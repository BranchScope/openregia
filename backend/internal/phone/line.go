// Package phone answers the calls of a VoIP number. It registers with the provider as a desk phone does, always from the inside
// out: nothing has to be opened in the firewall. The sound stays as the telephone network makes it (G.711): nobody encodes it again.
package phone

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"openregia/internal/guard"
)

// Account is what the provider gives.
type Account struct {
	Server    string // name or address, with the port if it is not the usual one
	Transport string // udp, tcp, tls
	User      string
	Login     string // if it is not the user
	Password  string
}

// State is how the line is doing.
type State struct {
	Up    bool
	Error string // what the provider said
	Code  int    // its number, 0 when it never answered
	Since time.Time
}

// Line is a number that can be called.
type Line struct {
	acc   Account
	allow func(netip.Addr) error
	ring  func(*Call) bool
	tell  func(State)
	log   *slog.Logger

	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	state  State
	calls  map[string]*Call
}

const (
	lasts = 300              // seconds of a registration
	beat  = 20 * time.Second // the way in through a router closes when nothing passes
)

// Open begins to answer. ring is called for each call, and says whether there is room for it. allow refuses the addresses where
// nobody may be sent.
func Open(acc Account, allow func(netip.Addr) error, ring func(*Call) bool, tell func(State)) *Line {
	ctx, cancel := context.WithCancel(context.Background())
	l := &Line{acc: acc, allow: allow, ring: ring, tell: tell, log: slog.With("phone", acc.User), cancel: cancel, done: make(chan struct{}), calls: map[string]*Call{}}
	go func() {
		defer close(l.done)
		for wait := time.Duration(0); ; wait = min(max(2*wait, 5*time.Second), 5*time.Minute) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			was := time.Now()
			err := l.serve(ctx)
			if ctx.Err() != nil {
				return
			}
			var r refusal
			if time.Since(was) > 10*time.Minute {
				wait = 0
			} else if errors.As(err, &r) { // who insists with the wrong password gets locked out
				wait = max(wait, time.Minute)
			}
			l.set(false, err)
		}
	}()
	return l
}

// Close hangs up everything, and tells the provider that nobody answers anymore.
func (l *Line) Close() {
	l.cancel()
	select {
	case <-l.done:
	case <-time.After(5 * time.Second):
	}
}

func (l *Line) State() State { l.mu.Lock(); defer l.mu.Unlock(); return l.state }

// refusal is an answer of the provider that is not a yes.
type refusal struct {
	code   int
	reason string
}

func (r refusal) Error() string { return fmt.Sprintf("%d %s", r.code, r.reason) }

func (l *Line) set(up bool, err error) {
	s := State{Up: up, Since: time.Now()}
	if err != nil {
		s.Error = err.Error()
		var r refusal
		if errors.As(err, &r) {
			s.Code = r.code
		}
	}
	l.mu.Lock()
	same := l.state.Up == s.Up && l.state.Error == s.Error && !l.state.Since.IsZero()
	if !same {
		l.state = s
	}
	l.mu.Unlock()
	if same {
		return
	}
	if up {
		l.log.Info("the phone line works")
	} else {
		l.log.Warn("the phone line does not work", "err", err)
	}
	l.tell(s)
}

// find gives the address of the provider: the one that its name announces for phones, or the plain one.
func (l *Line) find(ctx context.Context) (host string, to netip.AddrPort, err error) {
	host, port := l.acc.Server, 0
	if h, p, e := net.SplitHostPort(host); e == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	host = strings.Trim(host, "[]")
	name := host
	if _, e := netip.ParseAddr(host); e != nil && port == 0 {
		service, proto := "sip", l.acc.Transport
		if proto == "tls" {
			service, proto = "sips", "tcp"
		}
		if _, srv, e := net.DefaultResolver.LookupSRV(ctx, service, proto, host); e == nil && len(srv) > 0 && srv[0].Target != "." {
			name, port = strings.TrimSuffix(srv[0].Target, "."), int(srv[0].Port)
		}
	}
	if port == 0 {
		port = 5060
		if l.acc.Transport == "tls" {
			port = 5061
		}
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
	if err != nil {
		if ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", name); err != nil {
			return host, to, err
		}
	}
	for _, ip := range ips {
		if err = l.allow(ip.Unmap()); err == nil {
			return host, netip.AddrPortFrom(ip.Unmap(), uint16(port)), nil
		}
	}
	return host, to, err
}

