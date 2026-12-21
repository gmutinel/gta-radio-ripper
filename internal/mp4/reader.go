// Package mp4 reads the sample tables of an audio MP4/M4A and writes
// standalone M4A files for time ranges without re-encoding.
package mp4

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Track holds everything needed to cut the first audio track of a file.
type Track struct {
	Timescale  uint32 // media timescale (usually the sample rate)
	MediaTime  int64  // first edit's media_time (encoder priming), in media units
	Presented  int64  // presentation duration in media units (from elst or media)
	Stsd       []byte // raw 'stsd' box, copied verbatim into outputs
	Sizes      []uint32
	Offsets    []int64
	Times      []int64 // decode time of each sample; len = samples+1
	MoovEnd    int64   // file offset where 'moov' ends
	SampleRate uint32
	Channels   uint16
}

func (t *Track) Duration() float64 { return float64(t.Presented) / float64(t.Timescale) }

type box struct {
	typ        string
	start, end int64 // whole box
	data       int64 // payload start
}

func readBox(r io.ReaderAt, off, limit int64) (box, error) {
	var h [16]byte
	if _, err := r.ReadAt(h[:8], off); err != nil {
		return box{}, err
	}
	size := int64(binary.BigEndian.Uint32(h[:4]))
	b := box{typ: string(h[4:8]), start: off, data: off + 8}
	switch size {
	case 1:
		if _, err := r.ReadAt(h[8:16], off+8); err != nil {
			return box{}, err
		}
		size = int64(binary.BigEndian.Uint64(h[8:16]))
		b.data = off + 16
	case 0:
		if limit <= 0 {
			return box{}, errors.New("mp4: open-ended box with unknown size")
		}
		size = limit - off
	}
	if size < b.data-off || (limit > 0 && off+size > limit) {
		return box{}, fmt.Errorf("mp4: bad %q box size %d at %d", b.typ, size, off)
	}
	b.end = off + size
	return b, nil
}

func children(r io.ReaderAt, start, end int64) ([]box, error) {
	var out []box
	for off := start; off+8 <= end; {
		b, err := readBox(r, off, end)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
		off = b.end
	}
	return out, nil
}

func find(bs []box, typ string) (box, bool) {
	for _, b := range bs {
		if b.typ == typ {
			return b, true
		}
	}
	return box{}, false
}

func payload(r io.ReaderAt, b box) ([]byte, error) {
	n := b.end - b.data
	if n > 256<<20 {
		return nil, fmt.Errorf("mp4: %q box too large", b.typ)
	}
	buf := make([]byte, n)
	_, err := r.ReadAt(buf, b.data)
	return buf, err
}

// ReadTrack locates 'moov' by walking top-level boxes (reading only headers
// until moov) and parses the first sound track. size may be <=0 if unknown;
// r may block until bytes are available (growing download).
func ReadTrack(r io.ReaderAt, size int64) (*Track, error) {
	var moov box
	for off := int64(0); ; {
		if size > 0 && off >= size {
			return nil, errors.New("mp4: no moov box")
		}
		b, err := readBox(r, off, size)
		if err != nil {
			return nil, fmt.Errorf("mp4: reading top-level box: %w", err)
		}
		if b.typ == "moov" {
			moov = b
			break
		}
		off = b.end
	}
	kids, err := children(r, moov.data, moov.end)
	if err != nil {
		return nil, err
	}
	var movieTS uint32
	if mvhd, ok := find(kids, "mvhd"); ok {
		p, err := payload(r, mvhd)
		if err != nil {
			return nil, err
		}
		if p[0] == 1 && len(p) >= 24 {
			movieTS = binary.BigEndian.Uint32(p[20:24])
		} else if p[0] == 0 && len(p) >= 16 {
			movieTS = binary.BigEndian.Uint32(p[12:16])
		}
	}
	for _, k := range kids {
		if k.typ != "trak" {
			continue
		}
		t, err := parseTrak(r, k, movieTS)
		if err != nil {
			return nil, err
		}
		if t != nil {
			t.MoovEnd = moov.end
			return t, nil
		}
	}
	return nil, errors.New("mp4: no audio track")
}

