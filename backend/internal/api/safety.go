package api

import (
	"context"
	"fmt"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

// The key of a show that goes out some seconds late: see core.Rescue. Who is live from the browser has it on the desk; here it is
// for a show that comes from another program.
func (s *Server) safetyRoutes() {
	s.handle("GET", station+"/rescue", "station:view", "seconds_that_can_be_thrown_away", func(c *Ctx) error {
		return c.JSON(map[string]any{"safety": c.App.Engine(c.Station.ID).Live().Safety()})
	})
	s.handle("POST", station+"/rescue", "station:broadcast", "throw_away_what_was_not_heard", func(c *Ctx) error {
		gone, err := c.App.Engine(c.Station.ID).Rescue(0)
		if err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("action", "rescue", "", fmt.Sprintf("%.1f s", gone), nil)
		return c.JSON(map[string]float64{"gone": gone})
	})
	s.handle("POST", "/api/public/{station}/studio/rescue", "public", "throw_away_what_a_dj_said", func(c *Ctx) error {
		var in struct {
			helloMsg
			Press bool // else it only looks
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		d, err := s.dj(c, c.App.KnownStreamer, in.User, in.Password)
		if err != nil {
			return err
		}
		e := c.App.Engine(c.Station.ID)
		l := e.Live()
		if l == nil || l.StreamerID != d.ID {
			return &Error{400, i18n.Err("you_are_not_live"), ""}
		}
		if !in.Press {
			return c.JSON(map[string]any{"safety": l.Safety()})
		}
		gone, err := e.Rescue(0)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(map[string]float64{"gone": gone})
	})
}

// sayHowSafe tells the host, as long as the show lasts, how many seconds can still be thrown away.
func sayHowSafe(ctx context.Context, ws *websocket.Conn, e *core.Engine, l *core.Live) {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for e.Live() == l && tell(ctx, ws, map[string]any{"type": "safety", "safety": l.Safety()}) == nil {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
