package stream

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"
)

// Sound encoded only when somebody listens. The master, which is not encoded, is always there: the first listener of an
// address starts its encoder, which goes through the last seconds of the master in an instant and then keeps up with it.
// So whoever arrives finds the same reserve, and is as far from the live moment as if the encoder had never stopped.

// Encoder starts a program that reads samples (see Master) and writes a format. It ends with the context.
type Encoder func(ctx context.Context, format string, kbps int, hz Hz) (in io.WriteCloser, out io.ReadCloser, err error)

// Lazy is how an address that sleeps gets its sound.
type Lazy struct {
	Format string // mp3, aac, aacplus: what is made of frames that stand on their own
	Encode Encoder
	Master func() *Mount
	// Reserve is how many seconds of the past the encoder starts from: what a listener usually gets.
	Reserve float64
	// Own is the sound of the address, when it is not that of the station.
	Own *Own
	// Over is a voice over it, when there is one: see over.go.
	Over *Over
}

// Kind is the format, and whose sound it is.
func (l *Lazy) Kind() string {
	if l.Own == nil {
		return l.Format
	}
	return l.Format + "-" + l.Own.Name
}

// hz is the rate of its samples.
func (l *Lazy) hz() Hz {
	if l != nil && l.Master != nil {
		if m := l.Master(); m != nil {
			return m.Hz()
		}
	}
	return masterRate
}

// LazyFormats tells the content type of what can be encoded on demand. An Ogg stream carries the titles inside, and has to
// begin again at every track: those stay on.
var LazyFormats = map[string]string{"mp3": "audio/mpeg", "aac": "audio/aac", "aacplus": "audio/aacp"}

const (
	masterBlock = 4 // bytes of a sample, for both sides
	// preroll frames are encoded and thrown away: the first ones of an encoder start from silence.
	preroll = 4
)

// Rest is how long the encoder goes on after the last listener.
var Rest = 2 * time.Minute

// adtsRates are the rates of AAC, by the number that says which.
var adtsRates = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350, 0, 0, 0}

// frame measures the MP3 or AAC frame at the beginning of b: its bytes, and how many samples of the master it lasts.
// 0: there is not enough of it yet. Below zero: this is not a frame.
func frame(b []byte) (size, samples int) {
	if len(b) < 7 {
		return 0, 0
	}
	if b[0] != 0xFF {
		return -1, 0
	}
	if b[1]&0xF6 == 0xF0 { // AAC
		rate := adtsRates[b[2]>>2&15]
		if size = int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5])>>5; size < 7 || rate == 0 {
			return -1, 0
		}
		if samples = 1024; rate < 32000 { // AAC+: its frames are of half the rate
			samples = 2048
		}
	} else if b[1]&0xFE == 0xFA { // MP3
		kbps := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}[b[2]>>4]
		hz := [...]int{44100, 48000, 0, 0}[b[2]>>2&3]
		if kbps == 0 || hz == 0 {
			return -1, 0
		}
		size, samples = 144000*kbps/hz+int(b[2]>>1&1), 1152
	} else {
		return -1, 0
	}
	if len(b) < size {
		return 0, 0
	}
	return size, samples
}

// frameSize measures an MP3 or AAC frame of any rate from its first bytes, for the streams that come from elsewhere. 0: there are
// not enough of them. Below zero: this is not a frame.
func frameSize(b []byte) int {
	if len(b) < 7 {
		return 0
	}
	if b[0] == 0xFF && b[1]&0xF6 == 0xF0 { // AAC
		if n := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5])>>5; n >= 7 && b[2]>>2&15 < 13 {
			return n
		}
		return -1
	}
	version, rate := b[1]>>3&3, int(b[2]>>2&3)
	if b[0] != 0xFF || b[1]&0xE6 != 0xE2 || version == 1 || rate == 3 {
		return -1
	}
	kbps, k := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}, 144000
	hz := [...]int{44100, 48000, 32000}[rate]
	if version != 3 { // MPEG 2, and 2.5
		kbps, k = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}, 72000
		hz /= map[byte]int{2: 2, 0: 4}[version]
	}
	n := kbps[b[2]>>4]
	if n == 0 {
		return -1
	}
	return k*n/hz + int(b[2]>>1&1)
}

