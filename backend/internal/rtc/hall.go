package rtc

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// Hall is where the voices of a live show meet. Each one sends once, whatever the others are, and gets what the others
// send: nothing is encoded again and nothing is mixed here.
type Hall struct {
	s *Server

	mu    sync.Mutex
	seats []*Seat
	tape  atomic.Pointer[Tape]
}

// What somebody can do in a hall.
type Role byte

const (
	Guest Role = iota // hears the others
	Desk              // sees them too, and sends the sound for who is on the phone
	Phone             // a phone call
	Booth             // hears everybody. Only an earpiece hears them: never the show, nor what is recorded
)

// Seat is one of those who are there.
type Seat struct {
	ID   string
	Name string
	Role Role

	h      *Hall
	pc     *webrtc.PeerConnection
	up     bool
	sound  *source
	mic    *source // the voice alone of who sends more than that: only to record it
	camera *source
	calls  [Phones]*source // what who is on the phone hears
	dialed [Phones]string  // who that is
	slots  []*slot
	dial   func(*rtp.Packet) // for a phone: where its sound goes
	tell   func(Event)
	talks  atomic.Bool // for who is in the booth: they hold the button
	wide   bool        // and the guests hear them too
}

// Event is something that a seat must know.
type Event struct {
	Line  bool     // whether its line with the server works
	Slots []string // who is in each of its places, in the order of the layout. Nil when only the line changed
}

// Layout says what each part of a connection is for, by its name in the offer.
type Layout struct {
	Sound  string   `json:"sound"`
	Mic    string   `json:"mic"`
	Camera string   `json:"camera"`
	Calls  []string `json:"calls"` // for who is on the phone
	Voices []string `json:"voices"`
	Phones []string `json:"phones"`
	Faces  []string `json:"faces"`
	Ears   []string `json:"ears"` // who is in the booth, in the headphones
}

const Phones = 3

func (s *Server) NewHall() *Hall { return &Hall{s: s} }

// source is what somebody sends.
type source struct {
	seat *Seat
	kind string // sound, mic, camera
	to   atomic.Pointer[[]*slot]
	pc   *webrtc.PeerConnection
	ssrc atomic.Uint32
	dial atomic.Pointer[func(*rtp.Packet)]
}

// slot is a place where somebody gets what another one sends. It is always there, and who is in it changes.
type slot struct {
	name string // in the connection
	kind string // sound, phone, camera, ear
	from *source

	mu     sync.Mutex
	w      webrtc.TrackLocalWriter
	ssrc   uint32
	pts    map[string]uint8
	fresh  bool
	begun  bool
	seq    uint16
	ts     uint32
	dSeq   uint16
	dTS    uint32
	lastAt time.Time
}

func (x *slot) ID() string       { return "s" + x.name }
func (x *slot) StreamID() string { return "s" + x.name }
func (x *slot) RID() string      { return "" }
func (x *slot) Kind() webrtc.RTPCodecType {
	if x.kind == "camera" {
		return webrtc.RTPCodecTypeVideo
	}
	return webrtc.RTPCodecTypeAudio
}

func (x *slot) wants(mime string) bool {
	mime = strings.ToLower(mime)
	switch x.kind {
	case "sound", "ear":
		return mime == "audio/opus"
	case "phone":
		return mime == "audio/pcmu" || mime == "audio/pcma"
	}
	return mime == "video/vp8" || mime == "video/h264"
}

func (x *slot) Bind(c webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.pts = map[string]uint8{}
	var first *webrtc.RTPCodecParameters
	for _, p := range c.CodecParameters() {
		m := strings.ToLower(p.MimeType)
		if _, ok := x.pts[m]; ok || !x.wants(m) {
			continue
		}
		x.pts[m] = uint8(p.PayloadType)
		if first == nil {
			first = &p
		}
	}
	if first == nil {
		return webrtc.RTPCodecParameters{}, webrtc.ErrUnsupportedCodec
	}
	x.w, x.ssrc = c.WriteStream(), uint32(c.SSRC())
	return *first, nil
}

