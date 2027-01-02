package api

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/safety"
	"openregia/internal/storage"
	"openregia/internal/video"
)

// Real-time events (Server-Sent Events): the browser reconnects by itself.
func (s *Server) sse(c *Ctx, station uint, may func(*core.Event) bool, hello func(send func(string, any))) error {
	fl := http.NewResponseController(c.W)
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	ch, stop := c.App.Bus.Subscribe()
	defer stop()
	write := func(typ string, b []byte) error {
		_ = fl.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if _, err := io.WriteString(c.W, "event: "+typ+"\ndata: "+string(i18n.JSON(c.Lang(), b))+"\n\n"); err != nil {
			return err
		}
		return fl.Flush()
	}
	io.WriteString(c.W, "retry: 3000\n\n")
	build, _ := json.Marshal(s.build)
	_ = write("build", build)
	hello(func(typ string, v any) {
		b, _ := json.Marshal(v)
		_ = write(typ, b)
	})
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-c.R.Context().Done():
			if context.Cause(c.R.Context()) == core.ErrDoor {
				_ = write("door", []byte("{}"))
			}
			return nil
		case <-beat.C:
			if write("ping", []byte("{}")) != nil {
				return nil
			}
		case e := <-ch:
			if e.Station != station || e.To != "" && e.To != c.tab || !may(&e) {
				continue
			}
			if write(e.Type, e.Data) != nil {
				return nil
			}
		}
	}
}

func (s *Server) studioRoutes() {
	s.handle("GET", station+"/events", "station:view", "real_time_updates_sse", s.stationEvents)

	// ------------------------------------------------ live from the browser
	s.handle("GET", station+"/studio/live", "station:studio", "live_from_the_browser_websocket", s.studioLive)
	s.handle("GET", "/api/public/{station}/studio/live", "public", "live_from_the_browser_with_dj", s.djLive)

	s.handle("GET", station+"/studio/camera", "station:studio", "camera_of_the_host_websocket", s.studioCamera)
	s.handle("GET", "/api/public/{station}/studio/camera", "public", "camera_of_the_dj_websocket", s.djCamera)

	// ------------------------------------------------ messages
	s.handle("GET", station+"/messages", "station:studio", "messages_from_listeners", listMessages)
	s.handle("POST", station+"/messages/read", "station:studio", "mark_as_read", readMessages)
	s.handle("DELETE", station+"/messages/{id}", "station:studio", "delete_a_message", deleteMessage)

	s.handle("GET", station+"/messages/{id}/audio", "station:studio", "hear_a_voice_message", messageAudio)
	s.handle("POST", station+"/messages/{id}/air", "station:broadcast", "put_a_voice_message_on_air", airMessage)

	// ------------------------------------------------ comments of the lives
	s.handle("GET", station+"/chat", "station:studio", "comments_of_the_lives", listChat)
	s.handle("POST", station+"/chat/show", "station:studio", "show_a_comment_in_the_video", showComment)
	s.mux.HandleFunc("POST /api/kick", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<18))
		if err != nil || r.Header.Get("Kick-Event-Type") != "chat.message.sent" || s.app.KickEvent(r.Header.Get("Kick-Event-Message-Id"), r.Header.Get("Kick-Event-Message-Timestamp"), r.Header.Get("Kick-Event-Signature"), b) != nil {
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	// ------------------------------------------------ voice clips
	s.handle("POST", station+"/voice", "station:media", "save_a_voice_clip_recorded", saveVoiceClip)
}