func here(to netip.AddrPort) (netip.Addr, error) {
	c, err := net.Dial("udp", to.String()) // nothing leaves: it only asks which of our addresses would be used
	if err != nil {
		return netip.Addr{}, err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}

// serve registers and answers, until the provider stops answering.
func (l *Line) serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	look, done := context.WithTimeout(ctx, 15*time.Second)
	host, to, err := l.find(look)
	done()
	if err != nil {
		return err
	}
	mine, err := here(to)
	if err != nil {
		return err
	}
	quiet := slog.New(slog.DiscardHandler)
	ua, err := sipgo.NewUA(sipgo.WithUserAgent("OpenRegia"), sipgo.WithUserAgentHostname(host),
		sipgo.WithUserAgenTLSConfig(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}),
		sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerLogger(quiet)), sipgo.WithUserAgentTransactionLayerOptions(sip.WithTransactionLayerLogger(quiet)))
	if err != nil {
		return err
	}
	defer ua.Close()
	srv, err := sipgo.NewServer(ua, sipgo.WithServerLogger(quiet))
	if err != nil {
		return err
	}
	opts := []sipgo.ClientOption{sipgo.WithClientNAT(), sipgo.WithClientHostname(mine.String()), sipgo.WithClientLogger(quiet)}
	var sock net.PacketConn
	port := 0
	if l.acc.Transport == "udp" {
		if sock, err = net.ListenPacket("udp", net.JoinHostPort(mine.String(), "0")); err != nil {
			return err
		}
		defer sock.Close()
		port = sock.LocalAddr().(*net.UDPAddr).Port
		at := net.JoinHostPort(mine.String(), strconv.Itoa(port))
		opts = append(opts, sipgo.WithClientPort(port), sipgo.WithClientConnectionAddr(at))
		go func() { _ = srv.ServeUDP(sock) }()
		for range 200 { // the requests have to leave from there too
			if c, _ := srv.TransportLayer().GetConnection("udp", at); c != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	cl, err := sipgo.NewClient(ua, opts...)
	if err != nil {
		return err
	}
	secret := make([]byte, 8)
	_, _ = rand.Read(secret)
	d := &desk{l: l, ctx: ctx, host: host, to: to, mine: mine, secret: hex.EncodeToString(secret), ua: &sipgo.DialogUA{Client: cl, RewriteContact: true}}
	d.contact(mine.String(), port)
	srv.OnInvite(func(r *sip.Request, tx sip.ServerTransaction) {
		defer guard.Catch("phone")
		d.invite(r, tx)
	})
	srv.OnAck(func(r *sip.Request, tx sip.ServerTransaction) {
		if c := l.find1(r); c != nil {
			_ = c.dlg.ReadAck(r, tx)
		}
	})
	srv.OnBye(func(r *sip.Request, tx sip.ServerTransaction) {
		if c := l.find1(r); c != nil {
			_ = c.dlg.ReadBye(r, tx)
			c.end()
			return
		}
		_ = tx.Respond(sip.NewResponseFromRequest(r, 481, "Call Does Not Exist", nil))
	})
	fine := func(r *sip.Request, tx sip.ServerTransaction) {
		_ = tx.Respond(sip.NewResponseFromRequest(r, 200, "OK", nil))
	}
	srv.OnOptions(fine)
	srv.OnInfo(fine)
	srv.OnNotify(fine)
	srv.OnUpdate(func(r *sip.Request, tx sip.ServerTransaction) {
		if c := l.find1(r); c != nil && len(r.Body()) > 0 {
			c.again(r, tx)
			return
		}
		fine(r, tx)
	})
	defer func() {
		l.mu.Lock()
		calls := make([]*Call, 0, len(l.calls))
		for _, c := range l.calls {
			calls = append(calls, c)
		}
		l.mu.Unlock()
		for _, c := range calls {
			c.Hangup()
		}
	}()
	return d.stay(ctx, sock)
}

// desk is a registration in progress.
type desk struct {
	l      *Line
	ctx    context.Context
	host   string
	to     netip.AddrPort
	mine   netip.Addr
	public netip.Addr // how the provider sees us
	secret string     // the name to call: only the provider knows it
	ua     *sipgo.DialogUA
	seq    uint32
	id     string
}

func (d *desk) contact(host string, port int) {
	p := sip.NewParams()
	if d.l.acc.Transport != "udp" {
		p.Add("transport", d.l.acc.Transport)
	}
	d.ua.ContactHDR = sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: d.secret, Host: host, Port: port, UriParams: p}}
}

