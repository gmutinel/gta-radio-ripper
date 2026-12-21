// Command gtarip rips GTA radio stations from gtamusic.fun into tagged tracks.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"gtarip/internal/catalog"
	"gtarip/internal/cover"
	"gtarip/internal/dl"
	"gtarip/internal/rip"
	"gtarip/internal/ui"
)

var version = "dev"

const usage = `gtarip %s - rip GTA radio stations from gtamusic.fun into tagged tracks

Usage:
  gtarip list   [selectors] [--tracks]       games / stations / tracks in the catalog
  gtarip plan   [selectors] [flags]          show what rip would do (no writes)
  gtarip rip    [selectors] [flags]          download, split, tag (resumable)
  gtarip update                              refresh the catalog from the site
  gtarip export [selectors] --csv|--json     dump tracklists
  gtarip version

Selectors (case-insensitive, globs allowed):
  v                 every station of a game        (gtarip list shows game ids)
  v/radio-mirror-park  one station                 (gtarip list v shows station ids)
  'sa/*rock*'       glob on station ids
  --all             everything (required by rip/plan when no selector is given)
  --exclude SEL     drop matching stations (repeatable)

Run "gtarip <command> -h" for the flags of a command.
`

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

type common struct {
	out, cache, catalogFile, site string
	refresh                       bool
	all                           bool
	exclude                       stringList
}

func (c *common) register(fs *flag.FlagSet, selection bool) {
	fs.StringVar(&c.out, "out", "out", "output folder")
	fs.StringVar(&c.cache, "cache", "", "cache folder for sources/state/covers (default <out>/.gtarip)")
	fs.StringVar(&c.catalogFile, "catalog", "", "catalog snapshot file (default <cache>/catalog.json)")
	fs.StringVar(&c.site, "site", catalog.DefaultSite, "site to read the catalog from")
	fs.BoolVar(&c.refresh, "refresh", false, "refresh the catalog from the site before running")
	if selection {
		fs.BoolVar(&c.all, "all", false, "select every station")
		fs.Var(&c.exclude, "exclude", "exclude stations matching `SEL` (repeatable)")
	}
}

func (c *common) cacheDir() string {
	if c.cache != "" {
		return c.cache
	}
	return filepath.Join(c.out, ".gtarip")
}

func (c *common) catalogPath() string {
	if c.catalogFile != "" {
		return c.catalogFile
	}
	return filepath.Join(c.cacheDir(), "catalog.json")
}

func userAgent() string { return "gtarip/" + version }

var httpClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   20 * time.Second,
	ForceAttemptHTTP2:     true,
	ResponseHeaderTimeout: 60 * time.Second,
}}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := run(ctx, os.Args[1:])
	os.Exit(code)
}

func run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
	cmd, args := args[0], args[1:]
	var err error
	switch cmd {
	case "list", "ls":
		err = cmdList(ctx, args)
	case "plan":
		err = cmdRip(ctx, args, true)
	case "rip":
		err = cmdRip(ctx, args, false)
	case "update":
		err = cmdUpdate(ctx, args)
	case "export":
		err = cmdExport(ctx, args)
	case "version", "--version", "-v":
		fmt.Printf("gtarip %s (%s, %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n"+usage, cmd, version)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		return 2
	case ctx.Err() != nil:
		fmt.Fprintln(os.Stderr, "\nInterrupted. Run the same command again to resume.")
		return 130
	default:
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
}

var errUsage = errors.New("usage")

// parse allows flags and positional arguments to be interleaved.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue // let flag report it
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	if err := fs.Parse(flags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, errUsage
	}
	return pos, nil
}

func newFlagSet(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: gtarip %s %s\n\nFlags:\n", name, synopsis)
		fs.PrintDefaults()
	}
	return fs
}

func loadCatalog(ctx context.Context, c *common, force bool) (*catalog.Catalog, error) {
	p := c.catalogPath()
	if !force && !c.refresh {
		cat, err := catalog.Load(p)
		if err == nil {
			return cat, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "warning: %v; refreshing\n", err)
		}
	}
	fmt.Fprintf(os.Stderr, "Fetching catalog from %s ...\n", c.site)
	cat, err := catalog.Fetch(ctx, httpClient, c.site, userAgent())
	if err != nil {
		if old, lerr := catalog.Load(p); lerr == nil && !force {
			fmt.Fprintf(os.Stderr, "warning: catalog refresh failed (%v); using snapshot from %s\n", err, old.FetchedAt.Format(time.DateOnly))
			return old, nil
		}
		return nil, err
	}
	if err := cat.Save(p); err != nil {
		return nil, err
	}
	n, t := 0, 0
	for _, st := range cat.Stations() {
		n++
		t += len(st.Tracks)
	}
	fmt.Fprintf(os.Stderr, "Catalog: %d games, %d stations, %d tracks -> %s\n", len(cat.Games), n, t, p)
	for _, w := range cat.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	return cat, nil
}

