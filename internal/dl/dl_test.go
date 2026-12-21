package dl

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type server struct {
	data        []byte
	etag        string
	cutFirst    int  // abort the first GET after this many bytes (0 = never)
	ignoreRange bool // always answer 200 with the full body
	gets        atomic.Int32
	ranged      atomic.Int32
}

func newServer(t *testing.T, s *server) *httptest.Server {
	sum := md5.Sum(s.data)
	s.etag = `"` + hex.EncodeToString(sum[:]) + `"`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", s.etag)
		w.Header().Set("Accept-Ranges", "bytes")
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(s.data)))
			return
		}
		n := s.gets.Add(1)
		body, status := s.data, http.StatusOK
		if rg := r.Header.Get("Range"); rg != "" && !s.ignoreRange && r.Header.Get("If-Range") == s.etag {
			s.ranged.Add(1)
			start, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
			body, status = s.data[start:], http.StatusPartialContent
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(s.data)-1, len(s.data)))
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(status)
		if n == 1 && s.cutFirst > 0 {
			w.Write(body[:s.cutFirst])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.Write(body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	return b
}

func client() *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}, UserAgent: "test", Retries: 3}
}

func run(t *testing.T, c *Client, path, url string) (*GrowingFile, int64) {
	t.Helper()
	ctx := context.Background()
	info, err := c.Head(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	g, have, need, err := Open(path, url, info)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	var total atomic.Int64
	total.Add(have)
	if need {
		err = c.Fetch(ctx, g, path, url, info, have, func(d int64) { total.Add(d) })
		g.Finish(err)
		if err != nil {
			t.Fatal(err)
		}
	}
	return g, total.Load()
}

func TestResumeAfterDroppedConnection(t *testing.T) {
	s := &server{data: payload(3 << 20), cutFirst: 1 << 20}
	ts := newServer(t, s)
	path := filepath.Join(t.TempDir(), "a.m4a")
	g, total := run(t, client(), path, ts.URL+"/a.m4a")
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, s.data) || total != int64(len(s.data)) {
		t.Fatalf("content mismatch (len %d, progress %d)", len(got), total)
	}
	if s.ranged.Load() != 1 {
		t.Errorf("expected one ranged resume request, got %d", s.ranged.Load())
	}
	m, _ := ReadMeta(path)
	if !m.Complete || m.Verified != "md5" {
		t.Errorf("meta: %+v", m)
	}
	if g.Generation() != 0 {
		t.Errorf("resume must not discard data")
	}
	// Second run: nothing to download.
	before := s.gets.Load()
	run(t, client(), path, ts.URL+"/a.m4a")
	if s.gets.Load() != before {
		t.Error("complete file was downloaded again")
	}
}

func TestCorruptPartialIsRefetched(t *testing.T) {
	s := &server{data: payload(1 << 20)}
	ts := newServer(t, s)
	url := ts.URL + "/b.m4a"
	path := filepath.Join(t.TempDir(), "b.m4a")
	bad := append([]byte{}, s.data[:4096]...)
	bad[100] ^= 0xFF
	os.WriteFile(path, bad, 0o644)
	writeMeta(path, &Meta{URL: url, ETag: s.etag, Size: int64(len(s.data))})
	g, _ := run(t, client(), path, url)
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, s.data) {
		t.Fatal("content mismatch after checksum restart")
	}
	if g.Generation() == 0 {
		t.Error("restart must bump generation so consumers redo their work")
	}
}

func TestServerIgnoringRange(t *testing.T) {
	s := &server{data: payload(2 << 20), cutFirst: 512 << 10, ignoreRange: true}
	ts := newServer(t, s)
	path := filepath.Join(t.TempDir(), "c.m4a")
	_, total := run(t, client(), path, ts.URL+"/c.m4a")
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, s.data) || total != int64(len(s.data)) {
		t.Fatalf("content mismatch (progress %d)", total)
	}
}

func TestGrowingFileBlocksUntilAvailable(t *testing.T) {
	f, _ := os.Create(filepath.Join(t.TempDir(), "g"))
	g := NewGrowingFile(f, 0)
	defer g.Close()
	done := make(chan []byte)
	go func() {
		b := make([]byte, 4)
		g.ReadAt(b, 2)
		done <- b
	}()
	select {
	case <-done:
		t.Fatal("ReadAt returned before data was written")
	case <-time.After(50 * time.Millisecond):
	}
	f.WriteAt([]byte("abcdef"), 0)
	g.advance(6)
	if b := <-done; string(b) != "cdef" {
		t.Fatalf("got %q", b)
	}
	g.Finish(nil)
	if _, err := g.ReadAt(make([]byte, 1), 10); err == nil {
		t.Error("expected EOF past end of finished file")
	}
}
