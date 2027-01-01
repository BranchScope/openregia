package phone

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/pion/rtp"

	"openregia/internal/guard"
)

// The two ways the telephone network has to write the sound. Every phone knows one of them, nearly all of them both.
const (
	muLaw = 0
	aLaw  = 8
	tick  = 160 // samples in 20 ms
	still = 90 * time.Second
)

// Call is somebody on the phone.
type Call struct {
	ID     string
	Number string // empty when they hide it
	Name   string

	line *Line
	dlg  *sipgo.DialogServerSession
	sock *net.UDPConn
	law  uint8
	own  string // our side of the agreement
	hear func(*rtp.Packet)
	gone func()
	over chan struct{}
	once sync.Once
	// answered: they have heard that we picked up, and must be told when it ends.
	answered atomic.Bool

	mu   sync.Mutex
	to   netip.AddrPort
	seq  uint16
	ts   uint32
	ssrc uint32
	last time.Time
	src  uint32 // what the desk sends now
	at   uint32
}

type media struct {
	to    netip.AddrPort
	law   uint8
	way   string // sendrecv, sendonly, recvonly, inactive
	event string // the number that means "somebody pressed a key", which has to be repeated
}

// readSDP finds in the offer where the other side wants its sound, and in which form.
func readSDP(b []byte) (m media, err error) {
	bad := errors.New("no sound that can be understood in the call")
	m.way = "sendrecv"
	host := ""
	port := 0
	found := false
	law := -1
	section := ""
	for l := range strings.Lines(string(b)) {
		l = strings.TrimSpace(l)
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		switch k {
		case "m":
			f := strings.Fields(v)
			section = ""
			if len(f) < 4 || f[0] != "audio" || found {
				continue
			}
			if f[2] != "RTP/AVP" {
				return m, bad
			}
			section, found = "audio", true
			p, _, _ := strings.Cut(f[1], "/")
			if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
				return m, bad
			}
			for _, x := range f[3:] {
				if x == "0" || x == "8" {
					law, _ = strconv.Atoi(x)
					break
				}
			}
		case "c":
			if f := strings.Fields(v); len(f) == 3 && (section == "audio" || host == "") {
				host, _, _ = strings.Cut(f[2], "/")
			}
		case "a":
			if section == "" && found {
				continue
			}
			switch v {
			case "sendonly", "recvonly", "inactive", "sendrecv":
				m.way = v
			}
			if x, ok := strings.CutPrefix(v, "rtpmap:"); ok && strings.Contains(x, "telephone-event/8000") {
				if n, _, _ := strings.Cut(x, " "); len(n) <= 3 { // it is said back to them: nothing but a number
					if v, err := strconv.ParseUint(n, 10, 7); err == nil {
						m.event = strconv.Itoa(int(v))
					}
				}
			}
		}
	}
	ip, e := netip.ParseAddr(host)
	if !found || law < 0 || e != nil {
		return m, bad
	}
	m.to, m.law = netip.AddrPortFrom(ip.Unmap(), uint16(port)), uint8(law)
	return m, nil
}

