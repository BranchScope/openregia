package rtc

import (
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// client is one of the browsers.
type client struct {
	t     *testing.T
	pc    *webrtc.PeerConnection
	sound *webrtc.TrackLocalStaticSample
	mic   *webrtc.TrackLocalStaticSample
	call  *webrtc.TrackLocalStaticSample
	seat  *Seat
	stop  chan struct{}

	mu    sync.Mutex
	slots []string
	heard map[string][]byte // what arrived in each place
	jumps int
}

func opusAs(n byte) []byte { return []byte{0xf8, 0xff, 0xfe, n} }

func track(t *testing.T, mime string, id string) *webrtc.TrackLocalStaticSample {
	x, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: mime}, id, id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// join sits somebody down: voice is what their packets carry.
func join(t *testing.T, h *Hall, id string, role Role, voice byte) *client {
	t.Helper()
	c := &client{t: t, heard: map[string][]byte{}, stop: make(chan struct{}), sound: track(t, webrtc.MimeTypeOpus, "sound")}
	c.seat = h.Sit(id, "Name of "+id, role, func(e Event) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if e.Slots != nil {
			c.slots = e.Slots
		}
	})
	c.connect(role)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-tick.C:
				_ = c.sound.WriteSample(media.Sample{Data: opusAs(voice), Duration: 20 * time.Millisecond})
				if c.mic != nil {
					_ = c.mic.WriteSample(media.Sample{Data: opusAs(voice + 100), Duration: 20 * time.Millisecond})
				}
				if c.call != nil {
					_ = c.call.WriteSample(media.Sample{Data: []byte(strings.Repeat("\x55", 160)), Duration: 20 * time.Millisecond})
				}
			}
		}
	}()
	t.Cleanup(c.leave)
	return c
}

func (c *client) leave() {
	select {
	case <-c.stop:
	default:
		close(c.stop)
		c.pc.Close()
		c.seat.Leave()
	}
}

func (c *client) connect(role Role) {
	t := c.t
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	c.pc = pc
	send := func(x webrtc.TrackLocal) *webrtc.RTPTransceiver {
		y, err := pc.AddTransceiverFromTrack(x, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
		if err != nil {
			t.Fatal(err)
		}
		return y
	}
	get := func() *webrtc.RTPTransceiver {
		y, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
		if err != nil {
			t.Fatal(err)
		}
		return y
	}
	order := []*webrtc.RTPTransceiver{send(c.sound)}
	if role == Desk {
		c.mic, c.call = track(t, webrtc.MimeTypeOpus, "mic"), track(t, webrtc.MimeTypePCMU, "call")
		order = append(order, send(c.mic), send(c.call))
	}
	voices := []*webrtc.RTPTransceiver{get(), get(), get()}
	phone := get()
	_ = phone.SetCodecPreferences([]webrtc.RTPCodecParameters{mulaw})
	ear := get()
	pc.OnTrack(func(tr *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		place := ""
		for _, y := range pc.GetTransceivers() {
			if y.Receiver() == r {
				place = y.Mid()
			}
		}
		last := -1
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			c.mu.Lock()
			if last >= 0 && uint16(last)+1 != p.SequenceNumber {
				c.jumps++
			}
			last = int(p.SequenceNumber)
			c.heard[place] = p.Payload
			c.mu.Unlock()
		}
	})
	o, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(o); err != nil {
		t.Fatal(err)
	}
	<-ready
	l := Layout{Sound: order[0].Mid(), Voices: []string{voices[0].Mid(), voices[1].Mid(), voices[2].Mid()}, Phones: []string{phone.Mid()}, Ears: []string{ear.Mid()}}
	if role == Desk {
		l.Mic, l.Calls = order[1].Mid(), []string{order[2].Mid()}
	}
	a, err := c.seat.Connect(pc.LocalDescription().SDP, l, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: a}); err != nil {
		t.Fatal(err)
	}
}

// hears says who is where, and what arrives from there.
func (c *client) hears() map[string]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]byte{}
	var places []string
	for _, y := range c.pc.GetTransceivers() {
		if y.Direction() == webrtc.RTPTransceiverDirectionRecvonly {
			places = append(places, y.Mid())
		}
	}
	for i, id := range c.slots {
		if b := c.heard[places[i]]; id != "" && len(b) > 0 {
			out[id] = b[len(b)-1]
		}
	}
	return out
}

