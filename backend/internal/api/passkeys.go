package api

import (
	"cmp"
	"encoding/json"
	"net/url"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

type waUser struct {
	u      *model.User
	creds  []webauthn.Credential
	handle []byte // what the passkey calls the account
}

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

func (w waUser) WebAuthnID() []byte {
	if w.handle != nil {
		return w.handle
	}
	return []byte(core.HashToken("openregia-user-" + w.u.Email + w.u.CreatedAt.UTC().Format(time.RFC3339)))[:32]
}

func (w waUser) WebAuthnName() string { return w.u.Email }

func (w waUser) WebAuthnDisplayName() string { return cmp.Or(w.u.Name, w.u.Email) }

func (w waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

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
	w, err := webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: c.App.Settings().InstanceName, RPOrigins: []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationPreferred}})
	if err != nil { // opened with an IP address: passkeys belong to a name
		return nil, bad("passkeys_only_work_when_openregia")
	}
	return w, nil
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

func (s *Server) beginPasskeySignIn(c *Ctx) error {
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
}

func finishPasskeySignIn(c *Ctx) error {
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
	cr, err := wa.FinishDiscoverableLogin(func(raw, handle []byte) (webauthn.User, error) {
		if err := c.DB.Where("cred_id = ?", raw).First(&pk).Error; err != nil {
			return nil, err
		}
		if err := c.DB.First(&u, pk.UserID).Error; err != nil {
			return nil, err
		}
		w := c.waUser(&u)
		w.handle = handle // it was made out of the email, which can have changed: the key itself says whose it is
		return w, nil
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
}

func listPasskeys(c *Ctx) error {
	out := []model.Passkey{}
	c.DB.Where("user_id = ?", c.User.ID).Order("id").Find(&out)
	return c.JSON(out)
}

func beginPasskey(c *Ctx) error {
	if err := signedIn(c); err != nil {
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
}

func finishPasskey(c *Ctx) error {
	if err := signedIn(c); err != nil {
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
}

func deletePasskey(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	c.DB.Where("user_id = ?", c.User.ID).Delete(&model.Passkey{}, c.ID("id"))
	return c.OK()
}
