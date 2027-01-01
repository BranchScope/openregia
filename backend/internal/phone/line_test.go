package phone

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
	"github.com/pion/rtp"
)

// provider is the smallest telephone company.
type provider struct {
	addr  string
	ua    *sipgo.UserAgent
	cl    *sipgo.Client
	mu    sync.Mutex
	at    *sip.ContactHeader
	src   string
	asked int
	left  bool
	bye   chan struct{}
}

func (p *provider) where() (*sip.ContactHeader, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at, p.src
}

func company(t *testing.T, network string) *provider {
	t.Helper()
	p := &provider{bye: make(chan struct{}, 9)}
	p.ua, _ = sipgo.NewUA(sipgo.WithUserAgent("company"))
	t.Cleanup(func() { p.ua.Close() })
	srv, _ := sipgo.NewServer(p.ua)
	chal := digest.Challenge{Realm: "phones", Nonce: "n0nce", Algorithm: "MD5"}
	srv.OnRegister(func(r *sip.Request, tx sip.ServerTransaction) {
		h := r.GetHeader("Authorization")
		good := false
		if h != nil {
			c, err := digest.ParseCredentials(h.Value())
			want, err2 := digest.Digest(&chal, digest.Options{Method: "REGISTER", URI: c.URI, Username: "radio", Password: "right"})
			good = err == nil && err2 == nil && c.Response == want.Response
		}
		p.mu.Lock()
		p.asked++
		n := p.asked
		p.mu.Unlock()
		switch {
		case h == nil:
			res := sip.NewResponseFromRequest(r, 401, "Unauthorized", nil)
			res.AppendHeader(sip.NewHeader("WWW-Authenticate", chal.String()))
			_ = tx.Respond(res)
		case !good:
			_ = tx.Respond(sip.NewResponseFromRequest(r, 403, "Forbidden", nil))
		default:
			p.mu.Lock()
			p.at, p.src, p.left = r.Contact(), r.Source(), r.GetHeader("Expires").Value() == "0"
			p.mu.Unlock()
			res := sip.NewResponseFromRequest(r, 200, "OK", nil)
			res.AppendHeader(r.Contact().Clone())
			res.AppendHeader(sip.NewHeader("Expires", "120"))
			_ = tx.Respond(res)
		}
		_ = n
	})
	srv.OnBye(func(r *sip.Request, tx sip.ServerTransaction) {
		_ = tx.Respond(sip.NewResponseFromRequest(r, 200, "OK", nil))
		p.bye <- struct{}{}
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if network == "udp" {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p.addr = c.LocalAddr().String()
		go func() { _ = srv.ServeUDP(c) }()
		p.cl, _ = sipgo.NewClient(p.ua, sipgo.WithClientAddr(p.addr), sipgo.WithClientConnectionAddr(p.addr))
	} else {
		c, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p.addr = c.Addr().String()
		go func() { _ = srv.ServeTCP(c) }()
		p.cl, _ = sipgo.NewClient(p.ua, sipgo.WithClientHostname("127.0.0.1"))
	}
	_ = ctx
	return p
}

func soon(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 500 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func offer(port int, forms string) []byte {
	return []byte(fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP %s\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:101 telephone-event/8000\r\na=sendrecv\r\n", port, forms))
}

// call rings the number, as the company does when somebody dials it.
func (p *provider) call(t *testing.T, network, forms string) (*sipgo.DialogClientSession, *net.UDPConn, error) {
	t.Helper()
	at, src := p.where()
	sock, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sock.Close() })
	h, _, _ := net.SplitHostPort(p.addr)
	port, _ := strconv.Atoi(p.addr[len(h)+1:])
	ua := sipgo.DialogUA{Client: p.cl, ContactHDR: sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "company", Host: h, Port: port}}}
	r := sip.NewRequest(sip.INVITE, at.Address)
	r.SetTransport(map[string]string{"udp": "UDP", "tcp": "TCP"}[network])
	r.SetDestination(src)
	from := sip.FromHeader{DisplayName: "Marta", Address: sip.Uri{Scheme: "sip", User: "+390101234567", Host: "phones"}, Params: sip.NewParams()}
	from.Params.Add("tag", "abc")
	r.AppendHeader(&from)
	r.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	r.SetBody(offer(sock.LocalAddr().(*net.UDPAddr).Port, forms))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d, err := ua.WriteInvite(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.WaitAnswer(ctx, sipgo.AnswerOptions{}); err != nil {
		return nil, sock, err
	}
	return d, sock, d.Ack(ctx)
}

func TestCall(t *testing.T) {
	slog.SetLogLoggerLevel(slog.LevelError)
	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			p := company(t, network)
			calls := make(chan *Call, 9)
			heard := make(chan *rtp.Packet, 999)
			var full atomic.Bool
			l := Open(Account{Server: p.addr, Transport: network, User: "radio", Password: "right"}, func(netip.Addr) error { return nil }, func(c *Call) bool {
				if full.Load() {
					return false
				}
				c.Hear(func(p *rtp.Packet) {
					select {
					case heard <- p:
					default:
					}
				})
				calls <- c
				return true
			}, func(State) {})
			defer l.Close()
			soon(t, "it does not register", func() bool { return l.State().Up })

			d, sock, err := p.call(t, network, "8 101")
			if err != nil {
				t.Fatal(err)
			}
			c := <-calls
			if c.Number != "+390101234567" || c.Name != "Marta" {
				t.Errorf("who calls: %q %q", c.Number, c.Name)
			}
			m, err := readSDP(d.InviteResponse.Body())
			if err != nil || m.law != aLaw || m.way != "sendrecv" {
				t.Fatalf("the answer: %+v %v\n%s", m, err, d.InviteResponse.Body())
			}
			// silence comes at once, to open the way
			b := make([]byte, 2000)
			_ = sock.SetReadDeadline(time.Now().Add(2 * time.Second))
			n, _, err := sock.ReadFrom(b)
			var got rtp.Packet
			if err != nil || got.Unmarshal(b[:n]) != nil || got.PayloadType != aLaw || got.Payload[0] != 0xd5 {
				t.Fatalf("no silence: %v %+v", err, got.Header)
			}
			voice := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: aLaw, SequenceNumber: 7, Timestamp: 160, SSRC: 5}, Payload: []byte{1, 2, 3}}
			raw, _ := voice.Marshal()
			_, _ = sock.WriteToUDPAddrPort(raw, m.to)
			if x := <-heard; x.PayloadType != aLaw || string(x.Payload) != "\x01\x02\x03" {
				t.Errorf("their voice: %+v", x)
			}
			// what the desk says, in the other form: it has to be changed
			for i := range 5 {
				c.Say(&rtp.Packet{Header: rtp.Header{PayloadType: muLaw, SSRC: 9, Timestamp: uint32(1000 + 160*i)}, Payload: []byte{0x80, 0x00}})
			}
			soon(t, "the desk is not heard", func() bool {
				n, _, err := sock.ReadFrom(b)
				return err == nil && got.Unmarshal(b[:n]) == nil && got.PayloadType == aLaw && len(got.Payload) == 2 && got.Payload[0] == toA[0x80]
			})
			// they hang up
			if err := d.Bye(context.Background()); err != nil {
				t.Error("their goodbye:", err)
			}
			select {
			case <-c.Done():
			case <-time.After(2 * time.Second):
				t.Error("it goes on after they hung up")
			}
			// we hang up
			if _, _, err = p.call(t, network, "0 8"); err != nil {
				t.Fatal(err)
			}
			c = <-calls
			if c.law != muLaw {
				t.Error("the first form they like is not used")
			}
			c.Hangup()
			select {
			case <-p.bye:
			case <-time.After(3 * time.Second):
				t.Error("they do not know that we hung up")
			}
			full.Store(true)
			if _, _, err = p.call(t, network, "0 8"); err == nil {
				t.Error("a call is answered with nobody in the studio")
			}
			if _, _, err = p.call(t, network, "9 18"); err == nil {
				t.Error("a sound nobody understands is accepted")
			}
			l.mu.Lock()
			if len(l.calls) != 0 {
				t.Error("calls left behind", len(l.calls))
			}
			l.mu.Unlock()
			l.Close()
			p.mu.Lock()
			defer p.mu.Unlock()
			if !p.left {
				t.Error("it goes away without a word")
			}
		})
	}
}

