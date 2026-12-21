package cover

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func near(c color.Color, r, g, b uint8) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(a uint32, b uint8) bool { x := int(a>>8) - int(b); return x > -24 && x < 24 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

func TestFallbackLetterboxAndCache(t *testing.T) {
	webp, err := os.ReadFile("testdata/wide.webp") // 64x32 red at 50% alpha
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/hd.webp" {
			http.NotFound(w, r)
			return
		}
		w.Write(webp)
	}))
	defer srv.Close()

	m := &Manager{HTTP: srv.Client(), CacheDir: t.TempDir(), Size: 100}
	urls := []string{srv.URL + "/hd.webp", srv.URL + "/logo.webp"}
	c, err := m.Get(context.Background(), "g", "s", urls)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != urls[1] {
		t.Fatalf("source %q", c.Source)
	}
	img := decode(t, c.JPEG)
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 100 {
		t.Fatalf("size %v", b)
	}
	if !near(img.At(50, 5), 0, 0, 0) {
		t.Errorf("letterbox not black: %v", img.At(50, 5))
	}
	if !near(img.At(50, 50), 128, 0, 0) {
		t.Errorf("alpha not flattened onto black: %v", img.At(50, 50))
	}

	m2 := &Manager{HTTP: srv.Client(), CacheDir: m.CacheDir, Size: 100}
	before := hits.Load()
	c2, err := m2.Get(context.Background(), "g", "s", urls)
	if err != nil || hits.Load() != before || !bytes.Equal(c2.JPEG, c.JPEG) || c2.Source != urls[1] {
		t.Fatalf("disk cache not used: err=%v hits=%d->%d", err, before, hits.Load())
	}
}

func TestOverride(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "g"), 0o755)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for i := range img.Pix {
		img.Pix[i] = 255 // opaque white
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	os.WriteFile(filepath.Join(dir, "g.png"), buf.Bytes(), 0o644)

	m := &Manager{CacheDir: t.TempDir(), Overrides: dir, Size: 64}
	c, err := m.Get(context.Background(), "g", "s", nil)
	if err != nil {
		t.Fatal(err)
	}
	out := decode(t, c.JPEG)
	if !near(out.At(0, 0), 255, 255, 255) || out.Bounds().Dx() != 64 {
		t.Fatalf("override not used unpadded: %v %v", out.At(0, 0), out.Bounds())
	}
	if _, err := (&Manager{CacheDir: t.TempDir()}).Get(context.Background(), "x", "y", nil); err == nil {
		t.Fatal("expected error with no sources")
	}
}
