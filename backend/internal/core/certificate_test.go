package core

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A certificate that has expired, or is about to, is noticed: and Let's Encrypt, which blocks those who insist, is not asked every minute.
func TestCertificateExpires(t *testing.T) {
	le := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "", http.StatusForbidden) }))
	defer le.Close()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	prepare := func(from, to time.Duration) *App {
		x := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "radio.test"}, DNSNames: []string{"radio.test"}, NotBefore: time.Now().Add(from), NotAfter: time.Now().Add(to)}
		der, err := x509.CreateCertificate(rand.Reader, x, x, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		k, _ := x509.MarshalECPrivateKey(key)
		var b bytes.Buffer
		_ = pem.Encode(&b, &pem.Block{Type: "EC PRIVATE KEY", Bytes: k})
		_ = pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: der})
		a := &App{appState: &appState{Cfg: Config{CertDir: t.TempDir(), ACMEDirectory: le.URL}, HTTP: http.DefaultClient, ctx: context.Background()}}
		a.settings.Store(&Settings{HTTPSDomain: "radio.test"})
		a.initHTTPS()
		if err := a.https.acme.Cache.Put(a.ctx, "radio.test", b.Bytes()); err != nil {
			t.Fatal(err)
		}
		return a
	}
	const day = 24 * time.Hour
	look := func(a *App, try *certTry) *Cert { c := a.obtain(try); a.https.cert.Store(c); return c }

	a := prepare(-10*day, 80*day)
	if c := look(a, &certTry{domain: "radio.test"}); c.Error != "" || !a.CertReady() || a.CertTrouble() != nil {
		t.Error("a good one:", c, a.CertTrouble())
	}
	a = prepare(-80*day, 10*day)
	if look(a, &certTry{domain: "radio.test"}); !a.CertReady() || a.CertTrouble() == nil {
		t.Error("ten days left, and nobody has renewed it:", a.Cert(), a.CertTrouble())
	}
	a = prepare(-90*day, -day)
	try := &certTry{domain: "radio.test"}
	if look(a, try); a.CertReady() || a.CertTrouble() == nil {
		t.Error("expired yesterday:", a.Cert(), a.CertTrouble())
	}
	for range 3 {
		look(a, try)
	}
	if try.fails > 1 {
		t.Errorf("Let's Encrypt was asked %d times in a row", try.fails)
	}
	a = prepare(-90*day, 1500*time.Millisecond)
	look(a, &certTry{domain: "radio.test"})
	time.Sleep(2500 * time.Millisecond) // the certificate has only whole seconds
	if c := look(a, &certTry{domain: "radio.test"}); c.Error == "" || a.CertReady() {
		t.Error("it expired while the program was running, and passes for good:", c)
	}
}