func (s *Server) stationEvents(c *Ctx) error {
	if c.tab = c.tabKey(c.Q("tab")); c.tab != "" {
		defer s.enter(c, c.tab)()
	}
	in, studio, seen := true, core.CanStation(c.User, c.Station.ID, "studio"), time.Now()
	return s.sse(c, c.Station.ID, func(e *core.Event) bool {
		if time.Since(seen) > 20*time.Second { // a page stays open for days, and in the meantime somebody can be taken off the staff
			x, no := &Ctx{W: c.W, R: c.R, S: s, App: c.App, DB: c.DB}, (*Error)(nil)
			err := s.authorize(x, "station:view")
			if in = !errors.As(err, &no); err == nil {
				studio = core.CanStation(x.User, c.Station.ID, "studio")
			}
			seen = time.Now()
		}
		if !studio && oneOf(e.Type, "message", "chat", "rundown") { // that there is something new, not what
			e.Data = []byte("null")
		}
		return in
	}, func(send func(string, any)) {
		send("nowplaying", c.App.Engine(c.Station.ID).NowPlaying())
	})
}

func (s *Server) studioLive(c *Ctx) error {
	if c.Session != nil && len(c.User.Access) > 0 && c.Session.Air != c.Station.ID { // if their time ends during the show, this device stays until the end of it
		c.DB.Model(&model.Session{}).Where("user_id = ?", c.User.ID).Update("air", gorm.Expr("CASE WHEN id = ? THEN ? ELSE 0 END", c.Session.ID, c.Station.ID))
	}
	return s.webDJ(c, func(helloMsg) (*model.Streamer, error) { return c.studioDJ() })
}

// studioDJ is who people with an account broadcast as: a DJ profile created just for them.
func (c *Ctx) studioDJ() (*model.Streamer, error) {
	name := "studio-" + itoa(c.User.ID)
	var d model.Streamer
	err := c.App.DB.Where("station_id = ? AND username = ?", c.Station.ID, name).First(&d).Error
	if err != nil {
		d = model.Streamer{StationID: c.Station.ID, Username: name, DisplayName: cmp.Or(c.User.Name, "Studio"), Comments: "Created by the browser studio", PasswordHash: core.HashPassword(core.Token(24)), IsActive: true}
		err = c.App.DB.Create(&d).Error
	}
	return &d, err
}

func (s *Server) djLive(c *Ctx) error {
	return s.webDJ(c, s.liveDJ(c))
}

func (s *Server) studioCamera(c *Ctx) error {
	name := "studio-" + itoa(c.User.ID)
	return s.camera(c, func(helloMsg) (*model.Streamer, error) {
		var d model.Streamer
		if c.App.DB.Where("station_id = ? AND username = ?", c.Station.ID, name).First(&d).Error != nil {
			return nil, i18n.Err("go_live_before_the_camera")
		}
		return &d, nil
	})
}

func (s *Server) djCamera(c *Ctx) error {
	return s.camera(c, s.liveDJ(c))
}

func listMessages(c *Ctx) error {
	out := []model.StudioMessage{}
	c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(200).Find(&out)
	var unread int64
	c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND NOT is_read", c.Station.ID).Count(&unread)
	var asked int64
	c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND NOT accepted AND played_at IS NULL", c.Station.ID).Count(&asked)
	return c.JSON(map[string]any{"rows": out, "unread": unread, "asked": asked})
}

func readMessages(c *Ctx) error {
	c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND NOT is_read", c.Station.ID).Update("is_read", true)
	return c.OK()
}

func deleteMessage(c *Ctx) error {
	var m model.StudioMessage
	if c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error == nil {
		c.App.DropMessage(&m)
	}
	return c.OK()
}

func voiceMessage(c *Ctx) (*model.StudioMessage, error) {
	var m model.StudioMessage
	if c.DB.Where("station_id = ? AND length > 0", c.Station.ID).First(&m, c.ID("id")).Error != nil {
		return nil, errNotFound
	}
	return &m, nil
}

func messageAudio(c *Ctx) error {
	m, err := voiceMessage(c)
	if err != nil {
		return err
	}
	c.W.Header().Set("Cache-Control", "private, max-age=3600")
	c.W.Header().Set("Content-Type", "audio/mpeg")
	http.ServeFile(c.W, c.R, c.App.MessagePath(m.ID))
	return nil
}