func (x *slot) Unbind(webrtc.TrackLocalContext) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.w = nil
	return nil
}

// write passes a packet on. For who receives, all those that ever arrive in a place are one long stream.
func (x *slot) write(p *rtp.Packet, mime string, rate uint32) {
	x.mu.Lock()
	defer x.mu.Unlock()
	pt, ok := x.pts[mime]
	if x.w == nil || !ok {
		return
	}
	h := p.Header
	if x.fresh {
		x.fresh = false
		if x.begun {
			x.dSeq = x.seq + 1 - h.SequenceNumber
			x.dTS = x.ts + uint32(max(1, int64(time.Since(x.lastAt).Seconds()*float64(rate)))) - h.Timestamp
		} else {
			x.dSeq, x.dTS = 0, 0
		}
		h.Marker = h.Marker || x.kind != "camera"
	}
	h.SSRC, h.PayloadType, h.Padding, h.PaddingSize, h.CSRC = x.ssrc, pt, false, 0, nil
	h.Extension, h.Extensions, h.ExtensionProfile = false, nil, 0
	h.SequenceNumber += x.dSeq
	h.Timestamp += x.dTS
	if !x.begun || int16(h.SequenceNumber-x.seq) > 0 {
		x.seq, x.ts, x.lastAt, x.begun = h.SequenceNumber, h.Timestamp, time.Now(), true
	}
	_, _ = x.w.WriteRTP(&h, p.Payload)
}

func (o *source) run(t *webrtc.TrackRemote) {
	o.ssrc.Store(uint32(t.SSRC()))
	o.ask()
	mime, rate := strings.ToLower(t.Codec().MimeType), t.Codec().ClockRate
	for {
		p, _, err := t.ReadRTP()
		if err != nil {
			return
		}
		if len(p.Payload) > 0 {
			o.pass(p, mime, rate)
		}
	}
}

func (o *source) pass(p *rtp.Packet, mime string, rate uint32) {
	if o.seat.Role == Booth && !o.seat.talks.Load() {
		return
	}
	if f := o.dial.Load(); f != nil {
		(*f)(p)
	}
	if l := o.to.Load(); l != nil {
		for _, x := range *l {
			x.write(p, mime, rate)
		}
	}
	if o.kind != "camera" && o.seat.Role != Booth {
		if t := o.seat.h.tape.Load(); t != nil {
			t.put(o, p, mime, rate)
		}
	}
}

// ask wants a complete picture: whoever begins to watch needs one.
func (o *source) ask() {
	if n := o.ssrc.Load(); n != 0 && o.kind == "camera" && o.pc != nil {
		_ = o.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: n}})
	}
}

// Sit gives a place to somebody. tell is called when something changes for them.
func (h *Hall) Sit(id, name string, role Role, tell func(Event)) *Seat {
	h.mu.Lock()
	defer h.mu.Unlock()
	x := &Seat{ID: id, Name: name, Role: role, h: h, tell: tell}
	h.seats = append(h.seats, x)
	return x
}

// Call is a seat for somebody on the phone: what they say is given to the function that is returned, what they hear
// arrives to dial.
func (h *Hall) Call(id, name string, dial func(*rtp.Packet)) (x *Seat, say func(p *rtp.Packet)) {
	x = h.Sit(id, name, Phone, func(Event) {})
	h.mu.Lock()
	x.dial, x.up = dial, true
	x.sound = &source{seat: x, kind: "sound"}
	o := x.sound
	h.mu.Unlock()
	h.arrange()
	return x, func(p *rtp.Packet) {
		mime := "audio/pcmu"
		if p.PayloadType == pcma {
			mime = "audio/pcma"
		}
		o.pass(p, mime, 8000)
	}
}

// Leave frees a place.
func (x *Seat) Leave() {
	h := x.h
	h.mu.Lock()
	h.seats = slices.DeleteFunc(h.seats, func(y *Seat) bool { return y == x })
	for _, y := range h.seats {
		y.aim()
	}
	pc := x.pc
	x.pc, x.up, x.sound, x.mic, x.camera = nil, false, nil, nil, nil
	h.mu.Unlock()
	if pc != nil {
		go pc.Close()
	}
	h.arrange()
}

