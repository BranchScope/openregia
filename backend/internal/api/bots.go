package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The calls of Telegram and Discord: what the control panel uses, and what the program of the bots uses.
func (s *Server) botRoutes() {

	register(s, botAccounts)
	register(s, botCalls)
	s.handle("GET", station+"/bots-status", "station:view", "whether_the_bots_are_running", botsStatus)
	s.handle("POST", station+"/bots/{id}/login", "station:webhooks", "sign_in_on_telegram", botSignIn)
	s.handle("DELETE", station+"/bots/{id}/login", "station:webhooks", "sign_out_of_telegram", botSignOut)

	s.handle("POST", "/api/bots/sync", "public", "for_the_program_of_the_bots", s.botsSync)
	s.handle("POST", "/api/bots/speech/{id}", "public", "for_the_program_of_the_bots", s.botsSpoke)
	s.mux.HandleFunc("GET /api/bots/voice/{token}/{file}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.app.VoiceFile(r.PathValue("file"))
		if !ok || !s.app.BotsAllowed(r.PathValue("token")) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, p)
	})
	s.handle("POST", "/api/bots/command", "public", "for_the_program_of_the_bots", s.botsCommand)
	for format, serve := range map[string]func(http.ResponseWriter, *http.Request, uint){"sound": s.app.ServeBotsSound, "opus": s.app.ServeBotsOpus} {
		s.mux.HandleFunc("GET /api/bots/"+format+"/{token}/{station}", func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseUint(r.PathValue("station"), 10, 32)
			if err != nil || !s.app.BotsAllowed(r.PathValue("token")) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			serve(w, r, uint(id))
		})
	}
	s.mux.HandleFunc("GET /api/bots/video/{token}/{station}/{file}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseUint(r.PathValue("station"), 10, 32)
		if err != nil || !s.app.BotsAllowed(r.PathValue("token")) {
			http.NotFound(w, r)
			return
		}
		s.app.ServeBotsVideo(w, r, uint(id), r.PathValue("file"))
	})
}

func ownBot(c *Ctx, id uint) error { // an account of this station
	return c.DB.Where("station_id = ?", c.Station.ID).First(&model.BotAccount{}, id).Error
}

var botAccounts = resource[model.BotAccount]{
	path: "bots", perm: "webhooks", class: "bot", name: func(b *model.BotAccount) string { return b.Kind },
	defaults: func(_ *Ctx, b *model.BotAccount) { b.IsEnabled = true },
	check: func(c *Ctx, old, b *model.BotAccount) error {
		if old != nil {
			b.Kind = old.Kind
			if b.Token == hidden {
				b.Token = old.Token
			}
			if b.APIHash == hidden {
				b.APIHash = old.APIHash
			}
			if b.APIID != old.APIID || b.APIHash != old.APIHash {
				b.Session = "" // a session belongs to the application that opened it
			}
		}
		return core.CheckBotAccount(b)
	},
	after: func(c *Ctx, old, b *model.BotAccount) {
		if b == nil {
			c.DB.Where("account_id = ?", old.ID).Delete(&model.BotCall{})
			c.App.Engine(c.Station.ID).SyncVideo()
		}
	},
	show: func(c *Ctx, list []*model.BotAccount) {
		for _, b := range list {
			c.App.ShowBot(b, c.Lang())
			if b.Token != "" {
				b.Token = hidden
			}
			if b.APIHash != "" {
				b.APIHash = hidden
			}
		}
	},
}

var botCalls = resource[model.BotCall]{
	path: "calls", perm: "webhooks", class: "call", name: func(x *model.BotCall) string { return x.Title },
	defaults: func(_ *Ctx, x *model.BotCall) { x.IsEnabled, x.Volume, x.Quality = true, 100, "1080" },
	check: func(c *Ctx, old, x *model.BotCall) error {
		if err := ownBot(c, x.AccountID); err != nil {
			return err
		}
		x.Asked = old != nil && old.Asked && !x.IsEnabled // turning it on is the yes
		var n int64
		c.DB.Model(&model.BotCall{}).Where("account_id = ? AND place = ? AND id <> ?", x.AccountID, x.Place, x.ID).Count(&n)
		if n > 0 {
			return bad("this_call_is_already_in_the_list")
		}
		return core.CheckBotCall(x)
	},
	after: func(c *Ctx, _, _ *model.BotCall) { c.App.Engine(c.Station.ID).SyncVideo() },
	show: func(c *Ctx, list []*model.BotCall) {
		for _, x := range list {
			c.App.ShowCall(x, c.Lang())
		}
	},
}

func botsStatus(c *Ctx) error {
	return c.JSON(map[string]any{"running": c.App.BotsOn()})
}

func botSignIn(c *Ctx) error {
	var in core.BotStep
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := ownBot(c, c.ID("id")); err != nil {
		return errNotFound
	}
	clean := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "")
	in.Phone, in.Code = clean.Replace(in.Phone), clean.Replace(in.Code)
	if in.Phone == "" && in.Code == "" && in.Password == "" {
		return &Error{400, i18n.Err("write_something_first"), ""}
	}
	c.App.BotLogin(c.ID("id"), in)
	return c.OK()
}

func botSignOut(c *Ctx) error {
	if err := ownBot(c, c.ID("id")); err != nil {
		return errNotFound
	}
	return c.DB.Model(&model.BotAccount{}).Where("id = ?", c.ID("id")).Update("session", "").Error // nothing to seal
}

// ---- the program of the bots
func (s *Server) botsAllowed(r *http.Request) bool {
	return s.app.BotsAllowed(r.Header.Get("X-Bots-Token"))
}

func (s *Server) botsSync(c *Ctx) error {
	if !s.botsAllowed(c.R) {
		return errDenied
	}
	var in struct {
		Accounts map[string]*core.BotReport `json:"accounts"`
		Wait     float64                    `json:"wait"` // seconds it can stay here, if nobody needs the voice
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Wait > 0 {
		c.App.AwaitSpeech(c.R.Context(), time.Duration(min(in.Wait, 5)*float64(time.Second)))
	}
	m := map[uint]*core.BotReport{}
	for k, r := range in.Accounts {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil && r != nil {
			m[uint(id)] = r
		}
	}
	work, err := c.App.SyncBots(m)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"accounts": work, "speech": c.App.SpeechWork(), "natural": c.App.NaturalSoon()})
}

func (s *Server) botsSpoke(c *Ctx) error {
	if !s.botsAllowed(c.R) {
		return errDenied
	}
	if err := c.App.Spoken(int(c.ID("id")), c.R.Body, c.Q("error")); err != nil {
		slog.Warn("synthetic voice", "error", err)
	}
	return c.OK()
}

func (s *Server) botsCommand(c *Ctx) error {
	if !s.botsAllowed(c.R) {
		return errDenied
	}
	var in struct {
		Account               uint
		Command, Place, Title string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	text, err := c.App.BotCommand(in.Account, in.Command, in.Place, in.Title)
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"text": text})
}
