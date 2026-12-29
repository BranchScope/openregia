package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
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
	acme *autocert.Manager
	http http.Handler // risponde alle verifiche di Let's Encrypt
	cert atomic.Pointer[Cert]
}

func (a *App) initHTTPS() {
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
func (a *App) ACMEChallenge(w http.ResponseWriter, r *http.Request) { a.https.http.ServeHTTP(w, r) }

func (a *App) Cert() *Cert { return a.https.cert.Load() }

// CertReady: il dominio ha un certificato valido, quindi ci si può mandare la gente.
func (a *App) CertReady() bool {
	c := a.Cert()
	return c != nil && c.Error == "" && c.Domain == a.Settings().HTTPSDomain
}

// keepCertificate procura il certificato appena c'è un dominio, senza aspettare la prima visita:
// nginx sta davanti e legge i file già pronti. Il rinnovo lo fa autocert, un mese prima della scadenza.
func (a *App) keepCertificate() {
	var last string
	var next time.Time
	fails := 0
	for {
		d := a.Settings().HTTPSDomain
		if d != last {
			last, fails, next = d, 0, time.Time{}
			a.https.cert.Store(nil)
		}
		if d != "" && time.Now().After(next) {
			c, wait := a.obtain(d, &fails)
			if old := a.Cert(); c.Error != "" && (old == nil || old.Error != c.Error) {
				slog.Warn("certificato HTTPS non ottenuto", "dominio", d, "motivo", c.Error)
			} else if c.Error == "" && old == nil {
				slog.Info("certificato HTTPS pronto", "dominio", d, "scade", c.Expires)
			}
			a.https.cert.Store(c)
			next = time.Now().Add(wait)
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

func (a *App) obtain(d string, fails *int) (*Cert, time.Duration) {
	c := &Cert{Domain: d}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	if _, err := net.DefaultResolver.LookupHost(ctx, d); err != nil {
		c.Error = "Il dominio non esiste ancora, oppure non punta a nessun server: aggiungi un record DNS di tipo A con l'indirizzo di questo server"
		return c, time.Minute
	}
	x, err := a.https.acme.GetCertificate(&tls.ClientHelloInfo{ServerName: d, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
		SupportedCurves: []tls.CurveID{tls.CurveP256}, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
	if err == nil && x.Leaf != nil {
		*fails = 0
		c.Expires = &x.Leaf.NotAfter
		return c, time.Hour
	}
	// Let's Encrypt blocca chi insiste: dopo ogni errore si aspetta il doppio, fino a un'ora.
	wait := min(2*time.Minute<<min(*fails, 5), time.Hour)
	*fails++
	slog.Debug("acme", "err", err)
	var ae *acme.Error
	if errors.As(err, &ae) && ae.StatusCode == http.StatusTooManyRequests {
		c.Error = "Let's Encrypt ha ricevuto troppe richieste per questo dominio e chiede di aspettare"
		return c, time.Hour
	}
	c.Error = fmt.Sprintf("Let's Encrypt non è riuscito a raggiungere questo server su http://%s: controlla che il dominio punti qui e che la porta 80 sia aperta", d)
	return c, wait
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