// Connect opens the line of a seat, in place of the one it had.
func (x *Seat) Connect(offer string, l Layout, where []string) (string, error) {
	h := x.h
	if len(l.Voices) > 16 || len(l.Phones) > Phones || len(l.Calls) > Phones || len(l.Faces) > 16 || len(l.Ears) > 4 {
		return "", errors.New("too many places")
	}
	pc, err := h.s.room.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return "", err
	}
	var slots []*slot
	for _, g := range []struct {
		kind  string
		names []string
	}{{"sound", l.Voices}, {"phone", l.Phones}, {"camera", l.Faces}, {"ear", l.Ears}} {
		for _, n := range g.names {
			slots = append(slots, &slot{name: n, kind: g.kind})
		}
	}
	// The library gives the places to the parts of the offer in their order.
	order := mids(offer)
	byPart := slices.Clone(slots)
	slices.SortFunc(byPart, func(a, b *slot) int { return slices.Index(order, a.name) - slices.Index(order, b.name) })
	for _, y := range byPart {
		t, err := pc.AddTransceiverFromTrack(y, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
		if err != nil {
			pc.Close()
			return "", err
		}
		if y.kind != "camera" {
			_ = t.SetCodecPreferences(spoken(y.kind))
		}
		go func() {
			for {
				list, _, err := t.Sender().ReadRTCP()
				if err != nil {
					return
				}
				for _, p := range list {
					switch p.(type) {
					case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
						h.mu.Lock()
						o := y.from
						h.mu.Unlock()
						if o != nil {
							o.ask()
						}
					}
				}
			}
		}()
	}
	mine := map[string]*source{l.Sound: {seat: x, kind: "sound", pc: pc}, l.Mic: {seat: x, kind: "mic", pc: pc}, l.Camera: {seat: x, kind: "camera", pc: pc}}
	var calls [Phones]*source
	for i, n := range l.Calls {
		calls[i] = &source{seat: x, kind: "call", pc: pc}
		mine[n] = calls[i]
	}
	delete(mine, "")
	pc.OnTrack(func(t *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		for _, y := range pc.GetTransceivers() {
			if y.Receiver() == r {
				if o := mine[y.Mid()]; o != nil {
					o.run(t)
				}
				return
			}
		}
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		h.mu.Lock()
		if x.pc != pc {
			h.mu.Unlock()
			return
		}
		was := x.up
		x.up = st == webrtc.PeerConnectionStateConnected || was && st == webrtc.PeerConnectionStateDisconnected
		now, tell := x.up, x.tell
		h.mu.Unlock()
		if now != was {
			h.arrange()
			tell(Event{Line: now})
		}
		if st == webrtc.PeerConnectionStateFailed {
			go pc.Close()
		}
	})
	answer, err := h.s.Answer(pc, offer, where)
	if err != nil {
		pc.Close()
		return "", err
	}
	h.mu.Lock()
	old := x.pc
	x.pc, x.up, x.slots = pc, false, slots
	x.sound, x.mic, x.camera, x.calls = mine[l.Sound], mine[l.Mic], mine[l.Camera], calls
	x.aim()
	h.mu.Unlock()
	if old != nil {
		go old.Close()
	}
	h.arrange()
	return tuned(answer, x.Role), nil
}

