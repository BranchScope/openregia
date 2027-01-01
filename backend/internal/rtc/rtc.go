// Package rtc talks with browsers and programs through WebRTC. Everything goes through one port, the one of the DJs: UDP
// when the network lets it through, TCP otherwise.
package rtc

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/logging"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// Server answers to who wants a connection. It never looks for others: it is always the other side that calls.
type Server struct {
	program *webrtc.API // for who sends sound and video from a program
	room    *webrtc.API // for who talks with others
	port    string      // the one seen from outside
	own     string      // an address written by who installed it
	sieve   *sieve

	mu    sync.Mutex
	names map[string]found
}

type found struct {
	ips []string
	at  time.Time
}

const (
	vp8     = 96
	h264    = 102
	opus    = 111
	pcmu    = 0
	pcma    = 8
	unknown = 10 * time.Minute // how long an address is trusted
)

var (
	back   = []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}, {Type: "goog-remb"}, {Type: "transport-cc"}}
	opusHi = webrtc.RTPCodecParameters{PayloadType: opus, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1;stereo=1;sprop-stereo=1"}}
	mulaw  = webrtc.RTPCodecParameters{PayloadType: pcmu, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000}}
	alaw   = webrtc.RTPCodecParameters{PayloadType: pcma, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMA, ClockRate: 8000}}
	avc    = webrtc.RTPCodecParameters{PayloadType: h264, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f", RTCPFeedback: back}}
	vp8Hi  = webrtc.RTPCodecParameters{PayloadType: vp8, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000, RTCPFeedback: back}}
)

// New uses a port that is already open. calls gives the TCP connections.
func New(udp net.PacketConn, calls net.Listener, port, own string) (*Server, error) {
	udp = &sieve{PacketConn: udp}
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	se := webrtc.SettingEngine{LoggerFactory: quiet}
	se.SetLite(true)
	se.SetICEUDPMux(ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: udp, Logger: quiet.NewLogger("udp")}))
	se.SetICETCPMux(ice.NewTCPMuxDefault(ice.TCPMuxParams{Listener: calls, Logger: quiet.NewLogger("tcp"), ReadBufferSize: 32, WriteBufferSize: 1 << 20}))
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeTCP4})
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIncludeLoopbackCandidate(true)
	se.SetICETimeouts(5*time.Second, 15*time.Second, 2*time.Second)
	if err := se.SetAnsweringDTLSRole(webrtc.DTLSRoleServer); err != nil {
		return nil, err
	}
	s := &Server{port: port, own: own, sieve: udp.(*sieve), names: map[string]found{}}
	var err error
	if s.program, err = speaks(se, []webrtc.RTPCodecParameters{opusHi}, []webrtc.RTPCodecParameters{avc}); err == nil {
		s.room, err = speaks(se, []webrtc.RTPCodecParameters{opusHi, mulaw, alaw}, []webrtc.RTPCodecParameters{vp8Hi, avc})
	}
	return s, err
}

func speaks(se webrtc.SettingEngine, sound, video []webrtc.RTPCodecParameters) (*webrtc.API, error) {
	m := &webrtc.MediaEngine{}
	for _, c := range sound {
		if err := m.RegisterCodec(c, webrtc.RTPCodecTypeAudio); err != nil {
			return nil, err
		}
	}
	for _, c := range video {
		if err := m.RegisterCodec(c, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	extra := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, extra); err != nil {
		return nil, err
	}
	return webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(extra), webrtc.WithSettingEngine(se)), nil
}

// Answer completes a connection: where are the addresses of this server, as the other side can see them.
func (s *Server) Answer(pc *webrtc.PeerConnection, offer string, where []string) (string, error) {
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return "", err
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(a); err != nil {
		return "", err
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		return "", errors.New("no address to answer from")
	}
	return s.address(pc.LocalDescription().SDP, where), nil
}

// address writes in the answer the addresses that work from outside, in place of those of this computer.
func (s *Server) address(sdp string, where []string) string {
	var own []string
	for i, ip := range where {
		n := strconv.Itoa(i + 1)
		own = append(own, "a=candidate:"+n+" 1 udp "+strconv.Itoa(2130706431-i)+" "+ip+" "+s.port+" typ host",
			"a=candidate:"+n+"0 1 tcp "+strconv.Itoa(1671430143-i)+" "+ip+" "+s.port+" typ host tcptype passive")
	}
	own = append(own, "a=end-of-candidates")
	var out []string
	first, media := true, false
	put := func() {
		if media && first {
			out, first = append(out, own...), false
		}
	}
	for l := range strings.SplitSeq(strings.TrimRight(sdp, "\r\n"), "\r\n") {
		if strings.HasPrefix(l, "a=candidate:") || l == "a=end-of-candidates" {
			continue
		}
		if strings.HasPrefix(l, "m=") {
			put()
			media = true
		}
		out = append(out, l)
	}
	put()
	return strings.Join(out, "\r\n") + "\r\n"
}

// Where finds the addresses of this server: that of the page the other side is on, that seen by a STUN server, and
// the one written by who installed it.
func (s *Server) Where(ctx context.Context, host, stunServer string) (out []string) {
	add := func(list ...string) {
		for _, x := range list {
			if a, err := netip.ParseAddr(x); err == nil && a.Unmap().Is4() && !slices.Contains(out, a.Unmap().String()) {
				out = append(out, a.Unmap().String())
			}
		}
	}
	if s.own != "" {
		add(s.look(ctx, s.own, resolve)...)
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		add("127.0.0.1")
	} else if _, err := netip.ParseAddr(host); err == nil {
		add(host)
	} else if host != "" {
		add(s.look(ctx, host, resolve)...)
	}
	if stunServer != "" {
		add(s.look(ctx, "stun "+stunServer, func(ctx context.Context, _ string) []string { return seen(ctx, stunServer) })...)
	}
	return out
}

func (s *Server) look(ctx context.Context, name string, find func(context.Context, string) []string) []string {
	s.mu.Lock()
	f, ok := s.names[name]
	s.mu.Unlock()
	if ok && time.Since(f.at) < unknown {
		return f.ips
	}
	ctx, done := context.WithTimeout(ctx, 2*time.Second)
	defer done()
	f = found{find(ctx, name), time.Now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.names) > 200 {
		clear(s.names)
	}
	s.names[name] = f
	return f.ips
}

func resolve(ctx context.Context, name string) (out []string) {
	list, _ := net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
	for _, a := range list[:min(len(list), 4)] {
		out = append(out, a.Unmap().String())
	}
	return out
}

// seen asks a STUN server which address this one has from outside.
func seen(ctx context.Context, server string) []string {
	server = strings.TrimPrefix(server, "stun:")
	if !strings.Contains(server, ":") {
		server += ":3478"
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "udp4", server)
	if err != nil {
		return nil
	}
	defer c.Close()
	ask := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
	b := make([]byte, 1500)
	for range 3 {
		if _, err := c.Write(ask.Raw); err != nil {
			return nil
		}
		_ = c.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
		n, err := c.Read(b)
		if err != nil {
			continue
		}
		m := &stun.Message{Raw: b[:n]}
		var a stun.XORMappedAddress
		if m.Decode() == nil && m.TransactionID == ask.TransactionID && a.GetFrom(m) == nil {
			return []string{a.IP.String()}
		}
	}
	return nil
}
