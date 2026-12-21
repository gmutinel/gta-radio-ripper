package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gmutinel/gta-radio-ripper/internal/rip"
)

var (
	sSection = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD21F")).Bold(true)
	sDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	sBarOn   = lipgloss.NewStyle().Foreground(lipgloss.Color("#DB35BB"))
	sBarCut  = lipgloss.NewStyle().Foreground(lipgloss.Color("#8A3DC1"))
	sBarOff  = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	sOK      = lipgloss.NewStyle().Foreground(lipgloss.Color("#4ADE80"))
	sWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD21F"))
	sErr     = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171"))
	sKey     = lipgloss.NewStyle().Foreground(lipgloss.Color("#FD5C88")).Bold(true)
	sStrong  = lipgloss.NewStyle().Bold(true)
)

type tickMsg time.Time

type finishMsg struct {
	summary string
	stopped bool
}

type model struct {
	u      *UI
	prog   *rip.Progress
	cancel context.CancelFunc
	rate   rates

	w, h int
	log  []logLine // oldest first; shown newest first
	// scroll is how many of the newest log lines are hidden above the view.
	scroll int
	warns  int
	errs   int

	snap     stats
	active   []activeRow
	peak     int
	stopping bool
	finished *finishMsg
}

type activeRow struct {
	label              string
	size, have         int64
	cut, total         int32
	download, cutting  bool
	encoding, enqueued int32
}

func (a activeRow) busy() bool { return a.download || a.cutting || a.encoding > 0 }

func newModel(u *UI, prog *rip.Progress, cancel context.CancelFunc, initial []logLine) *model {
	m := &model{u: u, prog: prog, cancel: cancel, w: 100, h: 30}
	for _, l := range initial {
		m.add(l)
	}
	m.refresh(false)
	return m
}

func (m *model) add(l logLine) {
	m.log = append(m.log, l)
	switch l.ev.Kind {
	case rip.EvWarn:
		m.warns++
	case rip.EvError:
		m.errs++
	}
	if m.scroll > 0 {
		m.scroll++ // keep the lines the user is reading in place
	}
}

func (m *model) refresh(final bool) {
	m.snap = m.rate.stats(m.prog, time.Now(), final)
	m.active = m.active[:0]
	if final {
		return
	}
	for _, a := range m.prog.Active() {
		m.active = append(m.active, activeRow{
			label: a.Label, size: a.Size, have: a.Have.Load(),
			cut: a.Cut.Load(), total: a.Total.Load(), download: a.Download.Load(),
			cutting: a.Cutting.Load(), encoding: a.Encoding.Load(), enqueued: a.Queued.Load(),
		})
	}
}

func tick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd { return tick() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if m.finished != nil {
			return m, nil
		}
		m.refresh(false)
		return m, tick()
	case logLine:
		m.add(msg)
	case finishMsg:
		m.finished = &msg
		m.refresh(true)
		if !m.u.Hold || msg.stopped {
			return m, tea.Quit
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scrollBy(-3)
		case tea.MouseWheelDown:
			m.scrollBy(3)
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			if m.finished != nil {
				return m, tea.Quit
			}
			if msg.String() == "ctrl+c" && !m.stopping {
				m.stopping = true
				m.cancel()
			}
		case "enter", "space":
			if m.finished != nil {
				return m, tea.Quit
			}
		case "up", "k":
			m.scrollBy(-1)
		case "down", "j":
			m.scrollBy(1)
		case "pgup", "b":
			m.scrollBy(-max(1, m.logRows()-1))
		case "pgdown", "f":
			m.scrollBy(max(1, m.logRows()-1))
		case "home", "g":
			m.scroll = 0
		case "end", "G":
			m.scrollBy(len(m.log))
		}
	}
	return m, nil
}

func (m *model) scrollBy(n int) {
	m.scroll = max(0, min(m.scroll+n, len(m.log)-m.logRows()))
}

// logRows is how many log lines fit under the fixed sections.
func (m *model) logRows() int {
	return max(1, m.h-len(m.top())-2)
}