func airMessage(c *Ctx) error {
	m, err := voiceMessage(c)
	if err != nil {
		return err
	}
	if c.Q("when") == "live" { // who is live played it from the studio
		c.App.Aired(m)
	} else if err := c.App.Engine(c.Station.ID).AirMessage(m, c.Q("when") != "next"); err != nil {
		return &Error{400, err, ""}
	}
	c.Audit("action", "message", m.ID, cmp.Or(m.Name, "?"), nil)
	return c.OK()
}

func listChat(c *Ctx) error {
	list, src, shown := c.App.Engine(c.Station.ID).Chat()
	return c.JSON(map[string]any{"messages": list, "sources": src, "shown": shown})
}

func showComment(c *Ctx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).ShowComment(in.ID); err != nil {
		return err
	}
	return c.OK()
}

func saveVoiceClip(c *Ctx) error {
	tmp, err := saveTemp(c, 500<<20)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	title := cmp.Or(strings.TrimSpace(c.Q("title")), i18n.T(c.Lang(), "voice_clip_date", "date", time.Now().In(c.Loc()).Format("2006-01-02 15.04")))
	out := c.App.Path("tmp", core.Token(8)+".mp3")
	defer os.Remove(out)
	if err := audio.Convert(tmp, out, "mp3", 192); err != nil {
		return bad("the_recording_cant_be_read")
	}
	d, err := c.store()
	if err != nil {
		return err
	}
	dst, err := core.FreeName(d, storage.Clean(core.VoiceDir+"/"+core.SafeName(title)+".mp3"))
	if err != nil {
		return err
	}
	m, err := c.App.StoreUpload(c.Station.MediaStorageID, dst, out)
	if err != nil {
		return err
	}
	m.Title, m.Artist = title, cmp.Or(c.User.Name, c.Station.Name)
	m.Artists, m.SongID = []string{m.Artist}, core.SongID(m.Artist, m.Title)
	c.DB.Model(m).Select("title", "artist", "artists", "song_id").Updates(m)
	_ = c.writeTags(m, false)
	// A link between two tracks: its last seconds go over the beginning of the next one.
	if n := c.QInt("over", 0, 20); n > 0 && m.Length > float64(n)+1 {
		end := m.Length
		if a, err := audio.Analyze(context.Background(), out, m.Length); err == nil && a.CueOut > float64(n)+1 { // without the silence at the end
			end = a.CueOut
		}
		at := end - float64(n)
		m.StartNext = &at
		c.DB.Model(m).Update("start_next", at)
	}
	if id := c.QInt("after", 0, math.MaxInt); id > 0 {
		if !core.CanStation(c.User, c.Station.ID, "broadcast") {
			return errDenied
		}
		if err := c.App.Engine(c.Station.ID).QueueAfter(m, uint(id)); err != nil {
			return err
		}
	} else if id := c.QInt("playlist", 0, math.MaxInt); id > 0 {
		if !core.CanStation(c.User, c.Station.ID, "playlists") {
			return errDenied
		}
		p, err := c.playlist(uint(id))
		if err != nil {
			return err
		}
		if err := c.App.LinkAfter(p, m.ID, uint(c.QInt("song", 0, math.MaxInt))); err != nil {
			return err
		}
		c.App.Engine(c.Station.ID).MarkDirty()
	} else if w := c.Q("when"); w != "" && core.CanStation(c.User, c.Station.ID, "broadcast") {
		if err := c.App.Engine(c.Station.ID).QueueMedia(m, w); err != nil {
			return err
		}
	}
	return c.JSON(m)
}

type helloMsg struct {
	Type     string
	User     string
	Password string
	Artist   string
	Title    string
	After    string // what follows the live show: resume or next. Empty: as the station prefers
	Again    bool   // the connection dropped: this one takes its place
	Line     string // the show has numbered pieces, and does not end with the connection: see core.Line
	Held     float64
	Late     bool    // only what is missing from the recording
	Total    int64   // with stop: how many pieces the show is made of
	Safety   float64 // seconds late that the host wants to be: see core.Rescue
	Upto     int64   // with rescue: the last piece recorded when the key was pressed
	On       bool    // with mic: it is open. With answer: yes
	Cue      string  // with answer: see booth.go
	Next     bool    // they take the place of who is live, when their turn comes: see core/guard.go
}

