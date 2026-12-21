// Package dl downloads files with HTTP range resume, integrity checks and a
// readable "growing file" so consumers can process data while it arrives.
package dl

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GrowingFile is an io.ReaderAt over a file being written sequentially.
// ReadAt blocks until the requested bytes are written or the download ends.
type GrowingFile struct {
	f    *os.File
	mu   sync.Mutex
	cond *sync.Cond
	n    int64 // bytes available
	gen  int   // incremented whenever data is discarded and refetched
	done bool
	err  error
}

func NewGrowingFile(f *os.File, have int64) *GrowingFile {
	g := &GrowingFile{f: f, n: have}
	g.cond = sync.NewCond(&g.mu)
	return g
}

func (g *GrowingFile) advance(n int64) {
	g.mu.Lock()
	g.n = n
	g.mu.Unlock()
	g.cond.Broadcast()
}

func (g *GrowingFile) reset() {
	g.mu.Lock()
	g.n = 0
	g.gen++
	g.mu.Unlock()
	g.cond.Broadcast()
}

// Generation changes when previously readable bytes were discarded; readers
// that observed an older generation must redo their work.
func (g *GrowingFile) Generation() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gen
}

// Finish marks the file complete (err == nil) or failed.
func (g *GrowingFile) Finish(err error) {
	g.mu.Lock()
	g.done, g.err = true, err
	g.mu.Unlock()
	g.cond.Broadcast()
}

func (g *GrowingFile) Available() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.n
}

func (g *GrowingFile) ReadAt(p []byte, off int64) (int, error) {
	need := off + int64(len(p))
	g.mu.Lock()
	for g.n < need && !g.done {
		g.cond.Wait()
	}
	n, done, err := g.n, g.done, g.err
	g.mu.Unlock()
	if n < need {
		if err != nil {
			return 0, err
		}
		if done && off >= n {
			return 0, io.EOF
		}
	}
	return g.f.ReadAt(p, off)
}

func (g *GrowingFile) Close() error { return g.f.Close() }

// Meta is persisted next to the data file to make resume safe.
type Meta struct {
	URL      string    `json:"url"`
	ETag     string    `json:"etag"`
	Size     int64     `json:"size"`
	Complete bool      `json:"complete"`
	Verified string    `json:"verified,omitempty"` // "md5" when checked against the ETag
	Updated  time.Time `json:"updated"`
}

func metaPath(p string) string { return p + ".json" }

func ReadMeta(p string) (*Meta, error) {
	b, err := os.ReadFile(metaPath(p))
	if err != nil {
		return nil, err
	}
	var m Meta
	return &m, json.Unmarshal(b, &m)
}

func writeMeta(p string, m *Meta) error {
	m.Updated = time.Now().UTC()
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := metaPath(p) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, metaPath(p))
}

// Remove deletes a cached file and its metadata.
func Remove(p string) {
	os.Remove(p)
	os.Remove(metaPath(p))
}

// Info is what a HEAD request tells us about a remote file.
type Info struct {
	Size int64
	ETag string
}

type Client struct {
	HTTP      *http.Client
	UserAgent string
	Retries   int
}

func (c *Client) req(ctx context.Context, method, url string) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", c.UserAgent)
	return r, nil
}

func (c *Client) Head(ctx context.Context, url string) (Info, error) {
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 && !sleep(ctx, backoff(attempt)) {
			return Info{}, ctx.Err()
		}
		r, err := c.req(ctx, http.MethodHead, url)
		if err != nil {
			return Info{}, err
		}
		resp, err := c.HTTP.Do(r)
		if err != nil {
			last = err
			continue
		}
		resp.Body.Close()
		if retryable(resp.StatusCode) {
			last = fmt.Errorf("HEAD %s: %s", url, resp.Status)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return Info{}, fmt.Errorf("HEAD %s: %s", url, resp.Status)
		}
		return Info{Size: resp.ContentLength, ETag: resp.Header.Get("ETag")}, nil
	}
	return Info{}, last
}

var md5ETag = regexp.MustCompile(`^"?([0-9a-fA-F]{32})"?$`)

func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func backoff(attempt int) time.Duration {
	d := time.Second << min(attempt-1, 5)
	return min(d, 30*time.Second)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Progress receives the number of bytes added (negative on restart).
type Progress func(delta int64)

// Open prepares path for download. If the cached file is already complete
// and matches info, the returned GrowingFile is finished and needDownload false.
func Open(path string, url string, info Info) (g *GrowingFile, have int64, needDownload bool, err error) {
	m, merr := ReadMeta(path)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, 0, false, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, false, err
	}
	have = st.Size()
	sameRemote := merr == nil && m.URL == url && (info.ETag == "" || m.ETag == info.ETag) && (info.Size <= 0 || m.Size == info.Size)
	if !sameRemote {
		have = 0
		if err := f.Truncate(0); err != nil {
			f.Close()
			return nil, 0, false, err
		}
	}
	g = NewGrowingFile(f, have)
	if sameRemote && m.Complete && have == m.Size {
		g.Finish(nil)
		return g, have, false, nil
	}
	if have > info.Size && info.Size > 0 {
		have = 0
		f.Truncate(0)
		g.reset()
	}
	return g, have, true, nil
}

