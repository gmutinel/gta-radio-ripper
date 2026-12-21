package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// config holds the interactive mode's settings and the last selection.
type config struct {
	OutDir      string   `json:"out_dir"`
	Downloads   int      `json:"downloads"`
	Format      string   `json:"format"`
	MP3Quality  int      `json:"mp3_quality"`
	CoverMode   string   `json:"cover_mode"`
	CoverSize   int      `json:"cover_size"`
	Intro       bool     `json:"intro"`
	Playlists   bool     `json:"playlists"`
	KeepSources bool     `json:"keep_sources"`
	Last        *lastRip `json:"last_rip,omitempty"`
}

type lastRip struct {
	Stations []string  `json:"stations"` // "game/station" keys
	Finished bool      `json:"finished"`
	At       time.Time `json:"at"`
}

func defaultOutDir() string { return filepath.Join(musicDir(), appTitle) }

func defaultConfig() *config {
	return &config{
		OutDir:     defaultOutDir(),
		Downloads:  3,
		Format:     "m4a",
		MP3Quality: 2,
		CoverMode:  "both",
		CoverSize:  1000,
		Playlists:  true,
	}
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir, _ = os.UserHomeDir()
	}
	return filepath.Join(dir, binName, "config.json")
}

// loadConfig returns the saved config, falling back to defaults for a
// missing file or missing/invalid fields.
func loadConfig() *config {
	c := defaultConfig()
	b, err := os.ReadFile(configPath())
	if err == nil {
		_ = json.Unmarshal(b, c)
	}
	d := defaultConfig()
	if c.OutDir == "" {
		c.OutDir = d.OutDir
	}
	if c.Downloads < 1 || c.Downloads > 16 {
		c.Downloads = d.Downloads
	}
	if c.Format != "m4a" && c.Format != "mp3" {
		c.Format = d.Format
	}
	if c.MP3Quality < 0 || c.MP3Quality > 9 {
		c.MP3Quality = d.MP3Quality
	}
	switch c.CoverMode {
	case "embed", "file", "both", "none":
	default:
		c.CoverMode = d.CoverMode
	}
	if c.CoverSize < 64 || c.CoverSize > 4096 {
		c.CoverSize = d.CoverSize
	}
	return c
}

func (c *config) save() error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (c *config) settings() ripSettings {
	var s ripSettings
	s.Opt.OutDir = c.OutDir
	s.Opt.CacheDir = filepath.Join(c.OutDir, cacheName)
	s.Opt.Format = c.Format
	s.Opt.MP3Quality = c.MP3Quality
	s.Opt.Downloads = c.Downloads
	s.Opt.Encoders = runtime.NumCPU()
	s.Opt.CoverMode = c.CoverMode
	s.Opt.Intro = c.Intro
	s.Opt.Playlists = c.Playlists
	s.Opt.KeepSources = c.KeepSources
	s.CoverSize = c.CoverSize
	return s
}