// dj finds the DJ who signs in with their own name and password. Whoever keeps guessing has to wait. The check says
// whether knowing them is enough (KnownStreamer), or they must also be allowed to go live right now (AuthStreamer).
func (s *Server) dj(c *Ctx, check func(station uint, user, password string) (*model.Streamer, error), user, password string) (*model.Streamer, error) {
	if !s.limit.Allow("dj:"+c.Net(), 10, 5*time.Minute) {
		return nil, errSlow
	}
	d, err := check(c.Station.ID, user, password)
	if err != nil {
		return nil, &Error{403, err, ""}
	}
	s.limit.Reset("dj:" + c.Net())
	return d, nil
}

// liveDJ is for whoever is about to go on air.
func (s *Server) liveDJ(c *Ctx) func(helloMsg) (*model.Streamer, error) {
	return func(m helloMsg) (*model.Streamer, error) {
		if m.Next { // it may not be their time yet: core.Relieve looks at it
			return s.dj(c, c.App.KnownStreamer, m.User, m.Password)
		}
		return s.dj(c, c.App.AuthStreamer, m.User, m.Password)
	}
}

// fromDesk does what the host asks during the show.
func (s *Server) fromDesk(ctx context.Context, ws *websocket.Conn, e *core.Engine, d *model.Streamer, m helloMsg) {
	l := e.Live()
	if l == nil || l.StreamerID != d.ID {
		return
	}
	switch m.Type {
	case "title":
		t := strings.TrimSpace(m.Title)
		if m.Artist != "" && t != "" {
			t = m.Artist + " - " + t
		}
		e.SetLiveTitle(l, t)
	case "mic":
		e.Mic(l, m.On)
	case "after":
		_ = tell(ctx, ws, map[string]any{"type": "after", "back": e.AfterLive(l, m.After != "next")})
	case "answer", "call":
		s.booths.fromDesk(d.StationID, m)
	case "give":
		_ = e.Give(l)
	case "agree":
		s.booths.agree(d.StationID, l, m.On)
	case "rescue":
		if gone, err := e.Rescue(m.Upto); err == nil {
			_ = tell(ctx, ws, map[string]any{"type": "rescued", "gone": gone})
		}
	}
}

