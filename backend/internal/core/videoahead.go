package core

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/video"
)

// onTheAir tells whether people hear the station, whoever plays it: after an update what the program before left is on for a while.
func (e *Engine) onTheAir() bool { return e.Running() || e.away.Load() != nil }

// runVideo makes the next seconds of the lives before leaving, with the sound prepared for them: see video.Ahead. songs are what plays.
func (e *Engine) runVideo(t *stream.Tape, songs []awaySong, till, end int64, room int) {
	v := e.video.Load()
	if v == nil || e.isLive() {
		return
	}
	ahead := &video.Tape{Hz: t.Hz(), Till: end, Samples: t.Samples, Room: room}
	np := *e.NowPlaying()
	for i, s := range songs {
		if s.Begin <= till-t.Hz().Of(2) || s.Item.IsJingle {
			continue
		}
		at := t.When(s.Begin)
		np.Now = &SongView{SongID: s.Item.SongID, Title: s.Item.Title, Artist: s.Item.Artist, Album: s.Item.Album, Text: songText(s.Item.Artist, s.Item.Title), StartedAt: &at, Duration: s.Item.Duration, MediaID: s.Item.MediaID}
		np.Next = nil
		for _, x := range songs[i+1:] {
			if !x.Item.IsJingle {
				np.Next = &SongView{Text: songText(x.Item.Artist, x.Item.Title), MediaID: x.Item.MediaID}
				break
			}
		}
		if s.Begin-till > t.Hz().Of(60) { // the video does not get there
			break
		}
		look, card, clip := e.sceneOf(&np)
		ahead.Scenes = append(ahead.Scenes, video.Scene{Pos: s.Begin, Look: look, Card: card, Clip: clip})
	}
	if m, err := mem.VirtualMemory(); err == nil {
		ahead.Room = min(room, int(m.Available/4))
	}
	v.Ahead(ahead)
}

// voicesFrom is where the sound of the lives begins while nobody makes their video: where a piece of it does, and some have already
// been on air.
func voicesFrom(till int64, hz stream.Hz) int64 {
	step := int64(147 * 1024) // in so many samples the pieces of sound of a video begin and end together, whatever their rate
	if hz == stream.HighRate {
		step = 160 * 1024
	}
	return till / step * step
}

// placeTime is the moment of a place of the broadcast, for who counts from its beginning: see carry.Moment.
func placeTime(pos int64, hz stream.Hz) time.Time {
	return time.Unix(0, 0).Add(hz.Time(pos))
}

// shelf are the pieces of a video for who takes it from here. nil: there are none.
func (e *Engine) shelf(output string) *video.Shelf {
	v := e.video.Load()
	if v == nil {
		return nil
	}
	return v.Shelf(output)
}

// shelves are those that the program before this one left.
func (c *comeback) shelves() map[string]*video.Shelf {
	c.mu.Lock()
	s := c.stock
	c.mu.Unlock()
	out := map[string]*video.Shelf{}
	if s == nil {
		return out
	}
	files := map[string][]byte{}
	for _, f := range s.Files {
		files[f.Path] = f.Data
	}
	for id, l := range c.note.Shelves {
		out[id] = video.Restore(l, func(name string) []byte { return files[l.Path+name] })
	}
	return out
}

// serveShelf hands out the list of a video, or one of its pieces.
func (a *App) serveShelf(w http.ResponseWriter, r *http.Request, st *model.Station, output, dir, file string) {
	s := a.Engine(st.ID).shelf(output)
	if s == nil {
		http.NotFound(w, r)
		return
	}
	b := s.File(file)
	switch {
	case b != nil:
		if a.countHLS(w, r, st, file, "", int64(len(b))) {
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b)
		}
	case strings.HasSuffix(file, ".m3u8"): // not even one piece yet
		http.NotFound(w, r)
	default:
		a.serveHLS(w, r, st, dir, file)
	}
}