func newCall(l *Line, d *desk, r *sip.Request, theirs media) (*Call, error) {
	sock, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(d.mine, 0)))
	if err != nil {
		return nil, err
	}
	c := &Call{ID: r.CallID().Value(), line: l, sock: sock, law: theirs.law, over: make(chan struct{}), hear: func(*rtp.Packet) {}, to: d.where(theirs.to), gone: func() {}}
	c.Number, c.Name = who(r)
	var b [10]byte
	_, _ = rand.Read(b[:])
	c.ssrc, c.seq, c.ts = binary.BigEndian.Uint32(b[:]), binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint32(b[6:])
	at := d.mine
	if d.public.IsValid() && !d.to.Addr().IsPrivate() {
		at = d.public
	}
	kind := "IP4"
	if at.Is6() {
		kind = "IP6"
	}
	name := map[uint8]string{muLaw: "PCMU", aLaw: "PCMA"}[c.law]
	form := strconv.Itoa(int(c.law))
	key := ""
	if theirs.event != "" {
		key = fmt.Sprintf("a=rtpmap:%[1]s telephone-event/8000\r\na=fmtp:%[1]s 0-15\r\n", theirs.event)
		form += " " + theirs.event
	}
	c.own = fmt.Sprintf("v=0\r\no=OpenRegia %[1]d %[1]d IN %[2]s %[3]s\r\ns=OpenRegia\r\nc=IN %[2]s %[3]s\r\nt=0 0\r\nm=audio %[4]d RTP/AVP %[5]s\r\na=rtpmap:%[6]d %[7]s/8000\r\n%[8]sa=ptime:20\r\na=%%s\r\n",
		time.Now().Unix(), kind, at, sock.LocalAddr().(*net.UDPAddr).Port, form, c.law, name, key)
	return c, nil
}

// where is the address the sound goes to: never one that is off limits, whatever the offer says.
func (d *desk) where(to netip.AddrPort) netip.AddrPort {
	if d.l.allow(to.Addr()) != nil {
		return netip.AddrPortFrom(d.to.Addr(), to.Port())
	}
	return to
}

var other = map[string]string{"sendonly": "recvonly", "recvonly": "sendonly", "inactive": "inactive"}

// answer accepts an offer.
func (c *Call) answer(r, base *sip.Request) *sip.Response {
	way := "sendrecv"
	if m, err := readSDP(r.Body()); err == nil && other[m.way] != "" {
		way = other[m.way]
	}
	return sip.NewSDPResponseFromRequest(base, []byte(fmt.Sprintf(c.own, way)))
}

// again answers to a new offer for the same call.
func (c *Call) again(r *sip.Request, tx sip.ServerTransaction) {
	if len(r.Body()) > 0 {
		m, err := readSDP(r.Body())
		if err != nil {
			_ = tx.Respond(sip.NewResponseFromRequest(r, 488, "Not Acceptable Here", nil))
			return
		}
		if c.line.allow(m.to.Addr()) == nil {
			c.mu.Lock()
			c.to = m.to
			c.mu.Unlock()
		}
	}
	res := c.answer(r, r)
	res.AppendHeader(sip.HeaderClone(c.dlg.InviteResponse.Contact()))
	_ = tx.Respond(res)
}

// Hear receives the voice of who is on the phone. It has to be set before ring says yes.
func (c *Call) Hear(f func(*rtp.Packet)) { c.hear = f }

// Done tells when the call is over.
func (c *Call) Done() <-chan struct{} { return c.over }

func (c *Call) end() {
	c.once.Do(func() {
		close(c.over)
		c.sock.Close()
		if c.answered.Load() { // before that, the last word of the other side has still to find us: see invite
			c.gone()
		}
	})
}

// Hangup ends the call from here.
func (c *Call) Hangup() {
	c.end()
	if c.answered.Load() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.dlg.Bye(ctx)
	}
}

func (c *Call) start() {
	go c.read()
	go func() { // until the desk sends something, silence: it opens the way back through the router, and the other side knows where we are
		t := time.NewTicker(20 * time.Millisecond)
		defer t.Stop()
		quiet := make([]byte, tick)
		for i := range quiet {
			quiet[i] = map[uint8]byte{muLaw: 0xff, aLaw: 0xd5}[c.law]
		}
		for {
			select {
			case <-c.over:
				return
			case <-t.C:
				c.mu.Lock()
				if time.Since(c.last) > 60*time.Millisecond {
					c.src = 0
					c.put(quiet, tick)
				}
				c.mu.Unlock()
			}
		}
	}()
}

