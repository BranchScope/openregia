package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"openregia/internal/i18n"
	"openregia/internal/visitor"
)

// Cert tells how the HTTPS certificate is doing, to show it in the settings.
type Cert struct {
	Domain  string     `json:"domain"`
	Expires *time.Time `json:"expires"`
	Error   string     `json:"error"`
	Late    string     `json:"late"`           // it should have been renewed by now: why it was not
	Gone    *time.Time `json:"gone,omitempty"` // since when the domain no longer leads here: only looked at with a spare one
	ended   *time.Time // it was good until then
}

type httpsState struct {
	acme  *autocert.Manager
	http  http.Handler // answers the checks from Let's Encrypt
	cert  atomic.Pointer[Cert]
	spare atomic.Pointer[Cert] // of the spare domain
	probe string               // secret answer: whoever gives it when the domain is called is this server
}

const probePath = "/.well-known/acme-challenge/openregia"

func (a *App) initHTTPS() {
	a.https.probe = Token(16)
	a.https.acme = &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(a.Cfg.CertDir), Client: &acme.Client{DirectoryURL: a.Cfg.ACMEDirectory},
		HostPolicy: func(_ context.Context, host string) error {
			if h, _, err := net.SplitHostPort(host); err == nil { // port other than 80, behind another router
				host = h
			}
			if s := a.Settings(); host == "" || !strings.EqualFold(s.HTTPSDomain, host) && !strings.EqualFold(s.SpareDomain, host) {
				return errors.New("no domain set")
			}
			return nil
		}}
	// It must be requested right away: otherwise autocert would only try the check on port 443, which behind nginx never gets here.
	a.https.http = a.https.acme.HTTPHandler(nil)
}

func (a *App) TLSConfig() *tls.Config {
	c := a.https.acme.TLSConfig()
	c.MinVersion = tls.VersionTLS12
	return c
}

// StreamTLS is for the port of the streams, where many programs and radio receivers keep calling without HTTPS.
func (a *App) StreamTLS() *tls.Config {
	c := a.TLSConfig()
	c.NextProtos = []string{"http/1.1"}
	return c
}

// ACMEChallenge answers at /.well-known/acme-challenge/.
func (a *App) ACMEChallenge(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == probePath {
		_, _ = io.WriteString(w, a.https.probe)
		return
	}
	a.https.http.ServeHTTP(w, r)
}

// pointsHere calls the domain as a visitor would and checks whether this server answers.
func (a *App) pointsHere(ctx context.Context, d string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+d+probePath, nil)
	if err != nil {
		return false
	}
	res, err := a.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64))
	return string(b) == a.https.probe
}

func (a *App) Cert() *Cert { return a.https.cert.Load() }

// CertReady: the domain has a valid certificate, so people can be sent there.
func (a *App) CertReady() bool {
	c := a.Cert()
	return c != nil && c.Error == "" && c.Domain == a.Settings().HTTPSDomain
}

// SpareAddress is the second address of this server, when people can already be sent there.
func (a *App) SpareAddress() string {
	d, c := a.Settings().SpareDomain, a.https.spare.Load()
	if d == "" || c == nil || c.Error != "" || c.Domain != d {
		return ""
	}
	return "https://" + d
}

// OnSpare tells whether somebody came from the spare domain.
func (a *App) OnSpare(r *http.Request) bool {
	d := a.Settings().SpareDomain
	return d != "" && strings.EqualFold(r.Host, d)
}

func (a *App) SpareCert() *Cert { return a.https.spare.Load() }

// Addresses are the first and the second address of this server. Nothing: there is only one.
func (a *App) Addresses() []string {
	first, spare := strings.TrimRight(a.Settings().BaseURL, "/"), a.SpareAddress()
	if first == "" || spare == "" || first == spare {
		return nil
	}
	return []string{first, spare}
}

