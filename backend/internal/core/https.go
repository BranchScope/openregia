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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"openregia/internal/i18n"
)

// Cert tells how the HTTPS certificate is doing, to show it in the settings.
type Cert struct {
	Domain  string     `json:"domain"`
	Expires *time.Time `json:"expires"`
	Error   string     `json:"error"`
	Late    string     `json:"late"` // it should have been renewed by now: why it was not
	ended   *time.Time // it was good until then
}

type httpsState struct {
	acme  *autocert.Manager
	http  http.Handler // answers the checks from Let's Encrypt
	cert  atomic.Pointer[Cert]
	probe string // secret answer: whoever gives it when the domain is called is this server
}

const probePath = "/.well-known/acme-challenge/openregia"

func (a *App) initHTTPS() {
	a.https.probe = Token(16)
	a.https.acme = &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(a.Cfg.CertDir), Client: &acme.Client{DirectoryURL: a.Cfg.ACMEDirectory},
		HostPolicy: func(_ context.Context, host string) error {
			if h, _, err := net.SplitHostPort(host); err == nil { // port other than 80, behind another router
				host = h
			}
			if d := a.Settings().HTTPSDomain; d == "" || !strings.EqualFold(d, host) {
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

// keepCertificate gets the certificate as soon as there is a domain, without waiting for the first visit:
// nginx sits in front and reads the finished files. autocert renews it, one month before it expires.
func (a *App) keepCertificate() {
	var t certTry
	for {
		d := a.Settings().HTTPSDomain
		if d != t.domain {
			t = certTry{domain: d}
			a.https.cert.Store(nil)
		}
		if d != "" && time.Now().After(t.next) {
			c := a.obtain(&t)
			if old := a.Cert(); c.Error != "" && (old == nil || old.Error != c.Error) {
				slog.Warn("HTTPS certificate not obtained", "domain", d, "reason", c.Error)
			} else if c.Error == "" && (old == nil || old.Error != "") {
				slog.Info("HTTPS certificate ready", "domain", d, "expires", c.Expires)
			}
			a.https.cert.Store(c)
		}
		if a.CertReady() && a.Settings().SetupDone && temporaryURL(a.Settings().BaseURL) { // links used the IP address until now
			_ = a.UpdateSettings(func(s *Settings) error { s.BaseURL = "https://" + d; return nil })
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// certTry remembers the attempts for a domain.
type certTry struct {
	domain string
	next   time.Time // next check
	ask    time.Time // Let's Encrypt is left alone until this time
	fails  int
	looks  int  // checks so far
	here   bool // at the last check the domain led here
}

func (a *App) obtain(t *certTry) *Cert {
	c := &Cert{Domain: t.domain}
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
			return a.Cert()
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
	c := a.Cert()
	if c == nil || c.Domain != a.Settings().HTTPSDomain || a.Passive() {
		return nil
	}
	if c.Late != "" {
		return &Warning{"certificate", i18n.Note("the_certificate_expires_and_is_not_renewed", "domain", c.Domain, "date", c.Expires.Format(time.DateOnly), "error", c.Late), i18n.Note("port_80_has_to_reach_this_server")}
	}
	if c.Error != "" && c.ended != nil {
		return &Warning{"certificate", i18n.Note("the_certificate_has_expired", "domain", c.Domain, "date", c.ended.Format(time.DateOnly), "error", c.Error), i18n.Note("port_80_has_to_reach_this_server")}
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

// Networks Cloudflare calls the sites it protects from (https://www.cloudflare.com/ips/).
var cloudflare = func() (l []netip.Prefix) {
	for _, s := range strings.Fields(`173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20
		188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22
		2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32`) {
		l = append(l, netip.MustParsePrefix(s))
	}
	return l
}()

func fromCloudflare(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && slices.ContainsFunc(cloudflare, func(p netip.Prefix) bool { return p.Contains(a.Unmap()) })
}

var proxyHeads = []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"}

// near tells whether an address belongs to this computer, to its network or to Cloudflare: the places a proxy can be in.
func near(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && (a.Unmap().IsPrivate() || a.Unmap().IsLoopback() || a.IsLinkLocalUnicast() || fromCloudflare(ip))
}

// behind finds the visitor in X-Forwarded-For. Every proxy adds at the end who called it, while the start is written by
// whoever calls: so it is read from the end, leaving out the proxies. known is how many of the last ones surely are.
func behind(heads []string, known int) string {
	l := strings.Split(strings.Join(heads, ","), ",")
	if l = l[:max(len(l)-known, 0)]; len(l) == 0 {
		return ""
	}
	last := ""
	for _, v := range slices.Backward(l) {
		ip, err := netip.ParseAddr(strings.TrimSpace(v))
		if err != nil {
			break
		}
		if last == "" {
			last = ip.Unmap().String()
		}
		if !near(ip.String()) {
			return ip.Unmap().String()
		}
	}
	return last // everyone is on the same network
}

// ClientIP works out the visitor's address. Headers count only if written by the nginx
// installed together, or if the administrator declared another proxy in front.
// Cloudflare is recognized by itself: whoever calls from its networks tells the truth about who is behind.
func (a *App) ClientIP(r *http.Request) string {
	var heads []string
	switch ours, theirs := a.fromProxy(r.RemoteAddr), a.Settings().TrustProxy; {
	case ours && theirs: // another proxy, then ours, which adds the address of the other
		if ip := behind(r.Header.Values("X-Forwarded-For"), 1); ip != "" {
			return ip
		}
		heads = []string{"CF-Connecting-IP", "X-Real-IP"}
	case ours && fromCloudflare(r.Header.Get("X-Real-IP")):
		heads = []string{"CF-Connecting-IP"}
	case ours:
		heads = []string{"X-Real-IP"}
	case theirs:
		if ip := behind(r.Header.Values("X-Forwarded-For"), 0); ip != "" {
			return ip
		}
		heads = []string{"X-Real-IP", "CF-Connecting-IP"}
	}
	for _, h := range heads {
		if ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get(h))); err == nil {
			return ip.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	return host
}

// Secure tells whether the visitor arrived over HTTPS.
func (a *App) Secure(r *http.Request) bool {
	return r.TLS != nil || ((a.fromProxy(r.RemoteAddr) || a.Settings().TrustProxy) && r.Header.Get("X-Forwarded-Proto") == "https")
}
