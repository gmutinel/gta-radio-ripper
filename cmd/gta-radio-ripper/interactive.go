package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/term"

	"github.com/gmutinel/gta-radio-ripper/internal/banner"
	"github.com/gmutinel/gta-radio-ripper/internal/catalog"
	"github.com/gmutinel/gta-radio-ripper/internal/ui"
)

func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

// printBanner writes the colored title and credits, downsampled to what the
// terminal supports; redirected output gets a single plain line.
func printBanner(w *os.File) {
	ui.EnableVT(w)
	cw := colorprofile.NewWriter(w, os.Environ())
	if cw.Profile <= colorprofile.ASCII {
		fmt.Fprintln(w, banner.Plain())
		fmt.Fprintln(w)
		return
	}
	cols := termWidth()
	fmt.Fprint(cw, "\n"+banner.Title(cols)+"\n"+banner.Credit(cols)+"\n")
}

var (
	cViolet  = lipgloss.Color("#8A3DC1")
	cLilac   = lipgloss.Color("#B98AE6")
	cMagenta = lipgloss.Color("#DB35BB")
	cPink    = lipgloss.Color("#FD5C88")
	cYellow  = lipgloss.Color("#FFD21F")
	cGrey    = lipgloss.Color("244")
)

func theme() huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		t := huh.ThemeCharm(isDark)
		f := &t.Focused
		f.Base = f.Base.BorderForeground(cViolet)
		f.Card = f.Base
		f.Title = f.Title.Foreground(cYellow).Bold(true)
		f.NoteTitle = f.NoteTitle.Foreground(cYellow).Bold(true)
		f.Description = f.Description.Foreground(cGrey)
		f.SelectSelector = f.SelectSelector.Foreground(cPink)
		f.MultiSelectSelector = f.MultiSelectSelector.Foreground(cPink)
		f.NextIndicator = f.NextIndicator.Foreground(cPink)
		f.PrevIndicator = f.PrevIndicator.Foreground(cPink)
		f.SelectedOption = f.SelectedOption.Foreground(cYellow)
		f.SelectedPrefix = lipgloss.NewStyle().Foreground(cYellow).SetString("✓ ")
		f.UnselectedPrefix = lipgloss.NewStyle().Foreground(cViolet).SetString("• ")
		f.FocusedButton = f.FocusedButton.Foreground(lipgloss.Color("#FFFFFF")).Background(cMagenta).Bold(true)
		f.Next = f.FocusedButton
		f.TextInput.Prompt = f.TextInput.Prompt.Foreground(cPink)
		f.TextInput.Cursor = f.TextInput.Cursor.Foreground(cYellow)
		t.Blurred = *f
		t.Blurred.Base = f.Base.BorderStyle(lipgloss.HiddenBorder())
		t.Blurred.Card = t.Blurred.Base
		t.Blurred.NextIndicator = lipgloss.NewStyle()
		t.Blurred.PrevIndicator = lipgloss.NewStyle()
		t.Group.Title = f.Title
		t.Group.Description = f.Description
		return t
	})
}

func form(fields ...huh.Field) *huh.Form {
	return themed(huh.NewForm(huh.NewGroup(fields...)))
}

// themed applies the theme and makes Esc go back like Ctrl+C, except while
// a list filter is being typed, where Esc clears the filter.
func themed(f *huh.Form) *huh.Form {
	filtering := false
	return f.WithTheme(theme()).WithProgramOptions(
		tea.WithOutput(os.Stderr),
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			k, ok := msg.(tea.KeyPressMsg)
			if !ok {
				return msg
			}
			switch k.String() {
			case "/":
				filtering = true
			case "enter":
				filtering = false
			case "esc":
				if filtering {
					filtering = false
					return msg
				}
				return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
			}
			return msg
		}))
}

var errBack = errors.New("back")

// ask runs a form; Esc/Ctrl+C become errBack.
func ask(f *huh.Form) error {
	err := f.Run()
	if errors.Is(err, huh.ErrUserAborted) || errors.Is(err, huh.ErrTimeout) {
		return errBack
	}
	return err
}