// register tells the provider where we are, or that we leave.
func (d *desk) register(ctx context.Context, seconds int) (granted int, moved bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	a := d.l.acc
	home := sip.Uri{Scheme: "sip", Host: d.host}
	r := sip.NewRequest(sip.REGISTER, home)
	r.SetTransport(strings.ToUpper(a.Transport))
	r.SetDestination(d.to.String())
	me := sip.Uri{Scheme: "sip", User: a.User, Host: d.host}
	if d.id == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		d.id = hex.EncodeToString(b)
	}
	from := sip.FromHeader{Address: me, Params: sip.NewParams()}
	from.Params.Add("tag", sip.GenerateTagN(12))
	id := sip.CallIDHeader(d.id)
	d.seq++
	r.AppendHeader(&from)
	r.AppendHeader(&sip.ToHeader{Address: me, Params: sip.NewParams()})
	r.AppendHeader(&id)
	r.AppendHeader(&sip.CSeqHeader{SeqNo: d.seq, MethodName: sip.REGISTER})
	c := d.ua.ContactHDR
	r.AppendHeader(c.Clone())
	x := sip.ExpiresHeader(seconds)
	r.AppendHeader(&x)
	res, err := d.ua.Client.Do(ctx, r)
	if err == nil && (res.StatusCode == 401 || res.StatusCode == 407) {
		login := a.Login
		if login == "" {
			login = a.User
		}
		d.seq++
		res, err = d.ua.Client.DoDigestAuth(ctx, r, res, sipgo.DigestAuth{Username: login, Password: a.Password})
	}
	if err != nil {
		return 0, false, err
	}
	if res.StatusCode == 423 && seconds > 0 && seconds < 3600 { // it wants longer ones
		if h := res.GetHeader("Min-Expires"); h != nil {
			if n, e := strconv.Atoi(strings.TrimSpace(h.Value())); e == nil && n > seconds && n <= 7200 {
				return d.register(ctx, n)
			}
		}
	}
	if res.StatusCode != 200 {
		return 0, false, refusal{res.StatusCode, res.Reason}
	}
	granted = seconds
	if h := res.GetHeader("Expires"); h != nil {
		if n, e := strconv.Atoi(strings.TrimSpace(h.Value())); e == nil && n > 0 {
			granted = n
		}
	}
	for _, h := range res.GetHeaders("Contact") {
		if c, ok := h.(*sip.ContactHeader); ok && c.Address.User == d.secret && c.Params != nil {
			if v, ok := c.Params.Get("expires"); ok {
				if n, e := strconv.Atoi(v); e == nil && n > 0 {
					granted = n
				}
			}
		}
	}
	// the answer says from which address we came out of the router: that is the one to call
	if v := res.Via(); v != nil && seconds > 0 {
		at, port := v.Host, v.Port
		if v.Params != nil {
			if x, ok := v.Params.Get("received"); ok && x != "" {
				at = x
			}
			if x, ok := v.Params.Get("rport"); ok && x != "" {
				if n, e := strconv.Atoi(x); e == nil {
					port = n
				}
			}
		}
		if ip, e := netip.ParseAddr(strings.Trim(at, "[]")); e == nil && port > 0 {
			d.public = ip.Unmap()
			if now := d.ua.ContactHDR.Address; now.Host != ip.String() || now.Port != port {
				d.contact(ip.String(), port)
				moved = true
			}
		}
	}
	return granted, moved, nil
}

