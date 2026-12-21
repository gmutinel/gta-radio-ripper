package rip

import (
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Progress is shared between the pipeline (writer) and the UI (reader).
type Progress struct {
	Start time.Time

	BytesTotal, BytesDone      atomic.Int64 // bytes this run must transfer
	TracksTotal, TracksDone    atomic.Int64 // outputs this run must write
	TracksFailed, TracksCached atomic.Int64
	SourcesTotal, SourcesDone  atomic.Int64
	SourcesFailed              atomic.Int64
	EncodeQueued               atomic.Int64 // MP3 encodes submitted and not finished
	EncodeRunning              atomic.Int64 // ffmpeg processes running now
	// TracksReady counts tracks cut (and encoded) whose station is not yet
	// committed: together with TracksDone it gives a smooth track progress.
	TracksReady atomic.Int64

	mu     sync.Mutex
	active map[string]*Active
	seq    int
	logFn  func(Event)
}

type EventKind int

const (
	EvInfo EventKind = iota
	EvDone
	EvWarn
	EvError
)

type Event struct {
	Kind EventKind
	Msg  string
}

// Active describes one source currently being processed.
type Active struct {
	seq      int
	Label    string
	Size     int64
	Have     atomic.Int64
	Cut      atomic.Int32
	Total    atomic.Int32
	Download atomic.Bool  // still transferring
	Cutting  atomic.Bool  // extracting tracks from the source
	Encoding atomic.Int32 // ffmpeg processes running for this source
	Queued   atomic.Int32 // tracks waiting for a free MP3 encoder
	ready    atomic.Int64
}

func (p *Progress) ready(a *Active, n int64) {
	a.ready.Add(n)
	p.TracksReady.Add(n)
}

// Busy reports whether the source is being worked on right now, as opposed
// to waiting (for covers, or for MP3 encoders busy with other stations).
func (a *Active) Busy() bool {
	return a.Download.Load() || a.Cutting.Load() || a.Encoding.Load() > 0
}

func NewProgress(log func(Event)) *Progress {
	return &Progress{Start: time.Now(), active: map[string]*Active{}, logFn: log}
}

func (p *Progress) log(k EventKind, msg string) {
	if p.logFn != nil {
		p.logFn(Event{k, msg})
	}
}

func (p *Progress) begin(id, label string, size int64, total int) *Active {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	a := &Active{seq: p.seq, Label: label, Size: size}
	a.Total.Store(int32(total))
	p.active[id] = a
	return a
}

func (p *Progress) end(id string) {
	p.mu.Lock()
	delete(p.active, id)
	p.mu.Unlock()
}

// Active returns the in-flight sources in start order.
func (p *Progress) Active() []*Active {
	p.mu.Lock()
	out := make([]*Active, 0, len(p.active))
	for _, a := range p.active {
		out = append(out, a)
	}
	p.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func sizeStr(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
