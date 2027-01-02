package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"slices"
	"strings"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// accountRoutes: what people do with their own account.
func (s *Server) accountRoutes() {
	s.handle("GET", "/api/me", "user", "user_permissions_and_stations", aboutMe)
	s.handle("PUT", "/api/me", "user", "edit_the_profile", s.editMe)
	s.handle("POST", "/api/me/password", "user", "change_the_password", s.changePassword)
	s.handle("POST", "/api/me/2fa/begin", "user", "prepare_two_step_verification", beginTwoFactor)
	s.handle("POST", "/api/qr", "user", "an_image_with_the_link", linkPicture)
	s.handle("POST", "/api/me/2fa/enable", "user", "turn_on_two_step_verification", enableTwoFactor)
	s.handle("POST", "/api/me/2fa/disable", "user", "turn_off_two_step_verification", s.disableTwoFactor)
	s.handle("GET", "/api/me/passkeys", "user", "my_passkeys", listPasskeys)
	s.handle("POST", "/api/me/passkeys/begin", "user", "start_registering_a_passkey", beginPasskey)
	s.handle("POST", "/api/me/passkeys/finish", "user", "finish_registering_a_passkey", finishPasskey)
	s.handle("DELETE", "/api/me/passkeys/{id}", "user", "delete_a_passkey", deletePasskey)
	s.handle("GET", "/api/me/keys", "user", "my_api_keys", listKeys)
	s.handle("POST", "/api/me/keys", "user", "create_an_api_key", createKey)
	s.handle("DELETE", "/api/me/keys/{id}", "user", "delete_an_api_key", deleteKey)
	s.handle("GET", "/api/me/sessions", "user", "signed_in_devices", listDevices)
	s.handle("DELETE", "/api/me/sessions/{id}", "user", "sign_out_a_device", signOutDevice)
}

func aboutMe(c *Ctx) error {
	if ck, err := c.R.Cookie(cookieName); err == nil && c.Session != nil { // whoever keeps using it stays signed in
		c.setSession(ck.Value, core.SessionTTL)
	}
	return c.JSON(meView(c))
}

func meView(c *Ctx) map[string]any {
	stations := []map[string]any{}
	var sts []model.Station
	c.DB.Order("name").Find(&sts)
	for _, st := range sts {

		perms := []string{}
		for _, a := range core.StationActions {
			if core.CanStation(c.User, st.ID, a[0]) {
				perms = append(perms, a[0])
			}
		}
		if len(perms) == 0 {
			continue
		}
		stations = append(stations, map[string]any{"id": st.ID, "uuid": st.UUID, "name": st.Name, "short_name": st.ShortName, "is_enabled": st.IsEnabled, "accent": st.Branding.Accent, "room": st.Room.Enabled, "permissions": perms})
	}
	global := []string{}
	for _, a := range core.GlobalActions {
		if core.CanGlobal(c.User, a[0]) {
			global = append(global, a[0])
		}
	}
	return map[string]any{"user": c.User, "global": global, "stations": stations, "until": c.User.Until(), "waiting": c.App.WaitingTwo(c.User), "locked": c.App.SomeLocked() && core.IsSuper(c.User), "small": c.App.Cfg.Small}
}

// signedIn guards what decides who can sign in as this person: an API key, which often lives in a script, isn't enough.
func signedIn(c *Ctx) error {
	if c.Session == nil {
		return &Error{403, i18n.Err("this_takes_signing_in"), ""}
	}
	return nil
}

func (s *Server) mayGuess(c *Ctx) bool {
	return s.limit.Allow("pw|"+itoa(c.User.ID), 8, 10*time.Minute)
}

