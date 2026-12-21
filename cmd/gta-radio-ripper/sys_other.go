//go:build !windows

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func musicDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS != "darwin" {
		if d := xdgMusicDir(home); d != "" {
			return d
		}
	}
	return filepath.Join(home, "Music")
}

// xdgMusicDir reads XDG_MUSIC_DIR from the environment or user-dirs.dirs.
func xdgMusicDir(home string) string {
	if d := os.Getenv("XDG_MUSIC_DIR"); d != "" {
		return d
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	f, err := os.Open(filepath.Join(cfg, "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || k != "XDG_MUSIC_DIR" {
			continue
		}
		v = strings.Trim(v, `"`)
		v = strings.Replace(v, "$HOME", home, 1)
		if !filepath.IsAbs(v) || filepath.Clean(v) == filepath.Clean(home) {
			return ""
		}
		return v
	}
	return ""
}

func hideFile(string) {}

func ownConsole() bool { return false }
