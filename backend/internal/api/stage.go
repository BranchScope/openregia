package api

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"time"

	"openregia/internal/model"
	"openregia/internal/video"
)

type stageSong struct {
	Started  int64    `json:"started"`
	At       int64    `json:"at"`       // at this moment of the broadcast, in milliseconds
	Position float64  `json:"position"` // the track was here, in seconds
	Lyrics   [][2]any `json:"lyrics"`
}

// stageLook is what stays the same from one track to the next.
type stageLook struct {
	Layouts     map[string][]model.Piece `json:"layouts"` // all four of them
	Still       bool                     `json:"still"`
	HideNext    bool                     `json:"hide_next"`
	HideAddress bool                     `json:"hide_address"`
	Name        string                   `json:"name"`
	Tagline     string                   `json:"tagline"`
}

func lookOf(st *model.Station) string {
	x := stageLook{Layouts: map[string][]model.Piece{}, Still: st.Video.Still, HideNext: st.Video.HideNext, HideAddress: st.Video.HideAddress, Name: st.Name, Tagline: st.Branding.Tagline}
	for _, n := range video.Arrangements {
		if x.Layouts[n] = st.Video.Layouts[n]; len(x.Layouts[n]) == 0 {
			x.Layouts[n] = video.Usual(n)
		}
	}
	b, _ := json.Marshal(x)
	return string(b)
}

// barsOf is how many bars a device draws: those of the arrangement with more room for them.
func barsOf(st *model.Station, shape string) (n int) {
	for _, name := range []string{shape, shape + "_lyrics"} {
		list := st.Video.Layouts[name]
		if len(list) == 0 {
			list = video.Usual(name)
		}
		for _, p := range list {
			if p.ID == "bars" {
				n = max(n, min(max(int(p.W/20), 8), video.Bands))
			}
		}
	}
	return n
}

// Pages left open before an update keep listening: whoever changes how something is written gives it another name too.
// Those from before 1.6.2 don't tell their shape, and would take these bars for something else: they get none.
//
// The bars travel as text: every character is the height of one of them, from 0 to 63, eight times per second. The
// device moves them from one height to the next.
const heights = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// written turns pairs of measures into text, with as many bars as the device draws: each one is the highest of those
// it stands for, so nothing that jumps gets lost.
func written(list []video.Beat, bars int) string {
	out := make([]byte, 0, (len(list)+1)/2*bars)
	for ; len(list) >= 2; list = list[2:] {
		for i := range bars {
			lo := i * video.Bands / bars
			v := byte(0)
			for x := lo; x < max((i+1)*video.Bands/bars, lo+1); x++ {
				v = max(v, list[0].Bars[x], list[1].Bars[x])
			}
			out = append(out, heights[v>>2])
		}
	}
	return string(out)
}

