package api

import (
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/core"
	"openregia/internal/farpc"
	"openregia/internal/model"
	"openregia/internal/video"
)

// The computers that make the live videos: see video/far.go and cmd/video.

const mostComputers = 5 // only one works at a time: the others are there in case it is off

var computers = resource[model.Computer]{
	path: "computers", perm: "webhooks", class: "computer", name: func(m *model.Computer) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Computer) { m.IsEnabled = true },
	check: func(c *Ctx, old, m *model.Computer) error {
		if m.Name = core.Clip(core.OneLine(m.Name), 40); m.Name == "" {
			return bad("give_it_a_name")
		}
		if m.Upload < 0 || m.Upload > 10000 {
			return bad("invalid_data")
		}
		if old != nil { // only the program tells these
			m.System, m.Card, m.Codec, m.SeenAt, m.Key, m.KeyHash, m.CreatedAt = old.System, old.Card, old.Codec, old.SeenAt, old.Key, old.KeyHash, old.CreatedAt
			return nil
		}
		if err := c.lasting("webhooks"); err != nil {
			return err
		}
		m.System, m.Card, m.Codec, m.SeenAt = "", "", "", nil
		var n int64
		if c.DB.Model(&model.Computer{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= mostComputers {
			return bad("no_more_than_n_computers", "n", mostComputers)
		}
		core.NewComputerKey(m)
		return nil
	},
	leaving: func(c *Ctx, m *model.Computer) func() {
		return func() { c.App.Engine(c.Station.ID).ComputersChanged(m.ID, true) }
	},
	after: func(c *Ctx, _, m *model.Computer) {
		if m != nil {
			c.App.Engine(c.Station.ID).ComputersChanged(m.ID, false)
		}
	},
	show: func(c *Ctx, list []*model.Computer) { c.App.ShowComputers(c.Station.ID, list) },
}

func (s *Server) computerRoutes() {
	register(s, computers)
	s.handle("GET", station+"/computers/{id}/program", "station:webhooks", "the_program_for_a_computer", func(c *Ctx) error {
		m, err := computers.find(c)
		if err != nil {
			return err
		}
		return sendProgram(c, c.Q("system"), farpc.Card{Address: hereOf(c), Key: m.Key})
	})
	s.handle("GET", station+"/computers/{id}/key", "station:webhooks", "the_key_of_a_computer", func(c *Ctx) error {
		m, err := computers.find(c)
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return c.JSON(map[string]any{"address": c.App.URL(""), "key": m.Key, "systems": core.ComputerSystems})
	})
	s.handle("POST", station+"/computers/{id}/key", "station:webhooks", "a_new_key_for_a_computer", func(c *Ctx) error {
		m, err := computers.find(c)
		if err != nil {
			return err
		}
		core.NewComputerKey(m)
		if err := c.DB.Select("key", "key_hash").Save(m).Error; err != nil {
			return err
		}
		c.Audit("update", "computer", m.ID, m.Name, nil)
		c.App.Engine(c.Station.ID).ComputersChanged(m.ID, true)
		return c.JSON(map[string]any{"address": c.App.URL(""), "key": m.Key, "systems": core.ComputerSystems})
	})
	s.handle("GET", farpc.Path, "public", "a_computer_that_makes_the_live_video_websocket", s.computer)
	s.handle("GET", farpc.Path+"/program/{system}", "public", "the_program_for_a_computer", func(c *Ctx) error {
		if !s.limit.Allow("program|"+c.Net(), 30, 10*time.Minute) {
			return errSlow
		}
		return sendProgram(c, c.R.PathValue("system"), farpc.Card{})
	})
	s.handle("GET", farpc.Path+"/font/{n}", "public", "a_font_for_a_computer_that_makes_the_live_video", func(c *Ctx) error {
		if _, err := s.knows(c); err != nil {
			return err
		}
		fonts := video.SystemFonts()
		n, err := strconv.Atoi(c.R.PathValue("n"))
		if err != nil || n < 0 || n >= len(fonts) {
			return errNotFound
		}
		http.ServeFile(c.W, c.R, filepath.Join(video.FontDir, fonts[n]))
		return nil
	})
	s.handle("GET", farpc.Path+"/clip/{name}", "public", "the_video_of_a_track_for_a_computer", func(c *Ctx) error {
		m, err := s.knows(c)
		if err != nil {
			return err
		}
		f := c.App.Engine(m.StationID).Helper()
		if f == nil || f.ID != m.ID {
			return errNotFound
		}
		p, ok := f.Clip(c.R.PathValue("name"))
		if !ok {
			return errNotFound
		}
		file, err := os.Open(p)
		if err != nil {
			return errNotFound
		}
		defer file.Close()
		_ = http.NewResponseController(c.W).SetWriteDeadline(time.Time{})
		c.W.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(c.W, c.R, "", time.Time{}, file)
		return nil
	})
}

// hereOf is the address of the control panel, as the browser that asks sees it: the computer can surely reach that one.
func hereOf(c *Ctx) string {
	here, err := url.Parse(c.Q("at"))
	host := c.R.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if err != nil || here.Scheme != "http" && here.Scheme != "https" || here.Hostname() != strings.Trim(host, "[]") {
		return c.App.URL("")
	}
	return here.Scheme + "://" + here.Host
}

// knows finds out which computer is asking.
func (s *Server) knows(c *Ctx) (*model.Computer, error) {
	who := "computer|" + c.Net()
	if m, ok := c.App.ComputerBy(c.R.Header.Get(farpc.Header)); ok {
		return m, nil
	}
	if !s.limit.Allow(who, 60, 10*time.Minute) {
		return nil, errSlow
	}
	return nil, errAuth
}

// computer is the connection with a computer that makes the videos.
func (s *Server) computer(c *Ctx) error {
	m, err := s.knows(c)
	if err != nil {
		return err
	}
	ws, err := websocket.Accept(c.W, c.R, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return nil
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	p := farpc.Over(ctx, cancel, ws, 16<<20)
	first, done := context.WithTimeout(ctx, 15*time.Second)
	b, err := p.Receive(first)
	done()
	var hello video.FarHello
	if err != nil || len(b) < 2 || b[0] != video.MsgHello || json.Unmarshal(b[1:], &hello) != nil {
		return nil
	}
	var st model.Station
	if err := c.DB.Select("name").First(&st, m.StationID).Error; err != nil {
		return nil
	}
	welcome := video.FarWelcome{Station: st.Name, Texts: c.App.ComputerTexts(), Fonts: video.SystemFonts(), Update: hello.Version != core.Version}
	busy := c.App.Engine(m.StationID).Helper()
	switch {
	case !m.IsEnabled:
		welcome.Wait = "off"
	case busy != nil && busy.ID != m.ID && !welcome.Update:
		welcome.Wait = "busy"
	}
	b, _ = json.Marshal(welcome)
	if p.Send(ctx, append([]byte{video.MsgWelcome}, b...)) != nil || welcome.Update || welcome.Wait != "" {
		return nil
	}
	slog.Info("a computer is ready to make the video", "station", m.StationID, "computer", m.Name, "system", hello.System, "codec", hello.Codec)
	err = c.App.ServeComputer(ctx, m, p, hello)
	slog.Info("the computer is gone", "station", m.StationID, "computer", m.Name, "why", err)
	why := "gone"
	if errors.Is(err, video.ErrBusy) {
		why = "busy"
	}
	ws.Close(websocket.StatusNormalClosure, why)
	return nil
}

// sendProgram hands out the program. For Windows, where it starts with a double click, it carries the address and the key.
func sendProgram(c *Ctx, system string, card farpc.Card) error {
	p, ok := core.ComputerProgram(system)
	if !ok {
		return bad("there_is_no_program_for_this_system")
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	var size [4]byte // gzip ends with the size of what is inside
	if _, err := f.Seek(-4, io.SeekEnd); err != nil {
		return err
	}
	if _, err := io.ReadFull(f, size[:]); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	var more []byte
	name := "openregia-video"
	if card.Eye {
		name = "openregia-eye"
	}
	if strings.HasPrefix(system, "windows") {
		name += ".exe"
		if card.Key != "" {
			more = card.Pack()
		}
	}
	h := c.W.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Content-Length", strconv.Itoa(int(binary.LittleEndian.Uint32(size[:]))+len(more)))
	h.Set("Cache-Control", "no-store")
	_ = http.NewResponseController(c.W).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	if _, err := io.Copy(c.W, z); err != nil {
		return nil // it went away
	}
	_, _ = c.W.Write(more)
	return nil
}
