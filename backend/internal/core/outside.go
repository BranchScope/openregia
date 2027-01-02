package core

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"openregia/internal/i18n"
)

// The addresses people write in the settings of a station (integrations, relays, remote lists) are called from here, where
// doors are open that nobody outside sees: the audio engines and, at many providers, a service that hands out the keys of
// the server. Those are refused, even when a name or a redirect leads there. The local network isn't: many keep a server in it.

func offLimits(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.Is4() && (ip.As4()[0] == 0 || ip.As4() == [4]byte{255, 255, 255, 255}) ||
		ip == netip.MustParseAddr("fd00:ec2::254") // where Amazon keeps those keys
}

// openDoor tells whether a port of this computer is one that everyone can reach anyway: a station can take the stream of another.
func (a *App) openDoor(port string) bool {
	for _, l := range []string{a.Cfg.HTTPAddr, a.Cfg.HTTPSAddr, a.Cfg.StreamAddr} {
		if _, p, err := net.SplitHostPort(l); err == nil && p == port {
			return true
		}
	}
	return false
}

func (a *App) allowed(ip netip.Addr, port string) error {
	if offLimits(ip) && !(ip.Unmap().IsLoopback() && a.openDoor(port)) {
		return i18n.Err("this_address_leads_inside_the_server")
	}
	return nil
}

// outDialer only goes where it may. The check is on the address in use, not on the one written.
func (a *App) outDialer() *net.Dialer {
	return &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		to, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		_, port, _ := net.SplitHostPort(address)
		return a.allowed(to.Addr().WithZone(""), port)
	}}
}

// outside makes a client that goes through it.
func (a *App) outside(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: a.outDialer().DialContext, ForceAttemptHTTP2: true, MaxIdleConns: 50, IdleConnTimeout: 90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second, ExpectContinueTimeout: time.Second}}
}

// CheckAddress does the same for the addresses other programs will call (the audio engine, ffmpeg): when they are saved,
// and when they are used. A name that isn't found is accepted: that server may be off.
func (a *App) CheckAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return i18n.Err("invalid_address")
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443", "rtmp": "1935", "rtmps": "443"}[u.Scheme]
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return a.allowed(ip.WithZone(""), port)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	l, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	for _, ip := range l {
		if err := a.allowed(ip.WithZone(""), port); err != nil {
			return err
		}
	}
	return nil
}