func TestRefused(t *testing.T) {
	p := company(t, "udp")
	l := Open(Account{Server: p.addr, Transport: "udp", User: "radio", Password: "wrong"}, func(netip.Addr) error { return nil }, func(*Call) bool { return false }, func(State) {})
	defer l.Close()
	soon(t, "it does not say that the password is wrong", func() bool { return l.State().Code == 403 })
	o := Open(Account{Server: p.addr, Transport: "udp", User: "radio", Password: "right"}, func(netip.Addr) error { return context.Canceled }, func(*Call) bool { return false }, func(State) {})
	defer o.Close()
	soon(t, "it goes where it may not", func() bool { return o.State().Error != "" && !o.State().Up })
}

func TestForms(t *testing.T) {
	for b, want := range map[byte]int{0x00: -32124, 0x80: 32124, 0xff: 0, 0xef: 132} {
		if v := readMu(b); v != want {
			t.Errorf("mu-law %x: %d, not %d", b, v, want)
		}
	}
	for b, want := range map[byte]int{0x2a: -32256, 0xaa: 32256, 0xd5: 8, 0x55: -8} {
		if v := readA(b); v != want {
			t.Errorf("A-law %x: %d, not %d", b, v, want)
		}
	}
	for i := range 256 {
		if b := byte(i); writeA(readA(b)) != b || writeMu(readMu(b)) != b && b != 0x7f {
			t.Errorf("%x changes: %x %x", b, writeA(readA(b)), writeMu(readMu(b)))
		}
	}
}

