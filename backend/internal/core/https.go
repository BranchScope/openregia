package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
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
)

// Cert dice a che punto è il certificato HTTPS, per mostrarlo nelle impostazioni.
type Cert struct {
	Domain  string     `json:"domain"`
	Expires *time.Time `json:"expires"`
	Error   string     `json:"error"`
}

type httpsState struct {
	acme  *autocert.Manager
	http  http.Handler // risponde alle verifiche di Let's Encrypt
	cert  atomic.Pointer[Cert]
	probe string // risposta segreta: chi la dà quando si chiama il dominio è questo server
}

const probePath = "/.well-known/acme-challenge/openregia"

func (a *App) initHTTPS() {
	a.https.probe = Token(16)
	a.https.acme = &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(a.Cfg.CertDir), Client: &acme.Client{DirectoryURL: a.Cfg.ACMEDirectory},
		HostPolicy: func(_ context.Context, host string) error {
			if h, _, err := net.SplitHostPort(host); err == nil { // porta diversa dalla 80, dietro un altro router
				host = h
			}
			if d := a.Settings().HTTPSDomain; d == "" || !strings.EqualFold(d, host) {
				return errors.New("dominio non configurato")
			}
			return nil
		}}
	// Va chiesto subito: senza, autocert proverebbe solo la verifica sulla porta 443, che dietro nginx non arriva fin qui.
	a.https.http = a.https.acme.HTTPHandler(nil)
}

func (a *App) TLSConfig() *tls.Config {
	c := a.https.acme.TLSConfig()
	c.MinVersion = tls.VersionTLS12
	return c
}

// ACMEChallenge risponde a /.well-known/acme-challenge/.
func (a *App) ACMEChallenge(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == probePath {
		_, _ = io.WriteString(w, a.https.probe)
		return
	}
	a.https.http.ServeHTTP(w, r)
}

// pointsHere chiama il dominio come farebbe un visitatore e guarda se risponde questo server.
func (a *App) pointsHere(ctx context.Context, d string) bool {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+d+probePath, nil)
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

// CertReady: il dominio ha un certificato valido, quindi ci si può mandare la gente.
func (a *App) CertReady() bool {
	c := a.Cert()
	return c != nil && c.Error == "" && c.Domain == a.Settings().HTTPSDomain
}

// keepCertificate procura il certificato appena c'è un dominio, senza aspettare la prima visita:
// nginx sta davanti e legge i file già pronti. Il rinnovo lo fa autocert, un mese prima della scadenza.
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
				slog.Warn("certificato HTTPS non ottenuto", "dominio", d, "motivo", c.Error)
			} else if c.Error == "" && (old == nil || old.Error != "") {
				slog.Info("certificato HTTPS pronto", "dominio", d, "scade", c.Expires)
			}
			a.https.cert.Store(c)
		}
		if a.CertReady() && a.Settings().SetupDone && temporaryURL(a.Settings().BaseURL) { // finora i link usavano l'indirizzo IP
			_ = a.UpdateSettings(func(s *Settings) { s.BaseURL = "https://" + d })
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// certTry ricorda i tentativi per un dominio.
type certTry struct {
	domain string
	next   time.Time // prossimo controllo
	ask    time.Time // prima di quest'ora non si disturba Let's Encrypt
	fails  int
	here   bool // all'ultimo controllo il dominio portava qui
}

func (a *App) obtain(t *certTry) *Cert {
	c := &Cert{Domain: t.domain}
	fail := func(s string) *Cert { c.Error = s; return c }
	t.next = time.Now().Add(time.Minute)
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	if _, err := a.https.acme.Cache.Get(ctx, t.domain); err != nil { // mai avuto: prima si guarda dove porta il dominio
		if _, err := net.DefaultResolver.LookupHost(ctx, t.domain); err != nil {
			t.here = false
			return fail("Il dominio non esiste ancora, oppure non punta a nessun server: aggiungi un record DNS di tipo A con l'indirizzo di questo server")
		}
		here := a.pointsHere(ctx, t.domain)
		if here && !t.here { // è appena arrivato qui: si chiede subito
			t.ask, t.fails = time.Time{}, 0
		}
		t.here = here
		if time.Now().Before(t.ask) {
			return a.Cert()
		}
	}
	x, err := a.https.acme.GetCertificate(&tls.ClientHelloInfo{ServerName: t.domain, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
		SupportedCurves: []tls.CurveID{tls.CurveP256}, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
	if err == nil && x.Leaf != nil {
		t.fails, t.next = 0, time.Now().Add(time.Hour)
		c.Expires = &x.Leaf.NotAfter
		return c
	}
	// Let's Encrypt blocca chi insiste: dopo ogni errore si aspetta di più, fino a due ore.
	t.ask = time.Now().Add(min(10*time.Minute<<min(t.fails, 4), 2*time.Hour))
	t.fails++
	slog.Debug("acme", "err", err)
	var ae *acme.Error
	if errors.As(err, &ae) && ae.StatusCode == http.StatusTooManyRequests {
		t.ask = time.Now().Add(2 * time.Hour)
		return fail("Let's Encrypt ha ricevuto troppe richieste per questo dominio e chiede di aspettare")
	}
	if !t.here {
		return fail("Il dominio non porta ancora a questo server: controlla che il record DNS di tipo A abbia il suo indirizzo e che la porta 80 sia aperta")
	}
	return fail(fmt.Sprintf("Il dominio porta qui, ma Let's Encrypt non riesce a raggiungerlo su http://%s: controlla che la porta 80 sia aperta a tutti", t.domain))
}

// temporaryURL riconosce gli indirizzi provvisori, usati prima di avere un dominio.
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

// ---------------------------------------------------------------- nginx davanti

// frontProxy riconosce l'nginx installato insieme al gestionale. Solo a lui si crede quando dice
// chi è il visitatore: sulle porte aperte a tutti chiunque potrebbe scrivere un indirizzo falso.
type frontProxy struct {
	mu  sync.Mutex
	ips map[string]bool
	at  time.Time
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
	// L'indirizzo cambia quando il contenitore viene ricreato: se arriva qualcuno di nuovo si ricontrolla.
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
	return p.ips[host]
}

// ClientIP ricava l'indirizzo del visitatore. Le intestazioni contano solo se le ha scritte l'nginx
// installato insieme, o se l'amministratore ha dichiarato di avere un altro proxy davanti.
func (a *App) ClientIP(r *http.Request) string {
	var heads []string
	switch ours, theirs := a.fromProxy(r.RemoteAddr), a.Settings().TrustProxy; {
	case ours && theirs: // un altro proxy, poi il nostro: il primo indirizzo è quello del visitatore
		heads = []string{"CF-Connecting-IP", "X-Forwarded-For"}
	case ours:
		heads = []string{"X-Real-IP"}
	case theirs:
		heads = []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"}
	}
	for _, h := range heads {
		if v, _, _ := strings.Cut(r.Header.Get(h), ","); v != "" {
			if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil {
				return ip.Unmap().String()
			}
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

// Secure dice se il visitatore è arrivato in HTTPS.
func (a *App) Secure(r *http.Request) bool {
	return r.TLS != nil || ((a.fromProxy(r.RemoteAddr) || a.Settings().TrustProxy) && r.Header.Get("X-Forwarded-Proto") == "https")
}
