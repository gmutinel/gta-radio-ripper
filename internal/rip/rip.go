// Package rip plans and runs the download → cut → tag pipeline.
package rip

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gmutinel/gta-radio-ripper/internal/catalog"
	"github.com/gmutinel/gta-radio-ripper/internal/cover"
	"github.com/gmutinel/gta-radio-ripper/internal/dl"
	"github.com/gmutinel/gta-radio-ripper/internal/mp4"
)

type Options struct {
	OutDir       string
	CacheDir     string
	Format       string // "m4a" (lossless remux) or "mp3" (ffmpeg re-encode)
	MP3Quality   int    // LAME VBR -q:a 0..9
	Downloads    int
	Encoders     int
	CoverMode    string // embed, file, both, none
	Intro        bool
	IgnoreSkip   bool
	KeepSources  bool
	Force        bool
	Playlists    bool
	ExcludeTitle *regexp.Regexp
	FFmpeg       string
}

func (o *Options) embedCover() bool { return o.CoverMode == "embed" || o.CoverMode == "both" }
func (o *Options) fileCover() bool  { return o.CoverMode == "file" || o.CoverMode == "both" }

type Output struct {
	Game    *catalog.Game
	Station *catalog.Station
	Seg     catalog.Segment
	Path    string // absolute
	Rel     string // relative to OutDir (state key)
	Key     string
	Cached  bool // already complete from a previous run
}

type Job struct {
	YT       string
	URL      string
	Stations []*catalog.Station
	Info     dl.Info
	Have     int64 // bytes already in the local cache
	Complete bool  // source already fully cached
	Outputs  []*Output
	Err      error // planning error (e.g. HEAD failed and nothing cached)
}

func (j *Job) Pending() int {
	n := 0
	for _, o := range j.Outputs {
		if !o.Cached {
			n++
		}
	}
	return n
}

type Plan struct {
	Jobs     []*Job
	Excluded int // outputs filtered by --exclude-title
	Warnings []string
}

func (p *Plan) Totals() (download, cachedBytes int64, pending, cached int) {
	for _, j := range p.Jobs {
		if j.Err != nil || j.Pending() == 0 {
			for _, o := range j.Outputs {
				if o.Cached {
					cached++
				}
			}
			continue
		}
		if !j.Complete {
			download += j.Info.Size - j.Have
		}
		cachedBytes += j.Have
		for _, o := range j.Outputs {
			if o.Cached {
				cached++
			} else {
				pending++
			}
		}
	}
	return
}

type Ripper struct {
	Cat     *catalog.Catalog
	Opt     Options
	DL      *dl.Client
	Covers  *cover.Manager
	State   *State
	Version string
}

func (r *Ripper) sourcePath(yt string) string {
	return filepath.Join(r.Opt.CacheDir, "sources", SafeName(yt)+".m4a")
}

func (r *Ripper) key(j *Job, st *catalog.Station, s catalog.Segment) string {
	b, _ := json.Marshal([]any{4, j.YT, j.Info.ETag, st.Key(), s, r.Opt.Format, r.Opt.MP3Quality, r.Opt.embedCover(), r.Cat.Game(st.Game).Title})
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:10])
}

