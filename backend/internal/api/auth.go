package api

import (
	"cmp"
	"crypto/subtle"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp/hotp"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

func (c *Ctx) secure() bool {
	return c.App.Secure(c.R)
}

func (c *Ctx) setSession(token string, ttl time.Duration) {
	http.SetCookie(c.W, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: c.secure(), MaxAge: int(ttl.Seconds())})
}

func (c *Ctx) login(u *model.User, full bool) error {
	if all, err := c.App.UserByID(u.ID); err != nil {
		return err
	} else if err := c.App.Barred(all); err != nil {
		return &Error{403, err, "ended"}
	}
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

var setupMu sync.Mutex

// authRoutes: the first setup, and signing in.
func (s *Server) authRoutes() {
	s.handle("GET", "/api/status", "public", "installation_status", installationStatus)
	s.handle("POST", "/api/setup", "public", "first_setup", s.setup)
	s.handle("POST", "/api/auth/login", "public", "sign_in_with_email_and_password", s.signIn)
	s.handle("POST", "/api/auth/2fa", "public", "second_factor", s.secondFactor)
	s.handle("POST", "/api/auth/logout", "public", "sign_out", signOut)
	s.handle("POST", "/api/auth/forgot", "public", "request_a_new_password", s.forgotPassword)
	s.handle("POST", "/api/auth/reset", "public", "set_the_new_password", resetPassword)
	s.handle("POST", "/api/auth/passkey/begin", "public", "start_signing_in_with_a_passkey", s.beginPasskeySignIn)
	s.handle("POST", "/api/auth/passkey/finish", "public", "finish_signing_in_with_a_passkey", finishPasskeySignIn)
}

func installationStatus(c *Ctx) error {
	st := aboutUs(c.App)
	if c.User != nil && core.IsSuper(c.User) {
		st["update"] = c.App.UpdateReady()
	}
	st["needs_2fa"] = c.Session != nil && !c.Session.TwoFAOk
	return c.JSON(st)
}

// aboutUs is what anybody may know of this installation.
func aboutUs(a *core.App) map[string]any {
	st, home := a.Settings(), ""
	if m := a.MainStation(); st.MainHome && m != nil {
		home = m.ShortName
	}
	return map[string]any{"setup_done": st.SetupDone, "home_station": home, "main_station": st.MainStationID, "name": st.InstanceName, "version": core.Version, "update": "", "instance": a.InstanceID(), "standby": a.StandbyState() != nil, "locale": st.Locale, "public_home": st.PublicHome, "mail": a.MailReady(), "custom_css": st.CustomCSS,
		"setup_code": !st.SetupDone && a.Cfg.SetupCode != "", "needs_2fa": false}
}

func (s *Server) setup(c *Ctx) error {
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
}

func (s *Server) signIn(c *Ctx) error {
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
}

func (s *Server) secondFactor(c *Ctx) error {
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
}

func signOut(c *Ctx) error {
	if c.Session != nil {
		c.DB.Delete(c.Session)
		c.App.ForgetDevices(c.Session.UserID, c.Session.ID, "")
	}
	c.setSession("", -time.Second)
	return c.OK()
}

func (s *Server) forgotPassword(c *Ctx) error {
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
}

func resetPassword(c *Ctx) error {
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
	c.App.ForgetDevices(t.UserID, "", "")
	if err := c.DB.Model(&model.User{}).Where("id = ?", t.UserID).Update("password_hash", core.HashPassword(in.Password)).Error; err != nil {
		return err
	}
	return c.OK()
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
	wrong := i18n.Err("the_codes_of_the_app_are_locked") // after a restore elsewhere: the recovery codes still work
	if !vault.Locked(u.TotpSecret) {
		wrong = checkTotp(u.ID, u.TotpSecret, code, time.Now())
	}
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
