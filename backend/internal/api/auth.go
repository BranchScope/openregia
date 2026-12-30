package api

import (
	"bytes"
	"cmp"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

func (c *Ctx) secure() bool {
	return c.App.Secure(c.R)
}

func (c *Ctx) setSession(token string, ttl time.Duration) {
	http.SetCookie(c.W, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: c.secure(), MaxAge: int(ttl.Seconds())})
}

func (c *Ctx) login(u *model.User, full bool) error {
	t, err := c.App.NewSession(u, c.IP(), c.R.UserAgent(), full)
	if err != nil {
		return err
	}
	c.setSession(t, core.SessionTTL)
	return nil
}

func normEmail(s string) (string, error) {
	a, err := mail.ParseAddress(strings.TrimSpace(s))
	if err != nil || a.Name != "" {
		return "", bad("invalid_email_address")
	}
	return strings.ToLower(a.Address), nil
}

type waUser struct {
	u     *model.User
	creds []webauthn.Credential
}

func (w waUser) WebAuthnID() []byte {
	return []byte(core.HashToken("openregia-user-" + w.u.Email + w.u.CreatedAt.UTC().Format(time.RFC3339)))[:32]
}
func (w waUser) WebAuthnName() string                       { return w.u.Email }
func (w waUser) WebAuthnDisplayName() string                { return cmp.Or(w.u.Name, w.u.Email) }
func (w waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (c *Ctx) waUser(u *model.User) waUser {
	var ps []model.Passkey
	c.DB.Where("user_id = ?", u.ID).Find(&ps)
	w := waUser{u: u}
	for _, p := range ps {
		var cr webauthn.Credential
		if json.Unmarshal(p.Data, &cr) == nil {
			w.creds = append(w.creds, cr)
		}
	}
	return w
}

// webauthn is set up on the address the browser is really using: with a wrong public
// address, passkeys would stop working.
func (c *Ctx) webauthn() (*webauthn.WebAuthn, error) {
	scheme := "http"
	if c.secure() {
		scheme = "https"
	}
	origin := scheme + "://" + c.R.Host
	if o := c.R.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err == nil && u.Host == c.R.Host {
			origin = o
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	return webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: c.App.Settings().InstanceName, RPOrigins: []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationPreferred}})
}

type challenges struct {
	mu sync.Mutex
	m  map[string]challenge
}
type challenge struct {
	s  *webauthn.SessionData
	at time.Time
}

func (x *challenges) put(s *webauthn.SessionData) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[string]challenge{}
	}
	for k, v := range x.m {
		if time.Since(v.at) > 5*time.Minute {
			delete(x.m, k)
		}
	}
	id := core.Token(18)
	x.m[id] = challenge{s, time.Now()}
	return id
}
func (x *challenges) take(id string) *webauthn.SessionData {
	x.mu.Lock()
	defer x.mu.Unlock()
	v, ok := x.m[id]
	delete(x.m, id)
	if !ok || time.Since(v.at) > 5*time.Minute {
		return nil
	}
	return v.s
}

var pending challenges

func meView(c *Ctx) map[string]any {
	stations := []map[string]any{}
	var sts []model.Station
	c.DB.Order("name").Find(&sts)
	for _, st := range sts {
		if !core.CanStation(c.User, st.ID, "view") {
			continue
		}
		perms := []string{}
		for _, a := range core.StationActions {
			if core.CanStation(c.User, st.ID, a[0]) {
				perms = append(perms, a[0])
			}
		}
		stations = append(stations, map[string]any{"id": st.ID, "uuid": st.UUID, "name": st.Name, "short_name": st.ShortName, "is_enabled": st.IsEnabled, "accent": st.Branding.Accent, "permissions": perms})
	}
	global := []string{}
	for _, a := range core.GlobalActions {
		if core.CanGlobal(c.User, a[0]) {
			global = append(global, a[0])
		}
	}
	return map[string]any{"user": c.User, "global": global, "stations": stations}
}

var setupMu sync.Mutex

