package api

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/mail"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/eye"
	"openregia/internal/farpc"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Who listens from outside: see internal/eye.

const mostEyes = 5

// A computer takes with it the token of the bot and the password of the mail, which are of the whole server: only who can read and
// change those may prepare one.
var errEyeKeys = bad("only_who_manages_the_server_can_do_this")

var eyes = resource[model.Eye]{
	path: "eyes", perm: "webhooks", class: "eye", name: func(m *model.Eye) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Eye) { m.IsEnabled, m.Telegram, m.Minutes = true, true, 3 },
	check: func(c *Ctx, old, m *model.Eye) error {
		if m.Minutes < 1 || m.Minutes > 120 {
			return bad("from_1_to_120_minutes")
		}
		var to []string
		for _, x := range m.Emails {
			if x = strings.TrimSpace(x); x == "" {
				continue
			}
			ad, err := mail.ParseAddress(x)
			if err != nil {
				return bad("invalid_email_address_address", "address", x)
			}
			to = append(to, ad.Address)
		}
		if m.Emails = to; len(to) > 10 {
			return bad("no_more_than_n_addresses", "n", 10)
		}
		m.Name = core.Clip(core.OneLine(m.Name), 60)
		if m.Address = strings.TrimSpace(m.Address); m.Address != "" && !strings.Contains(m.Address, "://") {
			m.Address = "https://" + m.Address
		}
		if old != nil {
			if (old.Address == "") != (m.Address == "") {
				return bad("invalid_data")
			}
			on, name, minutes, telegram, address := m.IsEnabled, m.Name, m.Minutes, m.Telegram, m.Address
			*m = *old // the rest only the eye tells
			m.IsEnabled, m.Name, m.Minutes, m.Telegram, m.Emails, m.Address = on, name, minutes, telegram, to, address
		} else {
			*m = model.Eye{StationID: m.StationID, Name: m.Name, Address: m.Address, Minutes: m.Minutes, Telegram: m.Telegram, Emails: to, IsEnabled: m.IsEnabled}
			var n int64
			if c.DB.Model(&model.Eye{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= mostEyes {
				return bad("no_more_than_n_eyes", "n", mostEyes)
			}
			core.NewEyeKey(m)
		}
		if m.Address == "" {
			if m.Name == "" {
				return bad("give_it_a_name")
			}
			if old == nil && !core.CanGlobal(c.User, "settings") {
				return errEyeKeys
			}
			return nil
		}
		if old == nil || old.Address != m.Address {
			name, t, err := c.App.FindRadio(c.R.Context(), m.Address)
			if err != nil {
				return &Error{400, err, ""}
			}
			if m.Page, m.Stream = t.Page, t.Stream; old == nil && m.Name == "" {
				m.Name = name
			}
			m.State = eye.State{}
		}
		if m.Name == "" {
			return bad("give_it_a_name")
		}
		return nil
	},
	after: func(c *Ctx, _, m *model.Eye) {
		if m != nil && m.Address != "" {
			c.App.EyesChanged()
		}
	},
	show: func(c *Ctx, l []*model.Eye) { c.App.ShowEyes(l) },
	hide: func(m *model.Eye) { m.Emails, m.Error = nil, "" },
}

func (s *Server) eyeRoutes() {
	register(s, eyes)
	mine := func(c *Ctx) (*model.Eye, error) { // one that is a computer
		m, err := eyes.find(c)
		if err != nil {
			return nil, err
		}
		if m.Address != "" {
			return nil, errNotFound
		}
		if !core.CanGlobal(c.User, "settings") {
			return nil, errEyeKeys
		}
		return m, nil
	}
	s.handle("GET", station+"/eyes/{id}/program", "station:webhooks", "the_program_that_listens_from_outside", func(c *Ctx) error {
		m, err := mine(c)
		if err != nil {
			return err
		}
		return sendProgram(c, c.Q("system"), farpc.Card{Address: hereOf(c), Key: m.Key, Eye: true})
	})
	s.handle("GET", station+"/eyes/{id}/key", "station:webhooks", "the_key_of_who_listens_from_outside", func(c *Ctx) error {
		m, err := mine(c)
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return c.JSON(map[string]any{"address": c.App.URL(""), "key": m.Key, "systems": core.ComputerSystems})
	})
	s.handle("POST", station+"/eyes/{id}/key", "station:webhooks", "a_new_key_for_who_listens_from_outside", func(c *Ctx) error {
		m, err := mine(c)
		if err != nil {
			return err
		}
		core.NewEyeKey(m)
		m.SeenAt, m.State = nil, eye.State{}
		if err := c.DB.Select("key", "key_hash", "own_hash", "seen_at", "state").Save(m).Error; err != nil {
			return err
		}
		c.Audit("update", "eye", m.ID, m.Name, nil)
		return c.JSON(map[string]any{"address": c.App.URL(""), "key": m.Key, "systems": core.ComputerSystems})
	})
	s.handle("POST", station+"/eyes/{id}/try", "station:webhooks", "a_message_to_try_who_listens_from_outside", func(c *Ctx) error {
		m, err := eyes.find(c)
		if err != nil {
			return err
		}
		if !s.limit.Allow("eye-try|"+m.Key, 10, 10*time.Minute) {
			return errSlow
		}
		later, err := c.App.TryEye(m)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(map[string]bool{"later": later})
	})
	// How it will reach people, for who is about to make one.
	s.handle("GET", station+"/eyes-means", "station:webhooks", "how_who_listens_from_outside_can_write", func(c *Ctx) error {
		x := &model.Eye{StationID: c.Station.ID, Telegram: true}
		return c.JSON(map[string]bool{"bot": c.App.TelegramBot().Token != "", "telegram": c.App.EyeReaches(x), "mail": c.App.MailReady(), "computer": core.CanGlobal(c.User, "settings")})
	})

	s.handle("POST", eye.Path, "public", "who_listens_from_outside_says_what_it_hears", func(c *Ctx) error {
		x, ok := c.App.EyeBy(c.R.Header.Get(eye.Header))
		if !ok {
			if !s.limit.Allow("eye|"+c.Net(), 60, 10*time.Minute) {
				return errSlow
			}
			return errAuth
		}
		var r eye.Report
		if err := json.NewDecoder(io.LimitReader(c.R.Body, 16<<10)).Decode(&r); err != nil || len(r.Own) < 20 {
			return bad("invalid_data")
		}
		own := core.HashToken(r.Own)
		if x.OwnHash != "" && subtle.ConstantTimeCompare([]byte(own), []byte(x.OwnHash)) != 1 {
			return &Error{409, i18n.Err("another_computer_uses_this_key"), "used"}
		}
		x.OwnHash = own
		o, err := c.App.EyeOrder(x, &r)
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return c.JSON(o)
	})
	s.handle("GET", eye.Path+"/program/{system}", "public", "the_program_that_listens_from_outside", func(c *Ctx) error {
		if !s.limit.Allow("program|"+c.Net(), 30, 10*time.Minute) {
			return errSlow
		}
		return sendProgram(c, c.R.PathValue("system"), farpc.Card{Eye: true})
	})
}