type app struct {
	cfg *config
	cat *catalog.Catalog
}

// interactive is the menu shown when the program is started without
// arguments in a terminal (e.g. by double-clicking it).
func interactive() (code int) {
	ui.EnableVT(os.Stdout)
	fmt.Print("\x1b]0;" + appTitle + "\a")
	// Ctrl+C must only stop the running task, never the whole menu.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		for range sig {
		}
	}()
	defer func() {
		if code != 0 && ownConsole() {
			pause("Press Enter to close ...")
		}
	}()

	a := &app{cfg: loadConfig()}
	for {
		a.screen()
		choice, err := a.mainMenu()
		if errors.Is(err, errBack) || choice == "quit" {
			return 0
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		if err := a.do(choice); err != nil && !errors.Is(err, errBack) {
			fmt.Fprintln(os.Stderr, "\nerror:", err)
			pause("")
		}
	}
}

func (a *app) screen() {
	fmt.Print("\x1b[H\x1b[2J\x1b[3J")
	printBanner(os.Stdout)
}

func (a *app) mainMenu() (string, error) {
	opts := []huh.Option[string]{
		huh.NewOption("Rip stations", "pick"),
		huh.NewOption("Rip everything", "all"),
	}
	if l := a.cfg.Last; l != nil && len(l.Stations) > 0 {
		state := "finished"
		if !l.Finished {
			state = "unfinished"
		}
		opts = append(opts, huh.NewOption(fmt.Sprintf("Resume last rip (%d station(s), %s, %s)", len(l.Stations), state, l.At.Local().Format("2 Jan 15:04")), "resume"))
	}
	opts = append(opts,
		huh.NewOption("Browse catalog", "browse"),
		huh.NewOption("Update catalog from gtamusic.fun", "update"),
		huh.NewOption("Settings", "settings"),
		huh.NewOption("Open output folder", "open"),
		huh.NewOption("Quit", "quit"),
	)
	var choice string
	err := ask(form(huh.NewSelect[string]().
		Title("What do you want to do?").
		Description("Output: " + a.cfg.OutDir).
		Options(opts...).
		Value(&choice)))
	return choice, err
}

// task runs fn with a context cancelled by Ctrl+C.
func task(fn func(ctx context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := fn(ctx)
	if ctx.Err() != nil {
		fmt.Println("\nStopped. Choose \"Resume last rip\" to continue where it left off.")
		pause("")
		return errBack
	}
	return err
}

func (a *app) do(choice string) error {
	switch choice {
	case "pick", "all", "resume", "browse":
		if err := task(a.loadCatalog(false)); err != nil {
			return err
		}
	}
	switch choice {
	case "pick":
		sts, err := a.pickStations()
		if err != nil {
			return err
		}
		return a.rip(sts, true)
	case "all":
		return a.rip(a.cat.Stations(), true)
	case "resume":
		var sts []*catalog.Station
		for _, st := range a.cat.Stations() {
			if slices.Contains(a.cfg.Last.Stations, st.Key()) {
				sts = append(sts, st)
			}
		}
		if len(sts) == 0 {
			return errors.New("the stations of the last rip are no longer in the catalog")
		}
		return a.rip(sts, false)
	case "browse":
		return a.browse()
	case "update":
		a.screen()
		err := task(a.loadCatalog(true))
		if err == nil {
			pause("")
		}
		return err
	case "settings":
		return a.settings()
	case "open":
		if err := os.MkdirAll(a.cfg.OutDir, 0o755); err != nil {
			return err
		}
		return openFolder(a.cfg.OutDir)
	}
	return nil
}

func (a *app) common() *common {
	return &common{out: a.cfg.OutDir, site: catalog.DefaultSite}
}

func (a *app) loadCatalog(force bool) func(context.Context) error {
	return func(ctx context.Context) error {
		if a.cat != nil && !force {
			return nil
		}
		if err := prepareCache(filepath.Join(a.cfg.OutDir, cacheName)); err != nil {
			return err
		}
		cat, err := loadCatalog(ctx, a.common(), force)
		if err == nil {
			a.cat = cat
		}
		return err
	}
}

func (a *app) gameOptions() []huh.Option[string] {
	w := 0
	for _, g := range a.cat.Games {
		w = max(w, utf8.RuneCountInString(g.Title))
	}
	var opts []huh.Option[string]
	for _, g := range a.cat.Games {
		n, d := 0, 0.0
		for _, st := range g.Stations {
			n += len(st.Tracks)
			d += st.Duration
		}
		label := fmt.Sprintf("%s  %4d  %2d stations  %4d tracks  %8s", pad(g.Title, w), g.Year, len(g.Stations), n, hms(d))
		opts = append(opts, huh.NewOption(label, g.ID))
	}
	return opts
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-utf8.RuneCountInString(s)))
}

