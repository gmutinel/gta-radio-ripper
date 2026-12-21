package rip

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var reserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SafeName makes a single path component valid on Windows, macOS and Linux.
func SafeName(s string) string {
	s = strings.NewReplacer(": ", " - ", ":", "-", `"`, "'", "/", "-", `\`, "-", "|", "-", "?", "", "*", "", "<", "(", ">", ")").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	s = strings.Join(strings.Fields(b.String()), " ")
	const maxBytes = 150 // leaves room for folders + extension under common limits
	if len(s) > maxBytes {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	s = strings.TrimRight(s, ". ")
	if s == "" {
		s = "_"
	}
	if base, _, _ := strings.Cut(s, "."); reserved[strings.ToUpper(base)] {
		s = "_" + s
	}
	return s
}

func trackFileName(index, total int, title, ext string) string {
	width := 2
	if total >= 100 {
		width = 3
	}
	return fmt.Sprintf("%0*d - %s.%s", width, index, SafeName(title), ext)
}

func stationDir(out, gameTitle, stationName string) string {
	return filepath.Join(out, SafeName(gameTitle), SafeName(stationName))
}