// put sends a piece of sound. With mu held.
func (c *Call) put(b []byte, step uint32) {
	c.seq++
	c.ts += step
	p := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: c.law, SequenceNumber: c.seq, Timestamp: c.ts, SSRC: c.ssrc}, Payload: b}
	if out, err := p.Marshal(); err == nil {
		_, _ = c.sock.WriteToUDPAddrPort(out, c.to)
	}
	if step > 0 {
		c.last = time.Now().Add(-20 * time.Millisecond)
	}
}

// Say sends to the phone what the desk mixed for it.
func (c *Call) Say(p *rtp.Packet) {
	if len(p.Payload) == 0 {
		return
	}
	b := p.Payload
	if p.PayloadType != c.law { // the browser and the phone chose two different ones
		b = make([]byte, len(p.Payload))
		t := &toA
		if c.law == muLaw {
			t = &toMu
		}
		for i, x := range p.Payload {
			b[i] = t[x]
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	step := uint32(len(b))
	if c.src == p.SSRC {
		if d := p.Timestamp - c.at; d > 0 && d < 8000 { // what got lost leaves a hole of the right length
			step = d
		} else if d == 0 || d > 1<<31 {
			return // an old one
		}
	}
	c.src, c.at = p.SSRC, p.Timestamp
	c.put(b, step)
	c.last = time.Now()
}

func (c *Call) read() {
	defer guard.Catch("phone")
	b := make([]byte, 1600)
	heard := time.Now()
	from := netip.AddrPort{}
	for {
		_ = c.sock.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, src, err := c.sock.ReadFromUDPAddrPort(b)
		if err != nil {
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				if time.Since(heard) > still {
					c.line.log.Info("a call has been silent for too long")
					c.Hangup()
					return
				}
				continue
			}
			c.end()
			return
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		var p rtp.Packet
		if p.Unmarshal(b[:n]) != nil || p.Version != 2 {
			continue
		}
		if from != src {
			if from.IsValid() && time.Since(heard) < 2*time.Second { // somebody else tries to get in
				continue
			}
			from = src
			c.mu.Lock()
			c.to = src // it answers from where it hears: routers want so
			c.mu.Unlock()
		}
		heard = time.Now()
		if p.PayloadType != muLaw && p.PayloadType != aLaw || len(p.Payload) == 0 {
			continue
		}
		p.Payload = append([]byte(nil), p.Payload...)
		c.hear(&p)
	}
}

// ---------------------------------------------------------------- from one form to the other

var toA, toMu [256]byte

func init() {
	for i := range 256 {
		toA[i] = writeA(readMu(byte(i)))
		toMu[i] = writeMu(readA(byte(i)))
	}
}

func readMu(b byte) int {
	b = ^b
	v := (int(b&0x0f)<<3 + 0x84) << (b >> 4 & 7)
	if v -= 0x84; b&0x80 != 0 {
		return -v
	}
	return v
}

func readA(b byte) int {
	b ^= 0x55
	v := int(b&0x0f)<<4 + 8
	if e := b >> 4 & 7; e > 0 {
		v = (v + 0x100) << (e - 1)
	}
	if b&0x80 == 0 {
		return -v
	}
	return v
}

func writeMu(v int) byte {
	s := byte(0)
	if v < 0 {
		v, s = -v, 0x80
	}
	v = min(v, 32635) + 0x84
	e := 7
	for m := 0x4000; e > 0 && v&m == 0; m >>= 1 {
		e--
	}
	return ^(s | byte(e<<4) | byte(v>>(e+3)&0x0f))
}

func writeA(v int) byte {
	s := byte(0x80)
	if v < 0 {
		v, s = -v-1, 0
	}
	v = min(max(v, 0), 32767)
	e := 7
	for m := 0x4000; e > 0 && v&m == 0; m >>= 1 {
		e--
	}
	b := byte(v >> 4 & 0x0f)
	if e > 0 {
		b = byte(v >> (e + 3) & 0x0f)
	}
	return (s | byte(e<<4) | b) ^ 0x55
}