func cmdUpdate(ctx context.Context, args []string) error {
	var c common
	fs := newFlagSet("update", "[flags]")
	c.register(fs, false)
	if _, err := parse(fs, args); err != nil {
		return err
	}
	_, err := loadCatalog(ctx, &c, true)
	return err
}

// selector matches "game" or "game/station" (glob, case-insensitive).
func matches(sel string, st *catalog.Station) bool {
	sel = strings.ToLower(strings.Trim(sel, "/"))
	g, s, hasStation := strings.Cut(sel, "/")
	if ok, _ := path.Match(g, strings.ToLower(st.Game)); !ok {
		return false
	}
	if !hasStation {
		return true
	}
	ok, _ := path.Match(s, strings.ToLower(st.ID))
	return ok
}

func validSelector(sel string) error {
	g, s, _ := strings.Cut(strings.ToLower(strings.Trim(sel, "/")), "/")
	if _, err := path.Match(g, ""); err != nil {
		return fmt.Errorf("bad selector %q: %w", sel, err)
	}
	if _, err := path.Match(s, ""); err != nil {
		return fmt.Errorf("bad selector %q: %w", sel, err)
	}
	return nil
}

func selectStations(cat *catalog.Catalog, sels, excl []string, all bool) ([]*catalog.Station, error) {
	for _, s := range append(append([]string{}, sels...), excl...) {
		if err := validSelector(s); err != nil {
			return nil, err
		}
	}
	used := make([]bool, len(sels))
	var out []*catalog.Station
	for _, st := range cat.Stations() {
		in := all && len(sels) == 0
		for i, s := range sels {
			if matches(s, st) {
				in, used[i] = true, true
			}
		}
		for _, s := range excl {
			if matches(s, st) {
				in = false
			}
		}
		if in {
			out = append(out, st)
		}
	}
	for i, s := range sels {
		if !used[i] {
			return nil, fmt.Errorf("selector %q matches nothing (see gtarip list)", s)
		}
	}
	return out, nil
}

func cmdList(ctx context.Context, args []string) error {
	var c common
	var tracks bool
	fs := newFlagSet("list", "[selectors] [flags]")
	c.register(fs, false)
	fs.BoolVar(&tracks, "tracks", false, "also list the tracks of each station")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	cat, err := loadCatalog(ctx, &c, false)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	defer tw.Flush()
	if len(pos) == 0 && !tracks {
		fmt.Fprintln(tw, "ID\tGAME\tYEAR\tSTATIONS\tTRACKS\tDURATION")
		for _, g := range cat.Games {
			n, d := 0, 0.0
			for _, st := range g.Stations {
				n += len(st.Tracks)
				d += st.Duration
			}
			fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%s\n", g.ID, g.Title, g.Year, len(g.Stations), n, hms(d))
		}
		fmt.Fprintln(tw, "\nUse \"gtarip list <game>\" for stations, add --tracks for tracklists.")
		return nil
	}
	sts, err := selectStations(cat, pos, nil, true)
	if err != nil {
		return err
	}
	if !tracks {
		fmt.Fprintln(tw, "SELECTOR\tSTATION\tTRACKS\tDURATION\tSOURCE")
	}
	for _, st := range sts {
		if !tracks {
			fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", st.Key(), st.Name, len(st.Tracks), hms(st.Duration), st.Source)
			continue
		}
		g := cat.Game(st.Game)
		fmt.Fprintf(tw, "\n%s  %s (%s)  [%s]\n", st.Key(), st.Name, g.Short, hms(st.Duration))
		segs, _ := st.Segments(catalog.SegmentOptions{})
		for _, s := range segs {
			end := "end"
			if s.End >= 0 {
				end = hms(s.End)
			}
			fmt.Fprintf(tw, "  %02d\t%s\t%s\t%s\n", s.Index, hms(s.Start), end, s.Title)
		}
	}
	return nil
}

