package stream

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The same port takes an old encoder, a browser and somebody who calls over HTTPS.
func TestIceListener(t *testing.T) {
	with := httptest.NewTLSServer(nil) // only for its certificate
	defer with.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 5))
		fmt.Fprintf(w, "%s %s %s", r.Method, r.URL.Path, b)
	})}
	go func() {
		_ = srv.Serve(IceListener{Listener: ln, Secure: &tls.Config{Certificates: with.TLS.Certificates, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12}})
	}()
	defer srv.Close()
	at := ln.Addr().String()

	trust := with.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	trust.ServerName = "example.com"
	for from, client := range map[string]*http.Client{"http": {}, "https": {Transport: &http.Transport{TLSClientConfig: trust}}} {
		for range 2 { // the second time on the same connection
			res, err := client.Post(from+"://"+at+"/radio.mp3", "text/plain", strings.NewReader("hello"))
			if err != nil {
				t.Fatal(from, err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if string(b) != "POST /radio.mp3 hello" {
				t.Errorf("%s: %q", from, b)
			}
		}
	}

	for _, secure := range []bool{false, true} {
		c, err := net.Dial("tcp", at)
		if err != nil {
			t.Fatal(err)
		}
		if secure {
			c = tls.Client(c, trust)
		}
		fmt.Fprint(c, "SOURCE /live ICE/1.0\r\nHost: x\r\nContent-Length: 5\r\n\r\nsound")
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(res.Body); string(b) != "SOURCE /live sound" {
			t.Errorf("an old encoder (secure: %v): %q", secure, b)
		}
		c.Close()
	}
}