// arrange gives a place to whoever speaks in front of whoever listens. Those who are in one stay there.
func (h *Hall) arrange() {
	h.mu.Lock()
	to := map[*source][]*slot{}
	var tell []func()
	for _, x := range h.seats {
		want := map[string][]*source{}
		for _, y := range h.seats {
			if y == x || !y.up {
				continue
			}
			if y.Role == Booth { // what they say has places of its own, and no other
				if y.sound != nil && (x.Role == Desk || x.Role == Guest && y.wide) {
					want["ear"] = append(want["ear"], y.sound)
				}
				continue
			}
			kind := "sound"
			if y.Role == Phone {
				kind = "phone"
			}
			if y.sound != nil {
				want[kind] = append(want[kind], y.sound)
			}
			if y.camera != nil && y.ID != "host" {
				want["camera"] = append(want["camera"], y.camera)
			}
		}
		names := make([]string, len(x.slots))
		changed := false
		for _, s := range x.slots {
			if s.from != nil && !slices.Contains(want[s.kind], s.from) {
				s.from, changed = nil, true
			}
			want[s.kind] = slices.DeleteFunc(want[s.kind], func(o *source) bool { return o == s.from })
		}
		for i, s := range x.slots {
			if s.from == nil && len(want[s.kind]) > 0 {
				s.from, want[s.kind], changed = want[s.kind][0], want[s.kind][1:], true
				s.mu.Lock()
				s.fresh = true
				s.mu.Unlock()
				for _, d := range []time.Duration{0, 700 * time.Millisecond, 2 * time.Second} { // the first one may get lost
					time.AfterFunc(d, s.from.ask)
				}
			}
			if s.from != nil {
				names[i] = s.from.seat.ID
				to[s.from] = append(to[s.from], s)
			}
		}
		if changed || !x.up {
			f := x.tell
			up := x.up
			tell = append(tell, func() { f(Event{Line: up, Slots: names}) })
		}
	}
	for _, x := range h.seats {
		for _, o := range []*source{x.sound, x.camera} {
			if o != nil {
				l := to[o]
				o.to.Store(&l)
			}
		}
	}
	h.mu.Unlock()
	for _, f := range tell {
		f()
	}
}

// Talk opens and closes the way from the booth to the headphones, and says whether those of the guests are among them.
func (x *Seat) Talk(on, wide bool) {
	x.talks.Store(on)
	x.h.mu.Lock()
	was := x.wide
	x.wide = wide
	x.h.mu.Unlock()
	if was != wide {
		x.h.arrange()
	}
}

// Dial decides who hears each of the sounds that a desk makes for the phones.
func (x *Seat) Dial(i int, id string) {
	h := x.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if i < 0 || i >= Phones {
		return
	}
	x.dialed[i] = id
	x.aim()
}

// aim sends each of those sounds to its phone. With h.mu held.
func (x *Seat) aim() {
	for i, o := range x.calls {
		if o == nil {
			continue
		}
		o.dial.Store(nil)
		for _, y := range x.h.seats {
			if x.dialed[i] != "" && y.ID == x.dialed[i] && y.Role == Phone {
				o.dial.Store(&y.dial)
			}
		}
	}
}

// Again says once more who is in each place: whoever listens to it has just come back.
func (x *Seat) Again() {
	h := x.h
	h.mu.Lock()
	names := make([]string, len(x.slots))
	for i, s := range x.slots {
		if s.from != nil {
			names[i] = s.from.seat.ID
		}
	}
	up := x.up
	h.mu.Unlock()
	x.tell(Event{Line: up, Slots: names})
}

// Up tells whether the line of a seat works.
func (x *Seat) Up() bool { x.h.mu.Lock(); defer x.h.mu.Unlock(); return x.up }

func spoken(kind string) []webrtc.RTPCodecParameters {
	if kind == "phone" {
		return []webrtc.RTPCodecParameters{mulaw, alaw}
	}
	return []webrtc.RTPCodecParameters{opusHi}
}

// mids are the names of the parts of an offer, in order.
func mids(sdp string) (out []string) {
	for l := range strings.Lines(sdp) {
		if s, ok := strings.CutPrefix(strings.TrimSpace(l), "a=mid:"); ok {
			out = append(out, s)
		}
	}
	return out
}

// tuned asks for the quality of a studio: calls between browsers settle for little.
func tuned(sdp string, r Role) string {
	rate := "128000"
	if r == Desk { // it sends the music too
		rate = "256000"
	}
	return strings.ReplaceAll(sdp, "useinbandfec=1", "useinbandfec=1;maxaveragebitrate="+rate)
}
