package core

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	a := &App{appState: &appState{Cfg: Config{Proxy: "nginx"}}}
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
		{"another proxy that adds itself after what the visitor wrote", "10.0.0.2:5000", true, map[string]string{"X-Real-Ip": "9.9.9.9", "X-Forwarded-For": "1.1.1.1, 203.0.113.7"}, "203.0.113.7"},
		{"two proxies, and a fake address", "172.18.0.4:5000", true, map[string]string{"X-Real-Ip": "10.0.0.9", "X-Forwarded-For": "1.1.1.1, 203.0.113.7, 10.0.0.9"}, "203.0.113.7"},
		{"Cloudflare, another proxy and ours", "172.18.0.4:5000", true, map[string]string{"X-Real-Ip": "10.0.0.9", "X-Forwarded-For": "1.1.1.1, 203.0.113.7, 162.158.0.1, 10.0.0.9"}, "203.0.113.7"},
		{"everyone at home", "172.18.0.4:5000", true, map[string]string{"X-Real-Ip": "10.0.0.9", "X-Forwarded-For": "192.168.1.20, 10.0.0.9"}, "192.168.1.20"},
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

func TestLimiter(t *testing.T) {
	var l Limiter
	for i := range 4 {
		if l.Allow("a", 3, time.Minute) != (i < 3) {
			t.Error("attempt", i)
		}
	}
	if !l.Allow("b", 3, time.Minute) {
		t.Error("somebody else")
	}
	if l.Reset("a"); !l.Allow("a", 3, time.Minute) {
		t.Error("after starting over")
	}
	for i := range 20001 {
		l.Allow(strconv.Itoa(i), 1, time.Nanosecond)
	}
	l.swept = time.Time{}
	if l.Allow("c", 1, time.Minute); len(l.hits) > 10 { // a, b, c and whoever came in the same instant
		t.Error("old attempts are still there:", len(l.hits))
	}
}

func TestNetOf(t *testing.T) {
	for ip, want := range map[string]string{"203.0.113.7": "203.0.113.7", "::ffff:203.0.113.7": "203.0.113.7", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "x": "x"} {
		if n := NetOf(ip); n != want {
			t.Errorf("%s: %s", ip, n)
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
