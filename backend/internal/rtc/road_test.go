package rtc

import (
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
)

// Two browsers' worth of networks are two addresses of this computer.
func TestRoad(t *testing.T) {
	udp, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(udp, tcp, strconv.Itoa(udp.LocalAddr().(*net.UDPAddr).Port), "")
	if err != nil {
		t.Fatal(err)
	}
	type end struct {
		road  *Road
		pc    *webrtc.PeerConnection
		open  chan struct{}
		heard atomic.Int32
		over  chan struct{}
	}
	dial := func(from string, not func(netip.Addr) bool) *end {
		t.Helper()
		c, err := net.ListenPacket("udp4", from+":0")
		if err != nil {
			t.Skip("this computer has only one address of its own:", err)
		}
		t.Cleanup(func() { c.Close() })
		se := webrtc.SettingEngine{}
		se.SetICEUDPMux(ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: c}))
		se.SetIncludeLoopbackCandidate(true)
		se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
		e := &end{open: make(chan struct{}), over: make(chan struct{})}
		if e.pc, err = webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.pc.Close() })
		d, _ := e.pc.CreateDataChannel("road", nil)
		d.OnOpen(func() { _ = d.Send([]byte("piece")); close(e.open) })
		o, _ := e.pc.CreateOffer(nil)
		ready := webrtc.GatheringCompletePromise(e.pc)
		if err := e.pc.SetLocalDescription(o); err != nil {
			t.Fatal(err)
		}
		<-ready
		r, answer, err := s.Road(e.pc.LocalDescription().SDP, []string{"127.0.0.1"}, not, func(_ *Road, text bool, b []byte) {
			if !text && string(b) == "piece" {
				e.heard.Add(1)
			}
		}, func(*Road) { close(e.over) })
		if err != nil {
			t.Fatal(err)
		}
		e.road = r
		if err := e.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
			t.Fatal(err)
		}
		return e
	}
	up := func(e *end, d time.Duration) bool {
		select {
		case <-e.open:
			time.Sleep(200 * time.Millisecond)
			return e.heard.Load() == 1
		case <-time.After(d):
			return false
		}
	}
	one := dial("127.0.0.1", func(netip.Addr) bool { return false })
	if !up(one, 8*time.Second) || one.road.From() != netip.MustParseAddr("127.0.0.1") {
		t.Fatal("the first road does not open", one.road.From())
	}
	not := func(a netip.Addr) bool { return a == one.road.From() }
	if same := dial("127.0.0.1", not); up(same, 3*time.Second) || same.road.From().IsValid() {
		t.Error("a second road opened by the same network")
	} else {
		same.road.Leave()
	}
	two := dial("127.0.0.2", not)
	if !up(two, 8*time.Second) || two.road.From() != netip.MustParseAddr("127.0.0.2") {
		t.Error("the second network is refused", two.road.From())
	}
	two.road.Leave()
	select {
	case <-two.over:
	case <-time.After(5 * time.Second):
		t.Error("nobody is told that it is over")
	}
	one.road.Leave()
	<-one.over
	time.Sleep(200 * time.Millisecond)
	if n := s.sieve.some.Load(); n != 0 {
		t.Error("roads that are gone are still looked at:", n)
	}
}
