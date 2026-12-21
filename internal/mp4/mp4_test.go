package mp4

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func openFixture(t *testing.T) (*os.File, *Track) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "sweep.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	st, _ := f.Stat()
	tr, err := ReadTrack(f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	return f, tr
}

func TestReadTrack(t *testing.T) {
	_, tr := openFixture(t)
	if tr.Timescale != 44100 || tr.SampleRate != 44100 || tr.Channels != 2 {
		t.Errorf("format: %+v", tr)
	}
	if tr.MediaTime != 1024 || tr.Presented != 12*44100 {
		t.Errorf("edit: media_time=%d presented=%d", tr.MediaTime, tr.Presented)
	}
	if len(tr.Sizes) != 518 || len(tr.Times) != 519 {
		t.Errorf("samples: %d", len(tr.Sizes))
	}
}

func TestResolvePreroll(t *testing.T) {
	_, tr := openFixture(t)
	r, err := tr.Resolve(2.5, 5)
	if err != nil {
		t.Fatal(err)
	}
	ms := int64(2.5*44100) + 1024
	if r.First != int(ms/1024)-1 || r.Skip != ms-int64(r.First)*1024 || r.Dur != int64(2.5*44100) {
		t.Errorf("range: %+v", r)
	}
	r0, _ := tr.Resolve(0, 1)
	if r0.First != 0 || r0.Skip != 1024 {
		t.Errorf("start range keeps source priming: %+v", r0)
	}
	rEnd, _ := tr.Resolve(11, -1)
	if rEnd.Last != len(tr.Sizes)-1 || rEnd.Dur != 44100 {
		t.Errorf("open end: %+v", rEnd)
	}
	if _, err := tr.Resolve(20, 30); err == nil {
		t.Error("expected error past end")
	}
}

func TestWriteRangeRoundTrip(t *testing.T) {
	f, tr := openFixture(t)
	r, err := tr.Resolve(2.5, 5)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	tags := &Tags{Title: "Sweep — è", Artist: "Test", Album: "A", Track: 2, TrackTotal: 5, Compilation: true, Cover: []byte("\xff\xd8\xff fakejpeg")}
	if err := tr.WriteRange(&out, f, r, tags); err != nil {
		t.Fatal(err)
	}
	back, err := ReadTrack(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if back.Presented != r.Dur || back.MediaTime != r.Skip || len(back.Sizes) != r.Last-r.First+1 {
		t.Errorf("round trip: presented=%d mediaTime=%d samples=%d", back.Presented, back.MediaTime, len(back.Sizes))
	}
	for i := range back.Sizes {
		a := make([]byte, back.Sizes[i])
		b := make([]byte, tr.Sizes[r.First+i])
		bytes.NewReader(out.Bytes()).ReadAt(a, back.Offsets[i])
		f.ReadAt(b, tr.Offsets[r.First+i])
		if !bytes.Equal(a, b) {
			t.Fatalf("sample %d differs", i)
		}
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed: skipping decode comparison")
	}
	dir := t.TempDir()
	cut := filepath.Join(dir, "cut.m4a")
	if err := os.WriteFile(cut, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pcm := func(p string) []int16 {
		o, err := exec.Command("ffmpeg", "-v", "error", "-i", p, "-f", "s16le", "-acodec", "pcm_s16le", "-").Output()
		if err != nil {
			t.Fatalf("ffmpeg decode %s: %v", p, err)
		}
		s := make([]int16, len(o)/2)
		binary.Read(bytes.NewReader(o), binary.LittleEndian, s)
		return s
	}
	src, got := pcm(filepath.Join("testdata", "sweep.m4a")), pcm(cut)
	want := src[int(2.5*44100)*2 : 5*44100*2]
	// Older decoders (e.g. ffmpeg 7.1) honour the start trim but not the end
	// trim of the edit list, so allow less than one AAC frame of tail.
	if len(got) < len(want) || len(got) >= len(want)+1024*2 {
		t.Fatalf("decoded %d samples, want %d (edit list not honoured?)", len(got)/2, len(want)/2)
	}
	got = got[:len(want)]
	maxDiff := 0
	for i := range want {
		d := int(got[i]) - int(want[i])
		if d < 0 {
			d = -d
		}
		maxDiff = max(maxDiff, d)
	}
	if maxDiff > 2 {
		t.Errorf("decoded audio differs from source range: max diff %d", maxDiff)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags=title,artist,track,compilation", "-of", "compact=p=0:nk=1", cut).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(probe, []byte("Sweep — è")) || !bytes.Contains(probe, []byte("2/5")) {
		t.Errorf("tags not read back by ffprobe: %s", probe)
	}
}
