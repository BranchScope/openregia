package api

import (
	"openregia/internal/core"
)

// The test channel: see core/channel.go. Whoever has its address can listen without signing in, and nothing more.
func (s *Server) channelRoutes() {
	base := station + "/channel"
	s.handle("GET", base, "station:playlists", "the_test_channel", func(c *Ctx) error {
		x := c.App.Engine(c.Station.ID).Channel()
		if x == nil {
			return c.JSON(nil)
		}
		return c.JSON(x.State())
	})
	s.handle("POST", base, "station:playlists", "open_a_test_channel", func(c *Ctx) error {
		var w core.ChannelWish
		if err := c.Bind(&w); err != nil {
			return err
		}
		x, err := c.App.Engine(c.Station.ID).OpenChannel(c.R.Context(), w)
		if err != nil {
			return err
		}
		c.Audit("action", "station", c.Station.ID, c.Station.Name, map[string]any{"hours": w.Hours})
		return c.JSON(x.State())
	})
	s.handle("POST", base+"/skip", "station:playlists", "skip_a_track_of_the_test_channel", func(c *Ctx) error {
		x := c.App.Engine(c.Station.ID).Channel()
		if x == nil {
			return errNotFound
		}
		if err := x.Skip(); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("DELETE", base, "station:playlists", "close_the_test_channel", func(c *Ctx) error {
		if x := c.App.Engine(c.Station.ID).Channel(); x != nil {
			x.Close()
		}
		return c.OK()
	})
}