func (s *Server) editMe(c *Ctx) error {
	var in struct {
		Name, Email, Locale, Theme *string
		Panel                      *model.Panel
		Ease                       *model.Ease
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
	if in.Panel != nil {
		if !goodPanel(in.Panel) {
			return bad("invalid_data")
		}
		if err := c.DB.Model(&model.User{ID: c.User.ID}).Select("Panel").Updates(&model.User{Panel: in.Panel}).Error; err != nil {
			return err
		}
	}
	if e := in.Ease; e != nil {
		if !slices.Contains([]int{100, 125, 150}, e.Text) || !oneOf(e.Font, "", "hyper", "dyslexic") {
			return bad("invalid_data")
		}
		b, _ := json.Marshal(e)
		up["ease"] = gorm.Expr("?::jsonb", string(b))
	}
	if in.Email != nil && *in.Email != c.User.Email {
		if err := signedIn(c); err != nil {
			return err
		}
		e, err := normEmail(*in.Email)
		if err != nil {
			return err
		}
		if !s.mayGuess(c) {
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
		if up["email"] != nil {
			if err := dropLinks(c.DB, c.User.ID); err != nil {
				return err
			}
		}
	}
	return c.OK()
}

func (s *Server) changePassword(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	var in struct{ Current, Password string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.mayGuess(c) {
		return errSlow
	}
	if !core.CheckPassword(c.User.PasswordHash, in.Current) {
		return bad("the_current_password_isnt_right")
	}
	if err := core.ValidPassword(in.Password); err != nil {
		return err
	}
	if err := c.DB.Model(&model.User{}).Where("id = ?", c.User.ID).Update("password_hash", core.HashPassword(in.Password)).Error; err != nil {
		return err
	}
	if err := dropLinks(c.DB, c.User.ID); err != nil {
		return err
	}
	q := c.DB.Where("user_id = ?", c.User.ID) // whoever was signed in elsewhere has to sign in again
	if c.Session != nil {
		q = q.Where("id <> ?", c.Session.ID)
	}
	if err := q.Delete(&model.Session{}).Error; err != nil {
		return err
	}
	if c.Session != nil {
		c.App.ForgetDevices(c.User.ID, "", c.Session.ID)
	} else {
		c.App.ForgetDevices(c.User.ID, "", "")
	}
	return c.OK()
}

// dropLinks makes the links to choose a password worth nothing, once the password or the address they went to is another one.
func dropLinks(db *gorm.DB, user uint) error {
	return db.Where("user_id = ?", user).Delete(&model.LoginToken{}).Error
}

func beginTwoFactor(c *Ctx) error {
	if err := signedIn(c); err != nil {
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
}

// linkPicture draws a link for the camera of a phone.
func linkPicture(c *Ctx) error {
	var in struct {
		Text string `json:"text"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Text == "" || len(in.Text) > 1000 {
		return bad("the_text_is_too_long")
	}
	img, err := squareOf(in.Text)
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"image": img})
}

// squareOf draws the QR code of a text.
func squareOf(text string) (string, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return "", err
	}
	side := code.Bounds().Dx()
	if code, err = barcode.Scale(code, side*6, side*6); err != nil {
		return "", err
	}
	var b bytes.Buffer
	_ = png.Encode(&b, code)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

func enableTwoFactor(c *Ctx) error {
	if err := signedIn(c); err != nil {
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
}

func (s *Server) disableTwoFactor(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	var in struct{ Password string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.mayGuess(c) {
		return errSlow
	}
	if !core.CheckPassword(c.User.PasswordHash, in.Password) {
		return bad("the_password_isnt_right")
	}
	c.User.TotpSecret, c.User.RecoveryCodes = "", nil
	if err := c.DB.Model(c.User).Select("TotpSecret", "RecoveryCodes").Updates(c.User).Error; err != nil {
		return err
	}
	c.Audit("update", "user", c.User.ID, c.User.Email, map[string]any{"2fa": false})
	return c.OK()
}

func listKeys(c *Ctx) error {
	out := []model.ApiKey{}
	c.DB.Where("user_id = ?", c.User.ID).Order("created_at").Find(&out)
	return c.JSON(out)
}

func createKey(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	var in struct {
		Comment  string
		StartsAt *time.Time `json:"starts_at"`
		EndsAt   *time.Time `json:"ends_at"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Comment) == "" {
		return bad("write_what_the_key_is_for")
	}
	if err := checkSpan(model.Stay{}, model.Stay{From: in.StartsAt, Until: in.EndsAt}); err != nil {
		return err
	}
	sec := core.Token(24)
	k := &model.ApiKey{ID: strings.ToLower(core.HashToken(core.Token(8))[:12]), UserID: c.User.ID, Hash: core.HashToken(sec), Comment: in.Comment, CreatedAt: time.Now(), StartsAt: in.StartsAt, EndsAt: in.EndsAt}
	if err := c.DB.Omit("User").Create(k).Error; err != nil {
		return err
	}
	c.App.DoorsChanged()
	k.Secret = k.ID + ":" + sec
	c.Audit("create", "api_key", k.ID, k.Comment, nil)
	return c.JSON(k)
}

func deleteKey(c *Ctx) error {
	var k model.ApiKey
	if c.DB.Limit(1).Find(&k, "user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).RowsAffected == 0 {
		return c.OK()
	}
	if err := c.DB.Omit("User").Delete(&k).Error; err != nil {
		return err
	}
	c.Audit("delete", "api_key", k.ID, k.Comment, nil)
	return c.OK()
}

func listDevices(c *Ctx) error {
	out := []model.Session{}
	c.DB.Where("user_id = ? AND two_fa_ok AND expires_at > ?", c.User.ID, time.Now()).Order("last_seen DESC").Find(&out)
	for i := range out {
		out[i].Current = c.Session != nil && out[i].ID == c.Session.ID
	}
	return c.JSON(out)
}

func signOutDevice(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).Delete(&model.Session{})
	c.App.ForgetDevices(c.User.ID, c.R.PathValue("id"), "")
	return c.OK()
}