func cmdExport(ctx context.Context, args []string) error {
	var c common
	var asCSV, asJSON bool
	var outFile string
	fs := newFlagSet("export", "[selectors] --csv|--json [flags]")
	c.register(fs, true)
	fs.BoolVar(&asCSV, "csv", false, "CSV: game,station,index,start,end,artist,title,url")
	fs.BoolVar(&asJSON, "json", false, "JSON catalog subset")
	fs.StringVar(&outFile, "o", "", "write to `FILE` instead of stdout")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if asCSV == asJSON {
		fmt.Fprintln(os.Stderr, "choose exactly one of --csv or --json")
		return errUsage
	}
	cat, err := loadCatalog(ctx, &c, false)
	if err != nil {
		return err
	}
	sts, err := selectStations(cat, pos, c.exclude, true)
	if err != nil {
		return err
	}
	var w io.Writer = os.Stdout
	if outFile != "" {
		f, err := os.Create(outFile)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	if asJSON {
		sub := *cat
		sub.Games = nil
		for _, g := range cat.Games {
			gg := *g
			gg.Stations = nil
			for _, st := range sts {
				if st.Game == g.ID {
					gg.Stations = append(gg.Stations, st)
				}
			}
			if len(gg.Stations) > 0 {
				sub.Games = append(sub.Games, &gg)
			}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(&sub)
	}
	cw := csv.NewWriter(w)
	cw.Write([]string{"game", "station", "index", "start", "end", "artist", "title", "url"})
	for _, st := range sts {
		segs, _ := st.Segments(catalog.SegmentOptions{})
		for _, s := range segs {
			end := ""
			if s.End >= 0 {
				end = strconv.FormatFloat(s.End, 'f', -1, 64)
			}
			cw.Write([]string{st.Game, st.ID, strconv.Itoa(s.Index), strconv.FormatFloat(s.Start, 'f', -1, 64), end, s.Artist, s.Name, cat.AudioURL(st)})
		}
	}
	cw.Flush()
	return cw.Error()
}

func cmdRip(ctx context.Context, args []string, dryRun bool) error {
	var c common
	var opt rip.Options
	var excludeTitle, coversDir string
	var coverSize int
	var noProgress, noPlaylist bool
	name := "rip"
	if dryRun {
		name = "plan"
	}
	fs := newFlagSet(name, "[selectors] [flags]")
	c.register(fs, true)
	fs.StringVar(&opt.Format, "format", "m4a", "m4a (lossless, no re-encode) or mp3 (needs ffmpeg)")
	fs.IntVar(&opt.MP3Quality, "mp3-quality", 2, "LAME VBR quality for mp3, 0 (best) .. 9")
	fs.IntVar(&opt.Downloads, "j", 3, "parallel downloads")
	fs.IntVar(&opt.Encoders, "encoders", runtime.NumCPU(), "parallel ffmpeg encoders (mp3 only)")
	fs.StringVar(&opt.CoverMode, "cover", "both", "embed | file | both | none")
	fs.IntVar(&coverSize, "cover-size", 1000, "cover size in pixels (square)")
	fs.StringVar(&coversDir, "covers-dir", "", "folder with custom covers: <game>/<station>.{jpg,png,webp} or <game>.{...}")
	fs.BoolVar(&opt.Intro, "intro", false, "also save the audio before the first listed track as track 00")
	fs.BoolVar(&opt.IgnoreSkip, "ignore-skip", false, "keep tracks inside the site's skip ranges (repeated filler)")
	fs.BoolVar(&opt.KeepSources, "keep-sources", false, "keep downloaded full-station files in the cache")
	fs.BoolVar(&opt.Force, "force", false, "rewrite outputs even if already done")
	fs.BoolVar(&noPlaylist, "no-playlist", false, "do not write a .m3u8 per station")
	fs.StringVar(&excludeTitle, "exclude-title", "", "skip tracks whose title matches `REGEX` (case-insensitive)")
	fs.BoolVar(&noProgress, "no-progress", false, "plain log output, no live progress")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 && !c.all {
		fmt.Fprintf(os.Stderr, "select something to %s (e.g. \"gtarip %s v\") or pass --all; see \"gtarip list\"\n", name, name)
		return errUsage
	}
	switch opt.Format {
	case "m4a", "mp3":
	default:
		return fmt.Errorf("--format must be m4a or mp3")
	}
	switch opt.CoverMode {
	case "embed", "file", "both", "none":
	default:
		return fmt.Errorf("--cover must be embed, file, both or none")
	}
	if opt.MP3Quality < 0 || opt.MP3Quality > 9 {
		return fmt.Errorf("--mp3-quality must be 0..9")
	}
	if coverSize < 64 || coverSize > 4096 {
		return fmt.Errorf("--cover-size must be 64..4096")
	}
	if excludeTitle != "" {
		re, err := regexp.Compile("(?i)" + excludeTitle)
		if err != nil {
			return fmt.Errorf("--exclude-title: %w", err)
		}
		opt.ExcludeTitle = re
	}
	opt.Playlists = !noPlaylist
	if opt.Format == "mp3" && !dryRun {
		ff, err := exec.LookPath("ffmpeg")
		if err != nil {
			return rip.ErrNoFFmpeg
		}
		opt.FFmpeg = ff
	}
	if opt.OutDir, err = filepath.Abs(c.out); err != nil {
		return err
	}
	if opt.CacheDir, err = filepath.Abs(c.cacheDir()); err != nil {
		return err
	}

	cat, err := loadCatalog(ctx, &c, false)
	if err != nil {
		return err
	}
	sts, err := selectStations(cat, pos, c.exclude, c.all)
	if err != nil {
		return err
	}
	if len(sts) == 0 {
		return fmt.Errorf("nothing selected")
	}
	if err := os.MkdirAll(opt.CacheDir, 0o755); err != nil {
		return err
	}
	state, err := rip.OpenState(filepath.Join(opt.CacheDir, "state.jsonl"))
	if err != nil {
		return err
	}
	defer state.Close()

	r := &rip.Ripper{
		Cat:     cat,
		Opt:     opt,
		DL:      &dl.Client{HTTP: httpClient, UserAgent: userAgent(), Retries: 6},
		State:   state,
		Version: version,
		Covers: &cover.Manager{
			HTTP: httpClient, UserAgent: userAgent(),
			CacheDir:   filepath.Join(opt.CacheDir, "covers"),
			Overrides:  coversDir,
			Size:       coverSize,
			Background: color.Black,
		},
	}

	u := ui.New(noProgress)
	fmt.Printf("Checking %d station(s) ...\n", len(sts))
	plan, err := r.Plan(ctx, sts)
	if err != nil {
		return err
	}
	for _, w := range dedupe(plan.Warnings) {
		u.Log(rip.Event{Kind: rip.EvWarn, Msg: w})
	}
	dlBytes, cachedBytes, pending, cached := plan.Totals()
	sources, failedPlan := 0, 0
	for _, j := range plan.Jobs {
		if j.Err != nil {
			failedPlan++
		} else if j.Pending() > 0 {
			sources++
		}
	}
	summary := fmt.Sprintf("%d station(s) in %d source file(s): %d track(s) to write, %d already done; download %s",
		len(sts), len(plan.Jobs), pending, cached, ui.Size(dlBytes))
	if cachedBytes > 0 {
		summary += fmt.Sprintf(" (+%s already cached)", ui.Size(cachedBytes))
	}
	if plan.Excluded > 0 {
		summary += fmt.Sprintf("; %d excluded by title", plan.Excluded)
	}
	if dryRun {
		printPlan(cat, plan)
		fmt.Println(summary)
		if failedPlan > 0 {
			return fmt.Errorf("%d source(s) unreachable", failedPlan)
		}
		return nil
	}
	fmt.Println(summary)
	if pending == 0 && failedPlan == 0 {
		fmt.Println("Nothing to do.")
		return nil
	}

	prog := rip.NewProgress(u.Log)
	u.Start(prog)
	runErr := r.Run(ctx, plan, prog)
	u.Stop()
	fmt.Printf("Done in %s: %d track(s) written, %d failed, %s downloaded -> %s\n",
		ui.Dur(time.Since(prog.Start)), prog.TracksDone.Load(), prog.TracksFailed.Load(), ui.Size(prog.BytesDone.Load()), opt.OutDir)
	if runErr == nil && prog.TracksFailed.Load() > 0 {
		runErr = fmt.Errorf("%d track(s) failed", prog.TracksFailed.Load())
	}
	return runErr
}

func printPlan(cat *catalog.Catalog, plan *rip.Plan) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATION\tTRACKS\tDONE\tSOURCE\tSTATUS")
	for _, j := range plan.Jobs {
		var names []string
		for _, st := range j.Stations {
			names = append(names, st.Key())
		}
		status := "download"
		switch {
		case j.Err != nil:
			status = "ERROR: " + j.Err.Error()
		case j.Pending() == 0:
			status = "done"
		case j.Complete:
			status = "cached"
		case j.Have > 0:
			status = fmt.Sprintf("resume at %.0f%%", 100*float64(j.Have)/float64(max(1, j.Info.Size)))
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\n", strings.Join(names, " + "), len(j.Outputs), len(j.Outputs)-j.Pending(), ui.Size(j.Info.Size), status)
	}
	tw.Flush()
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func hms(sec float64) string {
	return ui.Dur(time.Duration(sec * float64(time.Second)))
}