// listHeight is the huh height for a list of n options, capped so that the
// banner stays on screen. huh counts title, description and margins too.
func listHeight(n int) int {
	const chrome = 2
	return min(n, max(6, termHeight()-18-chrome)) + chrome
}

// multiPick asks until at least one option is selected. (A huh validator
// would flag the empty list before the user even touches it.)
func (a *app) multiPick(title, desc string, opts []huh.Option[string], filterable bool) ([]string, error) {
	hint := ""
	for {
		var v []string
		a.screen()
		ms := huh.NewMultiSelect[string]().Title(title).Description(desc + hint).Options(opts...).Filterable(filterable).Value(&v)
		if h := listHeight(len(opts)); h > 0 {
			ms = ms.Height(h)
		}
		if err := ask(form(ms)); err != nil {
			return nil, err
		}
		if len(v) > 0 {
			return v, nil
		}
		hint = "\nNothing was selected: pick at least one with space or x."
	}
}

func (a *app) pickStations() ([]*catalog.Station, error) {
	games, err := a.multiPick("Which games?", "space/x: toggle  ·  ctrl+a: all  ·  enter: next  ·  esc: back", a.gameOptions(), false)
	if err != nil {
		return nil, err
	}
	var sel []*catalog.Station
	w, gw := 0, 0
	for _, st := range a.cat.Stations() {
		if slices.Contains(games, st.Game) {
			sel = append(sel, st)
			w = max(w, utf8.RuneCountInString(st.Name))
			gw = max(gw, utf8.RuneCountInString(a.cat.Game(st.Game).Short))
		}
	}
	var opts []huh.Option[string]
	for _, st := range sel {
		label := fmt.Sprintf("%s  %s  %3d tracks  %8s", pad(a.cat.Game(st.Game).Short, gw), pad(st.Name, w), len(st.Tracks), hms(st.Duration))
		opts = append(opts, huh.NewOption(label, st.Key()).Selected(true))
	}
	keys, err := a.multiPick("Which stations?", "all preselected  ·  space/x: toggle  ·  ctrl+a: none/all  ·  /: filter  ·  enter: next", opts, true)
	if err != nil {
		return nil, err
	}
	var sts []*catalog.Station
	for _, st := range sel {
		if slices.Contains(keys, st.Key()) {
			sts = append(sts, st)
		}
	}
	return sts, nil
}
func termHeight() int {
	if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h > 0 {
		return h
	}
	return 30
}

