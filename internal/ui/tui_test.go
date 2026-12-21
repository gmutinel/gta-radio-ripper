package ui

import (
	"testing"
	"time"

	"github.com/gmutinel/gta-radio-ripper/internal/rip"
)

func TestLogScrollStaysPutOnNewLines(t *testing.T) {
	m := newModel(&UI{}, rip.NewProgress(nil), func() {}, nil)
	m.h = 20
	for i := range 50 {
		m.add(logLine{time.Now(), rip.Event{Msg: string(rune('a' + i%26))}})
	}
	m.scrollBy(5)
	before := m.scroll
	m.add(logLine{time.Now(), rip.Event{Msg: "new"}})
	if m.scroll != before+1 {
		t.Errorf("scroll = %d after a new line, want %d", m.scroll, before+1)
	}
	m.scrollBy(1000)
	if want := len(m.log) - m.logRows(); m.scroll != want {
		t.Errorf("scroll past the end = %d, want %d", m.scroll, want)
	}
	m.scroll = 0
	m.add(logLine{time.Now(), rip.Event{Msg: "newest"}})
	if m.scroll != 0 {
		t.Errorf("at the top, new lines should stay visible (scroll = %d)", m.scroll)
	}
}
