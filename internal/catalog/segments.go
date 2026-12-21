package catalog

import (
	"fmt"
	"strings"
)

// Segment is one output file cut from a station recording.
type Segment struct {
	Index  int     // 1-based track number; 0 for the intro before the first track
	Total  int     // number of numbered tracks in the station
	Start  float64 // seconds
	End    float64 // seconds; <0 means "until the end of the recording"
	Title  string  // raw tracklist title
	Artist string
	Name   string
}

type SegmentOptions struct {
	Intro      bool // also emit the audio before the first listed track
	IgnoreSkip bool // ignore the site's skip ranges (repeats/filler)
}

// SplitTitle splits "Artist — Title"; titles without the separator have no artist.
func SplitTitle(s string) (artist, name string) {
	if a, n, ok := strings.Cut(s, " — "); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(n) != "" {
		return strings.TrimSpace(a), strings.TrimSpace(n)
	}
	return "", strings.TrimSpace(s)
}

func inSkip(t float64, skip [][2]float64) bool {
	for _, r := range skip {
		if t >= r[0] && t < r[1] {
			return true
		}
	}
	return false
}

// Segments turns the tracklist into cut ranges. Tracks starting inside a skip
// range are dropped and a track ends where the next track or skip range starts.
func (s *Station) Segments(opt SegmentOptions) ([]Segment, []string) {
	var warns []string
	skip := s.Skip
	if opt.IgnoreSkip {
		skip = nil
	}
	var kept []Track
	for _, t := range s.Tracks {
		if inSkip(t.T, skip) {
			warns = append(warns, fmt.Sprintf("%s: %q starts in a skipped range, dropped", s.Key(), t.Title))
			continue
		}
		if n := len(kept); n > 0 && t.T <= kept[n-1].T {
			warns = append(warns, fmt.Sprintf("%s: %q has a duplicate offset, dropped", s.Key(), t.Title))
			continue
		}
		kept = append(kept, t)
	}
	endAfter := func(t float64, next float64) float64 {
		end := next
		for _, r := range skip {
			if r[0] > t && (end < 0 || r[0] < end) {
				end = r[0]
			}
		}
		return end
	}
	var segs []Segment
	if opt.Intro && len(kept) > 0 && kept[0].T >= 1 && !inSkip(0, skip) {
		segs = append(segs, Segment{Index: 0, Total: len(kept), Start: 0, End: endAfter(0, kept[0].T), Title: "Intro", Name: "Intro"})
	}
	for i, t := range kept {
		next := -1.0
		if i+1 < len(kept) {
			next = kept[i+1].T
		}
		a, n := SplitTitle(t.Title)
		segs = append(segs, Segment{Index: i + 1, Total: len(kept), Start: t.T, End: endAfter(t.T, next), Title: t.Title, Artist: a, Name: n})
	}
	return segs, warns
}
