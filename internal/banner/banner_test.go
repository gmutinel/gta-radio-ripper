package banner

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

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
	for _, tc := range []struct{ cols, lines int }{{120, 1}, {80, 2}, {60, 3}} {
		out := Credit(tc.cols, "1.2.3")
		plain := ansi.ReplaceAllString(out, "")
		if got := strings.Count(plain, "\n"); got != tc.lines {
			t.Errorf("Credit(%d) has %d lines, want %d: %q", tc.cols, got, tc.lines, plain)
		}
		for _, l := range strings.Split(strings.TrimSuffix(plain, "\n"), "\n") {
			if n := utf8.RuneCountInString(l); n > tc.cols {
				t.Errorf("Credit(%d) line is %d columns: %q", tc.cols, n, l)
			}
		}
		for _, want := range []string{"v1.2.3 made by Vash for fun", SiteURL, "Jack ♥"} {
			if !strings.Contains(plain, want) {
				t.Errorf("Credit(%d) misses %q: %q", tc.cols, want, plain)
			}
		}
		if !strings.Contains(out, Link(RepoURL, "")[:len(RepoURL)+5]) {
			t.Errorf("Credit(%d) does not link the author to the repository", tc.cols)
		}
	}
}

func TestCompact(t *testing.T) {
	for _, tc := range []struct{ cols, lines int }{{100, 1}, {60, 2}} {
		plain := ansi.ReplaceAllString(Compact("1.2.3", tc.cols), "")
		if got := strings.Count(plain, "\n"); got != tc.lines {
			t.Errorf("Compact(%d) has %d lines, want %d: %q", tc.cols, got, tc.lines, plain)
		}
		for _, l := range strings.Split(strings.TrimSuffix(plain, "\n"), "\n") {
			if n := utf8.RuneCountInString(l); n > tc.cols {
				t.Errorf("Compact(%d) line is %d columns: %q", tc.cols, n, l)
			}
		}
		if !strings.Contains(plain, "v1.2.3 made by Vash for fun") || strings.Contains(plain, "Jack") {
			t.Errorf("Compact(%d) = %q, want the author credit and no friend credit", tc.cols, plain)
		}
		checkAuthorLink(t, "Compact", Compact("1.2.3", tc.cols))
	}
	checkAuthorLink(t, "Credit", Credit(120, "1.2.3"))
}

var osc8 = regexp.MustCompile(`\x1b\]8;;([^\x1b]*)\x1b\\(.*?)\x1b\]8;;\x1b\\`)

// checkAuthorLink asserts the only hyperlink is "Vash" pointing to the repository.
func checkAuthorLink(t *testing.T, name, out string) {
	t.Helper()
	links := osc8.FindAllStringSubmatch(out, -1)
	if len(links) != 1 || links[0][1] != RepoURL || ansi.ReplaceAllString(links[0][2], "") != Author {
		t.Errorf("%s links = %q, want only %q -> %s", name, links, Author, RepoURL)
	}
}
