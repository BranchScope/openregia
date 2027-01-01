package rtc

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// A road carries data from a browser, by the network that we let it use. A page cannot choose the network of a request, but for a
// connection of this kind the browser tries each one it has: whoever does not answer to what comes from the first network leaves it
// only the second. So two roads of the same page go by two networks, if it has two.

// Road is one of them.
type Road struct {
	pc    *webrtc.PeerConnection
	out   atomic.Pointer[webrtc.DataChannel]
	heard atomic.Int64
	leave func()
}

const (
	roadQuiet = 4 * time.Second // a browser that is there says something four times a second
	roadMost  = 64 << 10
)

// sieve drops the calls of the browsers that should come by another network.
type sieve struct {
	net.PacketConn
	some atomic.Int32
	mu   sync.RWMutex
	not  map[string]func(netip.Addr) bool // by the name of the connection, as STUN has it
}

func (v *sieve) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, from, err := v.PacketConn.ReadFrom(p)
		if err != nil || v.some.Load() == 0 || !v.refuses(p[:n], from) {
			return n, from, err
		}
	}
}

func (v *sieve) refuses(p []byte, from net.Addr) bool {
	if !stun.IsMessage(p) {
		return false
	}
	m := &stun.Message{Raw: p}
	if m.Decode() != nil || m.Type != stun.BindingRequest {
		return false
	}
	name, err := m.Get(stun.AttrUsername)
	if err != nil {
		return false
	}
	own, _, _ := strings.Cut(string(name), ":")
	v.mu.RLock()
	not := v.not[own]
	v.mu.RUnlock()
	a, ok := from.(*net.UDPAddr)
	return not != nil && ok && not(a.AddrPort().Addr().Unmap())
}

func (v *sieve) set(name string, not func(netip.Addr) bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if not == nil {
		delete(v.not, name)
	} else {
		if v.not == nil {
			v.not = map[string]func(netip.Addr) bool{}
		}
		v.not[name] = not
	}
	v.some.Store(int32(len(v.not)))
}

// Road opens one. not says from which addresses it must not come, and is asked for as long as it lasts. over is called once.
func (s *Server) Road(offer string, where []string, not func(netip.Addr) bool, hear func(r *Road, text bool, b []byte), over func(*Road)) (*Road, string, error) {
	pc, err := s.room.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, "", err
	}
	r := &Road{pc: pc}
	name := ""
	var once sync.Once
	r.leave = func() {
		once.Do(func() {
			go func() {
				_ = pc.Close()
				s.sieve.set(name, nil)
				over(r)
			}()
		})
	}
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			r.leave()
		}
	})
	pc.OnDataChannel(func(d *webrtc.DataChannel) {
		d.OnOpen(func() {
			r.heard.Store(time.Now().UnixNano())
			r.out.Store(d)
		})
		d.OnMessage(func(m webrtc.DataChannelMessage) {
			r.heard.Store(time.Now().UnixNano())
			if len(m.Data) <= roadMost {
				hear(r, m.IsString, m.Data)
			}
		})
		d.OnClose(r.leave)
	})
	answer, err := s.Answer(pc, offer, where)
	if err != nil {
		_ = pc.Close()
		return nil, "", err
	}
	var udp []string // one that falls back to TCP would take the network of the page again
	for _, l := range strings.Split(answer, "\r\n") {
		if v, ok := strings.CutPrefix(l, "a=ice-ufrag:"); ok {
			name = v
		}
		if !strings.HasPrefix(l, "a=candidate:") || !strings.Contains(l, " tcp ") {
			udp = append(udp, l)
		}
	}
	if name == "" {
		_ = pc.Close()
		return nil, "", errors.New("a connection without a name")
	}
	s.sieve.set(name, not)
	time.AfterFunc(15*time.Second, func() {
		if r.out.Load() == nil {
			r.leave()
		}
	})
	return r, strings.Join(udp, "\r\n"), nil
}

// From is the address it comes from now. Not valid: nothing comes.
func (r *Road) From() (a netip.Addr) {
	if r.out.Load() == nil || time.Since(time.Unix(0, r.heard.Load())) > roadQuiet {
		return
	}
	if p, err := r.pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair(); err == nil && p != nil && p.Remote != nil {
		a, _ = netip.ParseAddr(p.Remote.Address)
	}
	return a.Unmap()
}

// Say writes to the browser.
func (r *Road) Say(b []byte) {
	if d := r.out.Load(); d != nil && d.BufferedAmount() < 1<<16 {
		_ = d.SendText(string(b))
	}
}

// Leave closes it.
func (r *Road) Leave() { r.leave() }
