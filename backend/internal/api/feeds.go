package api

import (
	"io"
	"net/http"
	"strings"
	"sync"

	"openregia/internal/core"
	"openregia/internal/model"
)

// feedRoutes: going live from a video program, with its own pictures.
func (s *Server) feedRoutes() {
	own := func(c *Ctx) (*model.Streamer, error) { return c.studioDJ() }
	s.handle("GET", station+"/studio/feed", "station:studio", "key_to_go_live_from_a_video_program", showFeed(own))
	s.handle("POST", station+"/studio/feed", "station:studio", "change_the_key_of_the_video_program", changeFeed(own))
	of := func(c *Ctx) (*model.Streamer, error) {
		var d model.Streamer
		if c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error != nil {
			return nil, errNotFound
		}
		return &d, nil
	}
	s.handle("GET", station+"/streamers/{id}/feed", "station:streamers", "key_of_a_dj_for_a_video_program", showFeed(of))
	s.handle("POST", station+"/streamers/{id}/feed", "station:streamers", "change_the_key_of_a_dj_for_a_video_program", changeFeed(of))
	s.handle("POST", "/api/public/{station}/studio/feed", "public", "key_of_the_video_program_with_dj", s.djFeed)

	calls := &calls{list: map[string]func(){}}
	s.handle("POST", "/api/public/{station}/whip", "public", "go_live_from_a_video_program_with_webrtc", calls.begin)
	s.handle("DELETE", "/api/public/{station}/whip/{call}", "public", "end_a_live_show_with_webrtc", calls.end)
}

type feedIn struct {
	Bare  *bool
	Renew bool
}

func feedAnswer(c *Ctx, d *model.Streamer, in feedIn) error {
	f, err := c.App.FeedOf(d, in.Renew)
	if err != nil {
		return err
	}
	if in.Bare != nil && *in.Bare != f.Bare {
		f.Bare = *in.Bare
		c.App.DB.Model(f).Update("bare", f.Bare)
	}
	if in.Renew {
		c.App.Engine(d.StationID).LeaveLive(d.ID) // who has the old one is out at once
	}
	return c.JSON(map[string]any{"key": f.Key, "bare": f.Bare, "port": c.App.Cfg.PublicStream, "station": c.Station.ShortName})
}

func showFeed(who func(*Ctx) (*model.Streamer, error)) func(*Ctx) error {
	return func(c *Ctx) error {
		d, err := who(c)
		if err != nil {
			return err
		}
		return feedAnswer(c, d, feedIn{})
	}
}

func changeFeed(who func(*Ctx) (*model.Streamer, error)) func(*Ctx) error {
	return func(c *Ctx) error {
		d, err := who(c)
		if err != nil {
			return err
		}
		var in feedIn
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.Renew {
			c.Audit("update", "dj", d.ID, d.Username, nil)
		}
		return feedAnswer(c, d, in)
	}
}

func (s *Server) djFeed(c *Ctx) error {
	var in struct {
		helloMsg
		feedIn
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	d, err := s.dj(c, c.App.KnownStreamer, in.User, in.Password)
	if err != nil {
		return err
	}
	return feedAnswer(c, d, in.feedIn)
}

// calls are the programs that are sending with WebRTC.
type calls struct {
	mu   sync.Mutex
	list map[string]func()
}

func (x *calls) begin(c *Ctx) error {
	offer, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<18))
	if err != nil {
		return err
	}
	key := strings.TrimSpace(strings.TrimPrefix(c.R.Header.Get("Authorization"), "Bearer "))
	id := core.Token(18)
	over := make(chan struct{})
	answer, leave, err := c.App.WHIP(c.R.Context(), c.Station.ShortName, key, string(offer), c.R.Host, c.IP(), func() { close(over) })
	if err != nil {
		return &Error{403, err, ""}
	}
	x.mu.Lock()
	x.list[id] = leave
	x.mu.Unlock()
	go func() { // most programs just go away
		<-over
		x.mu.Lock()
		delete(x.list, id)
		x.mu.Unlock()
	}()
	h := c.W.Header()
	h.Set("Content-Type", "application/sdp")
	h.Set("Location", "/api/public/"+c.Station.ShortName+"/whip/"+id)
	c.mark()
	c.W.WriteHeader(http.StatusCreated)
	_, err = io.WriteString(c.W, answer)
	return err
}

func (x *calls) end(c *Ctx) error {
	id := c.R.PathValue("call")
	x.mu.Lock()
	leave := x.list[id]
	delete(x.list, id)
	x.mu.Unlock()
	if leave == nil {
		return errNotFound
	}
	leave()
	return c.OK()
}
