package onpaper

import (
	"net/netip"
	"net/url"
	"strings"
)

// Open tells whether an address can be read by anybody: without a user, without anything after the question mark, without a part that
// looks like a key, and not inside somebody's network.
func Open(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	if Inside(h) {
		return false
	}
	for p := range strings.SplitSeq(u.Path, "/") {
		if likeKey(p) {
			return false
		}
	}
	return true
}

// Inside tells whether a name only means something inside a network.
func Inside(host string) bool {
	for _, end := range []string{".local", ".lan", ".internal", ".home", ".localhost", ".home.arpa"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return !strings.Contains(host, ".")
}

// likeKey tells whether a word looks made by chance: long, with letters and digits mixed together.
func likeKey(s string) bool {
	if len(s) < 20 {
		return false
	}
	turns, was := 0, 0
	for _, r := range s {
		is := 0
		switch {
		case r >= '0' && r <= '9':
			is = 1
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			is = 2
		case r != '-' && r != '_':
			return false
		}
		if is != 0 && is != was {
			turns, was = turns+1, is
		}
	}
	return turns > 4
}
