// Package banner renders the "GTA Radio Ripper" title and its credits line.
package banner

import (
	"fmt"
	"strings"
)

const (
	SiteURL = "https://gtamusic.fun/"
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

// Credit returns the source and credits line(s) shown under the title.
func Credit(cols int) string {
	site := fg(grey) + "audio & tracklists: " + fg(yellow) + "\x1b[4m" + SiteURL + reset
	jack := fg(grey) + Credits + " " + fg(magenta) + "♥" + reset
	if cols < 20+len(SiteURL)+5+len(Credits)+2 {
		return site + "\n" + jack + "\n"
	}
	return site + fg(grey) + "  ·  " + reset + jack + "\n"
}

// Plain is the uncolored title for logs and non-terminal output.
func Plain() string {
	return "GTA Radio Ripper - audio & tracklists: " + SiteURL + " - " + Credits + " <3"
}