func parseTrak(r io.ReaderAt, trak box, movieTS uint32) (*Track, error) {
	tk, err := children(r, trak.data, trak.end)
	if err != nil {
		return nil, err
	}
	mdia, ok := find(tk, "mdia")
	if !ok {
		return nil, nil
	}
	md, err := children(r, mdia.data, mdia.end)
	if err != nil {
		return nil, err
	}
	hdlr, ok := find(md, "hdlr")
	if !ok {
		return nil, nil
	}
	hp, err := payload(r, hdlr)
	if err != nil {
		return nil, err
	}
	if len(hp) < 12 || string(hp[8:12]) != "soun" {
		return nil, nil
	}
	t := &Track{}
	mdhd, ok := find(md, "mdhd")
	if !ok {
		return nil, errors.New("mp4: missing mdhd")
	}
	mp, err := payload(r, mdhd)
	if err != nil {
		return nil, err
	}
	if len(mp) >= 24 && mp[0] == 1 {
		t.Timescale = binary.BigEndian.Uint32(mp[20:24])
	} else if len(mp) >= 16 {
		t.Timescale = binary.BigEndian.Uint32(mp[12:16])
	}
	if t.Timescale == 0 {
		return nil, errors.New("mp4: zero timescale")
	}
	minf, ok := find(md, "minf")
	if !ok {
		return nil, errors.New("mp4: missing minf")
	}
	mi, err := children(r, minf.data, minf.end)
	if err != nil {
		return nil, err
	}
	stbl, ok := find(mi, "stbl")
	if !ok {
		return nil, errors.New("mp4: missing stbl")
	}
	st, err := children(r, stbl.data, stbl.end)
	if err != nil {
		return nil, err
	}
	get := func(typ string) ([]byte, error) {
		b, ok := find(st, typ)
		if !ok {
			return nil, nil
		}
		return payload(r, b)
	}
	stsd, ok := find(st, "stsd")
	if !ok {
		return nil, errors.New("mp4: missing stsd")
	}
	raw := make([]byte, stsd.end-stsd.start)
	if _, err := r.ReadAt(raw, stsd.start); err != nil {
		return nil, err
	}
	t.Stsd = raw
	// stsd: fullbox(4) count(4) entry: size(4) fmt(4) reserved(6) dref(2) reserved(8) channels(2) bits(2) ... rate(4 @ +32)
	if len(raw) >= 16+36 {
		e := raw[16:]
		t.Channels = binary.BigEndian.Uint16(e[24:26])
		t.SampleRate = binary.BigEndian.Uint32(e[32:36]) >> 16
	}

	stts, err := get("stts")
	if err != nil {
		return nil, err
	}
	stsz, err := get("stsz")
	if err != nil {
		return nil, err
	}
	stsc, err := get("stsc")
	if err != nil {
		return nil, err
	}
	stco, err := get("stco")
	if err != nil {
		return nil, err
	}
	co64, err := get("co64")
	if err != nil {
		return nil, err
	}
	if stts == nil || stsz == nil || stsc == nil || (stco == nil && co64 == nil) {
		return nil, errors.New("mp4: incomplete sample table (stz2/fragmented files unsupported)")
	}
	if err := t.buildTables(stts, stsz, stsc, stco, co64); err != nil {
		return nil, err
	}

	t.Presented = t.Times[len(t.Times)-1]
	if edts, ok := find(tk, "edts"); ok {
		ed, err := children(r, edts.data, edts.end)
		if err != nil {
			return nil, err
		}
		if elst, ok := find(ed, "elst"); ok {
			p, err := payload(r, elst)
			if err != nil {
				return nil, err
			}
			t.applyEdit(p, movieTS)
		}
	}
	return t, nil
}

