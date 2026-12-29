package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Eventi in tempo reale (Server-Sent Events): il browser si ricollega da solo.
func (s *Server) sse(c *Ctx, station uint, onlyPublic bool, hello func(send func(string, any))) error {
	fl := http.NewResponseController(c.W)
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	ch, stop := c.App.Bus.Subscribe()
	defer stop()
	write := func(typ string, b []byte) error {
		_ = fl.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if _, err := io.WriteString(c.W, "event: "+typ+"\ndata: "+string(b)+"\n\n"); err != nil {
			return err
		}
		return fl.Flush()
	}
	io.WriteString(c.W, "retry: 3000\n\n")
	hello(func(typ string, v any) {
		b, _ := json.Marshal(v)
		_ = write(typ, b)
	})
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-c.R.Context().Done():
			return nil
		case <-beat.C:
			if write("ping", []byte("{}")) != nil {
				return nil
			}
		case e := <-ch:
			if e.Station != station || (onlyPublic && !e.Public) {
				continue
			}
			if write(e.Type, e.Data) != nil {
				return nil
			}
		}
	}
}

func (s *Server) studioRoutes() {
	s.handle("GET", "/api/stations/{station}/events", "station:view", "Aggiornamenti in tempo reale (SSE)", func(c *Ctx) error {
		return s.sse(c, c.Station.ID, false, func(send func(string, any)) {
			send("nowplaying", c.App.Engine(c.Station.ID).NowPlaying())
		})
	})

	// ------------------------------------------------ diretta dal browser
	s.handle("GET", "/api/stations/{station}/studio/live", "station:studio", "Diretta dal browser (WebSocket)", func(c *Ctx) error {
		u := c.User
		return s.webDJ(c, func(helloMsg) (*model.Streamer, error) {
			// Chi ha un account del gestionale trasmette con un profilo DJ creato apposta per lui.
			name := "studio-" + itoa(u.ID)
			var d model.Streamer
			err := c.App.DB.Where("station_id = ? AND username = ?", c.Station.ID, name).First(&d).Error
			if err != nil {
				d = model.Streamer{StationID: c.Station.ID, Username: name, DisplayName: first(u.Name, "Studio"), Comments: "Creato dallo studio nel browser", PasswordHash: core.HashPassword(core.Token(24)), IsActive: true}
				err = c.App.DB.Create(&d).Error
			}
			return &d, err
		})
	})
	s.handle("GET", "/api/public/{station}/studio/live", "public", "Diretta dal browser con credenziali DJ (WebSocket)", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		c.Station = st
		return s.webDJ(c, func(m helloMsg) (*model.Streamer, error) {
			if !s.limit.Allow("dj:"+c.IP(), 10, 5*time.Minute) {
				return nil, errSlow
			}
			d, err := c.App.AuthStreamer(st.ID, m.User, m.Password)
			if err == nil {
				s.limit.Reset("dj:" + c.IP())
			}
			return d, err
		})
	})

	// ------------------------------------------------ messaggi
	s.handle("GET", "/api/stations/{station}/messages", "station:studio", "Messaggi degli ascoltatori", func(c *Ctx) error {
		out := []model.StudioMessage{}
		c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(200).Find(&out)
		var unread int64
		c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND NOT is_read", c.Station.ID).Count(&unread)
		return c.JSON(map[string]any{"rows": out, "unread": unread})
	})
	s.handle("POST", "/api/stations/{station}/messages/read", "station:studio", "Segna come letti", func(c *Ctx) error {
		c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND NOT is_read", c.Station.ID).Update("is_read", true)
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/messages/{id}", "station:studio", "Elimina un messaggio", func(c *Ctx) error {
		c.DB.Where("station_id = ? AND id = ?", c.Station.ID, c.ID("id")).Delete(&model.StudioMessage{})
		return c.OK()
	})

	// ------------------------------------------------ voci registrate
	s.handle("POST", "/api/stations/{station}/voice", "station:media", "Salva una voce registrata dal browser (?title&when)", func(c *Ctx) error {
		tmp, err := saveTemp(c, 500<<20)
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		title := first(strings.TrimSpace(c.Q("title")), "Voce del "+time.Now().In(c.Loc()).Format("02-01-2006 15.04"))
		out := c.App.Path("tmp", core.Token(8)+".mp3")
		defer os.Remove(out)
		if err := audio.Convert(tmp, out, "mp3", 192); err != nil {
			return bad("La registrazione non è leggibile")
		}
		d, err := c.store()
		if err != nil {
			return err
		}
		dst := core.FreeName(d, storage.Clean(core.VoiceDir+"/"+core.SafeName(title)+".mp3"))
		m, err := c.App.StoreUpload(c.Station.MediaStorageID, dst, out)
		if err != nil {
			return err
		}
		m.Title, m.Artist = title, first(c.User.Name, c.Station.Name)
		m.SongID = core.SongID(m.Artist, m.Title)
		c.DB.Model(m).Select("title", "artist", "song_id").Updates(m)
		_ = c.writeTags(m, false)
		if w := c.Q("when"); w != "" && core.CanStation(c.User, c.Station.ID, "broadcast") {
			if err := c.App.Engine(c.Station.ID).QueueMedia(m, w); err != nil {
				return err
			}
		}
		return c.JSON(m)
	})
}

type helloMsg struct {
	Type     string
	User     string
	Password string
	Artist   string
	Title    string
}

// webDJ riceve l'audio del microfono e dei piatti dal browser. Il primo messaggio
// contiene le credenziali, così non finiscono mai nell'indirizzo o nei log.
func (s *Server) webDJ(c *Ctx, auth func(helloMsg) (*model.Streamer, error)) error {
	ws, err := websocket.Accept(c.W, c.R, nil) // rifiuta da sé le richieste nate su altri siti
	if err != nil {
		return nil
	}
	defer ws.CloseNow()
	ws.SetReadLimit(4 << 20)
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	say := func(typ, msg string) error {
		b, _ := json.Marshal(map[string]string{"type": typ, "message": msg})
		wctx, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		return ws.Write(wctx, websocket.MessageText, b)
	}
	rctx, done := context.WithTimeout(ctx, 15*time.Second)
	_, b, err := ws.Read(rctx)
	done()
	var hi helloMsg
	if err != nil || json.Unmarshal(b, &hi) != nil || hi.Type != "hello" {
		return nil
	}
	d, err := auth(hi)
	if err != nil {
		_ = say("error", upper(err.Error()))
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	e := c.App.Engine(c.Station.ID)
	pr, pw := io.Pipe()
	go func() {
		for {
			typ, b, err := ws.Read(ctx)
			if err != nil {
				pw.CloseWithError(io.EOF)
				return
			}
			if typ == websocket.MessageBinary {
				if _, err := pw.Write(b); err != nil {
					return
				}
				continue
			}
			var m helloMsg
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			switch m.Type {
			case "title":
				if l := e.Live(); l != nil {
					t := strings.TrimSpace(m.Title)
					if m.Artist != "" && t != "" {
						t = m.Artist + " - " + t
					}
					e.SetLiveTitle(l, t)
				}
			case "stop":
				pw.Close()
				return
			}
		}
	}()
	err = e.GoLiveBrowser(ctx, d, pr, func() { pr.CloseWithError(errors.New("chiuso")) }, func() error { return say("ready", "") })
	if err != nil {
		_ = say("error", upper(err.Error()))
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	_ = say("ended", "")
	ws.Close(websocket.StatusNormalClosure, "")
	return nil
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