func TestSDP(t *testing.T) {
	for _, x := range []struct {
		in  string
		law int
	}{
		{"v=0\r\nc=IN IP4 1.2.3.4\r\nm=audio 4000 RTP/AVP 18 8 0\r\n", 8},
		{"v=0\nc=IN IP4 1.2.3.4\nm=video 5000 RTP/AVP 96\nm=audio 4000/2 RTP/AVP 0\nc=IN IP4 5.6.7.8/127\na=sendonly\n", 0},
		{"v=0\r\nc=IN IP4 1.2.3.4\r\nm=audio 4000 RTP/SAVP 8\r\n", -1},
		{"v=0\r\nm=audio 4000 RTP/AVP 8\r\n", -1},
		{"m=audio 99999 RTP/AVP 8\r\nc=IN IP4 1.2.3.4\r\n", -1},
		{"", -1}, {"m=audio", -1}, {"c=IN IP4\r\nm=audio 1 RTP/AVP 0", -1},
	} {
		m, err := readSDP([]byte(x.in))
		if (err == nil) != (x.law >= 0) || err == nil && int(m.law) != x.law {
			t.Errorf("%q: %+v %v", x.in, m, err)
		}
	}
	if m, _ := readSDP([]byte("v=0\nc=IN IP4 1.2.3.4\nm=audio 4000 RTP/AVP 0\nc=IN IP4 5.6.7.8\na=sendonly\n")); m.to.String() != "5.6.7.8:4000" || m.way != "sendonly" {
		t.Errorf("%+v", m)
	}
}

func TestEventIsANumber(t *testing.T) {
	for x, want := range map[string]string{"101": "101", "96": "96", "%s": "", "%1000000s": "", "999": "", "-1": "", "": ""} {
		m, err := readSDP([]byte("v=0\r\nc=IN IP4 10.0.0.1\r\nm=audio 4000 RTP/AVP 8 " + x + "\r\na=rtpmap:" + x + " telephone-event/8000\r\n"))
		if err != nil || m.event != want {
			t.Errorf("%q: %q %v", x, m.event, err)
		}
	}
}