func soon(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 200 {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(what)
}

func same(a map[string]byte, b map[string]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestHall(t *testing.T) {
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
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
	h := s.NewHall()
	host := join(t, h, "host", Desk, 1)
	ann := join(t, h, "ann", Guest, 2)
	bob := join(t, h, "bob", Guest, 3)
	defer func() {
		if t.Failed() {
			for _, c := range []*client{host, ann, bob} {
				t.Log(c.seat.ID, c.pc.ConnectionState(), c.seat.Up(), c.slots, c.heard)
			}
		}
	}()
	soon(t, "each one hears the others and not themselves", func() bool {
		return same(host.hears(), map[string]byte{"ann": 2, "bob": 3}) && same(ann.hears(), map[string]byte{"host": 1, "bob": 3}) && same(bob.hears(), map[string]byte{"host": 1, "ann": 2})
	})

	dir := t.TempDir()
	tape := h.Record(dir, time.Now().Add(-2*time.Second), 7)

	var dialed sync.Map
	seat, say := h.Call("tel", "Someone", func(p *rtp.Packet) { dialed.Store("last", p.Payload[0]) })
	stop := make(chan struct{})
	go func() {
		p := &rtp.Packet{Header: rtp.Header{Version: 2, SSRC: 9, PayloadType: pcmu}, Payload: []byte(strings.Repeat("\x33", 160))}
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				q := *p
				say(&q)
				p.SequenceNumber++
				p.Timestamp += 160
			}
		}
	}()
	host.seat.Dial(0, "tel")
	soon(t, "who is on the phone is heard, and hears what the desk makes for them", func() bool {
		b, _ := dialed.Load("last")
		return host.hears()["tel"] == 0x33 && ann.hears()["tel"] == 0x33 && b == byte(0x55)
	})
	close(stop)
	seat.Leave()

	bob.leave()
	soon(t, "who leaves is not heard any more", func() bool { return same(ann.hears(), map[string]byte{"host": 1}) })
	eve := join(t, h, "eve", Guest, 4)
	soon(t, "another one takes the place", func() bool { return same(ann.hears(), map[string]byte{"host": 1, "eve": 4}) })
	ann.mu.Lock()
	if ann.jumps > 2 { // the place of bob is one long stream for ann, whoever is in it
		t.Errorf("%d holes in what ann gets", ann.jumps)
	}
	ann.mu.Unlock()

	// The line of ann drops, and she calls again: she is the same person, and nobody loses the others.
	ann.pc.Close()
	ann.mu.Lock()
	ann.heard = map[string][]byte{}
	ann.mu.Unlock()
	ann.connect(Guest)
	soon(t, "who comes back hears everybody again", func() bool {
		return same(ann.hears(), map[string]byte{"host": 1, "eve": 4}) && same(eve.hears(), map[string]byte{"host": 1, "ann": 2})
	})

	// Who directs hears everybody, and is heard only in the headphones, and only while they hold the button.
	dir2 := join(t, h, "dir", Booth, 9)
	soon(t, "who directs hears everybody", func() bool {
		return same(dir2.hears(), map[string]byte{"host": 1, "ann": 2, "eve": 4})
	})
	time.Sleep(300 * time.Millisecond)
	if host.hears()["dir"] != 0 || ann.hears()["dir"] != 0 {
		t.Error("who directs is heard without holding the button")
	}
	dir2.seat.Talk(true, false)
	soon(t, "the host hears who directs", func() bool { return host.hears()["dir"] == 9 })
	time.Sleep(300 * time.Millisecond)
	if ann.hears()["dir"] != 0 {
		t.Error("a guest hears what was said to the host")
	}
	dir2.seat.Talk(true, true)
	soon(t, "the guests hear them when they want so", func() bool { return ann.hears()["dir"] == 9 && eve.hears()["dir"] == 9 })
	for _, c := range []*client{host, ann, eve} {
		c.mu.Lock()
		if i := slices.Index(c.slots, "dir"); i != 4 {
			t.Errorf("%s has who directs in the place %d, among the voices of the show", c.seat.ID, i)
		}
		c.mu.Unlock()
	}

	h.Stop(tape)
	took := time.Since(tape.begun)
	names := map[string]string{}
	for _, v := range Found(dir) {
		names[v.Name] = v.Path
	}
	for _, who := range []string{"host", "ann", "bob", "eve"} {
		if names["Name of "+who] == "" {
			t.Errorf("no recording of %s: %v", who, names)
		}
	}
	if p := names["Name of dir"]; p != "" {
		t.Error("who directs is in the recordings:", p)
	}
	if !strings.HasSuffix(names["Someone"], ".wav") {
		t.Error("no recording of who is on the phone")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return
	}
	for n, p := range names {
		b, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", p).Output()
		d, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil || d < took.Seconds()-.6 || d > took.Seconds()+.6 { // they all last as the show: they can be put one below the other
			fi, _ := os.Stat(p)
			t.Errorf("%s lasts %.2f s instead of %.2f (%v, %d bytes)", n, d, took.Seconds(), err, fi.Size())
		}
	}
}
