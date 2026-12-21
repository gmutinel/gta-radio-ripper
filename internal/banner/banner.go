// Package banner renders the "GTA Radio Ripper" title and its credits line.
package banner

import (
	"fmt"
	"strings"
)

const (
	SiteURL = "https://gtamusic.fun/"
	RepoURL = "https://github.com/gmutinel/gta-radio-ripper"
	Author  = "Vash"
	Credits = "inspired by my friend Jack"
)

var (
	yellow  = [3]uint8{255, 210, 31}
	magenta = [3]uint8{219, 53, 187}
	violet  = [3]uint8{138, 61, 193}
	grey    = [3]uint8{200, 200, 200}
)

// Width is the number of terminal columns the full title needs.
func Width() int { return len(pixels[0]) }

func fg(c [3]uint8) string { return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", c[0], c[1], c[2]) }
func bg(c [3]uint8) string { return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", c[0], c[1], c[2]) }

const reset = "\x1b[0m"

// Title returns the title as truecolor half-block art when it fits in cols,
// or a one-line version otherwise. Colors are 24-bit: wrap the output writer
// with colorprofile to downsample them on limited terminals.
func Title(cols int) string {
	if cols < Width() {
		return fg(magenta) + "\x1b[1mGTA " + fg(violet) + "Radio " + fg(yellow) + "Ripper" + reset + "\n"
	}
	var b strings.Builder
	for y := 0; y+1 < len(pixels); y += 2 {
		top, bot := pixels[y], pixels[y+1]
		line := ""
		for x := range len(top) {
			t, tok := palette[top[x]]
			u, uok := palette[bot[x]]
			switch {
			case !tok && !uok:
				line += reset + " "
			case tok && uok && t == u:
				line += reset + fg(t) + "█"
			case tok && !uok:
				line += reset + fg(t) + "▀"
			case !tok && uok:
				line += reset + fg(u) + "▄"
			default:
				line += reset + fg(t) + bg(u) + "▀"
			}
		}
		b.WriteString(strings.TrimRight(line, " ") + reset + "\n")
	}
	return b.String()
}

// Credit returns the version, author, source and credits line(s) shown under
// the title, wrapped to cols. The author name is an OSC 8 hyperlink to the
// repository (terminals without support just show the name).
func Credit(cols int, version string) string {
	sep := fg(grey) + "  ·  " + reset
	made := Version(version) + " made by "
	by := fg(grey) + made + Link(RepoURL, fg(yellow)+"\x1b[4m"+Author+reset) + fg(grey) + " for fun" + reset
	site := fg(grey) + "audio & tracklists: " + fg(yellow) + "\x1b[4m" + SiteURL + reset
	jack := fg(grey) + Credits + " " + fg(magenta) + "♥" + reset
	byW := len(made) + len(Author) + len(" for fun")
	siteW := len("audio & tracklists: ") + len(SiteURL)
	jackW := len(Credits) + 2
	switch {
	case cols >= byW+3+siteW+5+jackW:
		return by + fg(grey) + " - " + reset + site + sep + jack + "\n"
	case cols >= siteW+5+jackW:
		return by + "\n" + site + sep + jack + "\n"
	}
	return by + "\n" + site + "\n" + jack + "\n"
}

// Version formats a build version as shown to users ("v1.2.3" or "dev").
func Version(v string) string {
	if v == "" || v == "dev" {
		return "dev"
	}
	return "v" + strings.TrimPrefix(v, "v")
}

// Link wraps text in an OSC 8 hyperlink.
func Link(url, text string) string {
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// Compact is a colored header for screens too short for the title: one line
// when it fits in cols, two otherwise. The friend credit stays on the full
// title only.
func Compact(version string, cols int) string {
	name := fg(magenta) + "\x1b[1mGTA " + fg(violet) + "Radio " + fg(yellow) + "Ripper" + reset
	sep := fg(grey) + "  ·  "
	made := Version(version) + " made by "
	by := fg(grey) + "  " + made + Link(RepoURL, fg(yellow)+"\x1b[4m"+Author+reset) + fg(grey) + " for fun"
	site := SiteURL
	w := len("GTA Radio Ripper  ") + len(made) + len(Author) + len(" for fun") + 5 + len(SiteURL)
	if cols < w {
		site = strings.TrimPrefix(SiteURL, "https://")
		w -= len("https://")
	}
	if cols < w {
		return name + by + reset + "\n" + fg(grey) + site + reset + "\n"
	}
	return name + by + sep + site + reset + "\n"
}

// Plain is the uncolored title for logs and non-terminal output.
func Plain(version string) string {
	return "GTA Radio Ripper " + Version(version) + " by " + Author + " (" + RepoURL + ") - audio & tracklists: " + SiteURL + " - " + Credits + " <3"
}