func ffmpegAvailable() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// ripOptions lets the user adjust format and extras; choices become the new
// defaults.
func (a *app) ripOptions() error {
	c := a.cfg
	format := c.Format
	formats := []huh.Option[string]{huh.NewOption("M4A  (AAC, lossless cut, fast)", "m4a")}
	formatDesc := "MP3 needs ffmpeg in PATH"
	if ffmpegAvailable() {
		formats = append(formats, huh.NewOption("MP3  (re-encoded with ffmpeg, slower)", "mp3"))
		formatDesc = ""
	} else {
		format = "m4a"
	}
	covers := []huh.Option[string]{
		huh.NewOption("Embedded + cover.jpg in each folder", "both"),
		huh.NewOption("Embedded in each track", "embed"),
		huh.NewOption("cover.jpg in each folder", "file"),
		huh.NewOption("No covers", "none"),
	}
	var extras []string
	if c.Playlists {
		extras = append(extras, "playlist")
	}
	if c.Intro {
		extras = append(extras, "intro")
	}
	if c.KeepSources {
		extras = append(extras, "keep")
	}
	extraOpts := []huh.Option[string]{
		huh.NewOption("Playlist (.m3u8) per station", "playlist"),
		huh.NewOption("Intro / DJ chatter before the first track as track 00", "intro"),
		huh.NewOption("Keep the full station files (bigger cache, instant re-rips)", "keep"),
	}
	for i, o := range extraOpts {
		extraOpts[i] = o.Selected(slices.Contains(extras, o.Value))
	}
	a.screen()
	err := ask(themed(huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().Title("Format").Description(formatDesc).Options(formats...).Value(&format),
		huh.NewSelect[string]().Title("Covers").Options(covers...).Value(&c.CoverMode),
		huh.NewMultiSelect[string]().Title("Extras").Options(extraOpts...).Height(len(extraOpts)+2).Value(&extras),
	))))
	if err != nil {
		return err
	}
	c.Format = format
	c.Playlists = slices.Contains(extras, "playlist")
	c.Intro = slices.Contains(extras, "intro")
	c.KeepSources = slices.Contains(extras, "keep")
	return c.save()
}

func (a *app) rip(sts []*catalog.Station, askOptions bool) error {
	if askOptions {
		if err := a.ripOptions(); err != nil {
			return err
		}
	}
	s := a.cfg.settings()
	if err := s.validate(true); err != nil {
		return err
	}
	keys := make([]string, len(sts))
	for i, st := range sts {
		keys[i] = st.Key()
	}
	a.cfg.Last = &lastRip{Stations: keys, At: time.Now()}
	_ = a.cfg.save()

	sess, err := openSession(a.cat, s)
	if err != nil {
		return err
	}
	defer sess.Close()
	u := ui.New(false)
	a.screen()
	var sum planSummary
	var run func(context.Context) error
	err = task(func(ctx context.Context) error {
		plan, ps, err := planStations(ctx, sess, sts, u)
		sum = ps
		run = func(ctx context.Context) error { return execute(ctx, sess, plan, u) }
		return err
	})
	if err != nil {
		return err
	}
	if sum.Pending == 0 && sum.Failed == 0 {
		fmt.Println(sum.Text)
		fmt.Println("\nEverything is already ripped.")
		a.cfg.Last.Finished = true
		_ = a.cfg.save()
		pause("")
		return nil
	}
	desc := sum.Text
	if sum.Failed > 0 {
		desc += fmt.Sprintf("\n%d source(s) are unreachable right now and will be skipped.", sum.Failed)
	}
	desc += "\n\nOutput: " + s.Opt.OutDir + "\nYou can stop with Ctrl+C at any time and resume later."
	start := true
	if err := ask(form(huh.NewConfirm().Title("Start ripping?").Description(desc).Affirmative("Rip!").Negative("Back").Value(&start))); err != nil || !start {
		return errBack
	}
	fmt.Println()
	err = task(run)
	if err == nil {
		a.cfg.Last.Finished = true
		_ = a.cfg.save()
	}
	if err != nil && !errors.Is(err, errBack) {
		fmt.Fprintln(os.Stderr, "\nerror:", err)
		fmt.Println("Choose \"Resume last rip\" to retry what is missing.")
	}
	if !errors.Is(err, errBack) {
		pause("")
	}
	return nil
}

