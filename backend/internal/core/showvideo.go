package core

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path"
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
}

const roomLeft = 3 << 30 // bytes: below this the music needs the disk more

// filmShow starts keeping the video of a live show, when the station wants it.
func (e *Engine) filmShow(sess *model.LiveSession) {
	st := e.Station()
	if !st.Video.KeepShows {
		return
	}
	if d, err := disk.Usage(e.app.Cfg.DataDir); err == nil && d.Free < roomLeft {
		slog.Warn("video of the show not kept: the disk is almost full", "station", e.id)
		return
	}
	f := &filming{sess: sess, file: e.app.Path("tmp", "show-"+utoa(sess.ID)+"-"+Token(4)+".mkv")}
	e.vmu.Lock()
	f.quality = lightQuality(st.Video.ShowQuality, e.pace(showVideo, st.Video.ShowFrames))
	var best video.Quality
	for _, o := range e.videoOutputs() { // one that is already being made
		if o.URL != "" && !o.Quality.Size.Vertical() && o.Quality.Video > best.Video {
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

// keepShow closes the video of a show and puts it in the storage. The pictures are some seconds behind the sound.
func (e *Engine) keepShow(sess *model.LiveSession, s *model.Streamer, st model.Station) {
	e.vmu.Lock()
	f := e.show
	mine := f != nil && f.sess.ID == sess.ID && !f.closing
	if mine {
		f.closing = true
	}
	e.vmu.Unlock()
	if !mine {
		return
	}
	time.Sleep(9 * time.Second)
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
	defer os.Remove(f.file)
	if fi, err := os.Stat(f.file); err != nil || fi.Size() < 1<<20 || sess.EndedAt == nil && time.Since(sess.StartedAt) < 20*time.Second {
		return
	}
	out := strings.TrimSuffix(f.file, ".mkv") + ".mp4"
	defer os.Remove(out)
	ctx, cancel := context.WithTimeout(e.app.ctx, time.Hour)
	defer cancel()
	b, err := exec.CommandContext(ctx, "nice", "-n", "15", "ffmpeg", "-y", "-v", "error", "-protocol_whitelist", "file", "-i", f.file, "-c", "copy", "-movflags", "+faststart", out).CombinedOutput()
	if err != nil {
		slog.Error("video of the show not finished", "station", e.id, "error", err, "said", short(string(b), 300))
		return
	}
	fi, err := os.Stat(out)
	if err != nil {
		return
	}
	d, err := e.app.Driver(st.RecordingsStorageID)
	if err == nil {
		p := path.Join(SafeName(s.Username), sess.StartedAt.In(e.Loc()).Format("2006-01-02_15-04-05")+".mp4")
		if err = d.Put(p, out); err == nil {
			err = e.app.DB.Model(&model.LiveSession{}).Where("id = ?", sess.ID).Updates(map[string]any{"video_path": p, "video_size": fi.Size()}).Error
		}
	}
	if err != nil {
		slog.Error("video of the show not saved", "station", e.id, "error", err)
		return
	}
	e.app.Bus.Publish(e.id, "live", nil, false)
}
