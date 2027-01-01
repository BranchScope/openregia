package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
)

// HTTP3 is what the settings show about it.
type HTTP3 struct {
	On     bool   `json:"on"`
	Domain bool   `json:"domain"` // there is one, with its certificate: without, no browser would use it
	Here   bool   `json:"here"`   // the container that answers is running
	Open   bool   `json:"open"`   // and it answers on the address of the radio too
	Port   string `json:"port"`
	Button bool   `json:"button"` // the helper can start the container
	State  string `json:"state"`  // of the last time it was asked to
}

// port is the number in what Compose calls a port: 443, or 127.0.0.1:443.
func port(s string) string { return s[strings.LastIndex(s, ":")+1:] }

type http3 struct{ here, open, asked atomic.Bool }

const http3Helper = "http3:8443" // the name of the container in the Compose file

// AltSvc is the header that tells a browser to come back with HTTP/3: only when it will find somebody.
func (a *App) AltSvc() string {
	s := a.Settings()
	switch {
	case !s.HTTP3 || s.TrustProxy: // another proxy talks with the browsers, its own way
		return ""
	case a.h3.open.Load():
		return `h3=":` + a.Cfg.PublicHTTP3 + `"; ma=86400`
	case a.h3.asked.Load():
		return "clear"
	}
	return "" // it has just started, and does not know yet
}

// HTTP3 knocks, and says how it went.
func (a *App) HTTP3(ctx context.Context) HTTP3 {
	s, u := a.Settings(), a.Updates()
	h := HTTP3{On: s.HTTP3, Domain: s.HTTPSDomain != "" && a.CertReady(), Port: a.Cfg.PublicHTTP3, Button: u.Way == "button", State: u.HTTP3}
	if h.On {
		a.knockHTTP3(ctx)
		h.Here, h.Open = a.h3.here.Load(), a.h3.open.Load()
	}
	return h
}

func (a *App) knockHTTP3(ctx context.Context) {
	s := a.Settings()
	a.h3.here.Store(s.HTTP3 && quicAnswers(ctx, http3Helper))
	a.h3.open.Store(a.h3.here.Load() && s.HTTPSDomain != "" && a.CertReady() && quicAnswers(ctx, net.JoinHostPort(s.HTTPSDomain, a.Cfg.PublicHTTP3)))
	a.h3.asked.Store(true)
}

// tendHTTP3 knocks every five minutes while it is on: a firewall that closes the port must not leave the browsers knocking.
func (a *App) tendHTTP3() {
	if a.Settings().HTTP3 {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		a.knockHTTP3(ctx)
	}
}

// TurnHTTP3 asks the helper, if there is one, to start the container or to stop it.
func (a *App) TurnHTTP3(on bool) error {
	if err := a.UpdateSettings(func(s *Settings) error { s.HTTP3 = on; return nil }); err != nil {
		return err
	}
	a.h3.open.Store(false)
	u := a.Updates()
	if u.Way != "button" {
		return nil // the page shows the command
	}
	if u.State == "running" || u.Bots == "running" || u.HTTP3 == "running" {
		return i18n.Err("an_update_is_already_running")
	}
	if on {
		return askHelper("http3 on")
	}
	return askHelper("http3 off")
}

// quicAnswers asks for a version of QUIC that does not exist: whoever speaks it answers with the list of those it knows, and
// nothing has to be encrypted.
func quicAnswers(ctx context.Context, address string) bool {
	d := net.Dialer{Timeout: 4 * time.Second}
	c, err := d.DialContext(ctx, "udp", address)
	if err != nil {
		return false
	}
	defer c.Close()
	ask, me := make([]byte, 1200), make([]byte, 8) // a shorter one is not answered
	_, _ = rand.Read(ask)
	_, _ = rand.Read(me)
	ask[0] = 0xc0 | ask[0]&0x3f
	binary.BigEndian.PutUint32(ask[1:], 0x1a2a3a4a)
	ask[5], ask[14] = 8, 8
	copy(ask[15:], me)
	b := make([]byte, 1500)
	for range 3 { // one may get lost
		if _, err = c.Write(ask); err != nil {
			return false
		}
		_ = c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		if n, err := c.Read(b); err == nil && n >= 15 && b[0]&0x80 != 0 && bytes.Equal(b[1:6], []byte{0, 0, 0, 0, 8}) && bytes.Equal(b[6:14], me) {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
	}
	return false
}

// SayHTTP3 adds the header, where it makes sense: on the domain of the radio, to who already came with HTTPS.
func (a *App) SayHTTP3(w http.ResponseWriter, r *http.Request) {
	if s := a.AltSvc(); s != "" && strings.EqualFold(r.Host, a.Settings().HTTPSDomain) {
		w.Header().Set("Alt-Svc", s)
	}
}
