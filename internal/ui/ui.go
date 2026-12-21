// Package ui renders pipeline progress: a full-screen view on terminals, or
// plain log lines when the output is redirected or --no-progress is set.
package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/gmutinel/gta-radio-ripper/internal/rip"
)

type UI struct {
	// Header is shown on top of the full-screen view.
	Header string
	// Hold keeps the final view on screen until the user presses Enter.
	Hold bool

	out io.Writer
	tty bool

	mu      sync.Mutex
	events  []logLine
	prog    *rip.Progress
	program *tea.Program
	done    chan struct{}
	stop    chan struct{}
	lastLog time.Time
	rate    rates
}

type logLine struct {
	at time.Time
	ev rip.Event
}

// New returns a UI for stdout; plain forces line output even on a terminal.
func New(plain bool) *UI {
	tty := !plain && term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stdin.Fd())) && enableVT(os.Stdout)
	return &UI{out: os.Stdout, tty: tty}
}

// IsTTY reports whether the full-screen view is used.
func (u *UI) IsTTY() bool { return u.tty }

// Log records an event; it is safe to call from any goroutine.
func (u *UI) Log(ev rip.Event) {
	l := logLine{time.Now(), ev}
	u.mu.Lock()
	u.events = append(u.events, l)
	p := u.program
	if p == nil {
		fmt.Fprintln(u.out, plainEvent(ev))
	}
	u.mu.Unlock()
	if p != nil {
		p.Send(l)
	}
}

func plainEvent(ev rip.Event) string {
	switch ev.Kind {
	case rip.EvDone:
		return "✓ " + ev.Msg
	case rip.EvWarn:
		return "! " + ev.Msg
	case rip.EvError:
		return "✗ " + ev.Msg
	}
	return "  " + ev.Msg
}

// Start shows the progress of prog until Stop is called. On a terminal,
// Ctrl+C in the view calls cancel.
func (u *UI) Start(prog *rip.Progress, cancel context.CancelFunc) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.prog = prog
	u.done = make(chan struct{})
	if !u.tty {
		u.stop = make(chan struct{})
		u.lastLog = time.Now()
		go u.plainLoop()
		return
	}
	m := newModel(u, prog, cancel, append([]logLine(nil), u.events...))
	u.program = tea.NewProgram(m, tea.WithOutput(u.out))
	go func() {
		defer close(u.done)
		// An external SIGINT/SIGTERM ends the program before the model sees
		// it: treat that as a stop request too.
		if _, err := u.program.Run(); err != nil {
			cancel()
		}
	}()
}

// Stop ends the progress display with a final summary line. With Hold set,
// it returns once the user has dismissed the final view.
func (u *UI) Stop(summary string, stopped bool) {
	u.mu.Lock()
	p, done := u.program, u.done
	u.mu.Unlock()
	if done == nil {
		return
	}
	if p != nil {
		p.Send(finishMsg{summary: summary, stopped: stopped})
		<-done
		u.mu.Lock()
		u.program = nil
		u.mu.Unlock()
		return
	}
	close(u.stop)
	<-done
}

func (u *UI) plainLoop() {
	defer close(u.done)
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for {
		select {
		case <-u.stop:
			s := u.rate.stats(u.prog, time.Now(), true)
			fmt.Fprintln(u.out, s.plain())
			return
		case now := <-tk.C:
			if now.Sub(u.lastLog) >= 10*time.Second {
				u.lastLog = now
				fmt.Fprintln(u.out, u.rate.stats(u.prog, now, false).plain())
			}
		}
	}
}

// Problems returns the warnings and errors logged so far.
func (u *UI) Problems() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	for _, l := range u.events {
		if l.ev.Kind == rip.EvWarn || l.ev.Kind == rip.EvError {
			out = append(out, plainEvent(l.ev))
		}
	}
	return out
}

type sample struct {
	t     time.Time
	bytes int64
	done  int64
}

// rates keeps a sliding window of samples to compute current speeds.
type rates struct{ samples []sample }

