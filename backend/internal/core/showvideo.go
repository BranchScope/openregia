package core

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"openregia/internal/model"
	"openregia/internal/video"
)

// The video of a whole live show, kept next to its recording. When the show is already going to a platform, this costs
// nothing: the same pictures are written to a file too.

const showVideo = "show" // the output of the video engine

type filming struct {
	sess    *model.LiveSession
	quality video.Quality
	file    string
	closing bool // somebody is already putting it in the storage
	full    bool // it ends here: see fits
}

const roomLeft = 3 << 30 // bytes: below this the music needs the disk more

// fits tells whether a video can go on. At the end it is written once more, in the form that goes to the storage.
func (f *filming) fits(free uint64) bool {
	fi, err := os.Stat(f.file)
	return err != nil || free > roomLeft/3+uint64(fi.Size())
}

// filmShow starts keeping the video of a live show, when the station wants it.
func (e *Engine) filmShow(sess *model.LiveSession) {
	st := e.Station()
	e.vmu.Lock()
	going := e.show != nil && e.show.sess.ID == sess.ID // the line of the DJ has dropped, and is back
	e.vmu.Unlock()
	if !st.Video.KeepShows || going {
		return
	}
	if d, err := disk.Usage(e.app.Cfg.DataDir); err == nil && d.Free < roomLeft {
		slog.Warn("video of the show not kept: the disk is almost full", "station", e.id)
		return
	}
	f := &filming{sess: sess, file: e.app.Path("tmp", fmt.Sprintf("show-%d-%d.mkv", sess.ID, time.Now().UnixNano()))}
	e.vmu.Lock()
	f.quality = lightQuality(st.Video.ShowQuality, e.pace(showVideo, st.Video.ShowFrames))
	var best video.Quality
	for _, o := range e.videoOutputs() { // one that is already being made, in the codec that every browser plays
		if o.URL != "" && o.Quality.Codec == "" && !o.Quality.Size.Vertical() && o.Quality.Video > best.Video {
			best = o.Quality
		}
	}
	if best.Video > 0 {
		f.quality = best
	}
	e.show = f
	e.vmu.Unlock()
	e.SyncVideo()
}

// keepShow closes the video of a show and puts it in the storage. The pictures are some seconds behind the sound. If the program
// ended and began again during the show, there is a file for each time.
func (e *Engine) keepShow(sess *model.LiveSession, s *model.Streamer) {
	if e.app.ctx.Err() != nil { // the show may go on after the restart: see rescue
		return
	}
	e.vmu.Lock()
	f := e.show
	mine := f != nil && f.sess.ID == sess.ID
	if mine && f.closing {
		e.vmu.Unlock()
		return
	}
	if mine {
		f.closing = true
	}
	e.vmu.Unlock()
	if mine {
		time.Sleep(9 * time.Second)
	}
	e.keeping.Lock()
	defer e.keeping.Unlock()
	if mine {
		e.vmu.Lock()
		if e.show == f {
			e.show = nil
		}
		e.vmu.Unlock()
		v := e.video.Load()
		e.SyncVideo()
		if v != nil {
			v.Wait(showVideo)
		}
	}
	name := "show-" + utoa(sess.ID)
	files, _ := filepath.Glob(e.app.Path("tmp", name+"-*.mkv"))
	var size int64
	list := "ffconcat version 1.0\n"
	for _, p := range files {
		if fi, err := os.Stat(p); err == nil {
			size += fi.Size()
		}
		list += "file 'file:" + strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`) + "'\n"
	}
	out := e.app.Path("tmp", name+".mp4")
	failed := false
	defer func() {
		os.Remove(out)
		if e.app.ctx.Err() != nil { // it is for the next start
			return
		}
		if failed { // the disk is full, perhaps. What is still wrong after a day will always be
			if fi, err := os.Stat(files[0]); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
				e.app.later(cutFile{"show", sess.ID, files[0]})
				return
			}
		}
		for _, p := range files {
			os.Remove(p)
		}
	}()
	if size < 1<<20 || sess.EndedAt == nil && time.Since(sess.StartedAt) < 20*time.Second {
		return
	}
	ctx, cancel := context.WithTimeout(e.app.ctx, time.Hour)
	defer cancel()
	c := exec.CommandContext(ctx, "nice", "-n", "15", "ffmpeg", "-y", "-v", "error", "-protocol_whitelist", "file,pipe", "-f", "concat", "-safe", "0", "-i", "pipe:0", "-c", "copy", "-movflags", "+faststart", out)
	c.Stdin = strings.NewReader(list)
	if b, err := c.CombinedOutput(); err != nil {
		slog.Error("video of the show not finished", "station", e.id, "error", err, "said", short(string(b), 300))
		failed = true
		return
	}
	p := path.Join(SafeName(s.Username), sess.StartedAt.In(e.Loc()).Format("2006-01-02_15-04-05")+".mp4")
	if err := e.app.keep(leftover{e.id, sess.ID, "video", p}, out); err != nil {
		slog.Error("video of the show not saved", "station", e.id, "error", err)
		failed = true
	}
}