func (m *model) View() tea.View {
	top := m.top()
	rows := max(1, m.h-len(top)-2)
	m.scroll = max(0, min(m.scroll, len(m.log)-rows))

	lines := top
	title := sSection.Render("LOG") + sDim.Render("  newest first")
	if n := len(m.log); n > rows {
		first := m.scroll + 1
		last := min(n, m.scroll+rows)
		title += sDim.Render(fmt.Sprintf("  ·  %d-%d of %d  ·  ↑/↓ pgup/pgdn home/end, mouse wheel", first, last, n))
	}
	lines = append(lines, title)
	for i := 0; i < rows; i++ {
		idx := len(m.log) - 1 - m.scroll - i
		if idx < 0 {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, "  "+m.fmtLog(m.log[idx]))
	}
	lines = append(lines, m.footer())
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.w, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m *model) fmtLog(l logLine) string {
	t := sDim.Render(l.at.Format("15:04:05")) + " "
	switch l.ev.Kind {
	case rip.EvDone:
		return t + sOK.Render("✓ ") + l.ev.Msg
	case rip.EvWarn:
		return t + sWarn.Render("! "+l.ev.Msg)
	case rip.EvError:
		return t + sErr.Render("✗ "+l.ev.Msg)
	}
	return t + "  " + l.ev.Msg
}

func (m *model) footer() string {
	if f := m.finished; f != nil {
		s := sStrong.Render(f.summary)
		if m.u.Hold && !f.stopped {
			s = sKey.Render("enter") + sDim.Render(": back to the menu  ·  ") + s
		}
		return s
	}
	if m.stopping {
		return sWarn.Render("Stopping … finished tracks are kept, run it again to resume.")
	}
	return sKey.Render("ctrl+c") + sDim.Render(": stop (resume later)  ·  ") + sKey.Render("↑/↓") + sDim.Render(": scroll log")
}

