package rtc

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"
)

// Tape writes each voice of a show on its own, as it arrived. All the files begin at the same moment, with silence until
// that person speaks: put one below the other in any program, they are already together.
type Tape struct {
	Dir     string
	Session uint
	begun   time.Time

	mu    sync.Mutex
	over  bool
	voice map[string]*voice // by who speaks
}

// Voice is a finished file.
type Voice struct {
	Name string
	Path string
}

type voice struct {
	path  string
	do    chan *rtp.Packet
	done  chan struct{}
	write func(*rtp.Packet)
	end   func()
}

// Record begins to write the voices in a folder. The show began at that moment, maybe some time ago.
func (h *Hall) Record(dir string, begun time.Time, session uint) *Tape {
	t := &Tape{Dir: dir, Session: session, begun: begun, voice: map[string]*voice{}}
	h.tape.Store(t)
	return t
}

// Stop ends the recording.
func (h *Hall) Stop(t *Tape) {
	h.tape.CompareAndSwap(t, nil)
	t.mu.Lock()
	t.over = true
	list := t.voice
	t.mu.Unlock()
	for _, v := range list {
		close(v.do)
		<-v.done
	}
}

// Found are the voices in the folder of a tape, even if nobody had the time to stop it.
func Found(dir string) (out []Voice) {
	l, _ := os.ReadDir(dir)
	for _, f := range l {
		if _, name, ok := strings.Cut(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())), " "); ok {
			out = append(out, Voice{name, filepath.Join(dir, f.Name())})
		}
	}
	return out
}

// put takes a packet. The sound of a desk is not recorded here: it is the show itself. Its microphone is.
func (t *Tape) put(o *source, p *rtp.Packet, mime string, rate uint32) {
	x := o.seat
	if o.kind == "call" || o.kind == "sound" && x.ID == "host" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.over {
		return
	}
	v := t.voice[x.ID]
	if v == nil {
		if v = t.open(len(t.voice), x.Name, mime, rate); v == nil {
			return
		}
		t.voice[x.ID] = v
	}
	select {
	case v.do <- p:
	default: // the disk is stuck: the hole becomes silence
	}
}

func (t *Tape) open(n int, name, mime string, rate uint32) *voice {
	safe := strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name[:min(len(name), 200)])
	v := &voice{do: make(chan *rtp.Packet, 500), done: make(chan struct{}), path: filepath.Join(t.Dir, fmt.Sprintf("%02d %s", n, safe))}
	var err error
	if mime == "audio/opus" {
		v.path += ".ogg"
		err = v.opus()
	} else {
		v.path += ".wav"
		err = v.phone(mime == "audio/pcma")
	}
	if err != nil {
		return nil
	}
	go v.run(t.begun, int64(rate))
	return v
}

// run puts the packets in order and at their moment.
func (v *voice) run(begun time.Time, rate int64) {
	defer close(v.done)
	defer v.end()
	const wait = 5 // packets that may arrive in the wrong order
	step := rate / 50
	var held []*rtp.Packet
	at := int64(0) // samples written
	var first uint32
	var base int64 // the moment of the first one
	known := false
	quiet := func(until int64) {
		for ; at+step <= until; at += step {
			v.write(nil)
		}
	}
	put := func(p *rtp.Packet) {
		moment := base + int64(int32(p.Timestamp-first))
		if now := int64(time.Since(begun).Seconds() * float64(rate)); !known || moment > now+rate || moment < now-10*rate { // it began to count again: another browser, or the same after a while
			known, first, base = true, p.Timestamp, max(at, now)
			moment = base
		}
		if moment < at-step/2 {
			return // too late
		}
		quiet(moment)
		v.write(p)
		at += int64(length(p.Payload, rate, step))
	}
	for p := range v.do {
		i := len(held)
		for i > 0 && int16(p.SequenceNumber-held[i-1].SequenceNumber) < 0 && int16(p.SequenceNumber-held[i-1].SequenceNumber) > -100 {
			i--
		}
		held = append(held[:i], append([]*rtp.Packet{p}, held[i:]...)...)
		if len(held) > wait {
			put(held[0])
			held = held[1:]
		}
	}
	for _, p := range held {
		put(p)
	}
	quiet(int64(time.Since(begun).Seconds() * float64(rate)))
}

// length is how many samples a packet lasts.
func length(b []byte, rate, step int64) int64 {
	if rate == 8000 {
		return int64(len(b))
	}
	if len(b) == 0 {
		return step
	}
	var one int64 // tenths of a millisecond: the first byte of Opus says it
	switch c := b[0] >> 3; {
	case c < 12:
		one = []int64{100, 200, 400, 600}[c&3]
	case c < 16:
		one = []int64{100, 200}[c&1]
	default:
		one = []int64{25, 50, 100, 200}[c&3]
	}
	n := int64(1)
	switch b[0] & 3 {
	case 1, 2:
		n = 2
	case 3:
		if len(b) > 1 {
			n = int64(b[1] & 63)
		}
	}
	return n * one * rate / 10000
}

func (v *voice) opus() error {
	f, err := os.Create(v.path)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 64<<10)
	o, err := oggwriter.NewWith(w, 48000, 2)
	if err != nil {
		f.Close()
		return err
	}
	h := rtp.Header{Version: 2, Timestamp: 960}
	v.write = func(p *rtp.Packet) {
		b, n := []byte{0xf8, 0xff, 0xfe}, int64(960) // twenty milliseconds of silence
		if p != nil {
			b, n = p.Payload, length(p.Payload, 48000, 960)
		}
		_ = o.WriteRTP(&rtp.Packet{Header: h, Payload: b})
		h.Timestamp += uint32(n)
		h.SequenceNumber++
	}
	v.end = func() { _ = o.Close(); _ = w.Flush(); f.Close() }
	return nil
}

// phone writes a WAV with the samples as the phone gave them.
func (v *voice) phone(alaw bool) error {
	f, err := os.Create(v.path)
	if err != nil {
		return err
	}
	kind, silence := uint16(7), byte(0xff)
	if alaw {
		kind, silence = 6, 0xd5
	}
	head := func(n uint32) []byte {
		b := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, n+50)...)
		b = append(b, "WAVEfmt "...)
		for _, x := range []any{uint32(18), kind, uint16(1), uint32(8000), uint32(8000), uint16(1), uint16(8), uint16(0)} {
			b, _ = binary.Append(b, binary.LittleEndian, x)
		}
		b = append(b, "fact\x04\x00\x00\x00"...)
		b = append(binary.LittleEndian.AppendUint32(b, n), "data"...)
		return binary.LittleEndian.AppendUint32(b, n)
	}
	w := bufio.NewWriterSize(f, 16<<10)
	_, _ = w.Write(head(1 << 30)) // if nobody comes to write the true length, who reads it goes on to the end
	n := uint32(0)
	hush := make([]byte, 160)
	for i := range hush {
		hush[i] = silence
	}
	v.write = func(p *rtp.Packet) {
		b := hush
		if p != nil {
			b = p.Payload
		}
		_, _ = w.Write(b)
		n += uint32(len(b))
	}
	v.end = func() {
		_ = w.Flush()
		_, _ = f.WriteAt(head(n), 0)
		f.Close()
	}
	return nil
}