func (s *Server) authRoutes() {
	s.handle("GET", "/api/status", "public", "installation_status", func(c *Ctx) error {
		st, home := c.App.Settings(), ""
		if m := c.App.MainStation(); st.MainHome && m != nil {
			home = m.ShortName
		}
		news := ""
		if c.User != nil && core.IsSuper(c.User) {
			news = c.App.UpdateReady()
		}
		return c.JSON(map[string]any{"setup_done": st.SetupDone, "home_station": home, "main_station": st.MainStationID, "name": st.InstanceName, "version": core.Version, "update": news, "instance": c.App.InstanceID(), "standby": c.App.StandbyState() != nil, "locale": st.Locale, "public_home": st.PublicHome, "mail": c.App.MailReady(), "custom_css": st.CustomCSS,
			"setup_code": !st.SetupDone && c.App.Cfg.SetupCode != "", "needs_2fa": c.Session != nil && !c.Session.TwoFAOk})
	})
	s.handle("POST", "/api/setup", "public", "first_setup", func(c *Ctx) error {
		setupMu.Lock()
		defer setupMu.Unlock()
		var n int64
		c.DB.Model(&model.User{}).Count(&n)
		if n > 0 {
			return bad("the_first_setup_has_already_been")
		}
		if !s.limit.Allow("setup|"+c.Net(), 10, 10*time.Minute) {
			return errSlow
		}
		var in struct {
			Name, Email, Password string
			InstanceName          string `json:"instance_name"`
			BaseURL               string `json:"base_url"`
			Demo                  bool   `json:"demo"`
			Timezone              string `json:"timezone"`
			Code                  string `json:"code"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !c.App.SetupCodeOK(in.Code) {
			return &Error{403, i18n.Err("the_setup_code_isnt_right"), "setup_code"}
		}
		email, err := normEmail(in.Email)
		if err != nil {
			return err
		}
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		if in.BaseURL != "" {
			if err := validURL(in.BaseURL); err != nil {
				return err
			}
		}
		var role model.Role
		if err := c.DB.Where("is_super").First(&role).Error; err != nil {
			return err
		}
		u := &model.User{Name: strings.TrimSpace(in.Name), Email: email, PasswordHash: core.HashPassword(in.Password), Theme: "system", Roles: []model.Role{role}, CreatedAt: time.Now()}
		if err := c.DB.Create(u).Error; err != nil {
			return err
		}
		if err := c.App.UpdateSettings(func(s *core.Settings) error {
			s.SetupDone, s.Locale = true, c.Lang()
			s.InstanceName, s.BaseURL = cmp.Or(strings.TrimSpace(in.InstanceName), s.InstanceName), strings.TrimRight(in.BaseURL, "/")
			return nil
		}); err != nil {
			return err
		}
		if err := c.login(u, true); err != nil {
			return err
		}
		res := map[string]any{"ok": true}
		if in.Demo {
			st, err := c.App.CreateDemo(in.Timezone)
			if err != nil {
				res["warning"] = i18n.Note("the_demo_station_wasnt_completed_error", "error", err)
			}
			if st != nil {
				res["station"] = st.ShortName
			}
		}
		return c.JSON(res)
	})
	s.handle("POST", "/api/auth/login", "public", "sign_in_with_email_and_password", func(c *Ctx) error {
		var in struct{ Email, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if len(email) > 254 {
			return &Error{401, i18n.Err("wrong_email_or_password"), ""}
		}
		here := "login|" + c.Net()
		if !s.limit.Allow(here, 20, 10*time.Minute) || !s.limit.Allow(here+"|"+email, 8, 10*time.Minute) {
			return errSlow
		}
		var u model.User
		err := c.DB.Where("email = ?", email).First(&u).Error
		// Many computers trying the same account are stopped too, without shutting out its owner where they already signed in.
		if !s.limit.Allow("login|"+email, 60, 10*time.Minute) {
			var n int64
			if c.DB.Model(&model.Session{}).Where("user_id = ? AND two_fa_ok AND ip = ?", u.ID, c.IP()).Count(&n); n == 0 {
				return errSlow
			}
		}
		if err != nil {
			core.HashPassword(in.Password) // same response time: it does not reveal which emails exist
		}
		if err != nil || !core.CheckPassword(u.PasswordHash, in.Password) {
			return &Error{401, i18n.Err("wrong_email_or_password"), ""}
		}
		s.limit.Reset(here + "|" + email)
		if err := c.login(&u, u.TotpSecret == ""); err != nil {
			return err
		}
		return c.JSON(map[string]any{"two_factor": u.TotpSecret != ""})
	})
	s.handle("POST", "/api/auth/2fa", "public", "second_factor", func(c *Ctx) error {
		if c.Session == nil || c.Session.TwoFAOk {
			return errAuth
		}
		var in struct{ Code string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		who := "2fa|" + itoa(c.Session.UserID) // not by session: with the password one can open as many as they want
		if !s.limit.Allow(who, 10, 10*time.Minute) || !s.limit.Allow(who+"|day", 100, 24*time.Hour) {
			return errSlow
		}
		var u model.User
		if err := c.DB.First(&u, c.Session.UserID).Error; err != nil {
			return err
		}
		if err := c.checkCode(&u, in.Code); err != nil {
			return &Error{401, err, ""}
		}
		s.limit.Reset(who)
		c.DB.Delete(c.Session)
		if err := c.login(&u, true); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("POST", "/api/auth/logout", "public", "sign_out", func(c *Ctx) error {
		if c.Session != nil {
			c.DB.Delete(c.Session)
		}
		c.setSession("", -time.Second)
		return c.OK()
	})
	s.handle("POST", "/api/auth/forgot", "public", "request_a_new_password", func(c *Ctx) error {
		var in struct{ Email string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("forgot|"+c.Net(), 5, time.Hour) {
			return errSlow
		}
		if !c.App.MailReady() {
			return bad("sending_email_isnt_set_up")
		}
		base := c.home()
		if base == "" {
			return bad("the_public_address_is_missing")
		}
		var u model.User
		if c.DB.Where("email = ?", strings.ToLower(strings.TrimSpace(in.Email))).First(&u).Error == nil && s.limit.Allow("forgot|"+itoa(u.ID), 5, time.Hour) {
			t := core.Token(32)
			c.DB.Create(&model.LoginToken{UserID: u.ID, Hash: core.HashToken(t), ExpiresAt: time.Now().Add(time.Hour)})
			lang := cmp.Or(i18n.Match(u.Locale), c.App.Settings().Locale)
			go func() {
				_ = c.App.SendMail([]string{u.Email}, i18n.T(lang, "new_password_for_name", "name", c.App.Settings().InstanceName),
					i18n.T(lang, "hi_name_to_choose_a_new", "name", u.Name, "address", base+"/recover?token="+t))
			}()
		}
		return c.OK() // same answer even if the email does not exist
	})
	s.handle("POST", "/api/auth/reset", "public", "set_the_new_password", func(c *Ctx) error {
		var in struct{ Token, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		var t model.LoginToken
		if c.DB.Where("hash = ? AND expires_at > ?", core.HashToken(in.Token), time.Now()).First(&t).Error != nil {
			return bad("the_link_has_expired_or_was")
		}
		c.DB.Where("user_id = ?", t.UserID).Delete(&model.LoginToken{})
		c.DB.Where("user_id = ?", t.UserID).Delete(&model.Session{})
		if err := c.DB.Model(&model.User{}).Where("id = ?", t.UserID).Update("password_hash", core.HashPassword(in.Password)).Error; err != nil {
			return err
		}
		return c.OK()
	})

	// passkeys: sign-in
	s.handle("POST", "/api/auth/passkey/begin", "public", "start_signing_in_with_a_passkey", func(c *Ctx) error {
		if !s.limit.Allow("pk|"+c.Net(), 30, 10*time.Minute) {
			return errSlow
		}
		wa, err := c.webauthn()
		if err != nil {
			return err
		}
		o, ses, err := wa.BeginDiscoverableLogin()
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"id": pending.put(ses), "options": o})
	})
	s.handle("POST", "/api/auth/passkey/finish", "public", "finish_signing_in_with_a_passkey", func(c *Ctx) error {
		ses := pending.take(c.Q("id"))
		if ses == nil {
			return bad("times_up_try_again")
		}
		wa, err := c.webauthn()
		if err != nil {
			return err
		}
		var pk model.Passkey
		var u model.User
		cr, err := wa.FinishDiscoverableLogin(func(raw, _ []byte) (webauthn.User, error) {
			if err := c.DB.Where("cred_id = ?", raw).First(&pk).Error; err != nil {
				return nil, err
			}
			if err := c.DB.First(&u, pk.UserID).Error; err != nil {
				return nil, err
			}
			return c.waUser(&u), nil
		}, *ses, c.R)
		if err != nil {
			return &Error{401, i18n.Err("passkey_not_recognized"), ""}
		}
		b, _ := json.Marshal(cr)
		c.DB.Model(&pk).Updates(map[string]any{"data": b, "last_used": time.Now()})
		if err := c.login(&u, true); err != nil {
			return err
		}
		return c.OK()
	})

	// my account
	s.handle("GET", "/api/me", "user", "user_permissions_and_stations", func(c *Ctx) error {
		if ck, err := c.R.Cookie(cookieName); err == nil && c.Session != nil { // whoever keeps using it stays signed in
			c.setSession(ck.Value, core.SessionTTL)
		}
		return c.JSON(meView(c))
	})
	// own guards what decides who can sign in as this person: an API key, which often lives in a script, isn't enough.
	own := func(c *Ctx) error {
		if c.Session == nil {
			return &Error{403, i18n.Err("this_takes_signing_in"), ""}
		}
		return nil
	}
	guess := func(c *Ctx) bool { return s.limit.Allow("pw|"+itoa(c.User.ID), 8, 10*time.Minute) }
	s.handle("PUT", "/api/me", "user", "edit_the_profile", func(c *Ctx) error {
		var in struct {
			Name, Email, Locale, Theme *string
			CurrentPassword            string `json:"current_password"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		up := map[string]any{}
		if in.Name != nil {
			up["name"] = strings.TrimSpace(*in.Name)
		}
		if in.Locale != nil && (*in.Locale == "" || i18n.Match(*in.Locale) != "") {
			up["locale"] = i18n.Match(*in.Locale)
		}
		if in.Theme != nil && oneOf(*in.Theme, "system", "light", "dark") {
			up["theme"] = *in.Theme
		}
		if in.Email != nil && *in.Email != c.User.Email {
			if err := own(c); err != nil {
				return err
			}
			e, err := normEmail(*in.Email)
			if err != nil {
				return err
			}
			if !guess(c) {
				return errSlow
			}
			if !core.CheckPassword(c.User.PasswordHash, in.CurrentPassword) {
				return bad("to_change_your_email_type")
			}
			up["email"] = e
		}
		if len(up) > 0 {
			if err := c.DB.Model(&model.User{}).Where("id = ?", c.User.ID).Updates(up).Error; err != nil {
				return err
			}
		}
		return c.OK()
	})
	s.handle("POST", "/api/me/password", "user", "change_the_password", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		var in struct{ Current, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !guess(c) {
			return errSlow
		}
		if !core.CheckPassword(c.User.PasswordHash, in.Current) {
			return bad("the_current_password_isnt_right")
		}
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		c.DB.Model(&model.User{}).Where("id = ?", c.User.ID).Update("password_hash", core.HashPassword(in.Password))
		q := c.DB.Where("user_id = ?", c.User.ID) // whoever was signed in elsewhere has to sign in again
		if c.Session != nil {
			q = q.Where("id <> ?", c.Session.ID)
		}
		q.Delete(&model.Session{})
		return c.OK()
	})
	s.handle("POST", "/api/me/2fa/begin", "user", "prepare_two_step_verification", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		k, err := totp.Generate(totp.GenerateOpts{Issuer: c.App.Settings().InstanceName, AccountName: c.User.Email})
		if err != nil {
			return err
		}
		img, err := k.Image(220, 220)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		_ = png.Encode(&b, img)
		return c.JSON(map[string]string{"secret": k.Secret(), "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())})
	})
	s.handle("POST", "/api/me/2fa/enable", "user", "turn_on_two_step_verification", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		if c.User.TotpSecret != "" {
			return bad("two_step_verification_is_already_on")
		}
		var in struct{ Secret, Code string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := checkTotp(c.User.ID, in.Secret, strings.TrimSpace(in.Code), time.Now()); err != nil {
			if m := (*i18n.Message)(nil); errors.As(err, &m) && m.ID != "wrong_code" {
				return &Error{400, m, ""}
			}
			return bad("the_code_doesnt_match_check")
		}
		codes, hashes := []string{}, []string{}
		for range 8 {
			t := strings.ToLower(strings.NewReplacer("-", "a", "_", "b").Replace(core.Token(8)))[:10]
			codes = append(codes, t[:5]+"-"+t[5:])
			hashes = append(hashes, core.HashToken(t))
		}
		c.User.TotpSecret, c.User.RecoveryCodes = in.Secret, hashes
		if err := c.DB.Model(c.User).Select("TotpSecret", "RecoveryCodes").Updates(c.User).Error; err != nil {
			return err
		}
		c.Audit("update", "user", c.User.ID, c.User.Email, map[string]any{"2fa": true})
		return c.JSON(map[string]any{"recovery_codes": codes})
	})
	s.handle("POST", "/api/me/2fa/disable", "user", "turn_off_two_step_verification", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		var in struct{ Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !guess(c) {
			return errSlow
		}
		if !core.CheckPassword(c.User.PasswordHash, in.Password) {
			return bad("the_password_isnt_right")
		}
		c.User.TotpSecret, c.User.RecoveryCodes = "", nil
		c.DB.Model(c.User).Select("TotpSecret", "RecoveryCodes").Updates(c.User)
		c.Audit("update", "user", c.User.ID, c.User.Email, map[string]any{"2fa": false})
		return c.OK()
	})
	s.handle("GET", "/api/me/passkeys", "user", "my_passkeys", func(c *Ctx) error {
		out := []model.Passkey{}
		c.DB.Where("user_id = ?", c.User.ID).Order("id").Find(&out)
		return c.JSON(out)
	})
	s.handle("POST", "/api/me/passkeys/begin", "user", "start_registering_a_passkey", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		wa, err := c.webauthn()
		if err != nil {
			return err
		}
		u := c.waUser(c.User)
		var ex []protocol.CredentialDescriptor
		for _, k := range u.creds {
			ex = append(ex, k.Descriptor())
		}
		o, ses, err := wa.BeginRegistration(u, webauthn.WithExclusions(ex))
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"id": pending.put(ses), "options": o})
	})
	s.handle("POST", "/api/me/passkeys/finish", "user", "finish_registering_a_passkey", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		ses := pending.take(c.Q("id"))
		if ses == nil {
			return bad("times_up_try_again")
		}
		wa, err := c.webauthn()
		if err != nil {
			return err
		}
		cr, err := wa.FinishRegistration(c.waUser(c.User), *ses, c.R)
		if err != nil {
			return bad("the_passkey_couldnt_be_registered")
		}
		b, _ := json.Marshal(cr)
		p := &model.Passkey{UserID: c.User.ID, Name: cmp.Or(c.Q("name"), "Passkey"), CredID: cr.ID, Data: b, CreatedAt: time.Now()}
		if err := c.DB.Create(p).Error; err != nil {
			return err
		}
		return c.JSON(p)
	})
	s.handle("DELETE", "/api/me/passkeys/{id}", "user", "delete_a_passkey", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		c.DB.Where("user_id = ?", c.User.ID).Delete(&model.Passkey{}, c.ID("id"))
		return c.OK()
	})
	s.handle("GET", "/api/me/keys", "user", "my_api_keys", func(c *Ctx) error {
		out := []model.ApiKey{}
		c.DB.Where("user_id = ?", c.User.ID).Order("created_at").Find(&out)
		return c.JSON(out)
	})
	s.handle("POST", "/api/me/keys", "user", "create_an_api_key", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		var in struct{ Comment string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Comment) == "" {
			return bad("write_what_the_key_is_for")
		}
		sec := core.Token(24)
		k := &model.ApiKey{ID: strings.ToLower(core.HashToken(core.Token(8))[:12]), UserID: c.User.ID, Hash: core.HashToken(sec), Comment: in.Comment, CreatedAt: time.Now()}
		if err := c.DB.Omit("User").Create(k).Error; err != nil {
			return err
		}
		k.Secret = k.ID + ":" + sec
		c.Audit("create", "api_key", k.ID, k.Comment, nil)
		return c.JSON(k)
	})
	s.handle("DELETE", "/api/me/keys/{id}", "user", "delete_an_api_key", func(c *Ctx) error {
		c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).Delete(&model.ApiKey{})
		return c.OK()
	})
	s.handle("GET", "/api/me/sessions", "user", "signed_in_devices", func(c *Ctx) error {
		out := []model.Session{}
		c.DB.Where("user_id = ? AND two_fa_ok AND expires_at > ?", c.User.ID, time.Now()).Order("last_seen DESC").Find(&out)
		for i := range out {
			out[i].Current = c.Session != nil && out[i].ID == c.Session.ID
		}
		return c.JSON(out)
	})
	s.handle("DELETE", "/api/me/sessions/{id}", "user", "sign_out_a_device", func(c *Ctx) error {
		if err := own(c); err != nil {
			return err
		}
		c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).Delete(&model.Session{})
		return c.OK()
	})
}