// lineDJ is webDJ for a line that drops: see core.Line. A binary message is a piece: its number, whether a new recording begins
// with it, and the sound.
func (s *Server) lineDJ(ctx context.Context, c *Ctx, ws *websocket.Conn, d *model.Streamer, hi helloMsg) error {
	refuse := func(err error) error {
		_ = tell(ctx, ws, map[string]string{"type": "error", "message": i18n.Error(c.Lang(), err)})
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	e := c.App.Engine(c.Station.ID)
	l, err := e.Line(d, hi.Line, hi.Held, hi.Late)
	if errors.Is(err, core.ErrLineGone) {
		_ = tell(ctx, ws, map[string]string{"type": "gone"})
		ws.Close(websocket.StatusNormalClosure, "")
		return nil
	}
	if err != nil {
		return refuse(err)
	}
	conn, have, fresh := l.Join(hi.After, hi.Safety)
	defer l.Leave(conn)
	if !hi.Late {
		defer e.AtDesk(d.ID, presser(ctx, ws))()
		s.booths.say(c.Station.ID)
	}
	if tell(ctx, ws, map[string]any{"type": "go", "have": have, "fresh": fresh && !hi.Late}) != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !hi.Late {
		go func() { // it goes on after this connection: the next one finds it on air
			mine := false // the connections after the first one find it on air, and come back from here at once
			_ = l.Air(func(x *core.Live) {
				mine = true
				s.rooms.onAir(d.ID)
				after := "resume"
				if !x.Resumes() {
					after = "next"
				}
				_ = tell(ctx, ws, map[string]string{"type": "ready", "after": after})
			})
			if mine {
				s.rooms.offAir(d.ID)
			}
		}()
	}
	go func() {
		t := time.NewTicker(700 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			x := l.State()
			if x.Error != nil && !hi.Late {
				_ = refuse(x.Error)
				return
			}
			if tell(ctx, ws, struct {
				Type string `json:"type"`
				core.LineState
				Safety *safety.State `json:"safety,omitempty"`
			}{"state", x, e.Live().Safety()}) != nil {
				cancel()
				return
			}
		}
	}()
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		if typ == websocket.MessageBinary {
			if len(b) < 6 {
				continue
			}
			_, again, err := l.Take(conn, int64(binary.BigEndian.Uint32(b)), b[4]&1 != 0, b[5:])
			if err != nil {
				return refuse(err)
			}
			if again && !hi.Late {
				_ = tell(ctx, ws, map[string]string{"type": "fresh"})
			}
			continue
		}
		var m helloMsg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.Type == "stop" {
			e.Ends(d.ID)
			l.Over(m.Total)
			continue
		}
		if m.Type == "road" {
			var r roadMsg
			if json.Unmarshal(b, &r) == nil {
				s.openRoad(ctx, c.R.Host, l, r, func(v any) { _ = tell(ctx, ws, v) })
			}
			continue
		}
		s.fromDesk(ctx, ws, e, d, m)
	}
}

// webDJ receives the audio of microphone and decks from the browser. The first message
// carries the credentials, so they never end up in the address or in the logs.
func (s *Server) webDJ(c *Ctx, auth func(helloMsg) (*model.Streamer, error)) error {
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	ws, d, hi := s.studioDoor(ctx, c, auth)
	if ws == nil {
		return nil
	}
	defer ws.CloseNow()
	if hi.Line != "" {
		return s.lineDJ(ctx, c, ws, d, hi)
	}
	say := func(typ, msg string) error { return tell(ctx, ws, map[string]string{"type": typ, "message": msg}) }
	e := c.App.Engine(c.Station.ID)
	defer e.AtDesk(d.ID, presser(ctx, ws))()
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
			case "stop":
				e.Farewell(d.ID)
				e.Ends(d.ID)
				pw.Close()
				return
			case "take":
				e.Take(d.ID)
			default:
				s.fromDesk(ctx, ws, e, d, m)
			}
		}
	}()
	if hi.Again {
		e.LeaveLive(d.ID)
	}
	var live *core.Live
	hang := func() { pr.CloseWithError(errors.New("closed")) }
	ready := func(l *core.Live) error {
		live = l
		s.rooms.onAir(d.ID)
		after := "resume"
		if !l.Resumes() {
			after = "next"
		}
		if l.Safety() != nil {
			go sayHowSafe(ctx, ws, e, l)
		}
		return tell(ctx, ws, map[string]string{"type": "ready", "after": after})
	}
	var err error
	if hi.Next {
		err = e.Relieve(d, hi.After, hi.Safety, pr, hang, func() { _ = say("waits", "") }, func() { _ = say("turn", "") }, ready)
	} else {
		err = e.GoLiveBrowser(ctx, d, hi.After, hi.Safety, pr, hang, ready)
	}
	if live != nil { // otherwise they are on air from another page
		s.rooms.offAir(d.ID)
	}
	if err != nil {
		_ = say("error", i18n.Error(c.Lang(), err))
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	_ = tell(ctx, ws, map[string]any{"type": "ended", "again": live != nil && live.CanReturn()})
	ws.Close(websocket.StatusNormalClosure, "")
	return nil
}

// presser brings to the page of who is live what was pressed or said elsewhere: see core/home.go and booth.go.
func presser(ctx context.Context, ws *websocket.Conn) func(any) {
	return func(v any) { go func() { _ = tell(ctx, ws, v) }() }
}

