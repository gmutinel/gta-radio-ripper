package rip

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gmutinel/gta-radio-ripper/internal/catalog"
	"github.com/gmutinel/gta-radio-ripper/internal/cover"
	"github.com/gmutinel/gta-radio-ripper/internal/dl"
	"github.com/gmutinel/gta-radio-ripper/internal/mp4"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Game: Two & Co":         "Game - Two & Co",
		`AC/DC "Live"?`:          "AC-DC 'Live'",
		"con":                    "_con",
		"nul.txt":                "_nul.txt",
		"trailing... ":           "trailing",
		"a\tb\x00c  d":           "abc d",
		"<x>|y*":                 "(x)-y",
		"":                       "_",
		"Ünïcödé — ok":           "Ünïcödé — ok",
		strings.Repeat("é", 100): strings.Repeat("é", 75),
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestState(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.jsonl")
	s, err := OpenState(p)
	if err != nil {
		t.Fatal(err)
	}
	s.Mark("a/1.m4a", "k1")
	s.Mark("a/1.m4a", "k2")
	s.Mark("a/2.m4a", "k3")
	s.Close()
	s, err = OpenState(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Done("a/1.m4a", "k1") || !s.Done("a/1.m4a", "k2") || !s.Done("a/2.m4a", "k3") || s.Done("x", "k3") {
		t.Fatal("state not restored correctly")
	}
}

// fakeSite serves the 12 s sweep fixture as the audio of one source shared by
// two games, honouring Range/If-Range like the real CDN.
type fakeSite struct {
	data   []byte
	etag   string
	cut    atomic.Int64 // >0: abort the body after this many bytes
	ranged atomic.Int64 // last Range start seen
	gets   atomic.Int32
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/stations/") {
		http.NotFound(w, r) // no covers: must only warn
		return
	}
	w.Header().Set("ETag", f.etag)
	if r.Method == http.MethodGet {
		f.gets.Add(1)
		if rg := r.Header.Get("Range"); rg != "" {
			var n int64
			for _, c := range strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-") {
				n = n*10 + int64(c-'0')
			}
			f.ranged.Store(n)
		}
		if n := f.cut.Load(); n > 0 && r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(f.data)))
			w.WriteHeader(http.StatusOK)
			w.Write(f.data[:n])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
	}
	http.ServeContent(w, r, "a.m4a", time.Time{}, strings.NewReader(string(f.data)))
}