// Fetch downloads url into g's file starting at have, resuming on transient
// errors, then verifies size and (when the ETag is an MD5) content.
func (c *Client) Fetch(ctx context.Context, g *GrowingFile, path, url string, info Info, have int64, progress Progress) error {
	m := &Meta{URL: url, ETag: info.ETag, Size: info.Size}
	if err := writeMeta(path, m); err != nil {
		return err
	}
	restarted := false
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 && !sleep(ctx, backoff(attempt)) {
			return ctx.Err()
		}
		n, err := c.fetchOnce(ctx, g, url, info, have, progress)
		have = n
		if err == nil {
			if info.Size > 0 && have != info.Size {
				err = fmt.Errorf("size mismatch: got %d, want %d", have, info.Size)
			} else if hm := md5ETag.FindStringSubmatch(info.ETag); hm != nil {
				sum, herr := fileMD5(g.f, have)
				if herr != nil {
					return herr
				}
				if !strings.EqualFold(sum, hm[1]) {
					if restarted {
						return fmt.Errorf("checksum mismatch after full re-download (md5 %s, etag %s)", sum, hm[1])
					}
					// Corrupted (e.g. stale partial data): start over once.
					restarted = true
					progress(-have)
					have = 0
					g.f.Truncate(0)
					g.reset()
					last = errors.New("checksum mismatch, restarting")
					attempt--
					continue
				}
				m.Verified = "md5"
			}
			if err == nil {
				m.Complete = true
				if err := g.f.Sync(); err != nil {
					return err
				}
				return writeMeta(path, m)
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var perm permanentError
		if errors.As(err, &perm) {
			return err
		}
		last = err
	}
	return fmt.Errorf("download failed after %d attempts: %w", c.Retries+1, last)
}

type permanentError struct{ error }

func (c *Client) fetchOnce(ctx context.Context, g *GrowingFile, url string, info Info, have int64, progress Progress) (int64, error) {
	if info.Size > 0 && have == info.Size {
		return have, nil
	}
	r, err := c.req(ctx, http.MethodGet, url)
	if err != nil {
		return have, permanentError{err}
	}
	if have > 0 {
		r.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
		if info.ETag != "" {
			r.Header.Set("If-Range", info.ETag)
		}
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent && have > 0:
		start, ok := contentRangeStart(resp.Header.Get("Content-Range"))
		if !ok || start != have {
			return c.restart(g, have, progress, fmt.Errorf("unexpected Content-Range %q", resp.Header.Get("Content-Range")))
		}
	case resp.StatusCode == http.StatusOK:
		if have > 0 { // server ignored the range or the file changed
			progress(-have)
			have = 0
			if err := g.f.Truncate(0); err != nil {
				return 0, permanentError{err}
			}
			g.reset()
		}
		if et := resp.Header.Get("ETag"); info.ETag != "" && et != "" && et != info.ETag {
			return 0, permanentError{fmt.Errorf("remote file changed during download (ETag %s != %s); run again", et, info.ETag)}
		}
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return c.restart(g, have, progress, errors.New("range not satisfiable"))
	case retryable(resp.StatusCode):
		return have, fmt.Errorf("GET %s: %s", url, resp.Status)
	default:
		return have, permanentError{fmt.Errorf("GET %s: %s", url, resp.Status)}
	}

	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := g.f.WriteAt(buf[:n], have); err != nil {
				return have, permanentError{err}
			}
			have += int64(n)
			g.advance(have)
			progress(int64(n))
		}
		if rerr == io.EOF {
			return have, nil
		}
		if rerr != nil {
			return have, rerr
		}
	}
}

func (c *Client) restart(g *GrowingFile, have int64, progress Progress, cause error) (int64, error) {
	progress(-have)
	g.f.Truncate(0)
	g.reset()
	return 0, cause
}

func contentRangeStart(h string) (int64, bool) {
	// bytes 123-456/789
	h = strings.TrimPrefix(strings.TrimSpace(h), "bytes ")
	a, _, ok := strings.Cut(h, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(a, 10, 64)
	return n, err == nil
}

func fileMD5(f *os.File, n int64) (string, error) {
	h := md5.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, n)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