func tell(ctx context.Context, ws *websocket.Conn, v any) error {
	b, _ := json.Marshal(v)
	wctx, done := context.WithTimeout(ctx, 10*time.Second)
	defer done()
	return ws.Write(wctx, websocket.MessageText, b)
}

// studioDoor opens the connection and finds out who is there. The connection is nil when nobody can come in.
func (s *Server) studioDoor(ctx context.Context, c *Ctx, auth func(helloMsg) (*model.Streamer, error)) (*websocket.Conn, *model.Streamer, helloMsg) {
	ws, err := websocket.Accept(c.W, c.R, nil) // it refuses requests born on other sites by itself
	if err != nil {
		return nil, nil, helloMsg{}
	}
	ws.SetReadLimit(4 << 20)
	rctx, done := context.WithTimeout(ctx, 15*time.Second)
	_, b, err := ws.Read(rctx)
	done()
	var hi helloMsg
	if err != nil || json.Unmarshal(b, &hi) != nil || hi.Type != "hello" {
		ws.CloseNow()
		return nil, nil, hi
	}
	d, err := auth(hi)
	if err != nil {
		_ = tell(ctx, ws, map[string]string{"type": "error", "message": i18n.Error(c.Lang(), err)})
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil, nil, hi
	}
	return ws, d, hi
}

// camera receives what the host films while they are live from the browser: the recordings of the browser, one after
// the other, and when they must be seen. See video.Camera.
func (s *Server) camera(c *Ctx, auth func(helloMsg) (*model.Streamer, error)) error {
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	ws, d, _ := s.studioDoor(ctx, c, auth)
	if ws == nil {
		return nil
	}
	defer ws.CloseNow()
	e := c.App.Engine(c.Station.ID)
	mine := func() bool { l := e.Live(); return l != nil && l.StreamerID == d.ID }
	if !mine() {
		_ = tell(ctx, ws, map[string]string{"type": "error", "message": i18n.T(c.Lang(), "go_live_before_the_camera")})
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	again := func() { _ = tell(ctx, ws, map[string]string{"type": "again"}) }
	cam := e.NewCamera(again)
	to := e.See(cam, again) // the pictures wait as long as the sound does
	e.Film(cam, nil)
	came, size, kind := time.Now(), 0, ""
	defer func() {
		took := time.Since(came)
		to.End()
		// the only way to know what a phone really sent
		sound, pictures, said := cam.Report()
		_, found := cam.Lag()
		slog.Info("camera", "station", c.Station.ID, "seconds", math.Round(took.Seconds()*10)/10, "kb", size>>10, "kind", kind, "sound", sound, "pictures", pictures, "matched", found, "delay", math.Round(cam.Delay()*100)/100, "said", said)
	}()
	go func() {
		defer cancel()
		for tick := time.NewTicker(time.Second); mine(); <-tick.C {
			e.SyncVideo() // the public page may be waiting for it
			lag, ok := cam.Lag()
			sound, pictures, _ := cam.Report()
			if !e.Encoding() {
				pictures = -1 // nobody asked for them yet
			}
			if tell(ctx, ws, map[string]any{"type": "state", "video": e.Filming(), "found": ok, "lag": lag, "sound": sound, "pictures": pictures}) != nil {
				return
			}
		}
		ws.Close(websocket.StatusNormalClosure, "")
	}()
	begun := false
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		if typ == websocket.MessageBinary {
			if begun {
				size += len(b)
				to.Write(b)
			}
			continue
		}
		var m struct {
			Type string
			Kind string
			video.Turn
		}
		if json.Unmarshal(b, &m) != nil || m.At < 0 || m.At > 1e7 {
			continue
		}
		switch m.Type {
		case "start":
			begun, kind = true, m.Kind[:min(len(m.Kind), 60)]
			to.Start(m.At)
		case "show":
			to.Show(m.Turn)
		}
	}
}
