package core

import (
	"net/http"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	a := &App{Cfg: Config{Proxy: "nginx"}}
	a.proxy.ips, a.proxy.at = map[string]bool{"172.18.0.4": true}, time.Now()
	for _, c := range []struct {
		name, remote string
		trust        bool
		head         map[string]string
		want         string
	}{
		{"from our nginx", "172.18.0.4:5000", false, map[string]string{"X-Real-Ip": "203.0.113.7"}, "203.0.113.7"},
		{"the visitor writes a fake address", "172.18.0.4:5000", false, map[string]string{"X-Real-Ip": "203.0.113.7", "Cf-Connecting-Ip": "1.1.1.1", "X-Forwarded-For": "9.9.9.9, 203.0.113.7"}, "203.0.113.7"},
		{"straight to port 8000, with a fake header", "198.51.100.9:5000", false, map[string]string{"X-Real-Ip": "1.1.1.1"}, "198.51.100.9"},
		{"Cloudflare in front of our nginx", "172.18.0.4:5000", true, map[string]string{"X-Real-Ip": "162.158.0.1", "X-Forwarded-For": "203.0.113.7, 162.158.0.1"}, "203.0.113.7"},
		{"Cloudflare recognized automatically", "172.18.0.4:5000", false, map[string]string{"X-Real-Ip": "162.158.0.1", "Cf-Connecting-Ip": "203.0.113.7"}, "203.0.113.7"},
		{"another proxy instead of ours", "10.0.0.2:5000", true, map[string]string{"X-Real-Ip": "203.0.113.7"}, "203.0.113.7"},
		{"IPv4 inside IPv6", "[::ffff:198.51.100.9]:5000", false, nil, "198.51.100.9"},
	} {
		a.settings.Store(&Settings{TrustProxy: c.trust})
		a.proxy.at = time.Now()
		r := &http.Request{RemoteAddr: c.remote, Header: http.Header{}}
		for k, v := range c.head {
			r.Header.Set(k, v)
		}
		if got := a.ClientIP(r); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestTemporaryURL(t *testing.T) {
	for u, want := range map[string]bool{"": true, "http://203.0.113.7": true, "http://203.0.113.7:8080": true, "http://localhost": true, "https://203.0.113.7": false, "http://radio.example.com": false, "https://radio.example.com": false} {
		if temporaryURL(u) != want {
			t.Errorf("%q: want %v", u, want)
		}
	}
}
