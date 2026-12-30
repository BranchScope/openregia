package api

import (
	"math"
	"strings"
	"time"
)

// transmission follows what goes out of a station: everything once a second, the levels ten times.
func (s *Server) transmission(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	if !strings.Contains(c.R.Header.Get("Accept"), "text/event-stream") {
		return c.JSON(e.Transmission())
	}
	write := c.events()
	r := func(v float64) float64 { return math.Round(v*10) / 10 }
	for c.R.Context().Err() == nil {
		if !write("state", e.Transmission()) {
			return nil
		}
		m, stop, ok := e.Levels()
		if !ok {
			if !sleep(c.R, time.Second) {
				return nil
			}
			continue
		}
		sent := time.Now()
		quiet := time.NewTimer(3 * time.Second)
		for ok && c.R.Context().Err() == nil {
			now, newer, more := m.Read()
			ok = more && write("levels", map[string]any{"left": r(now.Left), "right": r(now.Right), "loudness": r(now.Loudness), "full": now.Full})
			if ok && time.Since(sent) >= time.Second {
				sent = time.Now()
				ok = write("state", e.Transmission())
			}
			quiet.Reset(3 * time.Second)
			select {
			case <-newer:
			case <-quiet.C: // the station stopped
				ok = false
			case <-c.R.Context().Done():
			}
		}
		quiet.Stop()
		stop()
	}
	return nil
}
