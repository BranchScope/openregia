package api

import (
	"context"
	"encoding/binary"
	"math"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The show in other languages. See core/languages.go.

var languages = resource[model.Language]{
	path: "languages", perm: "streamers", class: "other_language", name: func(l *model.Language) string { return l.Name },
	defaults: func(_ *Ctx, l *model.Language) { l.Lower, l.IsEnabled, l.CreatedAt = 16, true, time.Now() },
	check: func(c *Ctx, old, l *model.Language) error {
		l.Key = ""
		if old != nil {
			l.Key = old.Key
		}
		return c.App.Engine(c.Station.ID).CheckLanguage(l)
	},
	after: func(c *Ctx, _, _ *model.Language) { c.App.Engine(c.Station.ID).Reload() },
	show:  func(c *Ctx, list []*model.Language) { c.App.Engine(c.Station.ID).ShowLanguages(list) },
	hide:  func(l *model.Language) { l.Key = "" },
}

func (s *Server) languageRoutes() {
	register(s, languages)
	s.handle("POST", station+"/languages/{id}/link", "station:streamers", "another_link_for_the_interpreter", func(c *Ctx) error {
		l, err := languages.find(c)
		if err != nil {
			return err
		}
		l.Key = core.Token(18)
		l.KeyHash = core.HashToken(l.Key)
		if err := c.DB.Model(l).Select("key", "key_hash").Updates(l).Error; err != nil {
			return err
		}
		c.Audit("update", "other_language", l.ID, l.Name, nil)
		c.App.Engine(c.Station.ID).Reload()
		c.App.Engine(c.Station.ID).ShowLanguages([]*model.Language{l})
		return c.JSON(l)
	})
	s.handle("GET", "/api/public/{station}/interpreter", "public", "interpret_a_live_show_websocket", s.interpret)
}

// interpret is the line with an interpreter. In both directions a piece of sound is where it belongs (see stream.Hear) and its
// samples: what they say carries the place of what they were hearing.
func (s *Server) interpret(c *Ctx) error {
	if !s.limit.Allow("guest:"+c.Net(), 60, 10*time.Minute) {
		return errSlow
	}
	e := c.App.Engine(c.Station.ID)
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	var me *core.Interpreter
	in := make(chan struct{}) // the sound comes after the answer
	s.talk(c, soundMax, func(m roomMsg, p *seat) error {
		name := core.Clip(core.OneLine(m.Name), 40)
		if name == "" {
			return bad("write_your_name")
		}
		l, x, err := e.Interpret(ctx, m.Token, name, func(at int64, pcm []int16) {
			<-in
			b := binary.LittleEndian.AppendUint64(make([]byte, 0, 8+2*len(pcm)), math.Float64bits(float64(at)))
			for _, v := range pcm {
				b = binary.LittleEndian.AppendUint16(b, uint16(v))
			}
			p.sound(b)
		}, func() {
			p.send(roomMsg{Type: "out"})
			p.leave()
		})
		if err != nil {
			return err
		}
		me = x
		p.send(roomMsg{Type: "in", Name: l.Name, Station: c.Station.Name})
		close(in)
		go func() {
			for t := time.NewTicker(2 * time.Second); ; {
				list := []*model.Language{l}
				e.ShowLanguages(list)
				np := e.NowPlaying()
				m := roomMsg{Type: "state", On: np.Live.Active, N: l.Listeners}
				if np.Now != nil {
					m.Message = np.Now.Text
				}
				m.Voices = e.VoiceLate(x) > 0.3 // their line does not keep up
				p.pass(m)
				select {
				case <-t.C:
				case <-ctx.Done():
					t.Stop()
					return
				}
			}
		}()
		return nil
	}, func(roomMsg) {}, func(b []byte) {
		if len(b) < 10 || len(b) > soundMax/10 {
			return
		}
		at := math.Float64frombits(binary.LittleEndian.Uint64(b))
		if !(at >= 0 && at < 1e15) {
			return
		}
		pcm := make([]int16, (len(b)-8)/2)
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(b[8+2*i:]))
		}
		me.Say(int64(at), pcm)
	})
	if me != nil {
		e.Hush(me)
	}
	return nil
}
