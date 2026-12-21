// Package cover builds square JPEG album art from station logos.
package cover

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type Cover struct {
	JPEG   []byte
	Hash   string // content hash, part of the output state key
	Source string // where it came from (URL or local file)
}

type Manager struct {
	HTTP       *http.Client
	UserAgent  string
	CacheDir   string // cached rendered covers
	Overrides  string // optional folder: <game>/<station>.{jpg,png,webp} or <game>.{...}
	Size       int
	Background color.Color

	mu    sync.Mutex
	cache map[string]*entry
}

type entry struct {
	once sync.Once
	c    *Cover
	err  error
}

var exts = []string{".jpg", ".jpeg", ".png", ".webp"}

// Get returns the cover for a station, trying local overrides first and then
// the remote candidates in order. Results are memoised and cached on disk.
func (m *Manager) Get(ctx context.Context, game, station string, urls []string) (*Cover, error) {
	key := game + "/" + station
	m.mu.Lock()
	if m.cache == nil {
		m.cache = map[string]*entry{}
	}
	e, ok := m.cache[key]
	if !ok {
		e = &entry{}
		m.cache[key] = e
	}
	m.mu.Unlock()
	e.once.Do(func() { e.c, e.err = m.load(ctx, game, station, urls) })
	return e.c, e.err
}

func (m *Manager) load(ctx context.Context, game, station string, urls []string) (*Cover, error) {
	if m.Overrides != "" {
		for _, base := range []string{filepath.Join(m.Overrides, game, station), filepath.Join(m.Overrides, game)} {
			for _, ext := range exts {
				p := base + ext
				b, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				out, err := m.render(b, 0)
				if err != nil {
					return nil, fmt.Errorf("cover override %s: %w", p, err)
				}
				return m.finish(out, p), nil
			}
		}
	}
	cached := filepath.Join(m.CacheDir, game, fmt.Sprintf("%s-%d.jpg", station, m.Size))
	if b, err := os.ReadFile(cached); err == nil && len(b) > 0 {
		src, _ := os.ReadFile(cached + ".src")
		return m.finish(b, string(src)), nil
	}
	var errs []error
	for _, u := range urls {
		raw, err := m.fetch(ctx, u)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out, err := m.render(raw, 0.06)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u, err))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cached), 0o755); err == nil {
			os.WriteFile(cached, out, 0o644)
			os.WriteFile(cached+".src", []byte(u), 0o644)
		}
		return m.finish(out, u), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("no cover available: %w", errors.Join(errs...))
}

func (m *Manager) finish(b []byte, src string) *Cover {
	h := sha1.Sum(b)
	return &Cover{JPEG: b, Hash: hex.EncodeToString(h[:8]), Source: src}
}

func (m *Manager) fetch(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", m.UserAgent)
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

// render letterboxes img onto a square canvas (pad = margin fraction) and
// encodes it as JPEG; transparency is flattened onto the background.
func (m *Manager) render(raw []byte, pad float64) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	size := m.Size
	if size <= 0 {
		size = 1000
	}
	bg := m.Background
	if bg == nil {
		bg = color.Black
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	sb := src.Bounds()
	inner := float64(size) * (1 - 2*pad)
	scale := min(inner/float64(sb.Dx()), inner/float64(sb.Dy()))
	w, h := int(float64(sb.Dx())*scale+0.5), int(float64(sb.Dy())*scale+0.5)
	x, y := (size-w)/2, (size-h)/2
	draw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), src, sb, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
