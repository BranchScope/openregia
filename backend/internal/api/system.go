package api

import (
	"io"

	psnet "github.com/shirou/gopsutil/v4/net"

	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// systemRoutes: how the server is, its updates, and the move from AzuraCast.
func (s *Server) systemRoutes() {
	s.handle("GET", "/api/system/azuracast", "super", "progress_of_the_move", func(c *Ctx) error { return c.JSON(c.App.Move()) })
	s.handle("POST", "/api/system/azuracast", "super", "move_from_azuracast", moveFromAzuraCast)
	s.handle("GET", "/api/system/updates", "super", "updates_of_openregia", func(c *Ctx) error { return c.JSON(updatesView(c)) })
	s.handle("POST", "/api/system/updates/check", "super", "look_for_updates_now", s.lookForUpdates)
	s.handle("POST", "/api/system/updates", "super", "install_an_update", installUpdate)
	s.handle("POST", "/api/system/bots", "super", "turn_the_bots_on_or_off", turnBots)
	s.handle("GET", "/api/system/http3", "super", "http3_and_whether_it_gets_through", func(c *Ctx) error { return c.JSON(c.App.HTTP3(c.R.Context())) })
	s.handle("POST", "/api/system/http3", "super", "turn_http3_on_or_off", turnHTTP3)
	s.handle("PUT", "/api/system/card", "global:settings", "turn_the_graphics_card_on_or_off", turnCard)
	s.handle("GET", "/api/system/database", "global:settings", "how_the_database_is_doing", func(c *Ctx) error { return c.JSON(c.App.Database()) })
	s.handle("PUT", "/api/system/database", "global:settings", "let_the_database_look_after_itself", turnDatabase)
	s.handle("POST", "/api/system/database/care", "global:settings", "look_after_the_database_now", careForDatabase)
	s.handle("GET", "/api/system/logs", "global:logs", "openregias_log", systemLog)
	s.handle("GET", "/api/system", "user", "server_status", systemStatus)
	s.handle("GET", "/api/system/crowd", "user", "how_many_listeners_the_server_can_take", func(c *Ctx) error {
		if !seesServer(c) {
			return errDenied
		}
		s := c.App.CrowdState()
		return c.JSON(map[string]any{"line": s.Line, "run": s.Run, "verdicts": s.Verdicts(), "work": c.App.CrowdWork()})
	})
	s.handle("POST", "/api/system/crowd", "global:settings", "try_with_pretend_listeners", startCrowd)
	s.handle("PUT", "/api/system/crowd", "global:settings", "write_how_fast_the_line_is", setLine)
	s.handle("DELETE", "/api/system/crowd", "global:settings", "stop_the_pretend_listeners", func(c *Ctx) error {
		c.App.StopTest("crowd")
		return c.JSON(c.App.CrowdWork())
	})
	s.handle("GET", "/api/system/history", "user", "how_the_server_did_in_the_last_days", func(c *Ctx) error {
		if !seesServer(c) {
			return errDenied
		}
		days, _ := strconv.Atoi(c.Q("days"))
		return c.JSON(c.App.Vitals(days))
	})
	s.handle("GET", "/api/metrics", "user", "the_state_of_the_server_for_prometheus", func(c *Ctx) error {
		if !seesServer(c) {
			return errDenied
		}
		c.W.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, err := io.WriteString(c.W, c.App.Metrics())
		return err
	})
}

func moveFromAzuraCast(c *Ctx) error {
	if err := c.App.MoveFromAzuraCast(c.R.Body, c.User); err != nil {
		return err
	}
	return c.JSON(c.App.Move())
}

func (s *Server) lookForUpdates(c *Ctx) error {
	if !s.limit.Allow("updates", 6, 10*time.Minute) {
		return errSlow
	}
	_ = c.App.CheckUpdates() // what went wrong is in the answer
	return c.JSON(updatesView(c))
}

func updatesView(c *Ctx) core.Updates {
	u := c.App.Updates()
	u.Night = c.App.Night()
	return u
}

func installUpdate(c *Ctx) error {
	var in struct{ Version string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Update(in.Version); err != nil {
		return err
	}
	c.Audit("update", "system", "", core.Version+" → "+in.Version, nil)
	return c.OK()
}

func turnBots(c *Ctx) error {
	var in struct{ On bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.TurnBots(in.On); err != nil {
		return err
	}
	c.Audit("update", "system", "", "bots: "+strconv.FormatBool(in.On), nil)
	return c.JSON(c.App.Updates())
}

func turnHTTP3(c *Ctx) error {
	var in struct{ On bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.TurnHTTP3(in.On); err != nil {
		return err
	}
	c.Audit("update", "system", "", "HTTP/3: "+strconv.FormatBool(in.On), nil)
	return c.JSON(c.App.HTTP3(c.R.Context()))
}

func turnCard(c *Ctx) error {
	var in struct{ On bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.UseCard(c.R.Context(), in.On); err != nil {
		return err
	}
	c.Audit("update", "system", "", "GPU: "+strconv.FormatBool(in.On), nil)
	return c.OK()
}

func turnDatabase(c *Ctx) error {
	var in struct{ On bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.UpdateSettings(func(s *core.Settings) error { s.DatabaseCare = in.On; return nil }); err != nil {
		return err
	}
	if err := c.App.SetDatabase(in.On || c.App.Cfg.Small); err != nil {
		return err
	}
	c.Audit("update", "system", "", "PostgreSQL: "+strconv.FormatBool(in.On), nil)
	return c.JSON(c.App.Database())
}

func systemLog(c *Ctx) error {
	return c.JSON(map[string]string{"text": core.Tail(c.App.Path("openregia.log"), 200_000)})
}

func careForDatabase(c *Ctx) error {
	v := c.App.Database()
	if v.Busy {
		return bad("the_database_is_already_being_looked_after")
	}
	go func() { _ = c.App.CareForDatabase() }() // it may take a while: the page asks again
	c.Audit("update", "system", "", "PostgreSQL", nil)
	return c.OK()
}

func startCrowd(c *Ctx) error {
	var in struct {
		Station uint `json:"station"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var st model.Station
	if c.DB.First(&st, in.Station).Error != nil || !core.CanStation(c.User, st.ID, "view") {
		return bad("station_not_found")
	}
	if err := c.App.StartCrowd(st.ID); err != nil {
		return err
	}
	c.Audit("action", "system", "", i18n.Note("trial_with_pretend_listeners"), nil)
	return c.JSON(c.App.CrowdWork())
}

func setLine(c *Ctx) error {
	var in struct {
		Line int `json:"line"` // Mbit/s, towards the internet
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Line < 0 || in.Line > 1_000_000 {
		return bad("write_the_speed_in_mbit")
	}
	return c.App.SetLine(in.Line)
}

func seesServer(c *Ctx) bool {
	return core.CanGlobal(c.User, "logs") || core.CanGlobal(c.User, "settings")
}

func systemStatus(c *Ctx) error {
	if !seesServer(c) {
		return errDenied
	}
	pc, _ := cpu.Percent(200*time.Millisecond, false)
	vm, _ := mem.VirtualMemory()
	du, _ := disk.Usage(c.App.Cfg.DataDir)
	la, _ := load.Avg()
	in, out := network.speed()
	warnings := c.App.Warnings()
	if w := c.App.TrialTrouble(); w != nil {
		warnings = append(warnings, *w)
	}
	res := map[string]any{"version": core.Version, "go": runtime.Version(), "started_at": c.App.Started, "cpus": runtime.NumCPU(), "net_in": in, "net_out": out, "analysis_pending": c.App.Jobs.Pending(),
		"work": c.App.Work(), "warnings": warnings}
	if len(pc) > 0 {
		res["cpu"] = pc[0]
	}
	if vm != nil {
		res["mem_used"], res["mem_total"] = vm.Used, vm.Total
	}
	if du != nil {
		res["disk_used"], res["disk_total"], res["disk_free"] = du.Used, du.Total, du.Free
	}
	if la != nil {
		res["load"] = la.Load1
	}
	var sts []model.Station
	c.DB.Order("name").Find(&sts)
	svc := []any{}
	for _, st := range sts {
		n, _ := c.App.Hub.Count(st.ID)
		svc = append(svc, map[string]any{"id": st.ID, "uuid": st.UUID, "name": st.Name, "short_name": st.ShortName, "status": c.App.Engine(st.ID).Status(), "listeners": n.Total})
	}
	res["stations"] = svc
	return c.JSON(res)
}

// meter measures how fast the network goes, from one question to the next.
type meter struct {
	sync.Mutex
	at            time.Time
	in, out       uint64
	inNow, outNow float64
}

var network meter

// speed gives the bytes a second that come in and go out.
func (m *meter) speed() (in, out float64) {
	m.Lock()
	defer m.Unlock()
	io, err := psnet.IOCounters(false)
	if dt := time.Since(m.at).Seconds(); err == nil && len(io) > 0 && dt > 1 {
		if !m.at.IsZero() {
			m.inNow, m.outNow = float64(io[0].BytesRecv-m.in)/dt, float64(io[0].BytesSent-m.out)/dt
		}
		m.at, m.in, m.out = time.Now(), io[0].BytesRecv, io[0].BytesSent
	}
	return m.inNow, m.outNow
}

// drillRoutes are the fire drill and the file to ask for help. See core/drill.go and core/helpfile.go.
func (s *Server) drillRoutes() {
	s.handle("GET", "/api/system/drill", "user", "how_the_fire_drills_went", func(c *Ctx) error {
		if !seesServer(c) {
			return errDenied
		}
		return c.JSON(map[string]any{"work": c.App.DrillWork(), "drills": c.App.Drills()})
	})
	s.handle("POST", "/api/system/drill", "global:settings", "start_a_fire_drill", func(c *Ctx) error {
		var in struct {
			Station uint `json:"station"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		var st model.Station
		if c.DB.First(&st, in.Station).Error != nil || !core.CanStation(c.User, st.ID, "view") {
			return bad("station_not_found")
		}
		if err := c.App.StartDrill(st.ID); err != nil {
			return err
		}
		c.Audit("action", "system", "", i18n.Note("fire_drill"), nil)
		return c.JSON(c.App.DrillWork())
	})
	s.handle("DELETE", "/api/system/drill", "global:settings", "stop_the_fire_drill", func(c *Ctx) error {
		c.App.StopTest("drill")
		return c.OK()
	})
	s.handle("GET", "/api/system/help", "super", "the_file_to_ask_for_help", func(c *Ctx) error {
		if !s.limit.Allow("help|"+itoa(c.User.ID), 20, 10*time.Minute) {
			return errSlow
		}
		return c.JSON(map[string]string{"text": c.App.HelpFile(c.R.Context()), "name": "openregia-help-" + time.Now().UTC().Format("2006-01-02") + ".txt"})
	})
}
