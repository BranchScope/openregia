// Package visitor works out who is really asking, when there are proxies in between.
package visitor

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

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

// Heads are the headers in which a proxy writes who called it.
var Heads = []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"}

// Inside tells whether an address belongs to this computer or to its network.
func Inside(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && (a.Unmap().IsPrivate() || a.Unmap().IsLoopback() || a.IsLinkLocalUnicast())
}

// Near tells whether an address belongs to this computer, to its network or to Cloudflare: the places a proxy can be in.
func Near(ip string) bool { return Inside(ip) || fromCloudflare(ip) }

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
		if !Near(ip.String()) {
			return ip.Unmap().String()
		}
	}
	return last // everyone is on the same network
}

// IP works out the visitor's address. Headers count only if written by the nginx installed together, which is ours, or if the
// administrator declared another proxy in front, which is theirs.
// Cloudflare is recognized by itself: whoever calls from its networks tells the truth about who is behind.
func IP(r *http.Request, ours, theirs bool) string {
	var heads []string
	switch {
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
