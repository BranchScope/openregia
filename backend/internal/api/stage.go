package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"time"

	"openregia/internal/video"
)

type stageSong struct {
	Started  int64    `json:"started"`
	At       int64    `json:"at"`       // at this moment of the broadcast, in milliseconds
	Position float64  `json:"position"` // the track was here, in seconds
	Lyrics   [][2]any `json:"lyrics"`
}

// stage serves the devices that draw the video of the public page by themselves.
func (s *Server) stage(c *Ctx) error {
	if !c.Station.Video.OnDevice() {
		return errNotFound
	}
	e := c.App.Engine(c.Station.ID)
	v, done := e.Watch()
	defer done()
	write := c.events()
	if !write("ping", time.Now().UnixMilli()) {
		return nil
	}
	if !write("look", map[string]any{"layouts": c.Station.Video.Layouts, "still": c.Station.Video.Still, "hide_next": c.Station.Video.HideNext, "hide_address": c.Station.Video.HideAddress}) {
		return nil
	}
	var seen int64
	var last video.Song
	var shown *video.Comment
	ping := time.Now()
	for c.R.Context().Err() == nil {
		if v == nil { // the station is not on yet
			if !sleep(c.R, 3*time.Second) || !write("ping", time.Now().UnixMilli()) {
				return nil
			}
			next, stop := e.Watch()
			stop()
			v = next
			continue
		}
		if x := e.Comment(); x != shown {
			if shown = x; !write("comment", x) {
				return nil
			}
		}
		list, total, more := v.Beats(seen)
		if seen == 0 {
			list = list[max(0, len(list)-15*video.PerSecond):] // nobody hears the radio later than this
		}
		seen = total
		if len(list) > 0 && !c.Station.Video.Still {
			bars := make([]byte, 0, len(list)*video.Bands)
			for _, b := range list {
				bars = append(bars, b.Bars[:]...)
			}
			if !write("bars", map[string]any{"at": list[0].At.UnixMilli(), "bars": base64.StdEncoding.EncodeToString(bars)}) {
				return nil
			}
			ping = time.Now()
		}
		if song, ok := v.Song(); ok {
			same := len(song.Lyrics) == len(last.Lyrics) && (len(song.Lyrics) == 0 || &song.Lyrics[0] == &last.Lyrics[0])
			drift := song.Position - last.Position - song.At.Sub(last.At).Seconds()
			if !song.Started.Equal(last.Started) || !same || len(song.Lyrics) > 0 && math.Abs(drift) > 0.12 {
				x := stageSong{Started: song.Started.UnixMilli(), At: song.At.UnixMilli(), Position: song.Position, Lyrics: [][2]any{}}
				for _, l := range song.Lyrics {
					x.Lyrics = append(x.Lyrics, [2]any{l.At, l.Text})
				}
				if !write("song", x) {
					return nil
				}
				last = song
			}
		}
		if time.Since(ping) > 15*time.Second {
			ping = time.Now()
			if !write("ping", ping.UnixMilli()) {
				return nil
			}
		}
		select {
		case <-more:
		case <-time.After(5 * time.Second):
		case <-c.R.Context().Done():
		}
		if !sleep(c.R, 350*time.Millisecond) { // a few at a time
			return nil
		}
	}
	return nil
}

// events opens a channel of live updates. What it returns sends one, and says whether anybody is still there.
func (c *Ctx) events() func(typ string, x any) bool {
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	fl := http.NewResponseController(c.W)
	return func(typ string, x any) bool {
		b, _ := json.Marshal(x)
		_ = fl.SetWriteDeadline(time.Now().Add(15 * time.Second))
		_, err := io.WriteString(c.W, "event: "+typ+"\ndata: "+string(b)+"\n\n")
		return err == nil && fl.Flush() == nil
	}
}

func sleep(r *http.Request, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-r.Context().Done():
		return false
	}
}
