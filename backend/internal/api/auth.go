package api

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"

	"openregia/internal/core"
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
		return "", bad("Indirizzo email non valido")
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
func (w waUser) WebAuthnDisplayName() string                { return first(w.u.Name, w.u.Email) }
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

// webauthn si configura sull'indirizzo che il browser sta usando davvero: con un
// indirizzo pubblico impostato male le passkey smetterebbero di funzionare.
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
		stations = append(stations, map[string]any{"id": st.ID, "name": st.Name, "short_name": st.ShortName, "is_enabled": st.IsEnabled, "accent": st.Branding.Accent, "permissions": perms})
	}
	global := []string{}
	for _, a := range core.GlobalActions {
		if core.CanGlobal(c.User, a[0]) {
			global = append(global, a[0])
		}
	}
	return map[string]any{"user": c.User, "global": global, "stations": stations}
}

func (s *Server) authRoutes() {
	s.handle("GET", "/api/status", "public", "Stato dell'installazione", func(c *Ctx) error {
		st := c.App.Settings()
		return c.JSON(map[string]any{"setup_done": st.SetupDone, "name": st.InstanceName, "version": core.Version, "locale": st.Locale, "public_home": st.PublicHome, "mail": c.App.MailReady(), "custom_css": st.CustomCSS,
			"setup_code": !st.SetupDone && c.App.Cfg.SetupCode != "", "needs_2fa": c.Session != nil && !c.Session.TwoFAOk})
	})
	var setupMu sync.Mutex
	s.handle("POST", "/api/setup", "public", "Prima configurazione", func(c *Ctx) error {
		setupMu.Lock()
		defer setupMu.Unlock()
		var n int64
		c.DB.Model(&model.User{}).Count(&n)
		if n > 0 {
			return bad("La configurazione iniziale è già stata completata")
		}
		var in struct {
			Name, Email, Password string
			InstanceName          string `json:"instance_name"`
			BaseURL               string `json:"base_url"`
			Demo                  bool   `json:"demo"`
			Code                  string `json:"code"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if k := c.App.Cfg.SetupCode; k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(strings.TrimSpace(in.Code))) != 1 {
			return &Error{403, "Il codice di installazione non è giusto: è quello scritto alla fine dell'installazione", "setup_code"}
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
		u := &model.User{Name: strings.TrimSpace(in.Name), Email: email, PasswordHash: core.HashPassword(in.Password), Locale: "it", Theme: "system", Roles: []model.Role{role}, CreatedAt: time.Now()}
		if err := c.DB.Create(u).Error; err != nil {
			return err
		}
		if err := c.App.UpdateSettings(func(s *core.Settings) {
			s.SetupDone = true
			s.InstanceName, s.BaseURL = first(strings.TrimSpace(in.InstanceName), s.InstanceName), strings.TrimRight(in.BaseURL, "/")
		}); err != nil {
			return err
		}
		if err := c.login(u, true); err != nil {
			return err
		}
		res := map[string]any{"ok": true}
		if in.Demo {
			st, err := c.App.CreateDemo()
			if err != nil {
				res["warning"] = "La stazione di prova non è stata completata: " + err.Error()
			}
			if st != nil {
				res["station"] = st.ShortName
			}
		}
		return c.JSON(res)
	})
	s.handle("POST", "/api/auth/login", "public", "Accesso con email e password", func(c *Ctx) error {
		var in struct{ Email, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if !s.limit.Allow("login|"+c.IP(), 20, 10*time.Minute) || !s.limit.Allow("login|"+email, 8, 10*time.Minute) {
			return errSlow
		}
		var u model.User
		err := c.DB.Where("email = ?", email).First(&u).Error
		if err != nil {
			core.HashPassword(in.Password) // stesso tempo di risposta: non rivela quali email esistono
		}
		if err != nil || !core.CheckPassword(u.PasswordHash, in.Password) {
			return &Error{401, "Email o password non corrette", ""}
		}
		s.limit.Reset("login|" + email)
		if err := c.login(&u, u.TotpSecret == ""); err != nil {
			return err
		}
		return c.JSON(map[string]any{"two_factor": u.TotpSecret != ""})
	})
	s.handle("POST", "/api/auth/2fa", "public", "Secondo fattore", func(c *Ctx) error {
		if c.Session == nil || c.Session.TwoFAOk {
			return errAuth
		}
		var in struct{ Code string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("2fa|"+c.Session.ID, 8, 10*time.Minute) {
			return errSlow
		}
		var u model.User
		if err := c.DB.First(&u, c.Session.UserID).Error; err != nil {
			return err
		}
		if !c.checkCode(&u, in.Code) {
			return &Error{401, "Codice non corretto", ""}
		}
		c.DB.Delete(c.Session)
		if err := c.login(&u, true); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("POST", "/api/auth/logout", "public", "Uscita", func(c *Ctx) error {
		if c.Session != nil {
			c.DB.Delete(c.Session)
		}
		c.setSession("", -time.Second)
		return c.OK()
	})
	s.handle("POST", "/api/auth/forgot", "public", "Richiesta di nuova password", func(c *Ctx) error {
		var in struct{ Email string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("forgot|"+c.IP(), 5, time.Hour) {
			return errSlow
		}
		if !c.App.MailReady() {
			return bad("L'invio delle email non è configurato. Dal server puoi usare: docker compose exec app openregia reset-password tua@email")
		}
		var u model.User
		if c.DB.Where("email = ?", strings.ToLower(strings.TrimSpace(in.Email))).First(&u).Error == nil {
			t := core.Token(32)
			c.DB.Create(&model.LoginToken{UserID: u.ID, Hash: core.HashToken(t), ExpiresAt: time.Now().Add(time.Hour)})
			base := first(c.App.Settings().BaseURL, "http://"+c.R.Host)
			go func() {
				_ = c.App.SendMail([]string{u.Email}, "Nuova password per "+c.App.Settings().InstanceName, "Ciao "+u.Name+",\n\nper scegliere una nuova password apri questo indirizzo entro un'ora:\n\n"+base+"/recupera?token="+t+"\n\nSe non l'hai chiesto tu, ignora questo messaggio.")
			}()
		}
		return c.OK() // stessa risposta anche se l'email non esiste
	})
	s.handle("POST", "/api/auth/reset", "public", "Imposta la nuova password", func(c *Ctx) error {
		var in struct{ Token, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		var t model.LoginToken
		if c.DB.Where("hash = ? AND expires_at > ?", core.HashToken(in.Token), time.Now()).First(&t).Error != nil {
			return bad("Il link è scaduto o è già stato usato: richiedine uno nuovo")
		}
		c.DB.Where("user_id = ?", t.UserID).Delete(&model.LoginToken{})
		c.DB.Where("user_id = ?", t.UserID).Delete(&model.Session{})
		if err := c.DB.Model(&model.User{}).Where("id = ?", t.UserID).Update("password_hash", core.HashPassword(in.Password)).Error; err != nil {
			return err
		}
		return c.OK()
	})

	// passkey: accesso
	s.handle("POST", "/api/auth/passkey/begin", "public", "Avvia accesso con passkey", func(c *Ctx) error {
		if !s.limit.Allow("pk|"+c.IP(), 30, 10*time.Minute) {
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
	s.handle("POST", "/api/auth/passkey/finish", "public", "Completa accesso con passkey", func(c *Ctx) error {
		ses := pending.take(c.Q("id"))
		if ses == nil {
			return bad("Tempo scaduto: riprova")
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
			return &Error{401, "Passkey non riconosciuta", ""}
		}
		b, _ := json.Marshal(cr)
		c.DB.Model(&pk).Updates(map[string]any{"data": b, "last_used": time.Now()})
		if err := c.login(&u, true); err != nil {
			return err
		}
		return c.OK()
	})

	// il mio account
	s.handle("GET", "/api/me", "user", "Utente, permessi e stazioni", func(c *Ctx) error { return c.JSON(meView(c)) })
	s.handle("PUT", "/api/me", "user", "Modifica profilo", func(c *Ctx) error {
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
		if in.Locale != nil && oneOf(*in.Locale, "it", "en") {
			up["locale"] = *in.Locale
		}
		if in.Theme != nil && oneOf(*in.Theme, "system", "light", "dark") {
			up["theme"] = *in.Theme
		}
		if in.Email != nil && *in.Email != c.User.Email {
			e, err := normEmail(*in.Email)
			if err != nil {
				return err
			}
			if !core.CheckPassword(c.User.PasswordHash, in.CurrentPassword) {
				return bad("Per cambiare email inserisci la password attuale")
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
	s.handle("POST", "/api/me/password", "user", "Cambia password", func(c *Ctx) error {
		var in struct{ Current, Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("pw|"+c.User.Email, 8, 10*time.Minute) {
			return errSlow
		}
		if !core.CheckPassword(c.User.PasswordHash, in.Current) {
			return bad("La password attuale non è corretta")
		}
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		c.DB.Model(&model.User{}).Where("id = ?", c.User.ID).Update("password_hash", core.HashPassword(in.Password))
		q := c.DB.Where("user_id = ?", c.User.ID) // chi era collegato altrove deve rientrare
		if c.Session != nil {
			q = q.Where("id <> ?", c.Session.ID)
		}
		q.Delete(&model.Session{})
		return c.OK()
	})
	s.handle("POST", "/api/me/2fa/begin", "user", "Prepara la verifica in due passaggi", func(c *Ctx) error {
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
	s.handle("POST", "/api/me/2fa/enable", "user", "Attiva la verifica in due passaggi", func(c *Ctx) error {
		var in struct{ Secret, Code string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !totp.Validate(strings.TrimSpace(in.Code), in.Secret) {
			return bad("Il codice non corrisponde: controlla che l'orario del telefono sia corretto")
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
		c.Audit("update", "Utente", c.User.ID, c.User.Email, map[string]any{"2fa": "attivata"})
		return c.JSON(map[string]any{"recovery_codes": codes})
	})
	s.handle("POST", "/api/me/2fa/disable", "user", "Disattiva la verifica in due passaggi", func(c *Ctx) error {
		var in struct{ Password string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !core.CheckPassword(c.User.PasswordHash, in.Password) {
			return bad("La password non è corretta")
		}
		c.User.TotpSecret, c.User.RecoveryCodes = "", nil
		c.DB.Model(c.User).Select("TotpSecret", "RecoveryCodes").Updates(c.User)
		c.Audit("update", "Utente", c.User.ID, c.User.Email, map[string]any{"2fa": "disattivata"})
		return c.OK()
	})
	s.handle("GET", "/api/me/passkeys", "user", "Le mie passkey", func(c *Ctx) error {
		out := []model.Passkey{}
		c.DB.Where("user_id = ?", c.User.ID).Order("id").Find(&out)
		return c.JSON(out)
	})
	s.handle("POST", "/api/me/passkeys/begin", "user", "Avvia registrazione passkey", func(c *Ctx) error {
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
	s.handle("POST", "/api/me/passkeys/finish", "user", "Completa registrazione passkey", func(c *Ctx) error {
		ses := pending.take(c.Q("id"))
		if ses == nil {
			return bad("Tempo scaduto: riprova")
		}
		wa, err := c.webauthn()
		if err != nil {
			return err
		}
		cr, err := wa.FinishRegistration(c.waUser(c.User), *ses, c.R)
		if err != nil {
			return bad("Registrazione della passkey non riuscita")
		}
		b, _ := json.Marshal(cr)
		p := &model.Passkey{UserID: c.User.ID, Name: first(c.Q("name"), "Passkey"), CredID: cr.ID, Data: b, CreatedAt: time.Now()}
		if err := c.DB.Create(p).Error; err != nil {
			return err
		}
		return c.JSON(p)
	})
	s.handle("DELETE", "/api/me/passkeys/{id}", "user", "Elimina passkey", func(c *Ctx) error {
		c.DB.Where("user_id = ?", c.User.ID).Delete(&model.Passkey{}, c.ID("id"))
		return c.OK()
	})
	s.handle("GET", "/api/me/keys", "user", "Le mie chiavi API", func(c *Ctx) error {
		out := []model.ApiKey{}
		c.DB.Where("user_id = ?", c.User.ID).Order("created_at").Find(&out)
		return c.JSON(out)
	})
	s.handle("POST", "/api/me/keys", "user", "Crea chiave API", func(c *Ctx) error {
		var in struct{ Comment string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Comment) == "" {
			return bad("Scrivi a cosa serve la chiave")
		}
		sec := core.Token(24)
		k := &model.ApiKey{ID: strings.ToLower(core.HashToken(core.Token(8))[:12]), UserID: c.User.ID, Hash: core.HashToken(sec), Comment: in.Comment, CreatedAt: time.Now()}
		if err := c.DB.Omit("User").Create(k).Error; err != nil {
			return err
		}
		k.Secret = k.ID + ":" + sec
		c.Audit("create", "Chiave API", k.ID, k.Comment, nil)
		return c.JSON(k)
	})
	s.handle("DELETE", "/api/me/keys/{id}", "user", "Elimina chiave API", func(c *Ctx) error {
		c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).Delete(&model.ApiKey{})
		return c.OK()
	})
	s.handle("GET", "/api/me/sessions", "user", "Dispositivi collegati", func(c *Ctx) error {
		out := []model.Session{}
		c.DB.Where("user_id = ? AND two_fa_ok AND expires_at > ?", c.User.ID, time.Now()).Order("last_seen DESC").Find(&out)
		for i := range out {
			out[i].Current = c.Session != nil && out[i].ID == c.Session.ID
		}
		return c.JSON(out)
	})
	s.handle("DELETE", "/api/me/sessions/{id}", "user", "Scollega dispositivo", func(c *Ctx) error {
		c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).Delete(&model.Session{})
		return c.OK()
	})
}

// checkCode accetta il codice dell'app oppure un codice di recupero, che vale una volta sola.
func (c *Ctx) checkCode(u *model.User, code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if totp.Validate(code, u.TotpSecret) {
		return true
	}
	h := core.HashToken(strings.ReplaceAll(code, "-", ""))
	for i, r := range u.RecoveryCodes {
		if r == h {
			u.RecoveryCodes = append(u.RecoveryCodes[:i:i], u.RecoveryCodes[i+1:]...)
			c.DB.Model(u).Select("RecoveryCodes").Updates(u)
			return true
		}
	}
	return false
}

var _ = gorm.ErrRecordNotFound