// top renders the fixed sections: header, overall progress and active work.
func (m *model) top() []string {
	s := m.snap
	var out []string
	if m.u.Header != "" {
		out = append(out, strings.Split(strings.TrimRight(m.u.Header, "\n"), "\n")...)
	}
	if m.u.Settings != "" {
		for _, l := range wrapParts(m.u.Settings, " · ", m.w-1) {
			out = append(out, sDim.Render(l))
		}
	}
	if len(out) > 0 {
		out = append(out, "")
	}

	out = append(out, sSection.Render("OVERALL"))
	bw := max(10, min(50, m.w-64))
	line := fmt.Sprintf("  %s %s  %s %s",
		bar(s.frac, bw, sBarOn), sStrong.Render(fmt.Sprintf("%5.1f%%", 100*s.frac)),
		sStrong.Render(fmt.Sprintf("%d/%d", s.tracksDone, s.tracksTotal)), sDim.Render("tracks"))
	line += fmt.Sprintf("   %s %s   %s %s", sDim.Render("ETA"), sStrong.Render(s.eta), sDim.Render("elapsed"), dur(s.elapsed))
	out = append(out, line)

	st := fmt.Sprintf("  %s %d/%d", sDim.Render("Stations"), s.sourcesDone, s.sourcesTotal)
	if s.sourcesFailed > 0 {
		st += sErr.Render(fmt.Sprintf(" (%d failed)", s.sourcesFailed))
	}
	st += fmt.Sprintf("   %s %s / %s", sDim.Render("Downloaded"), size(s.bytesDone), size(s.bytesTotal))
	if s.bytesDone < s.bytesTotal && m.finished == nil {
		st += sDim.Render(" at ") + size(int64(s.bps)) + "/s"
	}
	out = append(out, st)
	var extra []string
	if s.encRunning > 0 || s.encQueued > 0 {
		extra = append(extra, fmt.Sprintf("%s %d running, %d waiting", sDim.Render("MP3 encoders"), s.encRunning, max(0, s.encQueued-s.encRunning)))
	}
	if s.tracksCached > 0 {
		extra = append(extra, sDim.Render(fmt.Sprintf("%d tracks already done", s.tracksCached)))
	}
	if s.tracksFailed > 0 {
		extra = append(extra, sErr.Render(fmt.Sprintf("%d tracks failed", s.tracksFailed)))
	}
	if m.warns > 0 {
		extra = append(extra, sWarn.Render(fmt.Sprintf("%d warning(s)", m.warns)))
	}
	if len(extra) > 0 {
		out = append(out, "  "+strings.Join(extra, sDim.Render("   ·   ")))
	}
	out = append(out, "")

	var busy []activeRow
	waitEnc := 0
	for _, a := range m.active {
		if a.busy() {
			busy = append(busy, a)
		} else if a.enqueued > 0 {
			waitEnc++
		}
	}
	notStarted := s.sourcesTotal - s.sourcesDone - s.sourcesFailed - int64(len(m.active))

	// Leave at least 6 rows for the log.
	maxRows := max(1, min(8, m.h-len(out)-2-2-6))
	title := sSection.Render("NOW")
	switch {
	case m.finished != nil:
		title += sDim.Render("  idle")
	case len(busy) == 0:
		title += sDim.Render("  starting …")
	default:
		title += sDim.Render(fmt.Sprintf("  %d station file(s) in progress", len(busy)))
	}
	out = append(out, title)
	lw := 0
	for _, a := range busy {
		lw = max(lw, ansi.StringWidth(a.label))
	}
	lw = min(lw, max(16, m.w-60))
	for i, a := range busy {
		if i == maxRows-1 && len(busy) > maxRows {
			out = append(out, sDim.Render(fmt.Sprintf("  … and %d more", len(busy)-i)))
			break
		}
		label := ansi.Truncate(a.label, lw, "…")
		label += repeat(" ", lw-ansi.StringWidth(label))
		done := sDim.Render(fmt.Sprintf("%d/%d tracks", a.cut, a.total))
		switch {
		case a.download:
			f := ratio(a.have, a.size)
			out = append(out, fmt.Sprintf("  %s %s  %s %3.0f%%  %s / %s  %s",
				sBarOn.Render("↓"), label, bar(f, 14, sBarOn), 100*f, size(a.have), size(a.size), done))
		case a.cutting:
			f := ratio(int64(a.cut), int64(a.total))
			out = append(out, fmt.Sprintf("  %s %s  %s %3.0f%%  %s  %s",
				sBarCut.Render("✂"), label, bar(f, 14, sBarCut), 100*f, done, sDim.Render("cutting")))
		default:
			f := ratio(int64(a.cut), int64(a.total))
			out = append(out, fmt.Sprintf("  %s %s  %s %3.0f%%  %s  %s",
				sBarCut.Render("♪"), label, bar(f, 14, sBarCut), 100*f, done, sDim.Render(fmt.Sprintf("encoding %d", a.encoding))))
		}
	}
	// Keep the section as tall as it has been, so the log does not jump.
	shown := min(len(busy), maxRows)
	m.peak = min(max(m.peak, shown), maxRows)
	if m.finished == nil {
		for range m.peak - shown {
			out = append(out, "")
		}
		var q []string
		if waitEnc > 0 {
			q = append(q, fmt.Sprintf("%d waiting for an MP3 encoder", waitEnc))
		}
		if n := len(m.active) - len(busy) - waitEnc; n > 0 {
			q = append(q, fmt.Sprintf("%d getting ready", n))
		}
		if notStarted > 0 {
			q = append(q, fmt.Sprintf("%d not started yet", notStarted))
		}
		if len(q) > 0 {
			out = append(out, sDim.Render("  Queued: "+strings.Join(q, " · ")))
		} else {
			out = append(out, "")
		}
	}
	return append(out, "")
}

// wrapParts splits each line of s at sep so that no line exceeds width.
func wrapParts(s, sep string, width int) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		cur := ""
		for _, p := range strings.Split(line, sep) {
			switch {
			case cur == "":
				cur = p
			case ansi.StringWidth(cur+sep+p) <= width:
				cur += sep + p
			default:
				out = append(out, cur)
				cur = p
			}
		}
		out = append(out, cur)
	}
	return out
}

func bar(f float64, w int, on lipgloss.Style) string {
	n := int(f*float64(w) + 0.5)
	return on.Render(repeat("█", n)) + sBarOff.Render(repeat("░", w-n))
}
