// Package gate lets one port serve several kinds of traffic: who calls says what it is with the first bytes.
package gate

import (
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// UDP is a port shared by the browsers (WebRTC) and the programs that send SRT. Whoever reads from it gets the packets of
// the browsers. Those of SRT go to a server inside this computer, one line for each sender.
type UDP struct {
	*net.UDPConn
	srt func() string // starts the server of SRT, if it is not there yet, and says where it is

	mu    sync.Mutex
	peers map[netip.AddrPort]*peer
}

type peer struct {
	in         *net.UDPConn
	born, last time.Time
	inside     atomic.Bool // the server took them in
}

const (
	peerQuiet = 30 * time.Second
	mostPeers = 64
)

// Listen opens the port. srt is called when the first program of that kind arrives.
func Listen(addr string, srt func() string) (*UDP, error) {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	c, err := net.ListenUDP("udp", a)
	if err != nil {
		return nil, err
	}
	_, _ = c.SetReadBuffer(4<<20), c.SetWriteBuffer(4<<20)
	u := &UDP{UDPConn: c, srt: srt, peers: map[netip.AddrPort]*peer{}}
	go u.sweep()
	return u, nil
}

// ReadFrom returns the next packet of a browser.
func (u *UDP) ReadFrom(p []byte) (int, net.Addr, error) {
	n, from, err := u.ReadFromUDPAddrPort(p)
	return n, net.UDPAddrFromAddrPort(from), err
}

func (u *UDP) ReadFromUDPAddrPort(p []byte) (int, netip.AddrPort, error) {
	for {
		n, from, err := u.UDPConn.ReadFromUDPAddrPort(p)
		if err != nil {
			return n, from, err
		}
		if !u.pass(p[:n], from) {
			return n, netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), nil
		}
	}
}

func (u *UDP) ReadFromAddrPort(p []byte) (int, netip.AddrPort, error) {
	return u.ReadFromUDPAddrPort(p)
}
func (u *UDP) WriteToAddrPort(p []byte, to netip.AddrPort) (int, error) {
	return u.WriteToUDPAddrPort(p, to)
}

// Knock tells whether a packet is the first of an SRT connection: a control packet of the kind "handshake".
func Knock(b []byte) bool { return len(b) >= 64 && binary.BigEndian.Uint32(b) == 0x80000000 }

// pass gives the packets of SRT to their server.
func (u *UDP) pass(b []byte, from netip.AddrPort) bool {
	u.mu.Lock()
	x := u.peers[from]
	if x == nil && Knock(b) && u.room() {
		if a, err := net.ResolveUDPAddr("udp", u.srt()); err == nil {
			if in, err := net.DialUDP("udp", nil, a); err == nil {
				_, _ = in.SetReadBuffer(1<<20), in.SetWriteBuffer(4<<20)
				x = &peer{in: in, born: time.Now()}
				u.peers[from] = x
				go u.back(x, from)
			}
		}
	}
	if x != nil {
		x.last = time.Now()
	}
	u.mu.Unlock()
	if x == nil {
		return false
	}
	_, _ = x.in.Write(b)
	return true
}

// room tells whether one more can come in. When the places are over, who knocked first and never got in leaves theirs: anybody can
// knock, and from any address. With mu held.
func (u *UDP) room() bool {
	if len(u.peers) < mostPeers {
		return true
	}
	var old netip.AddrPort
	for k, x := range u.peers {
		if !x.inside.Load() && (!old.IsValid() || x.born.Before(u.peers[old].born)) {
			old = k
		}
	}
	if !old.IsValid() {
		return false
	}
	u.peers[old].in.Close()
	delete(u.peers, old)
	return true
}

// back takes the answers of the SRT server to who is outside.
func (u *UDP) back(x *peer, to netip.AddrPort) {
	b := make([]byte, 2048)
	for {
		n, err := x.in.Read(b)
		if err != nil {
			return
		}
		if n > 1 && b[0] == 0x80 && b[1] != 0 { // it says more than its name only to who is in, or is leaving
			x.inside.Store(b[1] != 5)
		}
		_, _ = u.WriteToUDPAddrPort(b[:n], to)
	}
}

func (u *UDP) sweep() {
	for range time.Tick(peerQuiet / 3) {
		u.mu.Lock()
		for k, x := range u.peers {
			if time.Since(x.last) > peerQuiet {
				x.in.Close()
				delete(u.peers, k)
			}
		}
		u.mu.Unlock()
	}
}

// Queue is a listener whose connections were accepted somewhere else.
type Queue struct {
	addr net.Addr
	ch   chan net.Conn
	once sync.Once
	done chan struct{}
}

func NewQueue(addr net.Addr) *Queue {
	return &Queue{addr: addr, ch: make(chan net.Conn, 16), done: make(chan struct{})}
}

func (q *Queue) Put(c net.Conn) {
	select {
	case q.ch <- c:
	default:
		c.Close()
	}
}

func (q *Queue) Accept() (net.Conn, error) {
	select {
	case c := <-q.ch:
		return c, nil
	case <-q.done:
		return nil, net.ErrClosed
	}
}

func (q *Queue) Close() error   { q.once.Do(func() { close(q.done) }); return nil }
func (q *Queue) Addr() net.Addr { return q.addr }