func (a *app) browse() error {
	for {
		var gid string
		a.screen()
		opts := a.gameOptions()
		sel := huh.NewSelect[string]().Title("Browse which game?").Description("esc: back to the menu").Options(opts...).Value(&gid)
		if h := listHeight(len(opts)); h > 0 {
			sel = sel.Height(h)
		}
		if err := ask(form(sel)); err != nil {
			return err
		}
		g := a.cat.Game(gid)
		for {
			w := 0
			for _, st := range g.Stations {
				w = max(w, utf8.RuneCountInString(st.Name))
			}
			opts := []huh.Option[string]{}
			for _, st := range g.Stations {
				opts = append(opts, huh.NewOption(fmt.Sprintf("%s  %3d tracks  %8s", pad(st.Name, w), len(st.Tracks), hms(st.Duration)), st.ID))
			}
			var id string
			a.screen()
			sel := huh.NewSelect[string]().
				Title(g.Title + " - which station?").
				Description("esc: back to games").
				Options(opts...).
				Value(&id)
			if h := listHeight(len(opts)); h > 0 {
				sel = sel.Height(h)
			}
			err := ask(form(sel))
			if errors.Is(err, errBack) {
				break
			}
			if err != nil {
				return err
			}
			for _, st := range g.Stations {
				if st.ID == id {
					a.screen()
					printTracklist(os.Stdout, g, st)
					pause("Press Enter to go back ...")
				}
			}
		}
	}
}

func printTracklist(w io.Writer, g *catalog.Game, st *catalog.Station) {
	fmt.Fprintf(w, "%s - %s  [%s]\n\n", g.Title, st.Name, hms(st.Duration))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	segs, _ := st.Segments(catalog.SegmentOptions{})
	for _, s := range segs {
		fmt.Fprintf(tw, "  %02d\t%s\t%s\n", s.Index, hms(s.Start), s.Title)
	}
	tw.Flush()
	fmt.Fprintln(w)
}

func (a *app) settings() error {
	c := *a.cfg
	downloads := strconv.Itoa(c.Downloads)
	quality := strconv.Itoa(c.MP3Quality)
	size := strconv.Itoa(c.CoverSize)
	num := func(lo, hi int) func(string) error {
		return func(s string) error {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil || n < lo || n > hi {
				return fmt.Errorf("enter a number from %d to %d", lo, hi)
			}
			return nil
		}
	}
	a.screen()
	err := ask(themed(huh.NewForm(huh.NewGroup(
		huh.NewInput().Title("Output folder").
			Description("Default: "+defaultOutDir()).
			Value(&c.OutDir).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return errors.New("required")
				}
				return nil
			}),
		huh.NewInput().Title("Parallel downloads").Description("1-16; 3 is gentle on the site").Value(&downloads).Validate(num(1, 16)),
		huh.NewInput().Title("MP3 quality").Description("LAME VBR, 0 = best ... 9 = smallest").Value(&quality).Validate(num(0, 9)),
		huh.NewInput().Title("Cover size (px)").Value(&size).Validate(num(64, 4096)),
	))))
	if err != nil {
		return err
	}
	c.OutDir = expandHome(strings.TrimSpace(c.OutDir))
	c.Downloads, _ = strconv.Atoi(strings.TrimSpace(downloads))
	c.MP3Quality, _ = strconv.Atoi(strings.TrimSpace(quality))
	c.CoverSize, _ = strconv.Atoi(strings.TrimSpace(size))
	if c.OutDir != a.cfg.OutDir {
		a.cat = nil // the catalog snapshot lives in the output folder's cache
	}
	*a.cfg = c
	return a.cfg.save()
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func openFolder(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot open %s: %w", dir, err)
	}
	go cmd.Wait()
	return nil
}

// pause waits for Enter; Ctrl+C is swallowed by the interactive handler.
func pause(msg string) {
	if msg == "" {
		msg = "Press Enter to return to the menu ..."
	}
	fmt.Print("\n" + msg)
	var b [1]byte
	for {
		n, err := os.Stdin.Read(b[:])
		if err != nil || n == 0 || b[0] == '\n' {
			break
		}
	}
	fmt.Println()
}
