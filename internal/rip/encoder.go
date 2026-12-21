package rip

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gmutinel/gta-radio-ripper/internal/mp4"
)

// encodeTask converts a cut M4A segment to MP3 with ffmpeg (optional path).
type encodeTask struct {
	out  *Output
	in   string
	tags *mp4.Tags
	done chan error
}

func (t *encodeTask) wait(ctx context.Context) error {
	select {
	case err := <-t.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type encoderPool struct {
	ctx   context.Context
	r     *Ripper
	prog  *Progress
	queue chan *encodeTask
	wg    sync.WaitGroup
}

func newEncoderPool(ctx context.Context, r *Ripper, prog *Progress) *encoderPool {
	p := &encoderPool{ctx: ctx, r: r, prog: prog, queue: make(chan *encodeTask, 1024)}
	if r.Opt.Format != "mp3" {
		return p
	}
	for i := 0; i < max(1, r.Opt.Encoders); i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for t := range p.queue {
				err := p.encode(t)
				p.prog.EncodeQueued.Add(-1)
				os.Remove(t.in)
				t.done <- err
			}
		}()
	}
	return p
}

func (p *encoderPool) submit(t *encodeTask) {
	p.prog.EncodeQueued.Add(1)
	p.queue <- t
}

func (p *encoderPool) close() {
	close(p.queue)
	p.wg.Wait()
}

func (p *encoderPool) encode(t *encodeTask) error {
	if p.ctx.Err() != nil {
		return p.ctx.Err()
	}
	o := t.out
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(o.Path), "."+filepath.Base(o.Path)+".tmp.mp3")
	args := []string{"-nostdin", "-y", "-v", "error", "-i", t.in}
	var coverFile string
	if len(t.tags.Cover) > 0 {
		coverFile = t.in + ".jpg"
		if err := os.WriteFile(coverFile, t.tags.Cover, 0o644); err != nil {
			return err
		}
		defer os.Remove(coverFile)
		args = append(args, "-i", coverFile, "-map", "0:a", "-map", "1:v", "-c:v", "copy",
			"-disposition:v", "attached_pic", "-metadata:s:v", "comment=Cover (front)")
	}
	args = append(args, "-map_metadata", "-1", "-c:a", "libmp3lame", "-q:a", strconv.Itoa(p.r.Opt.MP3Quality), "-id3v2_version", "3")
	tg := t.tags
	meta := [][2]string{
		{"title", tg.Title}, {"artist", tg.Artist}, {"album", tg.Album}, {"album_artist", tg.AlbumArtist},
		{"genre", tg.Genre}, {"date", tg.Year}, {"comment", tg.Comment}, {"compilation", "1"},
		{"track", fmt.Sprintf("%d/%d", tg.Track, tg.TrackTotal)},
	}
	for _, m := range meta {
		if m[1] != "" {
			args = append(args, "-metadata", m[0]+"="+m[1])
		}
	}
	args = append(args, "-f", "mp3", tmp)
	cmd := exec.CommandContext(p.ctx, p.r.Opt.FFmpeg, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.Remove(tmp)
		if p.ctx.Err() != nil {
			return p.ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if err := os.Rename(tmp, o.Path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