// stage serves the devices that draw the video of the public page by themselves.
func (s *Server) stage(c *Ctx) error {
	if !c.Station.Video.OnDevice() {
		return errNotFound
	}
	shape, bars := c.Q("shape"), 0
	if shape != "tall" {
		shape = "wide"
	}
	e := c.App.Engine(c.Station.ID)
	v, done := e.Watch(c.Q("whole") == "1")
	defer done()
	write := c.events()
	if !write("build", s.build) || !write("ping", time.Now().UnixMilli()) {
		return nil
	}
	var seen int64
	var last video.Song
	// Also when there are none: a device that comes back, after its screen was off, may still be showing one that is over.
	shown, goal, now := e.Comment(), e.GoalBar(time.Now()), e.Poll()
	if !write("comment", shown) || !write("goal", goal) || !write("poll", now) {
		return nil
	}
	b, _ := json.Marshal(now)
	poll := string(b)
	var shown *video.Comment
	var poll string
	var goal *video.Goal
	var match *video.Match
	var filming *video.Camera
	var known *model.Station
	look := ""
	ping, bar, vote := time.Now(), time.Time{}, time.Time{}
	for c.R.Context().Err() == nil {
		st := e.Current()
		if !st.Video.OnDevice() {
			return nil
		}
		if st != known { // whoever arranges the video sees it change everywhere
			known, bars = st, barsOf(st, shape)
			if x := lookOf(st); x != look {
				if look = x; !write("look", json.RawMessage(x)) {
					return nil
				}
			}
		}
		if v == nil { // the station is not on yet
			if !sleep(c.R, 3*time.Second) || !write("ping", time.Now().UnixMilli()) {
				return nil
			}
			next, stop := e.Watch(false)
			stop()
			v = next
			continue
		}
		if x := e.Comment(); x != shown {
			if shown = x; !write("comment", x) {
				return nil
			}
		}
		if x := e.GoalBar(time.Now()); x != goal {
			if goal = x; !write("goal", x) {
				return nil
			}
		}
		if x := e.MatchBar(time.Now()); x != match {
			if match = x; !write("match", x) {
				return nil
			}
		}
		if time.Since(vote) > 950*time.Millisecond {
			vote = time.Now()
			if b, _ := json.Marshal(e.Poll()); string(b) != poll {
				if poll = string(b); !write("poll", json.RawMessage(b)) {
					return nil
				}
			}
		}
		if x := e.Camera(); x != filming {
			if filming = x; x != nil && !write("camera", map[string]int64{"id": x.ID}) {
				return nil
			}
		}
		if time.Since(bar) > 950*time.Millisecond && bars > 0 && !st.Video.Still && c.Q("shape") != "" { // one message per second: every one wakes up the phone
			bar = time.Now()
			list, total, _ := v.Beats(seen)
			if seen == 0 {
				list = list[max(0, len(list)-15*video.PerSecond):] // nobody hears the radio later than this
			}
			if len(list)%2 > 0 { // it waits for the other half of the pair
				list, total = list[:len(list)-1], total-1
			}
			if seen = total; len(list) > 0 {
				if !write("bars", map[string]any{"at": list[0].At.UnixMilli(), "count": bars, "bars": written(list, bars)}) {
					return nil
				}
				ping = time.Now()
			}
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
		if !sleep(c.R, 250*time.Millisecond) {
			return nil
		}
	}
	return nil
}

// reel sends the camera of the host, as it is filmed, to a device that draws the video by itself. Every piece begins
// with its length (four bytes) and what it is: 'S' the script, which says when the camera must be seen, 'C' what a
// decoder must know, 'K' a complete picture, 'P' another one. The last three carry their moment, in seconds.
func (s *Server) reel(c *Ctx) error {
	cam := c.App.Engine(c.Station.ID).Camera()
	if cam == nil || cam.ID != int64(c.QInt("id", 0, math.MaxInt)) || !c.Station.Video.OnDevice() {
		return errNotFound
	}
	h := c.W.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	fl := http.NewResponseController(c.W)
	var buf []byte
	piece := func(kind byte, at float64, b []byte) {
		n := 1 + len(b)
		if kind != 'S' {
			n += 8
		}
		buf = binary.BigEndian.AppendUint32(buf, uint32(n))
		if buf = append(buf, kind); kind != 'S' {
			buf = binary.BigEndian.AppendUint64(buf, math.Float64bits(at))
		}
		buf = append(buf, b...)
	}
	n := cam.Begin(time.UnixMilli(int64(c.QInt("from", 0, math.MaxInt))))
	script := cam.Script()
	for first := true; ; first = false {
		list, next, more := cam.Shots(n)
		n = next
		x := cam.Script()
		if first || !x.Same(script) {
			script = x
			zero := int64(0)
			if !x.Zero.IsZero() {
				zero = x.Zero.UnixMilli()
			}
			b, _ := json.Marshal(map[string]any{"zero": zero, "turns": x.Turns, "over": x.Over})
			piece('S', 0, b)
		}
		for _, p := range list {
			kind := byte('P')
			switch {
			case p.Setup:
				kind = 'C'
			case p.Key:
				kind = 'K'
			}
			piece(kind, p.At, p.Data)
		}
		if len(buf) > 0 {
			_ = fl.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := c.W.Write(buf); err != nil || fl.Flush() != nil {
				return nil
			}
			buf = buf[:0]
		}
		if x.Gone {
			return nil
		}
		select {
		case <-more:
		case <-c.R.Context().Done():
			return nil
		}
	}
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
