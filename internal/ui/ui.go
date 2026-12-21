// Package ui renders pipeline progress on a terminal (or as plain log lines).
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-runewidth"
	"golang.org/x/term"

	"github.com/gmutinel/gta-radio-ripper/internal/rip"
)

type UI struct {
	out   io.Writer
	fd    int
	tty   bool
	color bool
	prog  *rip.Progress

	mu      sync.Mutex
	pending []rip.Event
	drawn   int
	samples []sample
	stop    chan struct{}
	stopped chan struct{}
	lastLog time.Time
}

type sample struct {
	t     time.Time
	bytes int64
	done  int64
}

// New returns a UI for stdout; plain forces line output even on a terminal.
func New(plain bool) *UI {
	fd := int(os.Stdout.Fd())
	tty := !plain && term.IsTerminal(fd) && enableVT(os.Stdout)
	return &UI{
		out:   os.Stdout,
		fd:    fd,
		tty:   tty,
		color: tty && os.Getenv("NO_COLOR") == "",
	}
}

func (u *UI) IsTTY() bool { return u.tty }

// Log is safe to call from any goroutine.
func (u *UI) Log(ev rip.Event) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.prog == nil || !u.tty {
		fmt.Fprintln(u.out, u.fmtEvent(ev))
		return
	}
	u.pending = append(u.pending, ev)
}