// home is the address of this installation, to write in a message. The one in the request isn't believed: whoever sends it
// can write any, and the link with the key to the account would go there.
func (c *Ctx) home() string {
	st := c.App.Settings()
	if st.BaseURL != "" {
		return st.BaseURL
	}
	if st.HTTPSDomain != "" {
		return "https://" + st.HTTPSDomain
	}
	host := c.R.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); host == "localhost" || err == nil && (a.IsPrivate() || a.IsLoopback()) {
		return "http://" + c.R.Host // at home, or trying it out
	}
	return ""
}

// used remembers the last code each person signed in with: whoever read it over their shoulder can't use it again.
var used struct {
	sync.Mutex
	last map[uint]int64
}

func checkTotp(user uint, secret, code string, now time.Time) error {
	for _, d := range []int64{0, -1, 1} {
		step := now.Unix()/30 + d
		want, err := hotp.GenerateCode(secret, uint64(step))
		if err != nil || subtle.ConstantTimeCompare([]byte(want), []byte(code)) != 1 {
			continue
		}
		used.Lock()
		defer used.Unlock()
		if used.last == nil {
			used.last = map[uint]int64{}
		}
		if step <= used.last[user] {
			return i18n.Err("this_code_was_already_used")
		}
		used.last[user] = step
		return nil
	}
	return i18n.Err("wrong_code")
}

// checkCode accepts the code from the app or a recovery code, which works only once.
func (c *Ctx) checkCode(u *model.User, code string) error {
	code = strings.ToLower(strings.TrimSpace(code))
	wrong := checkTotp(u.ID, u.TotpSecret, code, time.Now())
	if wrong == nil {
		return nil
	}
	h := core.HashToken(strings.ReplaceAll(code, "-", ""))
	for i, r := range u.RecoveryCodes {
		if r == h {
			u.RecoveryCodes = append(u.RecoveryCodes[:i:i], u.RecoveryCodes[i+1:]...)
			c.DB.Model(u).Select("RecoveryCodes").Updates(u)
			return nil
		}
	}
	return wrong
}

var _ = gorm.ErrRecordNotFound