// follow hands over the sound of the master from a moment on: first what is set aside, then what arrives. The channel closes if
// whoever reads it falls behind.
func (m *Mount) follow(from int64) (<-chan *chunk, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := len(m.ring)
	for i > 0 && m.ring[i-1].till > from {
		i--
	}
	ch := make(chan *chunk, len(m.ring)-i+tapBuffer)
	for _, c := range m.ring[i:] {
		ch <- c
	}
	if m.followers == nil {
		m.followers = map[chan *chunk]struct{}{}
	}
	m.followers[ch] = struct{}{}
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.followers[ch]; ok {
			delete(m.followers, ch)
			close(ch)
		}
	}
}

// Stretch is some sound of the master, and the place of its first sample in the count of the broadcast.
type Stretch struct {
	PCM []byte
	Pos int64
	Hz  Hz
}

// Follow is follow for who works on plain samples. Below zero from counts back from now, in milliseconds.
func (m *Mount) Follow(from int64) (<-chan Stretch, func()) {
	if from < 0 {
		from = m.position() - m.Hz().Of(float64(-from)/1000)
	}
	sound, stop := m.follow(from)
	out, done := make(chan Stretch), make(chan struct{})
	go func() {
		defer close(out)
		for c := range sound {
			select {
			case out <- Stretch{c.data, c.begins(), m.Hz()}:
			case <-done:
				return
			}
		}
	}()
	return out, sync.OnceFunc(func() { close(done); stop() })
}

// begins is the place of the first sample of a chunk of the master.
func (c *chunk) begins() int64 { return c.till - int64(len(c.data)/masterBlock) }

// position is that of the sound that has not come yet.
func (m *Mount) position() int64 { m.mu.Lock(); defer m.mu.Unlock(); return m.pos }

// oldest is that of the first sample still set aside.
func (m *Mount) oldest() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.ring) == 0 {
		return m.pos
	}
	return m.ring[0].begins()
}

// place says where a frame belongs: the position of its first sample, when its last one was ready, and what was playing.
type place struct {
	pos   int64
	at    time.Time
	title string
}

var errBehind = errors.New("the encoder does not keep up")

// pour encodes the master from a moment on, and hands over every frame with its place until each says no.
func (l *Lazy) pour(ctx context.Context, kbps int, from int64, each func(b []byte, samples int, p place) bool) error {
	master := l.Master()
	if master == nil {
		return errors.New("there is no sound")
	}
	if l.Own != nil {
		var done func()
		master, done = l.Own.Open(master)
		defer done()
	}
	if l.Over != nil {
		var done func()
		master, done = l.Over.Open(master)
		defer done()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hz := master.Hz()
	in, out, err := l.Encode(ctx, l.Format, kbps, hz)
	if err != nil {
		return err
	}
	defer out.Close()
	start := from - preroll*2048 // four frames of AAC+, eight of AAC
	if l.Format == "mp3" {
		start = from - 2*preroll*1152
	}
	sound, stop := master.follow(start)
	defer stop()
	if master.Hz() != hz { // it has just changed
		return errBehind
	}

	type mark struct {
		fed  int64 // samples given to the encoder up to the end of this chunk
		from *chunk
	}
	var mu sync.Mutex
	var marks []mark
	fed, begun := int64(0), false
	behind := make(chan struct{})
	go func() {
		defer in.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case c, ok := <-sound:
				if !ok {
					close(behind)
					cancel()
					return
				}
				d := c.data
				if skip := start - c.begins(); skip > 0 && !begun {
					d = d[min(int(skip)*masterBlock, len(d)):]
				}
				begun = begun || len(d) > 0
				mu.Lock()
				fed += int64(len(d) / masterBlock)
				marks = append(marks, mark{fed, c})
				mu.Unlock()
				if _, err := in.Write(d); err != nil {
					return
				}
			}
		}
	}()

	buf, n := make([]byte, 0, 16384), int64(0) // n: samples of the frames that came out
	read := make([]byte, 8192)
	for {
		k, err := out.Read(read)
		buf = append(buf, read[:k]...)
		for {
			size, samples := frame(buf)
			if size == 0 {
				break
			}
			if size < 0 { // it never happens with our encoders
				buf = buf[1:]
				continue
			}
			b := append([]byte(nil), buf[:size]...)
			buf = buf[size:]
			mu.Lock()
			for len(marks) > 1 && marks[0].fed < n+int64(samples) {
				marks = marks[1:]
			}
			m := marks[0]
			mu.Unlock()
			p := place{pos: m.from.till - (m.fed - n), at: m.from.at, title: m.from.title}
			n += int64(samples)
			if p.pos < from-int64(samples)/2 { // the ones before the beginning
				continue
			}
			if !each(b, samples, p) {
				return nil
			}
		}
		if err != nil {
			select {
			case <-behind:
				return errBehind
			default:
			}
			return err
		}
	}
}

