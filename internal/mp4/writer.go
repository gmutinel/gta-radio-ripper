package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
)

// Tags are iTunes-style metadata written into the output 'ilst'.
type Tags struct {
	Title, Artist, Album, AlbumArtist, Genre, Comment, Year, Tool string
	Track, TrackTotal                                             int
	Compilation                                                   bool
	Cover                                                         []byte // JPEG or PNG
}

// Range resolves a presentation time range (seconds) into the sample range to
// copy. One extra AAC frame is kept before the start as decoder pre-roll and
// trimmed through the edit list, so cuts are sample-accurate and click-free in
// players that honour edit lists / iTunSMPB.
type Range struct {
	First, Last int   // inclusive sample indexes to copy
	Skip        int64 // media units to trim at the start (edit media_time)
	Dur         int64 // presented media units
	EndOffset   int64 // file offset just past the last copied sample
}

func (t *Track) Resolve(start, end float64) (Range, error) {
	ts := float64(t.Timescale)
	ps := int64(start*ts + 0.5)
	pe := int64(end*ts + 0.5)
	if end < 0 || pe > t.Presented {
		pe = t.Presented
	}
	if ps < 0 {
		ps = 0
	}
	if ps >= pe {
		return Range{}, fmt.Errorf("mp4: empty range %.3f-%.3f (media %.3fs)", start, end, t.Duration())
	}
	ms, me := ps+t.MediaTime, pe+t.MediaTime
	n := len(t.Sizes)
	// sample containing media time x: last i with Times[i] <= x
	at := func(x int64) int {
		i := sort.Search(n, func(i int) bool { return t.Times[i] > x }) - 1
		if i < 0 {
			i = 0
		}
		return i
	}
	fs, fe := at(ms), at(me-1)
	first := fs
	if first > 0 {
		first-- // pre-roll
	}
	r := Range{First: first, Last: fe, Skip: ms - t.Times[first], Dur: me - ms}
	r.EndOffset = t.Offsets[fe] + int64(t.Sizes[fe])
	return r, nil
}

type bw struct{ bytes.Buffer }

func (b *bw) u8(v uint8)   { b.WriteByte(v) }
func (b *bw) u16(v uint16) { b.Write(binary.BigEndian.AppendUint16(nil, v)) }
func (b *bw) u32(v uint32) { b.Write(binary.BigEndian.AppendUint32(nil, v)) }
func (b *bw) u64(v uint64) { b.Write(binary.BigEndian.AppendUint64(nil, v)) }
func (b *bw) str(s string) { b.WriteString(s) }

func mkbox(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	out = binary.BigEndian.AppendUint32(out, uint32(n))
	out = append(out, typ...)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func full(version uint8, flags uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, uint32(version)<<24|flags&0xFFFFFF)
}

var matrix = []uint32{0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000}

func (t *Track) buildMoov(r Range, mdatPayload int64, tags *Tags) []byte {
	ts := t.Timescale
	samples := r.Last - r.First + 1
	mediaDur := t.Times[r.Last+1] - t.Times[r.First]

	var mvhd bw
	mvhd.Write(full(0, 0))
	mvhd.u32(0)
	mvhd.u32(0)
	mvhd.u32(ts)
	mvhd.u32(uint32(r.Dur))
	mvhd.u32(0x10000)
	mvhd.u16(0x100)
	mvhd.Write(make([]byte, 10))
	for _, m := range matrix {
		mvhd.u32(m)
	}
	mvhd.Write(make([]byte, 24))
	mvhd.u32(2)

	var tkhd bw
	tkhd.Write(full(0, 3))
	tkhd.u32(0)
	tkhd.u32(0)
	tkhd.u32(1)
	tkhd.u32(0)
	tkhd.u32(uint32(r.Dur))
	tkhd.Write(make([]byte, 8))
	tkhd.u16(0)
	tkhd.u16(1) // alternate group
	tkhd.u16(0x100)
	tkhd.u16(0)
	for _, m := range matrix {
		tkhd.u32(m)
	}
	tkhd.u32(0)
	tkhd.u32(0)

	var elst bw
	elst.Write(full(0, 0))
	elst.u32(1)
	elst.u32(uint32(r.Dur))
	elst.u32(uint32(r.Skip))
	elst.u32(0x10000)

	var mdhd bw
	mdhd.Write(full(0, 0))
	mdhd.u32(0)
	mdhd.u32(0)
	mdhd.u32(ts)
	mdhd.u32(uint32(mediaDur))
	mdhd.u16(0x55C4) // 'und'
	mdhd.u16(0)

	var hdlr bw
	hdlr.Write(full(0, 0))
	hdlr.u32(0)
	hdlr.str("soun")
	hdlr.Write(make([]byte, 12))
	hdlr.str("SoundHandler\x00")

	var smhd bw
	smhd.Write(full(0, 0))
	smhd.u32(0)

	var dref bw
	dref.Write(full(0, 0))
	dref.u32(1)
	dref.Write(mkbox("url ", full(0, 1)))

	// stts: run-length encode sample durations
	var sttsE bw
	entries := 0
	for i := r.First; i <= r.Last; {
		d := t.Times[i+1] - t.Times[i]
		j := i + 1
		for j <= r.Last && t.Times[j+1]-t.Times[j] == d {
			j++
		}
		sttsE.u32(uint32(j - i))
		sttsE.u32(uint32(d))
		entries++
		i = j
	}
	var stts bw
	stts.Write(full(0, 0))
	stts.u32(uint32(entries))
	stts.Write(sttsE.Bytes())

	var stsc bw
	stsc.Write(full(0, 0))
	stsc.u32(1)
	stsc.u32(1)
	stsc.u32(uint32(samples))
	stsc.u32(1)

	var stsz bw
	stsz.Write(full(0, 0))
	stsz.u32(0)
	stsz.u32(uint32(samples))
	for i := r.First; i <= r.Last; i++ {
		stsz.u32(t.Sizes[i])
	}

	var stco bw
	stco.Write(full(0, 0))
	stco.u32(1)
	stco.u32(uint32(mdatPayload))

	stbl := mkbox("stbl", t.Stsd, mkbox("stts", stts.Bytes()), mkbox("stsc", stsc.Bytes()), mkbox("stsz", stsz.Bytes()), mkbox("stco", stco.Bytes()))
	minf := mkbox("minf", mkbox("smhd", smhd.Bytes()), mkbox("dinf", mkbox("dref", dref.Bytes())), stbl)
	mdia := mkbox("mdia", mkbox("mdhd", mdhd.Bytes()), mkbox("hdlr", hdlr.Bytes()), minf)
	trak := mkbox("trak", mkbox("tkhd", tkhd.Bytes()), mkbox("edts", mkbox("elst", elst.Bytes())), mdia)

	padding := mediaDur - r.Skip - r.Dur
	smpb := fmt.Sprintf(" 00000000 %08X %08X %016X 00000000 00000000 00000000 00000000 00000000 00000000 00000000 00000000", r.Skip, padding, r.Dur)
	udta := mkbox("udta", metaBox(tags, smpb))
	return mkbox("moov", mkbox("mvhd", mvhd.Bytes()), trak, udta)
}