func (t *Track) applyEdit(p []byte, movieTS uint32) {
	if len(p) < 8 {
		return
	}
	n := binary.BigEndian.Uint32(p[4:8])
	v1 := p[0] == 1
	off := 8
	for i := uint32(0); i < n; i++ {
		var dur, mt int64
		if v1 {
			if off+20 > len(p) {
				return
			}
			dur = int64(binary.BigEndian.Uint64(p[off:]))
			mt = int64(binary.BigEndian.Uint64(p[off+8:]))
			off += 20
		} else {
			if off+12 > len(p) {
				return
			}
			dur = int64(binary.BigEndian.Uint32(p[off:]))
			mt = int64(int32(binary.BigEndian.Uint32(p[off+4:])))
			off += 12
		}
		if mt < 0 {
			continue // empty edit (leading silence); ignore
		}
		t.MediaTime = mt
		if movieTS > 0 && dur > 0 {
			t.Presented = dur * int64(t.Timescale) / int64(movieTS)
		} else {
			t.Presented = t.Times[len(t.Times)-1] - mt
		}
		if max := t.Times[len(t.Times)-1] - mt; t.Presented > max {
			t.Presented = max
		}
		return // only the first real edit is meaningful for audio
	}
}

func (t *Track) buildTables(stts, stsz, stsc, stco, co64 []byte) error {
	u32 := binary.BigEndian.Uint32
	if len(stsz) < 12 || len(stts) < 8 || len(stsc) < 8 || (co64 != nil && len(co64) < 8) || (co64 == nil && len(stco) < 8) {
		return errors.New("mp4: truncated sample table")
	}
	fixed := u32(stsz[4:])
	count := int(u32(stsz[8:]))
	if count <= 0 || count > 50_000_000 {
		return fmt.Errorf("mp4: implausible sample count %d", count)
	}
	if fixed == 0 && len(stsz) < 12+4*count {
		return errors.New("mp4: short stsz table")
	}
	t.Sizes = make([]uint32, count)
	for i := range t.Sizes {
		if fixed != 0 {
			t.Sizes[i] = fixed
		} else {
			t.Sizes[i] = u32(stsz[12+4*i:])
		}
	}

	t.Times = make([]int64, 0, count+1)
	var now int64
	n := int(u32(stts[4:]))
	for i := 0; i < n && 8+8*i+8 <= len(stts); i++ {
		c := int(u32(stts[8+8*i:]))
		d := int64(u32(stts[12+8*i:]))
		for j := 0; j < c && len(t.Times) < count; j++ {
			t.Times = append(t.Times, now)
			now += d
		}
	}
	if len(t.Times) != count {
		return fmt.Errorf("mp4: stts covers %d of %d samples", len(t.Times), count)
	}
	t.Times = append(t.Times, now)

	var chunks []int64
	if co64 != nil {
		cn := int(u32(co64[4:]))
		for i := 0; i < cn && 8+8*i+8 <= len(co64); i++ {
			chunks = append(chunks, int64(binary.BigEndian.Uint64(co64[8+8*i:])))
		}
	} else {
		cn := int(u32(stco[4:]))
		for i := 0; i < cn && 8+4*i+4 <= len(stco); i++ {
			chunks = append(chunks, int64(u32(stco[8+4*i:])))
		}
	}
	type run struct{ first, per int }
	var runs []run
	rn := int(u32(stsc[4:]))
	for i := 0; i < rn && 8+12*i+12 <= len(stsc); i++ {
		runs = append(runs, run{int(u32(stsc[8+12*i:])), int(u32(stsc[12+12*i:]))})
	}
	t.Offsets = make([]int64, 0, count)
	s := 0
	for ri, rr := range runs {
		last := len(chunks)
		if ri+1 < len(runs) {
			last = runs[ri+1].first - 1
		}
		for c := rr.first; c <= last && c-1 < len(chunks); c++ {
			off := chunks[c-1]
			for k := 0; k < rr.per && s < count; k++ {
				t.Offsets = append(t.Offsets, off)
				off += int64(t.Sizes[s])
				s++
			}
		}
	}
	if len(t.Offsets) != count {
		return fmt.Errorf("mp4: chunk map covers %d of %d samples", len(t.Offsets), count)
	}
	return nil
}
