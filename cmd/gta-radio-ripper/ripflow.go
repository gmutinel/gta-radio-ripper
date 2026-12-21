package main

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/gmutinel/gta-radio-ripper/internal/catalog"
	"github.com/gmutinel/gta-radio-ripper/internal/cover"
	"github.com/gmutinel/gta-radio-ripper/internal/dl"
	"github.com/gmutinel/gta-radio-ripper/internal/rip"
	"github.com/gmutinel/gta-radio-ripper/internal/ui"
)

// ripSettings is everything a rip needs besides the station selection; it is
// shared by the "rip"/"plan" commands and the interactive menu.
type ripSettings struct {
	Opt       rip.Options
	CoverSize int
	CoversDir string
}

func (s *ripSettings) validate(needFFmpeg bool) error {
	switch s.Opt.Format {
	case "m4a", "mp3":
	default:
		return fmt.Errorf("format must be m4a or mp3")
	}
	switch s.Opt.CoverMode {
	case "embed", "file", "both", "none":
	default:
		return fmt.Errorf("cover mode must be embed, file, both or none")
	}
	if s.Opt.MP3Quality < 0 || s.Opt.MP3Quality > 9 {
		return fmt.Errorf("mp3 quality must be 0..9")
	}
	if s.CoverSize < 64 || s.CoverSize > 4096 {
		return fmt.Errorf("cover size must be 64..4096")
	}
	if s.Opt.Downloads < 1 {
		s.Opt.Downloads = 1
	}
	if s.Opt.Encoders < 1 {
		s.Opt.Encoders = 1
	}
	if s.Opt.Format == "mp3" && needFFmpeg {
		ff, err := exec.LookPath("ffmpeg")
		if err != nil {
			return rip.ErrNoFFmpeg
		}
		s.Opt.FFmpeg = ff
	}
	var err error
	if s.Opt.OutDir, err = filepath.Abs(s.Opt.OutDir); err != nil {
		return err
	}
	s.Opt.CacheDir, err = filepath.Abs(s.Opt.CacheDir)
	return err
}

type session struct {
	*rip.Ripper
	state *rip.State
}

func openSession(cat *catalog.Catalog, s ripSettings) (*session, error) {
	if err := prepareCache(s.Opt.CacheDir); err != nil {
		return nil, err
	}
	state, err := rip.OpenState(filepath.Join(s.Opt.CacheDir, "state.jsonl"))
	if err != nil {
		return nil, err
	}
	return &session{state: state, Ripper: &rip.Ripper{
		Cat:     cat,
		Opt:     s.Opt,
		DL:      &dl.Client{HTTP: httpClient, UserAgent: userAgent(), Retries: 6},
		State:   state,
		Version: version,
		Covers: &cover.Manager{
			HTTP: httpClient, UserAgent: userAgent(),
			CacheDir:   filepath.Join(s.Opt.CacheDir, "covers"),
			Overrides:  s.CoversDir,
			Size:       s.CoverSize,
			Background: color.Black,
		},
	}}, nil
}

func (s *session) Close() { s.state.Close() }

type planSummary struct {
	Text            string
	Pending, Cached int
	Failed          int // sources that could not be reached
	Download        int64
}

func summarize(plan *rip.Plan, stations int) planSummary {
	dlBytes, cachedBytes, pending, cached := plan.Totals()
	failed := 0
	for _, j := range plan.Jobs {
		if j.Err != nil {
			failed++
		}
	}
	text := fmt.Sprintf("%d station(s) in %d source file(s): %d track(s) to write, %d already done; download %s",
		stations, len(plan.Jobs), pending, cached, ui.Size(dlBytes))
	if cachedBytes > 0 {
		text += fmt.Sprintf(" (+%s already cached)", ui.Size(cachedBytes))
	}
	if plan.Excluded > 0 {
		text += fmt.Sprintf("; %d excluded by title", plan.Excluded)
	}
	return planSummary{Text: text, Pending: pending, Cached: cached, Failed: failed, Download: dlBytes}
}

// planStations checks what is left to do, logging plan warnings to u.
func planStations(ctx context.Context, s *session, sts []*catalog.Station, u *ui.UI) (*rip.Plan, planSummary, error) {
	fmt.Printf("Checking %d station(s) ...\n", len(sts))
	plan, err := s.Plan(ctx, sts)
	if err != nil {
		return nil, planSummary{}, err
	}
	for _, w := range dedupe(plan.Warnings) {
		u.Log(rip.Event{Kind: rip.EvWarn, Msg: w})
	}
	return plan, summarize(plan, len(sts)), nil
}

// execute runs a plan with the live progress display and prints the outcome.
func execute(ctx context.Context, s *session, plan *rip.Plan, u *ui.UI) error {
	prog := rip.NewProgress(u.Log)
	u.Start(prog)
	err := s.Run(ctx, plan, prog)
	u.Stop()
	fmt.Printf("Done in %s: %d track(s) written, %d failed, %s downloaded -> %s\n",
		ui.Dur(time.Since(prog.Start)), prog.TracksDone.Load(), prog.TracksFailed.Load(), ui.Size(prog.BytesDone.Load()), s.Opt.OutDir)
	if err == nil && prog.TracksFailed.Load() > 0 {
		err = fmt.Errorf("%d track(s) failed", prog.TracksFailed.Load())
	}
	return err
}

// prepareCache creates the cache folder, moving a cache left by the old
// "gtarip" name if there is one, and hides it on Windows.
func prepareCache(dir string) error {
	if _, err := os.Stat(dir); os.IsNotExist(err) && filepath.Base(dir) == cacheName {
		old := filepath.Join(filepath.Dir(dir), ".gtarip")
		if fi, err := os.Stat(old); err == nil && fi.IsDir() {
			_ = os.Rename(old, dir)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	hideFile(dir)
	return nil
}