// keepCertificate gets the certificates as soon as there is a domain, without waiting for the first visit:
// nginx sits in front and reads the finished files. autocert renews them, one month before they expire.
func (a *App) keepCertificate() {
	var first, spare certTry
	for {
		s := a.Settings()
		a.keepOne(&first, s.HTTPSDomain, &a.https.cert)
		a.keepOne(&spare, s.SpareDomain, &a.https.spare)
		if a.CertReady() && a.Settings().SetupDone && temporaryURL(a.Settings().BaseURL) { // links used the IP address until now
			_ = a.UpdateSettings(func(s *Settings) error { s.BaseURL = "https://" + s.HTTPSDomain; return nil })
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (a *App) keepOne(t *certTry, d string, at *atomic.Pointer[Cert]) {
	if d != t.domain {
		*t = certTry{domain: d}
		at.Store(nil)
	}
	if d == "" {
		return
	}
	old := at.Load()
	if time.Now().After(t.next) {
		c := a.obtain(t)
		if c.Error != "" && (old == nil || old.Error != c.Error) {
			slog.Warn("HTTPS certificate not obtained", "domain", d, "reason", c.Error)
		} else if c.Error == "" && (old == nil || old.Error != "") {
			slog.Info("HTTPS certificate ready", "domain", d, "expires", c.Expires)
		}
	}
	if a.Settings().SpareDomain == "" {
		t.led, t.gone = false, nil
	} else if t.last.Error == "" && time.Now().After(t.look) {
		a.follow(t)
	}
	c := *t.last
	if c.Gone = t.gone; old == nil || *old != c {
		at.Store(&c)
	}
}

// follow looks where a domain leads. One that expired keeps its certificate for weeks, and nobody would notice. Where this server cannot
// call itself it never led here, and nothing is said.
func (a *App) follow(t *certTry) {
	t.look = time.Now().Add(goneLook)
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	switch now := time.Now(); {
	case a.pointsHere(ctx, t.domain):
		t.led, t.gone = true, nil
	case t.led && t.gone == nil:
		t.gone = &now
	}
}

// goneLook is how often, goneFor is how long before somebody is told.
var goneLook, goneFor = 5 * time.Minute, 14 * time.Minute

// certTry remembers the attempts for a domain.
type certTry struct {
	domain string
	next   time.Time // next check
	ask    time.Time // Let's Encrypt is left alone until this time
	fails  int
	looks  int  // checks so far
	here   bool // at the last check the domain led here

	last *Cert
	look time.Time  // next time it is followed, with a spare domain
	led  bool       // it has led here at least once
	gone *time.Time // since when it does not
}

func (a *App) obtain(t *certTry) (c *Cert) {
	defer func() { t.last = c }()
	c = &Cert{Domain: t.domain}
	fail := func(s string) *Cert { c.Error = s; return c }
	t.next = time.Now().Add(time.Minute)
	if t.looks++; t.looks < 7 { // when everything has just been turned on, the first looks come before nginx answers
		t.next = time.Now().Add(10 * time.Second)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	was := a.savedCert(ctx, t.domain)
	if was != nil && time.Now().After(was.NotAfter) {
		c.ended = &was.NotAfter
	}
	if was == nil || c.ended != nil { // never had one, or it has expired: first see where the domain leads
		if _, err := net.DefaultResolver.LookupHost(ctx, t.domain); err != nil {
			t.here = false
			return fail(i18n.Note("the_domain_doesnt_exist_yet"))
		}
		here := a.pointsHere(ctx, t.domain)
		if here && !t.here { // it has just arrived here: request it right away
			t.ask, t.fails = time.Time{}, 0
		}
		t.here = here
		if time.Now().Before(t.ask) {
			return t.last
		}
	}
	x, err := a.https.acme.GetCertificate(&tls.ClientHelloInfo{ServerName: t.domain, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
		SupportedCurves: []tls.CurveID{tls.CurveP256}, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
	if err == nil && x.Leaf != nil && time.Now().Before(x.Leaf.NotAfter) { // autocert goes on giving one that has expired
		t.fails, t.next = 0, time.Now().Add(time.Hour)
		c.Expires = &x.Leaf.NotAfter
		if late(x.Leaf, time.Now()) {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second) // it may have waited for long
			defer cancel()
			if c.Late = i18n.Note("the_domain_doesnt_lead"); a.pointsHere(ctx, t.domain) {
				c.Late = i18n.Note("the_domain_leads_here_but_lets", "domain", t.domain)
			}
		}
		return c
	}
	// Let's Encrypt blocks those who insist: after each error the wait gets longer, up to two hours.
	t.ask = time.Now().Add(min(10*time.Minute<<min(t.fails, 4), 2*time.Hour))
	t.fails++
	slog.Debug("acme", "err", err)
	var ae *acme.Error
	if errors.As(err, &ae) && ae.StatusCode == http.StatusTooManyRequests {
		t.ask = time.Now().Add(2 * time.Hour)
		return fail(i18n.Note("lets_encrypt_has_received_too_many"))
	}
	if !t.here {
		return fail(i18n.Note("the_domain_doesnt_lead"))
	}
	return fail(i18n.Note("the_domain_leads_here_but_lets", "domain", t.domain))
}

// savedCert is the certificate on the disk, good or not. nil: there is none.
func (a *App) savedCert(ctx context.Context, domain string) *x509.Certificate {
	b, err := a.https.acme.Cache.Get(ctx, domain)
	if err != nil {
		return nil
	}
	for p, rest := pem.Decode(b); p != nil; p, rest = pem.Decode(rest) {
		if p.Type == "CERTIFICATE" { // the first is ours, the others are of who signed it
			x, _ := x509.ParseCertificate(p.Bytes)
			return x
		}
	}
	return nil
}

// late: a certificate is renewed when a third of its life is left, a month at most. Halfway through that something is wrong, and
// there is still time.
func late(x *x509.Certificate, now time.Time) bool {
	return x.NotAfter.Sub(now) < min(x.NotAfter.Sub(x.NotBefore)/3, 30*24*time.Hour)/2
}

// CertTrouble is for who looks after the server: without a certificate nobody can listen over HTTPS any more.
func (a *App) CertTrouble() *Warning {
	return a.domainTrouble("certificate", a.Cert(), a.Settings().HTTPSDomain)
}

// SpareTrouble is the same for the spare domain, which nobody would miss until the day it is needed.
func (a *App) SpareTrouble() *Warning {
	return a.domainTrouble("spare_domain", a.SpareCert(), a.Settings().SpareDomain)
}

func (a *App) domainTrouble(id string, c *Cert, domain string) *Warning {
	if c == nil || c.Domain != domain || a.Passive() {
		return nil
	}
	if c.Gone != nil && time.Since(*c.Gone) > goneFor {
		return &Warning{id, i18n.Note("the_domain_no_longer_leads_here", "domain", c.Domain), i18n.Note("look_if_it_expired_or_was_moved")}
	}
	if c.Late != "" {
		return &Warning{id, i18n.Note("the_certificate_expires_and_is_not_renewed", "domain", c.Domain, "date", c.Expires.Format(time.DateOnly), "error", c.Late), i18n.Note("port_80_has_to_reach_this_server")}
	}
	if c.Error != "" && c.ended != nil {
		return &Warning{id, i18n.Note("the_certificate_has_expired", "domain", c.Domain, "date", c.ended.Format(time.DateOnly), "error", c.Error), i18n.Note("port_80_has_to_reach_this_server")}
	}
	return nil
}

// temporaryURL recognizes provisional addresses, used before having a domain.
func temporaryURL(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" {
		return false
	}
	_, err = netip.ParseAddr(u.Hostname())
	return err == nil || u.Hostname() == "localhost"
}

// ---------------------------------------------------------------- nginx in front

// frontProxy recognizes the nginx installed together with OpenRegia. Only that one is believed
// when it says who the visitor is: on ports open to everyone, anyone could write a fake address.
type frontProxy struct {
	mu  sync.Mutex
	ips map[string]bool
	at  time.Time

	http3   string // the address of the container of HTTP/3, if it is there
	http3At time.Time
}

func (a *App) fromProxy(remote string) bool {
	if a.Cfg.Proxy == "" {
		return false
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	p := &a.proxy
	p.mu.Lock()
	defer p.mu.Unlock()
	// The address changes when the container is created again: when someone new shows up it is checked again.
	if age := time.Since(p.at); age > 30*time.Second || (!p.ips[host] && age > time.Second) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if l, err := net.DefaultResolver.LookupHost(ctx, a.Cfg.Proxy); err == nil {
			p.ips = map[string]bool{}
			for _, ip := range l {
				p.ips[ip] = true
			}
		}
		p.at = time.Now()
	}
	if p.ips[host] {
		return true
	}
	// The one of HTTP/3 is looked for only when somebody unknown comes from inside: most servers do not have it, and the question
	// would go out to the internet. With a dot at the end, or a domain of the server could answer in its place.
	if ip, err := netip.ParseAddr(host); err != nil || !ip.Unmap().IsPrivate() {
		return false
	}
	again := 5 * time.Second
	if p.http3 == "" && !a.Settings().HTTP3 {
		again = 5 * time.Minute // without internet the question takes a while, and everybody waits for it
	}
	if age := time.Since(p.http3At); p.http3 == host && age > 30*time.Second || p.http3 != host && age > again {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		p.http3 = ""
		if l, err := net.DefaultResolver.LookupHost(ctx, "http3."); err == nil && len(l) > 0 {
			p.http3 = l[0]
		}
		p.http3At = time.Now()
	}
	return p.http3 == host
}

// ClientIP works out the visitor's address: see visitor.IP.
func (a *App) ClientIP(r *http.Request) string {
	return visitor.IP(r, a.fromProxy(r.RemoteAddr), a.Settings().TrustProxy)
}

// Secure tells whether the visitor arrived over HTTPS.
func (a *App) Secure(r *http.Request) bool {
	return r.TLS != nil || ((a.fromProxy(r.RemoteAddr) || a.Settings().TrustProxy) && r.Header.Get("X-Forwarded-Proto") == "https")
}