// ---------------------------------------------------------------- an address

// kind is the content type of what a listener gets.
// Kind is the content type.
func (m *Mount) Kind() string { return m.kind() }

func (m *Mount) kind() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lazy != nil && m.src == nil {
		return LazyFormats[m.lazy.Format]
	}
	return m.ctype
}

// wake makes sure that the encoder of an address is on, and tells from where in the broadcast somebody who wants these seconds
// of the past has to listen. 0: the address is always on.
func (m *Mount) wake(sec float64) int64 {
	start, hz := int64(1), Hz(0)
	if x := m.sleeper(); x != nil { // before the lock: it goes through the list of the mounts
		hz = x.Hz()
		start = max(x.position()-hz.Of(sec+pieceLength)-m.behind(hz), 1) // as much as an address that is always on would give
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gone || m.lazy == nil || m.resting || m.src != nil && !m.awake { // or a station not restarted yet still sends it already encoded
		return 0
	}
	m.quiet = time.Now()
	if m.awake {
		return start
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.awake = true
	m.ctype = LazyFormats[m.lazy.Format]
	m.src = &source{close: cancel, since: time.Now()}
	m.ring, m.ringSize = nil, 0
	go m.encode(ctx, m.src, start-hz.Of(max(m.lazy.Reserve-sec, 0)))
	return start
}

// asleep turns the encoder off if nobody has been there for a while.
func (m *Mount) asleep(s *source) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.src != s {
		return true
	}
	if len(m.clients) > 0 || len(m.taps) > 0 || len(m.followers) > 0 {
		m.quiet = time.Now()
	}
	if time.Since(m.quiet) < Rest {
		return false
	}
	m.sleep()
	return true
}

func (m *Mount) sleep() { // with mu held
	m.src.close() // the encoder ends
	m.src, m.awake, m.ring, m.ringSize = nil, false, nil, 0
}

func (m *Mount) encode(ctx context.Context, s *source, next int64) {
	m.mu.Lock()
	l, kbps := m.lazy, m.Bitrate
	m.mu.Unlock()
	go func() {
		t := time.NewTicker(Rest / 10)
		defer t.Stop()
		for range t.C {
			if m.asleep(s) {
				return
			}
		}
	}()
	var piece []byte
	lasts := 0
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 5*time.Second) {
		began := time.Now()
		hz := l.hz()
		enough := hz.Of(pieceLength)
		err := l.pour(ctx, kbps, next, func(b []byte, samples int, p place) bool {
			next = p.pos + int64(samples)
			piece, lasts = append(piece, b...), lasts+samples
			if int64(lasts) < enough {
				return true
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			ok := m.send(s, &chunk{data: piece, title: p.title, at: p.at, till: next}, false)
			piece, lasts = nil, 0
			return ok
		})
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			wait = 100 * time.Millisecond
		}
		if l.hz() != hz { // the station started again with another rate: what was set aside would be heard before it
			m.mu.Lock()
			m.ring, m.ringSize = nil, 0
			m.mu.Unlock()
			piece, lasts = nil, 0
			continue
		}
		slog.Warn("the encoder of an address stopped: starting it again", "mount", m.Key, "err", err)
		select { // from where it was: who listens hears nothing of this
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}