// stats is a snapshot of the overall progress.
type stats struct {
	frac                  float64
	bytesTotal, bytesDone int64
	bps                   float64
	elapsed               time.Duration
	eta                   string
	tracksTotal           int64
	tracksDone            int64
	tracksFailed          int64
	tracksCached          int64
	sourcesTotal          int64
	sourcesDone           int64
	sourcesFailed         int64
	encoding              int64
}

func (r *rates) stats(p *rip.Progress, now time.Time, final bool) stats {
	s := stats{
		bytesTotal: p.BytesTotal.Load(), bytesDone: p.BytesDone.Load(),
		tracksTotal: p.TracksTotal.Load(), tracksDone: p.TracksDone.Load(),
		tracksFailed: p.TracksFailed.Load(), tracksCached: p.TracksCached.Load(),
		sourcesTotal: p.SourcesTotal.Load(), sourcesDone: p.SourcesDone.Load(),
		sourcesFailed: p.SourcesFailed.Load(), encoding: p.EncodeQueued.Load(),
		elapsed: now.Sub(p.Start),
	}
	cur := sample{now, s.bytesDone, s.tracksDone}
	r.samples = append(r.samples, cur)
	cut := 0
	for cut < len(r.samples)-1 && now.Sub(r.samples[cut].t) > 8*time.Second {
		cut++
	}
	r.samples = r.samples[cut:]
	first := r.samples[0]
	var tps float64
	if dt := now.Sub(first.t).Seconds(); dt > 0.5 {
		s.bps = float64(cur.bytes-first.bytes) / dt
		tps = float64(cur.done-first.done) / dt
	}
	if el := s.elapsed.Seconds(); s.bps <= 0 && el > 1 && !final {
		s.bps = float64(cur.bytes) / el
	}

	finished := s.tracksDone + s.tracksFailed
	switch {
	case s.bytesTotal > 0 && s.bytesDone < s.bytesTotal:
		s.frac = 0.9*float64(s.bytesDone)/float64(s.bytesTotal) + 0.1*ratio(finished, s.tracksTotal)
	case s.tracksTotal > 0 && s.bytesTotal == 0:
		s.frac = ratio(finished, s.tracksTotal)
	case s.tracksTotal > 0:
		s.frac = 0.9 + 0.1*ratio(finished, s.tracksTotal)
	default:
		s.frac = 1
	}
	s.eta = "--:--"
	switch {
	case final || (s.tracksTotal > 0 && finished >= s.tracksTotal):
		s.eta = "0:00"
	case s.bytesTotal > s.bytesDone && s.bps > 0:
		s.eta = dur(time.Duration(float64(s.bytesTotal-s.bytesDone) / s.bps * float64(time.Second)))
	case s.tracksTotal > finished && tps > 0:
		s.eta = dur(time.Duration(float64(s.tracksTotal-finished) / tps * float64(time.Second)))
	}
	return s
}

func (s stats) plain() string {
	return fmt.Sprintf("Stations %d/%d (%d failed) | Tracks %d/%d (%d failed, %d already done) | %5.1f%%  %s / %s  %s/s  elapsed %s  ETA %s",
		s.sourcesDone, s.sourcesTotal, s.sourcesFailed, s.tracksDone, s.tracksTotal, s.tracksFailed, s.tracksCached,
		100*s.frac, size(s.bytesDone), size(s.bytesTotal), size(int64(s.bps)), dur(s.elapsed), s.eta)
}

func ratio(a, b int64) float64 {
	if b <= 0 {
		return 0
	}
	return min(1, float64(a)/float64(b))
}

func size(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	f, i := float64(n), 0
	for f >= unit && i < 4 {
		f /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", f, []string{"B", "KB", "MB", "GB", "TB"}[i])
}

func dur(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Size and Dur are exported for the CLI summaries.
func Size(n int64) string        { return size(n) }
func Dur(d time.Duration) string { return dur(d) }

// EnableVT turns on ANSI escape processing for f (a no-op outside Windows).
func EnableVT(f *os.File) bool { return enableVT(f) }

func repeat(s string, n int) string { return strings.Repeat(s, max(0, n)) }