func (u *UI) paint(code, s string) string {
	if !u.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (u *UI) fmtEvent(ev rip.Event) string {
	switch ev.Kind {
	case rip.EvDone:
		return u.paint("32", "✓ ") + ev.Msg
	case rip.EvWarn:
		return u.paint("33", "! "+ev.Msg)
	case rip.EvError:
		return u.paint("31", "✗ "+ev.Msg)
	}
	return "  " + ev.Msg
}

// Start begins periodic rendering of prog until Stop is called.
func (u *UI) Start(prog *rip.Progress) {
	u.mu.Lock()
	u.prog = prog
	u.stop = make(chan struct{})
	u.stopped = make(chan struct{})
	u.lastLog = time.Now()
	u.mu.Unlock()
	go func() {
		defer close(u.stopped)
		interval := 200 * time.Millisecond
		if !u.tty {
			interval = time.Second
		}
		tk := time.NewTicker(interval)
		defer tk.Stop()
		for {
			select {
			case <-u.stop:
				u.render(true)
				return
			case <-tk.C:
				u.render(false)
			}
		}
	}()
}

func (u *UI) Stop() {
	if u.stop == nil {
		return
	}
	close(u.stop)
	<-u.stopped
	u.mu.Lock()
	u.prog = nil
	u.mu.Unlock()
}

func (u *UI) width() int {
	if w, _, err := term.GetSize(u.fd); err == nil && w > 20 {
		return w
	}
	return 100
}

func (u *UI) rates(now time.Time, p *rip.Progress) (bps, tps float64) {
	s := sample{now, p.BytesDone.Load(), p.TracksDone.Load()}
	u.samples = append(u.samples, s)
	cut := 0
	for cut < len(u.samples)-1 && now.Sub(u.samples[cut].t) > 8*time.Second {
		cut++
	}
	u.samples = u.samples[cut:]
	first := u.samples[0]
	if dt := now.Sub(first.t).Seconds(); dt > 0.5 {
		bps = float64(s.bytes-first.bytes) / dt
		tps = float64(s.done-first.done) / dt
	}
	if el := now.Sub(p.Start).Seconds(); bps <= 0 && el > 1 {
		bps = float64(s.bytes) / el
	}
	return
}

func (u *UI) render(final bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	p := u.prog
	if p == nil {
		return
	}
	now := time.Now()
	bps, tps := u.rates(now, p)
	status := u.status(p, now, bps, tps, final)
	if !u.tty {
		if final || now.Sub(u.lastLog) >= 10*time.Second {
			u.lastLog = now
			fmt.Fprintln(u.out, status[0]+" | "+status[1])
		}
		return
	}
	w := u.width()
	var b strings.Builder
	if u.drawn > 0 {
		fmt.Fprintf(&b, "\x1b[%dF", u.drawn)
	}
	b.WriteString("\x1b[J")
	for _, ev := range u.pending {
		b.WriteString(u.fmtEvent(ev))
		b.WriteByte('\n')
	}
	u.pending = u.pending[:0]
	for _, l := range status {
		b.WriteString(u.fit(l, w-1))
		b.WriteByte('\n')
	}
	u.drawn = len(status)
	if final {
		u.drawn = 0
	}
	io.WriteString(u.out, b.String())
}

// fit truncates a line to the terminal width, ignoring ANSI sequences.
func (u *UI) fit(s string, w int) string {
	if u.color {
		plain := stripANSI(s)
		if runewidth.StringWidth(plain) <= w {
			return s
		}
		return runewidth.Truncate(plain, w, "…")
	}
	return runewidth.Truncate(s, w, "…")
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (u *UI) status(p *rip.Progress, now time.Time, bps, tps float64, final bool) []string {
	bt, bd := p.BytesTotal.Load(), p.BytesDone.Load()
	tt, td, tf := p.TracksTotal.Load(), p.TracksDone.Load(), p.TracksFailed.Load()
	st, sd, sf := p.SourcesTotal.Load(), p.SourcesDone.Load(), p.SourcesFailed.Load()
	elapsed := now.Sub(p.Start)

	frac := 0.0
	switch {
	case bt > 0 && bd < bt:
		frac = 0.9*float64(bd)/float64(bt) + 0.1*ratio(td+tf, tt)
	case tt > 0:
		frac = 0.9 + 0.1*ratio(td+tf, tt)
		if bt == 0 {
			frac = ratio(td+tf, tt)
		}
	default:
		frac = 1
	}
	eta := "--:--"
	if bt > bd && bps > 0 {
		eta = dur(time.Duration(float64(bt-bd) / bps * float64(time.Second)))
	} else if tt > td+tf && tps > 0 {
		eta = dur(time.Duration(float64(tt-td-tf) / tps * float64(time.Second)))
	} else if final || (tt > 0 && td+tf >= tt) {
		eta = "0:00"
	}

	l1 := fmt.Sprintf("Sources %d/%d", sd, st)
	if sf > 0 {
		l1 += u.paint("31", fmt.Sprintf(" (%d failed)", sf))
	}
	l1 += fmt.Sprintf(" · Tracks %d/%d", td, tt)
	if c := p.TracksCached.Load(); c > 0 {
		l1 += fmt.Sprintf(" (+%d already done)", c)
	}
	if tf > 0 {
		l1 += u.paint("33", fmt.Sprintf(" · %d failed", tf))
	}
	if q := p.EncodeQueued.Load(); q > 0 {
		l1 += fmt.Sprintf(" · encoding %d", q)
	}
	l2 := fmt.Sprintf("%s %5.1f%%  %s / %s  %s/s  elapsed %s  ETA %s",
		u.bar(frac, 24), 100*frac, size(bd), size(bt), size(int64(bps)), dur(elapsed), eta)
	lines := []string{l1, l2}
	if u.tty && !final {
		act := p.Active()
		const maxRows = 8
		for i, a := range act {
			if i == maxRows {
				lines = append(lines, fmt.Sprintf("  … %d more", len(act)-maxRows))
				break
			}
			have := a.Have.Load()
			cut := fmt.Sprintf("cut %d/%d", a.Cut.Load(), a.Total.Load())
			if a.Download.Load() {
				lines = append(lines, fmt.Sprintf("  ↓ %s %3.0f%% %s/%s  %s  %s",
					u.bar(ratio(have, a.Size), 12), 100*ratio(have, a.Size), size(have), size(a.Size), cut, a.Label))
			} else {
				lines = append(lines, fmt.Sprintf("  ✂ %s %s  %s", u.bar(ratio(int64(a.Cut.Load()), int64(a.Total.Load())), 12), cut, a.Label))
			}
		}
	}
	return lines
}

func ratio(a, b int64) float64 {
	if b <= 0 {
		return 0
	}
	return min(1, float64(a)/float64(b))
}

func (u *UI) bar(f float64, w int) string {
	n := int(f*float64(w) + 0.5)
	return u.paint("36", strings.Repeat("█", n)) + u.paint("2", strings.Repeat("░", w-n))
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
