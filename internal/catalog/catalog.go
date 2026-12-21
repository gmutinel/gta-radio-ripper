// Package catalog discovers games, stations and tracklists from the public
// gtamusic.fun frontend bundle and stores them as a local JSON snapshot.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gmutinel/gta-radio-ripper/internal/jslit"
)

const (
	DefaultSite  = "https://gtamusic.fun"
	DefaultAudio = "https://audio.gtamusic.fun"
	SchemaVer    = 1
)

type Catalog struct {
	Schema    int       `json:"schema"`
	FetchedAt time.Time `json:"fetchedAt"`
	Site      string    `json:"site"`
	AudioBase string    `json:"audioBase"`
	Bundle    string    `json:"bundle"`
	Games     []*Game   `json:"games"`
	Warnings  []string  `json:"warnings,omitempty"`
}

type Game struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Short    string     `json:"short"`
	Year     int        `json:"year"`
	Stations []*Station `json:"stations"`
}

type Station struct {
	Game     string       `json:"game"`
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	YT       string       `json:"yt"`
	Duration float64      `json:"duration"`
	Alt      bool         `json:"alt,omitempty"`
	Skip     [][2]float64 `json:"skip,omitempty"`
	Source   string       `json:"source,omitempty"`
	Tracks   []Track      `json:"tracks"`
}

type Track struct {
	T     float64 `json:"t"`
	Title string  `json:"title"`
}

func (s *Station) Key() string { return s.Game + "/" + s.ID }

func (c *Catalog) Game(id string) *Game {
	for _, g := range c.Games {
		if g.ID == id {
			return g
		}
	}
	return nil
}

func (c *Catalog) Stations() []*Station {
	var out []*Station
	for _, g := range c.Games {
		out = append(out, g.Stations...)
	}
	return out
}

func (c *Catalog) AudioURL(s *Station) string {
	return strings.TrimRight(c.AudioBase, "/") + "/stations/" + url.PathEscape(s.YT) + ".m4a"
}

// LogoURLs lists cover candidates in the same fallback order the site uses.
func (c *Catalog) LogoURLs(s *Station) []string {
	base := strings.TrimRight(c.Site, "/")
	g, id := url.PathEscape(s.Game), url.PathEscape(s.ID)
	return []string{
		base + "/logos-hd/stations/" + g + "/" + id + ".webp",
		base + "/logos/" + g + "/" + id + ".png",
		base + "/games/" + g + ".webp",
	}
}

func Load(path string) (*Catalog, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Schema != SchemaVer {
		return nil, fmt.Errorf("%s: unsupported schema %d (run update)", path, c.Schema)
	}
	c.sortGames()
	return &c, nil
}

// releases holds first worldwide release dates (Wikipedia), used to order games
// chronologically; unknown games fall back to January 1st of their year.
var releases = map[string]string{
	"gta1":    "1997-11-28",
	"london":  "1999-03-31",
	"gta2":    "1999-10-22",
	"gta3":    "2001-10-22",
	"vc":      "2002-10-27",
	"sa":      "2004-10-26",
	"advance": "2004-10-26",
	"lcs":     "2005-10-24",
	"vcs":     "2006-10-31",
	"iv":      "2008-04-29",
	"ctw":     "2009-03-17",
	"v":       "2013-09-17",
	"online":  "2013-10-01",
	"vi":      "2026-11-19",
}

// Released returns the game's first release date as YYYY-MM-DD.
func (g *Game) Released() string {
	if d, ok := releases[g.ID]; ok {
		return d
	}
	if g.Year > 0 {
		return fmt.Sprintf("%04d-01-01", g.Year)
	}
	return "9999-12-31"
}

func (c *Catalog) sortGames() {
	sort.SliceStable(c.Games, func(i, j int) bool { return c.Games[i].Released() < c.Games[j].Released() })
}

func (c *Catalog) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var (
	reEntry      = regexp.MustCompile(`<script[^>]+src="(/assets/index-[^"]+\.js)"`)
	reTracklists = regexp.MustCompile(`(?:assets/)?(tracklists-[\w-]+\.js)`)
	reAudioBase  = regexp.MustCompile(`"(https://audio\.[a-z0-9.-]+)"`)
	reGame       = regexp.MustCompile(`\{id:"[^"]+",title:`)
)