// stay keeps the registration alive.
func (d *desk) stay(ctx context.Context, sock net.PacketConn) error {
	defer func() {
		bye, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _, _ = d.register(bye, 0)
	}()
	missed := 0
	for {
		granted, moved, err := d.register(ctx, lasts)
		if err == nil && moved {
			granted, _, err = d.register(ctx, lasts)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		next := time.Duration(max(granted, 40)) * time.Second * 8 / 10
		if err != nil {
			var r refusal
			if missed++; missed > 2 || errors.As(err, &r) || !d.l.State().Up {
				return err
			}
			next = 5 * time.Second // perhaps only a packet got lost
		} else {
			missed = 0
			d.l.set(true, nil)
			if sock == nil { // if the connection falls, only a new registration can open it again
				next = min(next, time.Minute)
			}
		}
		t := time.NewTicker(beat)
		end := time.After(next)
	wait:
		for {
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
				if sock != nil {
					_, _ = sock.WriteTo([]byte("\r\n\r\n"), net.UDPAddrFromAddrPort(d.to))
				}
			case <-end:
				break wait
			}
		}
		t.Stop()
	}
}

func (l *Line) find1(r *sip.Request) *Call {
	id := r.CallID()
	if id == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls[id.Value()]
}

// invite is somebody who calls.
func (d *desk) invite(r *sip.Request, tx sip.ServerTransaction) {
	l := d.l
	no := func(code int, why string) { _ = tx.Respond(sip.NewResponseFromRequest(r, code, why, nil)) }
	if c := l.find1(r); c != nil { // the same call, once more: the provider checks that it is alive, or changes something
		c.again(r, tx)
		return
	}
	src, _ := netip.ParseAddrPort(r.Source())
	if u := r.Recipient.User; u != d.secret && u != l.acc.User && src.Addr().Unmap() != d.to.Addr() {
		no(404, "Not Found")
		return
	}
	theirs, err := readSDP(r.Body())
	if err != nil {
		no(488, "Not Acceptable Here")
		return
	}
	if r.CallID() == nil || r.From() == nil {
		no(400, "Bad Request")
		return
	}
	c, err := newCall(l, d, r, theirs)
	if err != nil {
		l.log.Warn("a call cannot be answered", "err", err)
		no(500, "Server Error")
		return
	}
	if c.dlg, err = d.ua.ReadInvite(r, tx); err != nil {
		c.sock.Close()
		no(400, "Bad Request")
		return
	}
	id := r.CallID().Value()
	l.mu.Lock()
	l.calls[id] = c
	l.mu.Unlock()
	c.gone = func() {
		l.mu.Lock()
		delete(l.calls, id)
		l.mu.Unlock()
	}
	if d.ctx.Err() != nil || !l.ring(c) {
		c.end()
		c.gone()
		_ = c.dlg.Respond(486, "Busy Here", nil)
		return
	}
	c.start()
	if err := c.dlg.WriteResponse(c.answer(r, c.dlg.InviteRequest)); err != nil {
		l.log.Info("a call was not picked up", "err", err)
		c.end()
		c.gone()
		return
	}
	c.answered.Store(true)
	select {
	case <-c.over: // they were sent away in the meantime
		c.Hangup()
		c.gone()
	default:
	}
}

// who says the number that calls, and its name if the provider sends one.
func who(r *sip.Request) (number, name string) {
	from := r.From()
	number, name = from.Address.User, from.DisplayName
	if h := r.GetHeader("P-Asserted-Identity"); h != nil {
		v := h.Value()
		if _, rest, ok := strings.Cut(v, "sip:"); ok {
			if u, _, ok := strings.Cut(rest, "@"); ok && u != "" {
				number = u
			}
		} else if _, rest, ok := strings.Cut(v, "tel:"); ok {
			number = strings.TrimRight(rest, ">; ")
		}
	}
	number, _, _ = strings.Cut(number, ";")
	name = strings.Trim(name, "\" ")
	if name == number {
		name = ""
	}
	if low := strings.ToLower(number); low == "" || slices.Contains([]string{"anonymous", "unavailable", "unknown", "restricted"}, low) {
		return "", ""
	}
	return clean(number, 32), clean(name, 60)
}

// clean leaves out what a screen should not show.
func clean(s string, most int) string {
	r := []rune(strings.Map(func(c rune) rune {
		if c < 32 || c == 127 || c >= 0x202a && c <= 0x202e || c >= 0x2066 && c <= 0x2069 {
			return -1
		}
		return c
	}, s))
	return string(r[:min(len(r), most)])
}