func dataAtom(typ uint32, payload []byte) []byte {
	var b bw
	b.u32(typ)
	b.u32(0)
	b.Write(payload)
	return mkbox("data", b.Bytes())
}

func metaBox(tags *Tags, smpb string) []byte {
	var items [][]byte
	text := func(name, v string) {
		if v != "" {
			items = append(items, mkbox(name, dataAtom(1, []byte(v))))
		}
	}
	if tags != nil {
		text("\xa9nam", tags.Title)
		text("\xa9ART", tags.Artist)
		text("\xa9alb", tags.Album)
		text("aART", tags.AlbumArtist)
		text("\xa9gen", tags.Genre)
		text("\xa9day", tags.Year)
		text("\xa9cmt", tags.Comment)
		text("\xa9too", tags.Tool)
		if tags.Track > 0 {
			var p bw
			p.u16(0)
			p.u16(uint16(tags.Track))
			p.u16(uint16(tags.TrackTotal))
			p.u16(0)
			items = append(items, mkbox("trkn", dataAtom(0, p.Bytes())))
		}
		if tags.Compilation {
			items = append(items, mkbox("cpil", dataAtom(21, []byte{1})))
		}
		if len(tags.Cover) > 0 {
			typ := uint32(13) // JPEG
			if bytes.HasPrefix(tags.Cover, []byte("\x89PNG")) {
				typ = 14
			}
			items = append(items, mkbox("covr", dataAtom(typ, tags.Cover)))
		}
	}
	var mean, name bw
	mean.Write(full(0, 0))
	mean.str("com.apple.iTunes")
	name.Write(full(0, 0))
	name.str("iTunSMPB")
	items = append(items, mkbox("----", mkbox("mean", mean.Bytes()), mkbox("name", name.Bytes()), dataAtom(1, []byte(smpb))))

	var hdlr bw
	hdlr.Write(full(0, 0))
	hdlr.u32(0)
	hdlr.str("mdir")
	hdlr.str("appl")
	hdlr.Write(make([]byte, 8))
	hdlr.u8(0)

	var ilst []byte
	for _, it := range items {
		ilst = append(ilst, it...)
	}
	return mkbox("meta", full(0, 0), mkbox("hdlr", hdlr.Bytes()), mkbox("ilst", ilst))
}

// WriteRange writes a standalone faststart M4A for r, reading sample data from src.
func (t *Track) WriteRange(w io.Writer, src io.ReaderAt, r Range, tags *Tags) error {
	if r.First < 0 || r.Last >= len(t.Sizes) || r.First > r.Last {
		return errors.New("mp4: invalid range")
	}
	ftyp := mkbox("ftyp", []byte("M4A \x00\x00\x02\x00M4A isomiso2mp42"))
	var dataLen int64
	for i := r.First; i <= r.Last; i++ {
		dataLen += int64(t.Sizes[i])
	}
	if dataLen > 0xFFFFFFFF-8 {
		return errors.New("mp4: segment too large")
	}
	moov := t.buildMoov(r, 0, tags)
	payloadAt := int64(len(ftyp)+len(moov)) + 8
	moov = t.buildMoov(r, payloadAt, tags) // same size, real chunk offset
	if _, err := w.Write(ftyp); err != nil {
		return err
	}
	if _, err := w.Write(moov); err != nil {
		return err
	}
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(dataLen+8))
	copy(hdr[4:], "mdat")
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	// Copy contiguous sample runs with single reads.
	buf := make([]byte, 0, 1<<20)
	for i := r.First; i <= r.Last; {
		start := t.Offsets[i]
		end := start + int64(t.Sizes[i])
		j := i + 1
		for j <= r.Last && t.Offsets[j] == end && end-start < 4<<20 {
			end += int64(t.Sizes[j])
			j++
		}
		if int64(cap(buf)) < end-start {
			buf = make([]byte, end-start)
		}
		chunk := buf[:end-start]
		if _, err := src.ReadAt(chunk, start); err != nil {
			return fmt.Errorf("mp4: reading samples at %d: %w", start, err)
		}
		if _, err := w.Write(chunk); err != nil {
			return err
		}
		i = j
	}
	return nil
}