// Fetch downloads the site's frontend and builds a fresh catalog.
func Fetch(ctx context.Context, client *http.Client, site string, userAgent string) (*Catalog, error) {
	get := func(p string) (string, error) {
		u, err := url.JoinPath(site, p)
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("GET %s: %s", u, resp.Status)
		}
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	html, err := get("/")
	if err != nil {
		return nil, err
	}
	m := reEntry.FindStringSubmatch(html)
	if m == nil {
		return nil, errors.New("entry bundle not found in site HTML")
	}
	bundle, err := get(m[1])
	if err != nil {
		return nil, err
	}
	tl := reTracklists.FindStringSubmatch(bundle)
	if tl == nil {
		return nil, errors.New("tracklists chunk not referenced by bundle")
	}
	tracklists, err := get("/assets/" + tl[1])
	if err != nil {
		return nil, err
	}
	c, err := Parse(bundle, tracklists)
	if err != nil {
		return nil, err
	}
	c.Site = site
	c.Bundle = m[1]
	c.FetchedAt = time.Now().UTC()
	return c, nil
}

// Parse builds a catalog from the main bundle and the tracklists chunk.
func Parse(bundle, tracklists string) (*Catalog, error) {
	c := &Catalog{Schema: SchemaVer, AudioBase: DefaultAudio}
	if m := reAudioBase.FindStringSubmatch(bundle); m != nil {
		c.AudioBase = m[1]
	}
	seen := map[string]bool{}
	for _, loc := range reGame.FindAllStringIndex(bundle, -1) {
		v, _, err := jslit.ParseValue(bundle, loc[0])
		if err != nil {
			continue // not a pure data literal
		}
		g, warns := toGame(v)
		c.Warnings = append(c.Warnings, warns...)
		if g == nil || seen[g.ID] {
			continue
		}
		seen[g.ID] = true
		c.Games = append(c.Games, g)
	}
	if len(c.Games) == 0 {
		return nil, errors.New("no games found in bundle (site layout changed?)")
	}

	mod, err := jslit.ParseModule(tracklists)
	if err != nil {
		return nil, fmt.Errorf("tracklists: %w", err)
	}
	lists := mod.Exports
	if d, ok := mod.Default.(*jslit.Object); ok {
		lists = d.Values
	}
	for _, s := range c.Stations() {
		raw, ok := lists[s.YT].(*jslit.Object)
		if !ok {
			c.Warnings = append(c.Warnings, s.Key()+": no tracklist")
			continue
		}
		s.Source, _ = raw.Values["source"].(string)
		arr, _ := raw.Values["tracks"].([]any)
		for i, tv := range arr {
			to, ok := tv.(*jslit.Object)
			if !ok {
				continue
			}
			t, okT := to.Values["t"].(float64)
			title, okTi := to.Values["title"].(string)
			if !okT || !okTi || t < 0 {
				c.Warnings = append(c.Warnings, fmt.Sprintf("%s: track %d malformed, dropped", s.Key(), i+1))
				continue
			}
			s.Tracks = append(s.Tracks, Track{T: t, Title: strings.TrimSpace(title)})
		}
		if !sort.SliceIsSorted(s.Tracks, func(i, j int) bool { return s.Tracks[i].T < s.Tracks[j].T }) {
			sort.SliceStable(s.Tracks, func(i, j int) bool { return s.Tracks[i].T < s.Tracks[j].T })
			c.Warnings = append(c.Warnings, s.Key()+": tracklist not sorted, reordered")
		}
	}
	c.sortGames()
	return c, nil
}

func toGame(v any) (*Game, []string) {
	o, ok := v.(*jslit.Object)
	if !ok {
		return nil, nil
	}
	sts, ok := o.Values["stations"].([]any)
	if !ok {
		return nil, nil
	}
	g := &Game{}
	g.ID, _ = o.Values["id"].(string)
	g.Title, _ = o.Values["title"].(string)
	g.Short, _ = o.Values["short"].(string)
	if y, ok := o.Values["year"].(float64); ok {
		g.Year = int(y)
	}
	if g.ID == "" || g.Title == "" {
		return nil, nil
	}
	var warns []string
	for _, sv := range sts {
		so, ok := sv.(*jslit.Object)
		if !ok {
			continue
		}
		s := &Station{Game: g.ID}
		s.ID, _ = so.Values["id"].(string)
		s.Name, _ = so.Values["name"].(string)
		s.YT, _ = so.Values["yt"].(string)
		s.Duration, _ = so.Values["duration"].(float64)
		s.Alt, _ = so.Values["alt"].(bool)
		if skip, ok := so.Values["skip"].([]any); ok {
			for _, r := range skip {
				if p, ok := r.([]any); ok && len(p) == 2 {
					a, _ := p[0].(float64)
					b, _ := p[1].(float64)
					if b > a {
						s.Skip = append(s.Skip, [2]float64{a, b})
					}
				}
			}
		}
		if s.ID == "" || s.Name == "" {
			continue
		}
		if s.YT == "" {
			warns = append(warns, fmt.Sprintf("%s/%s: no audio id (unsupported station type), skipped", g.ID, s.ID))
			continue
		}
		g.Stations = append(g.Stations, s)
	}
	return g, warns
}
