package banner

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestTitle(t *testing.T) {
	for i, row := range pixels {
		if len(row) != Width() {
			t.Fatalf("pixel row %d is %d wide, want %d", i, len(row), Width())
		}
		for _, c := range []byte(row) {
			if _, ok := palette[c]; !ok && c != '.' {
				t.Fatalf("pixel row %d uses %q, missing from the palette", i, c)
			}
		}
	}
	lines := strings.Split(strings.TrimSuffix(Title(Width()), "\n"), "\n")
	if len(lines) != len(pixels)/2 {
		t.Fatalf("got %d lines, want %d", len(lines), len(pixels)/2)
	}
	for i, l := range lines {
		if n := utf8.RuneCountInString(ansi.ReplaceAllString(l, "")); n > Width() {
			t.Errorf("line %d is %d columns wide", i, n)
		}
	}
	if got := strings.Count(Title(Width()-1), "\n"); got != 1 {
		t.Errorf("narrow title has %d lines, want 1", got)
	}
}

func TestCredit(t *testing.T) {
	wide := ansi.ReplaceAllString(Credit(120), "")
	if strings.Count(wide, "\n") != 1 || !strings.Contains(wide, SiteURL) || !strings.Contains(wide, "Jack ♥") {
		t.Errorf("wide credit = %q", wide)
	}
	if n := utf8.RuneCountInString(strings.TrimSuffix(wide, "\n")); n > 79 {
		t.Errorf("credit line is %d columns, does not fit under the title", n)
	}
	if strings.Count(Credit(40), "\n") != 2 {
		t.Errorf("narrow credit should wrap: %q", Credit(40))
	}
}