func newRipper(t *testing.T, srvURL, out string, client *http.Client) *Ripper {
	tracks := []catalog.Track{{T: 2, Title: "Art — One"}, {T: 5.5, Title: "Two: Live"}, {T: 9, Title: "Three"}}
	mk := func(game string) *catalog.Station {
		return &catalog.Station{Game: game, ID: "st", Name: "Station", YT: "SRC", Duration: 12, Tracks: tracks}
	}
	cat := &catalog.Catalog{Schema: catalog.SchemaVer, Site: srvURL, AudioBase: srvURL, Games: []*catalog.Game{
		{ID: "g1", Title: "Game One", Short: "G1", Year: 2013, Stations: []*catalog.Station{mk("g1")}},
		{ID: "g2", Title: "Game: Two", Short: "G2", Year: 2013, Stations: []*catalog.Station{mk("g2")}},
	}}
	cache := filepath.Join(out, ".gtarip")
	os.MkdirAll(cache, 0o755)
	st, err := OpenState(filepath.Join(cache, "state.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Ripper{
		Cat:    cat,
		Opt:    Options{OutDir: out, CacheDir: cache, Format: "m4a", Downloads: 2, CoverMode: "both", Intro: true, Playlists: true},
		DL:     &dl.Client{HTTP: client, UserAgent: "test"},
		Covers: &cover.Manager{HTTP: client, CacheDir: filepath.Join(cache, "covers"), Size: 64},
		State:  st,
	}
}

func run(t *testing.T, r *Ripper) (*Plan, *Progress, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	plan, err := r.Plan(ctx, r.Cat.Stations())
	if err != nil {
		t.Fatal(err)
	}
	prog := NewProgress(nil)
	return plan, prog, r.Run(ctx, plan, prog)
}

func TestRipResumeDedupe(t *testing.T) {
	data, err := os.ReadFile("../mp4/testdata/sweep.m4a")
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum(data)
	site := &fakeSite{data: data, etag: `"` + hex.EncodeToString(sum[:]) + `"`}
	srv := httptest.NewServer(site)
	defer srv.Close()
	out := t.TempDir()

	// 1st run: the connection drops half way and there are no retries.
	site.cut.Store(int64(len(data) / 2))
	r := newRipper(t, srv.URL, out, srv.Client())
	if _, _, err := run(t, r); err == nil {
		t.Fatal("expected failure on truncated download")
	}
	meta, err := dl.ReadMeta(r.sourcePath("SRC"))
	if err != nil || meta.Complete {
		t.Fatalf("partial meta: %+v %v", meta, err)
	}

	// 2nd run resumes with a Range request and writes both games' tracks from one download.
	site.cut.Store(0)
	r = newRipper(t, srv.URL, out, srv.Client())
	plan, prog, err := run(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Jobs) != 1 {
		t.Fatalf("jobs = %d, want 1 shared source", len(plan.Jobs))
	}
	if got := site.ranged.Load(); got != int64(len(data)/2) {
		t.Fatalf("resume range start = %d, want %d", got, len(data)/2)
	}
	if prog.TracksDone.Load() != 8 || prog.TracksFailed.Load() != 0 {
		t.Fatalf("done=%d failed=%d", prog.TracksDone.Load(), prog.TracksFailed.Load())
	}
	if _, err := os.Stat(r.sourcePath("SRC")); !os.IsNotExist(err) {
		t.Fatal("source should be removed after success")
	}
	want := map[string]float64{"00 - Intro.m4a": 2, "01 - Art — One.m4a": 3.5, "02 - Two - Live.m4a": 3.5, "03 - Three.m4a": 3}
	for _, game := range []string{"Game One", "Game - Two"} {
		dir := filepath.Join(out, game, "Station")
		for name, dur := range want {
			f, err := os.Open(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			fi, _ := f.Stat()
			tr, err := mp4.ReadTrack(f, fi.Size())
			f.Close()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got := tr.Duration(); got < dur-0.001 || got > dur+0.001 {
				t.Errorf("%s/%s duration %.4f, want %.1f", game, name, got, dur)
			}
		}
		if b, err := os.ReadFile(filepath.Join(dir, "Station.m3u8")); err != nil || !strings.Contains(string(b), "#EXTINF:3,Station - Three") {
			t.Errorf("playlist: %q %v", b, err)
		}
	}

	// 3rd run: nothing left to do, no download.
	gets := site.gets.Load()
	r = newRipper(t, srv.URL, out, srv.Client())
	plan, prog, err = run(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, pending, cached := plan.Totals(); pending != 0 || cached != 8 || site.gets.Load() != gets {
		t.Fatalf("rerun: pending=%d cached=%d gets %d->%d", pending, cached, gets, site.gets.Load())
	}

	// Deleting an output makes only that one pending again.
	os.Remove(filepath.Join(out, "Game One", "Station", "03 - Three.m4a"))
	r = newRipper(t, srv.URL, out, srv.Client())
	if _, prog, err = run(t, r); err != nil || prog.TracksDone.Load() != 1 {
		t.Fatalf("re-rip deleted file: done=%d err=%v", prog.TracksDone.Load(), err)
	}
}

func TestRipMP3EncodesWhileDownloading(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	data, err := os.ReadFile("../mp4/testdata/sweep.m4a")
	if err != nil {
		t.Fatal(err)
	}
	site := &fakeSite{data: data, etag: `"sweep"`}
	srv := httptest.NewServer(site)
	defer srv.Close()
	out := t.TempDir()
	r := newRipper(t, srv.URL, out, srv.Client())
	r.Opt.Format, r.Opt.MP3Quality, r.Opt.Encoders, r.Opt.FFmpeg = "mp3", 5, 3, ff
	_, prog, err := run(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if prog.TracksDone.Load() != 8 || prog.TracksFailed.Load() != 0 {
		t.Fatalf("done=%d failed=%d", prog.TracksDone.Load(), prog.TracksFailed.Load())
	}
	if n, q, run := prog.TracksReady.Load(), prog.EncodeQueued.Load(), prog.EncodeRunning.Load(); n != 0 || q != 0 || run != 0 {
		t.Fatalf("left over: ready=%d queued=%d running=%d", n, q, run)
	}
	for _, game := range []string{"Game One", "Game - Two"} {
		if fi, err := os.Stat(filepath.Join(out, game, "Station", "01 - Art — One.mp3")); err != nil || fi.Size() == 0 {
			t.Fatalf("%s: mp3 missing: %v", game, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.Opt.CacheDir, "tmp", "*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