// Plan groups stations by audio source, queries remote sizes and determines
// which outputs still need work.
func (r *Ripper) Plan(ctx context.Context, stations []*catalog.Station) (*Plan, error) {
	plan := &Plan{}
	byYT := map[string]*Job{}
	for _, st := range stations {
		j := byYT[st.YT]
		if j == nil {
			j = &Job{YT: st.YT, URL: r.Cat.AudioURL(st)}
			byYT[st.YT] = j
			plan.Jobs = append(plan.Jobs, j)
		}
		j.Stations = append(j.Stations, st)
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, j := range plan.Jobs {
		wg.Add(1)
		go func(j *Job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r.planJob(ctx, j, plan)
		}(j)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, j := range plan.Jobs {
		for _, o := range j.Outputs {
			if r.Opt.ExcludeTitle != nil && r.Opt.ExcludeTitle.MatchString(o.Seg.Title) {
				plan.Excluded++
			}
		}
	}
	return plan, nil
}

func (r *Ripper) planJob(ctx context.Context, j *Job, plan *Plan) {
	path := r.sourcePath(j.YT)
	meta, merr := dl.ReadMeta(path)
	info, err := r.DL.Head(ctx, j.URL)
	if err != nil {
		if merr == nil && meta.Complete && meta.URL == j.URL {
			info = dl.Info{Size: meta.Size, ETag: meta.ETag} // offline: trust the verified cache
		} else {
			j.Err = err
		}
	}
	j.Info = info
	if merr == nil && meta.URL == j.URL && meta.ETag == info.ETag && meta.Size == info.Size {
		if st, err := os.Stat(path); err == nil {
			j.Have = min(st.Size(), info.Size)
			j.Complete = meta.Complete && st.Size() == info.Size
		}
	}
	segOpt := catalog.SegmentOptions{Intro: r.Opt.Intro, IgnoreSkip: r.Opt.IgnoreSkip}
	for _, st := range j.Stations {
		g := r.Cat.Game(st.Game)
		segs, warns := st.Segments(segOpt)
		if len(warns) > 0 {
			r.addWarnings(plan, warns)
		}
		dir := stationDir(r.Opt.OutDir, g.Title, st.Name)
		for _, s := range segs {
			if r.Opt.ExcludeTitle != nil && r.Opt.ExcludeTitle.MatchString(s.Title) {
				continue
			}
			p := filepath.Join(dir, trackFileName(s.Index, s.Total, s.Title, r.Opt.Format))
			rel, _ := filepath.Rel(r.Opt.OutDir, p)
			rel = filepath.ToSlash(rel)
			o := &Output{Game: g, Station: st, Seg: s, Path: p, Rel: rel, Key: r.key(j, st, s)}
			if !r.Opt.Force && r.State.Done(rel, o.Key) {
				if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
					o.Cached = true
				}
			}
			j.Outputs = append(j.Outputs, o)
		}
	}
}

var planMu sync.Mutex

func (r *Ripper) addWarnings(p *Plan, w []string) {
	planMu.Lock()
	p.Warnings = append(p.Warnings, w...)
	planMu.Unlock()
}

// Run executes the plan. It returns an error summarising failed sources.
func (r *Ripper) Run(ctx context.Context, plan *Plan, prog *Progress) error {
	var jobs []*Job
	for _, j := range plan.Jobs {
		if j.Err != nil {
			prog.log(EvError, fmt.Sprintf("%s: %v", jobLabel(r.Cat, j), j.Err))
			prog.SourcesFailed.Add(1)
			continue
		}
		if j.Pending() > 0 {
			jobs = append(jobs, j)
		}
	}
	dlBytes, _, pending, cached := plan.Totals()
	prog.BytesTotal.Store(dlBytes)
	prog.TracksTotal.Store(int64(pending))
	prog.TracksCached.Store(int64(cached))
	prog.SourcesTotal.Store(int64(len(jobs)))
	if len(jobs) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(r.Opt.CacheDir, "tmp"), 0o755); err != nil {
		return err
	}

	enc := newEncoderPool(ctx, r, prog)
	defer enc.close()

	dlSlots := make(chan struct{}, max(1, r.Opt.Downloads))
	var wg sync.WaitGroup
	var failMu sync.Mutex
	var failed []string
	for _, j := range jobs {
		enc.waitRoom(ctx)
		select {
		case dlSlots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(j *Job) {
			defer wg.Done()
			released := false
			release := func() {
				if !released {
					released = true
					<-dlSlots
				}
			}
			defer release()
			if err := r.runJob(ctx, j, prog, enc, release); err != nil {
				if ctx.Err() != nil {
					return // interrupted, not failed
				}
				prog.SourcesFailed.Add(1)
				prog.log(EvError, fmt.Sprintf("%s: %v", jobLabel(r.Cat, j), err))
				failMu.Lock()
				failed = append(failed, jobLabel(r.Cat, j))
				failMu.Unlock()
				return
			}
			prog.SourcesDone.Add(1)
		}(j)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		n := len(failed)
		if n > 5 {
			failed = append(failed[:5], fmt.Sprintf("and %d more (see the log)", n-5))
		}
		return fmt.Errorf("%d source(s) failed: %s", n, strings.Join(failed, ", "))
	}
	return nil
}

func jobLabel(c *catalog.Catalog, j *Job) string {
	var names []string
	for _, st := range j.Stations {
		g := c.Game(st.Game)
		names = append(names, g.Short+" / "+st.Name)
	}
	return strings.Join(names, " + ")
}

// runJob downloads one source and cuts all its pending outputs while the
// download is still in progress. release frees the download slot as soon as
// the network transfer ends.
func (r *Ripper) runJob(ctx context.Context, j *Job, prog *Progress, enc *encoderPool, release func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	label := jobLabel(r.Cat, j)
	act := prog.begin(j.YT, label, j.Info.Size, j.Pending())
	defer prog.end(j.YT)
	// Tracks cut or encoded but never committed (failed or stopped run) must
	// not keep counting towards the progress.
	defer func() {
		cancel()
		prog.ready(act, -act.ready.Load())
	}()

	covers := map[string]*cover.Cover{}
	if r.Opt.CoverMode != "none" {
		for _, st := range j.Stations {
			c, err := r.Covers.Get(ctx, st.Game, st.ID, r.Cat.LogoURLs(st))
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				prog.log(EvWarn, fmt.Sprintf("%s / %s: cover: %v", st.Game, st.Name, err))
				continue
			}
			covers[st.Key()] = c
		}
	}

	path := r.sourcePath(j.YT)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	g, have, need, err := dl.Open(path, j.URL, j.Info)
	if err != nil {
		return err
	}
	closed := false
	closeSrc := func() {
		if !closed {
			closed = true
			g.Close()
		}
	}
	defer closeSrc()
	act.Have.Store(have)

	dlErr := make(chan error, 1)
	if need {
		act.Download.Store(true)
		if have > 0 {
			prog.log(EvInfo, fmt.Sprintf("↓ %s: resuming download at %s / %s", label, sizeStr(have), sizeStr(j.Info.Size)))
		} else {
			prog.log(EvInfo, fmt.Sprintf("↓ %s: downloading %s (%d tracks)", label, sizeStr(j.Info.Size), j.Pending()))
		}
		go func() {
			err := r.DL.Fetch(ctx, g, path, j.URL, j.Info, have, func(d int64) {
				act.Have.Add(d)
				prog.BytesDone.Add(d)
			})
			act.Download.Store(false)
			if err != nil {
				cancel() // cutters must see cancellation before the read error
			} else {
				prog.log(EvInfo, fmt.Sprintf("↓ %s: download complete", label))
			}
			g.Finish(err)
			release()
			dlErr <- err
		}()
	} else {
		prog.log(EvInfo, fmt.Sprintf("✂ %s: source cached, cutting %d tracks", label, j.Pending()))
		release()
		dlErr <- nil
	}

	tr, err := mp4.ReadTrack(g, j.Info.Size)
	if err != nil {
		if derr := waitErr(dlErr); derr != nil {
			return derr
		}
		return fmt.Errorf("parsing source: %w", err)
	}
	gen := g.Generation()

	var pendingOuts []*Output
	for _, o := range j.Outputs {
		if !o.Cached {
			pendingOuts = append(pendingOuts, o)
		}
	}
	sort.SliceStable(pendingOuts, func(a, b int) bool { return pendingOuts[a].Seg.Start < pendingOuts[b].Seg.Start })

	// MP3 encodes are submitted as soon as each track is cut, so the encoders
	// work while the source is still downloading.
	var tasks []*encodeTask
	cutAll := func(count bool) ([]*Output, error) {
		act.Cutting.Store(true)
		defer act.Cutting.Store(false)
		var ok []*Output
		for _, o := range pendingOuts {
			t, err := r.cut(ctx, tr, g, o, covers[o.Station.Key()])
			if err != nil {
				if ctx.Err() != nil {
					if derr := waitErr(dlErr); derr != nil {
						return nil, derr
					}
					return nil, ctx.Err()
				}
				prog.log(EvWarn, fmt.Sprintf("%s: %v", o.Rel, err))
				if count {
					prog.TracksFailed.Add(1)
				}
				continue
			}
			if t != nil {
				t.ctx, t.act = ctx, act
				tasks = append(tasks, t)
				enc.submit(t)
				continue
			}
			ok = append(ok, o)
			act.Cut.Add(1)
			prog.ready(act, 1)
		}
		return ok, nil
	}
	ok, err := cutAll(true)
	if err != nil {
		return err
	}
	if err := waitErr(dlErr); err != nil {
		return err
	}
	if g.Generation() != gen {
		// The source was re-downloaded under us: redo every cut from verified data.
		prog.log(EvWarn, label+": source re-downloaded, re-cutting")
		stale := tasks
		tasks = nil
		for _, t := range stale {
			t.wait(ctx) // they share temp files with the new cuts
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		prog.ready(act, -act.ready.Load())
		act.Cut.Store(0)
		if ok, err = cutAll(false); err != nil {
			return err
		}
	}

	written := 0
	commit := func(o *Output) error {
		if err := r.State.Mark(o.Rel, o.Key); err != nil {
			return err
		}
		o.Cached = true
		written++
		prog.ready(act, -1)
		prog.TracksDone.Add(1)
		return nil
	}
	for _, o := range ok {
		if err := commit(o); err != nil {
			return err
		}
	}
	closeSrc()
	for _, t := range tasks {
		if err := t.wait(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			prog.log(EvWarn, fmt.Sprintf("%s: encode: %v", t.out.Rel, err))
			prog.TracksFailed.Add(1)
			continue
		}
		if err := commit(t.out); err != nil {
			return err
		}
	}

	for _, st := range j.Stations {
		r.finishStation(j, st, covers[st.Key()], prog)
	}
	if !r.Opt.KeepSources {
		complete := true
		for _, o := range j.Outputs {
			complete = complete && o.Cached
		}
		if complete {
			dl.Remove(path)
		}
	}
	prog.log(EvDone, fmt.Sprintf("%s  (%d tracks)", label, written))
	return nil
}

func waitErr(ch chan error) error {
	err := <-ch
	ch <- err
	return err
}

func (r *Ripper) tags(o *Output, c *cover.Cover) *mp4.Tags {
	st, g := o.Station, o.Game
	artist := o.Seg.Artist
	if artist == "" {
		artist = st.Name
	}
	t := &mp4.Tags{
		Title:       o.Seg.Name,
		Artist:      artist,
		Album:       st.Name + " (" + g.Short + ")",
		AlbumArtist: g.Title,
		Genre:       "Soundtrack",
		Year:        strconv.Itoa(g.Year),
		Comment:     fmt.Sprintf("%s/%s, tracklist: %s", st.Game, st.ID, st.Source),
		Tool:        "GTA Radio Ripper " + r.Version,
		Track:       o.Seg.Index,
		TrackTotal:  o.Seg.Total,
		Compilation: true,
	}
	if c != nil && r.Opt.embedCover() {
		t.Cover = c.JPEG
	}
	return t
}

// cut writes one output. For m4a it is final; for mp3 it returns an encode
// task operating on a temporary m4a.
func (r *Ripper) cut(ctx context.Context, tr *mp4.Track, src *dl.GrowingFile, o *Output, c *cover.Cover) (*encodeTask, error) {
	if o.Seg.Start >= tr.Duration() {
		return nil, fmt.Errorf("starts at %.0fs, past the end of the recording (%.0fs)", o.Seg.Start, tr.Duration())
	}
	rg, err := tr.Resolve(o.Seg.Start, o.Seg.End)
	if err != nil {
		return nil, err
	}
	tags := r.tags(o, c)
	target := o.Path
	if r.Opt.Format == "mp3" {
		sum := sha1.Sum([]byte(o.Rel))
		target = filepath.Join(r.Opt.CacheDir, "tmp", hex.EncodeToString(sum[:8])+".m4a")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}
	tmp := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	werr := tr.WriteRange(f, src, rg, tags)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, werr
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if r.Opt.Format == "mp3" {
		return &encodeTask{out: o, in: target, tags: tags, done: make(chan error, 1)}, nil
	}
	return nil, nil
}

// finishStation writes the folder cover and the playlist for a station.
func (r *Ripper) finishStation(j *Job, st *catalog.Station, c *cover.Cover, prog *Progress) {
	g := r.Cat.Game(st.Game)
	dir := stationDir(r.Opt.OutDir, g.Title, st.Name)
	if _, err := os.Stat(dir); err != nil {
		return
	}
	if c != nil && r.Opt.fileCover() {
		if err := os.WriteFile(filepath.Join(dir, "cover.jpg"), c.JPEG, 0o644); err != nil {
			prog.log(EvWarn, fmt.Sprintf("%s: cover.jpg: %v", st.Key(), err))
		}
	}
	if !r.Opt.Playlists {
		return
	}
	var lines []string
	lines = append(lines, "#EXTM3U", "#PLAYLIST:"+st.Name+" ("+g.Short+")")
	for _, o := range j.Outputs {
		if o.Station != st || !o.Cached {
			continue
		}
		dur := -1
		if o.Seg.End > 0 {
			dur = int(o.Seg.End - o.Seg.Start)
		} else if st.Duration > o.Seg.Start {
			dur = int(st.Duration - o.Seg.Start)
		}
		artist := o.Seg.Artist
		if artist == "" {
			artist = st.Name
		}
		lines = append(lines, fmt.Sprintf("#EXTINF:%d,%s - %s", dur, artist, o.Seg.Name), filepath.Base(o.Path))
	}
	name := filepath.Join(dir, SafeName(st.Name)+".m3u8")
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		prog.log(EvWarn, fmt.Sprintf("%s: playlist: %v", st.Key(), err))
	}
}

var ErrNoFFmpeg = errors.New("ffmpeg not found in PATH (required for --format mp3)")
