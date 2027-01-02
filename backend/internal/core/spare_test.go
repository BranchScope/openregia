package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type mapped struct{ to string }

func (m mapped) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = m.to
	return http.DefaultTransport.RoundTrip(r)
}

// A domain that stops leading here is told after a while, and only if it had led here before.
func TestSpareDomain(t *testing.T) {
	defer func(a, b time.Duration) { goneLook, goneFor = a, b }(goneLook, goneFor)
	goneLook, goneFor = 0, 0
	a := &App{appState: &appState{Cfg: Config{CertDir: t.TempDir()}, ctx: context.Background()}}
	a.settings.Store(&Settings{BaseURL: "https://radio.test", HTTPSDomain: "radio.test", SpareDomain: "radio2.test"})
	a.initHTTPS()
	var gone atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if gone.Load() {
			_, _ = io.WriteString(w, "this domain is for sale")
			return
		}
		_, _ = io.WriteString(w, a.https.probe)
	}))
	defer s.Close()
	a.HTTP = &http.Client{Transport: mapped{strings.TrimPrefix(s.URL, "http://")}}
	until := time.Now().Add(80 * 24 * time.Hour)
	try := func() *certTry { // its certificate is good for a long time
		return &certTry{domain: "radio2.test", next: time.Now().Add(time.Hour), last: &Cert{Domain: "radio2.test", Expires: &until}}
	}

	if a.Addresses() != nil {
		t.Error("there is no certificate yet, and people are already sent there")
	}
	gone.Store(true)
	x := try()
	a.keepOne(x, "radio2.test", &a.https.spare)
	if l := a.Addresses(); len(l) != 2 || l[1] != "https://radio2.test" {
		t.Error("the two addresses:", l)
	}
	if a.SpareTrouble() != nil {
		t.Error("it never led here: this server may be unable to call itself")
	}
	gone.Store(false)
	a.keepOne(x, "radio2.test", &a.https.spare)
	gone.Store(true)
	a.keepOne(x, "radio2.test", &a.https.spare)
	if w := a.SpareTrouble(); w == nil || w.ID != "spare_domain" {
		t.Error("it no longer leads here, and nobody is told")
	}
	gone.Store(false)
	a.keepOne(x, "radio2.test", &a.https.spare)
	if w := a.SpareTrouble(); w != nil {
		t.Error("it is back:", w)
	}
}
