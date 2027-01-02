package api

import (
	"math"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

// broadcastRoutes: going on air, what is going on, and the queue.
func (s *Server) broadcastRoutes() {
	ctl := func(action, summary string, fn func(*Ctx, *core.Engine) error) {
		s.handle("POST", station+"/"+action, "station:broadcast", summary, func(c *Ctx) error {
			if err := fn(c, c.App.Engine(c.Station.ID)); err != nil {
				return &Error{400, err, ""}
			}
			c.Audit("action", "broadcast", "", i18n.Note(summary), nil)
			return c.OK()
		})
	}
	ctl("start", "go_on_air", func(_ *Ctx, e *core.Engine) error { return e.Start() })
	ctl("stop", "stop_broadcasting", func(_ *Ctx, e *core.Engine) error { e.StopProc(); return nil })
	ctl("restart", "apply_the_changes", func(_ *Ctx, e *core.Engine) error { return e.Restart() })
	ctl("skip", "skip_the_track", func(_ *Ctx, e *core.Engine) error { return e.Skip() })
	ctl("check", "check_the_audio_configuration", func(_ *Ctx, e *core.Engine) error { return e.CheckScript() })
	ctl("kick-dj", "disconnect_the_dj", func(c *Ctx, e *core.Engine) error {
		ban := time.Duration(0)
		if c.Q("ban") == "1" {
			ban = time.Duration(max(c.Station.DisconnectBan, 60)) * time.Second
		}
		if !e.KickLive(ban) {
			return bad("no_dj_is_live")
		}
		return nil
	})
	s.safetyRoutes()
	s.handle("GET", station+"/overview", "station:view", "overview_on_air_listeners_live_show", overview)
	s.handle("POST", station+"/checkup", "station:broadcast", "try_everything", checkUp)
	s.handle("GET", station+"/health", "station:view", "station_checks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Health()) })
	s.handle("GET", station+"/transmission", "super", "live_transmission_data", s.transmission)
	s.handle("GET", station+"/logs", "station:logs", "audio_engine_log", stationLog)
	s.handle("GET", station+"/config", "global:stations", "generated_audio_configuration", audioConfig)
	s.handle("GET", station+"/queue", "station:view", "next_tracks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Queue()) })
	s.handle("DELETE", station+"/queue/{id}", "station:broadcast", "remove_from_the_queue", unqueue)
	s.handle("DELETE", station+"/queue", "station:broadcast", "rebuild_the_queue", func(c *Ctx) error { c.App.Engine(c.Station.ID).QueueClear(); return c.OK() })
	s.handle("PUT", station+"/queue/order", "station:broadcast", "reorder_the_queue", orderQueue)
}

func overview(c *Ctx) error {
	c.App.WaitForAir(c.R, c.Station, 8*time.Second)
	e := c.App.Engine(c.Station.ID)
	n, per := c.App.Hub.Count(c.Station.ID)
	return c.JSON(map[string]any{"station": stationView(c, c.Station), "status": e.Status(), "nowplaying": e.NowPlaying(), "on_air": e.OnAirNow(), "live": e.Live().View(), "listeners": n.Total, "unique": n.Unique, "mounts": per, "elsewhere": c.watchingNow(), "seasons": e.SeasonsNow(), "plan_b": c.planView(e.PlanNow())})
}

var checking sync.Map // one check-up at a time for each station

func checkUp(c *Ctx) error {
	if _, busy := checking.LoadOrStore(c.Station.ID, true); busy {
		return bad("a_check_up_is_already_running")
	}
	defer checking.Delete(c.Station.ID)
	return c.JSON(c.App.Engine(c.Station.ID).CheckUp(c.R.Context(), core.CanGlobal(c.User, "settings")))
}

func stationLog(c *Ctx) error {
	return c.JSON(map[string]string{"text": core.Tail(c.App.Engine(c.Station.ID).LogPath(), 200_000)})
}

var typed = regexp.MustCompile(`((?:password|license_key)=")(?:[^"\\]|\\.)*"`)

func audioConfig(c *Ctx) error {
	st := c.Station
	b, _ := os.ReadFile(c.App.Engine(st.ID).ConfigPath())
	text := strings.NewReplacer(st.ApiSecret, "••••••", st.HarborPass, "••••••").Replace(string(b))
	return c.JSON(map[string]string{"text": typed.ReplaceAllString(text, `${1}••••••"`)})
}

func unqueue(c *Ctx) error {
	if err := c.App.Engine(c.Station.ID).QueueRemove(c.ID("id")); err != nil {
		return err
	}
	return c.OK()
}

func orderQueue(c *Ctx) error {
	var ids []uint
	if err := c.Bind(&ids); err != nil {
		return err
	}
	c.App.Engine(c.Station.ID).QueueMove(ids)
	return c.OK()
}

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
