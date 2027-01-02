package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/flv"
	"openregia/internal/rate"
)

// The video can be made by a computer somewhere else, usually the one of who makes the radio: it has a graphics card, and the server
// does not. A small program there (cmd/video) receives what is on the screen, not the screen itself: titles, covers, the height of the
// bars, the recordings of the cameras. It draws the same pictures the server would draw, encodes them, and sends them back.

// FarProtocol changes when the two sides no longer understand each other.
const FarProtocol = 1

// Pipe is the connection with the computer. A message is a kind, one byte, and its content.
type Pipe interface {
	Send(ctx context.Context, b []byte) error
	Receive(ctx context.Context) ([]byte, error)
	Alive(ctx context.Context) bool // whether the other side answers
}

// ErrBusy says that another computer is already at work.
var ErrBusy = errors.New("another computer is at work")

const (
	MsgHello   = 'h' // to the server: FarHello
	MsgWelcome = 'w' // to the computer: FarWelcome
	msgMake    = 'm' // to the computer: farMake
	msgEnough  = 'e' // to the computer: the number of a video nobody needs any more
	msgImage   = 'i' // to the computer: 16 bytes of name, and a picture
	msgShow    = 's' // to the computer: farShow
	msgTick    = 't' // to the computer: see farTick
	msgCamera  = 'c' // to the computer: farCamera
	msgPiece   = 'p' // to the computer: camera, recording, whether it is over, and a piece of it
	msgAgain   = 'a' // to the server: the camera has to start its recording again
	msgVideo   = 'v' // to the server: number of the video, number of the picture, FLV
	msgEnd     = 'x' // to the server: number of a video that could not be made, and why
)

// FarHello is how the computer introduces itself.
type FarHello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"`
	Name     string `json:"name"`
	System   string `json:"system"`
	Codec    string `json:"codec"`
	Card     string `json:"card"` // the graphics card, as it calls itself
	// The newer codecs it can make, each with its encoder.
	Newer map[string]string `json:"newer,omitempty"`

	ID    uint `json:"-"`
	Here  bool `json:"-"` // it is the graphics card of this server
	Limit int  `json:"-"` // kbps its line can send. 0: all it needs
}

// FarWelcome is the answer. The program has to be the same version as the server: the two draw the same pictures.
type FarWelcome struct {
	Station string            `json:"station"`
	Texts   map[string]string `json:"texts"`
	Fonts   []string          `json:"fonts"`
	Update  bool              `json:"update"` // get the program again, then come back
	Wait    string            `json:"wait"`   // busy, off: come back later
}

type farMake struct {
	Job     uint32
	Quality Quality
	First   int64
	Apart   bool // nobody watches it, so nobody is told about it
}

type farShow struct {
	ID          uint32
	Version     int
	Look        Look
	Card        Card
	Photo, Logo string
	Cover       string
	Start       float64
	Clip        *farClip
}

type farClip struct {
	Name string
	At   float64
	N    int64
	Mute bool
}

type farCamera struct {
	ID     int64
	Lag    float64
	Found  bool
	Over   float64
	Closed bool
	Shown  []Turn
}

// farTick is a moment without its sound.
type farTick struct {
	Job    uint32
	Show   uint32
	N, At  int64 // At in nanoseconds since 1970
	Camera int64
	Parts  uint8 // which of the bars follow
}

// Far is a computer that makes videos for this station.
type Far struct {
	FarHello
	Since time.Time
	Sent  rate.Meter // to it
	Got   rate.Meter // from it

	pipe Pipe
	out  chan []byte
	done chan struct{}
	stop context.CancelFunc
	sent atomic.Bool // away, by somebody of the station

	mu     sync.Mutex
	jobs   map[uint32]chan pic
	takes  map[uint32]Quality // what each of them is, when it is for who watches
	job    uint32
	shown  []*shown // the last ones, with their numbers
	shows  []uint32
	show   uint32
	names  map[image.Image]string
	there  map[string]bool // pictures it has
	clips  map[string]string
	camera *Camera
	filmed farCamera
	taken  map[*take]bool
}

// Serve gives the videos of the station to a computer, until it goes away.
func (e *Engine) Serve(ctx context.Context, p Pipe, hello FarHello) error {
	if old := e.Helper(); old != nil && (!old.Here || hello.Here) { // a computer takes the place of the card of this server
		ask, done := context.WithTimeout(ctx, 3*time.Second)
		alive := old.pipe.Alive(ask)
		done()
		if alive && e.Helper() == old {
			return ErrBusy
		}
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	f := &Far{FarHello: hello, Since: time.Now(), pipe: p, takes: map[uint32]Quality{}, out: make(chan []byte, 2048), done: make(chan struct{}), stop: stop, jobs: map[uint32]chan pic{}, names: map[image.Image]string{}, there: map[string]bool{}, clips: map[string]string{}, taken: map[*take]bool{}}
	e.mu.Lock()
	old := e.far
	e.far = f
	list := []*encoder{}
	for _, x := range e.encoders {
		list = append(list, x)
	}
	e.mu.Unlock()
	if old != nil { // it does not answer any more
		old.stop()
	}
	for _, x := range list {
		x.divide()
	}
	defer func() {
		e.mu.Lock()
		if e.far == f {
			e.far = nil
		}
		e.mu.Unlock()
		f.leave()
	}()
	go func() {
		defer stop()
		for {
			select {
			case b := <-f.out:
				if err := p.Send(ctx, b); err != nil {
					return
				}
				f.Sent.Add(len(b))
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		b, err := p.Receive(ctx)
		if err != nil {
			return err
		}
		f.Got.Add(len(b))
		if len(b) < 1 {
			continue
		}
		switch body := b[1:]; b[0] {
		case msgVideo:
			if len(body) < 12+16 {
				continue
			}
			tags := flv.Split(body[12:])
			if len(tags) != 1 || tags[0].Kind() != flv.Picture || !tags[0].Setup() && !tags[0].Shown() {
				return errors.New("the video that arrives cannot be read")
			}
			n := int64(binary.BigEndian.Uint64(body[4:]))
			if tags[0].Setup() {
				n = -1
			}
			f.give(binary.BigEndian.Uint32(body), pic{n, tags[0]})
		case msgEnd:
			if len(body) >= 4 {
				e.Log.Warn("the computer could not make a video", "computer", f.Name, "said", string(body[4:min(len(body), 1000)]))
				f.finish(binary.BigEndian.Uint32(body))
			}
		case msgAgain:
			f.mu.Lock()
			c := f.camera
			f.mu.Unlock()
			if c != nil {
				c.again()
			}
		}
	}
}

// Helper is the computer that is connected, if there is one.
func (e *Engine) Helper() *Far { e.mu.Lock(); defer e.mu.Unlock(); return e.far }

// Expect says that a computer may come: what is started from now on is ready for it, and nobody notices when it arrives.
func (e *Engine) Expect(yes bool) { e.expects.Store(yes) }

// Dismiss sends it away. It may come back at once.
func (f *Far) Dismiss() { f.sent.Store(true); f.stop() }

// Clip is the file behind a name that was given to the computer.
func (f *Far) Clip(name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.clips[name]
	return p, ok
}

func (f *Far) leave() {
	f.stop()
	close(f.done)
	f.mu.Lock()
	defer f.mu.Unlock()
	for n, ch := range f.jobs {
		close(ch)
		delete(f.jobs, n)
	}
}

// Codecs are the newer ones it can make.
func (f *Far) Codecs() []string { return slices.Sorted(maps.Keys(f.Newer)) }

// makesIt tells whether it can make a video like this.
func (f *Far) makesIt(q Quality) bool {
	return (q.Codec == "" || f.Newer[q.Codec] != "") && f.fits(q)
}

// fits tells whether the line of the computer can carry one more video. What goes out in H.264 in place of it is about to end.
func (f *Far) fits(q Quality) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	sum := q.Video
	for _, o := range f.takes {
		if q.Codec == "" || o != q.plain() {
			sum += o.Video
		}
	}
	return f.Limit <= 0 || sum <= f.Limit
}

// give hands over a picture. With nobody taking them they are thrown away: whoever decides sees that they do not arrive.
func (f *Far) give(job uint32, p pic) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch := f.jobs[job]; ch != nil {
		select {
		case ch <- p:
		default:
		}
	}
}

func (f *Far) finish(job uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.takes, job)
	if ch := f.jobs[job]; ch != nil {
		close(ch)
		delete(f.jobs, job)
	}
}

// tell sends a message, unless too many are waiting already: a connection that cannot carry them is of no use.
func (f *Far) tell(kind byte, body []byte) bool {
	select {
	case f.out <- append([]byte{kind}, body...):
		return true
	case <-f.done:
		return false
	default:
		f.stop()
		return false
	}
}

func (f *Far) tellAs(kind byte, v any) bool {
	b, err := json.Marshal(v)
	return err == nil && f.tell(kind, b)
}

// makes asks for the pictures of a video, from that moment on. apart: they are not for who watches, see encoder.card.
func (f *Far) makes(ctx context.Context, q Quality, l *trail, from int64, apart bool) *maker {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan pic, 16*FPS)
	f.mu.Lock()
	select {
	case <-f.done:
		close(ch)
		f.mu.Unlock()
		return &maker{far: f, pics: ch, stop: cancel, since: time.Now(), last: time.Now()}
	default:
	}
	f.job++
	job := f.job
	if f.jobs[job] = ch; !apart {
		f.takes[job] = q
	}
	f.mu.Unlock()
	f.tellAs(msgMake, farMake{job, q, q.pictureAt(from), apart})
	go func() {
		defer f.tell(msgEnough, binary.BigEndian.AppendUint32(nil, job))
		l.follow(ctx, from, func(_ int64, t tick) bool {
			return ctx.Err() == nil && f.moment(job, &t, q.fps() > FPS)
		})
	}()
	now := time.Now()
	return &maker{far: f, pics: ch, since: now, last: now, stop: func() { cancel(); f.finish(job) }}
}

// moment tells the computer what there is to see at a moment.
func (f *Far) moment(job uint32, t *tick, quick bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	show, ok := f.known(t.show)
	if !ok {
		return false
	}
	if !t.apart {
		f.watch(t)
	}
	h := farTick{Job: job, Show: show, N: t.n, At: t.at.UnixNano()}
	if t.camera != nil {
		h.Camera = t.camera.ID
	}
	bars := []*[Bands]float32{t.levels, nil, nil}
	if quick {
		bars[1], bars[2] = t.smooth[0], t.smooth[1]
	}
	for i, b := range bars {
		if b != nil {
			h.Parts |= 1 << i
		}
	}
	b := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(make([]byte, 0, 40+4*Bands), h.Job), h.Show)
	for _, v := range []int64{h.N, h.At, h.Camera} {
		b = binary.BigEndian.AppendUint64(b, uint64(v))
	}
	b = append(b, h.Parts)
	for _, x := range bars {
		if x != nil {
			for _, v := range x {
				b = binary.BigEndian.AppendUint32(b, math.Float32bits(v))
			}
		}
	}
	return f.tell(msgTick, b)
}

func readTick(b []byte) (h farTick, bars [3]*[Bands]float32, ok bool) {
	if len(b) < 33 {
		return h, bars, false
	}
	h = farTick{Job: binary.BigEndian.Uint32(b), Show: binary.BigEndian.Uint32(b[4:]), N: int64(binary.BigEndian.Uint64(b[8:])), At: int64(binary.BigEndian.Uint64(b[16:])), Camera: int64(binary.BigEndian.Uint64(b[24:])), Parts: b[32]}
	b = b[33:]
	for i := range bars {
		if h.Parts>>i&1 == 0 {
			continue
		}
		if len(b) < 4*Bands {
			return h, bars, false
		}
		bars[i] = &[Bands]float32{}
		for k := range bars[i] {
			bars[i][k] = math.Float32frombits(binary.BigEndian.Uint32(b[4*k:]))
		}
		b = b[4*Bands:]
	}
	return h, bars, true
}

// known gives the number of what is shown, after telling the computer about it if it is new. With f.mu held.
func (f *Far) known(s *shown) (uint32, bool) {
	if i := slices.Index(f.shown, s); i >= 0 {
		return f.shows[i], true
	}
	f.show++
	m := farShow{ID: f.show, Version: s.version, Look: s.look, Card: s.card, Start: s.start}
	m.Look.Photo, m.Look.Logo, m.Card.Cover = nil, nil, nil
	for to, img := range map[*string]image.Image{&m.Photo: s.look.Photo, &m.Logo: s.look.Logo, &m.Cover: s.card.Cover} {
		var ok bool
		if *to, ok = f.picture(img); !ok {
			return 0, false
		}
	}
	if c := s.clip; c != nil {
		sum := sha256.Sum256([]byte(c.path))
		name := hex.EncodeToString(sum[:16])
		if len(f.clips) > 200 {
			clear(f.clips)
		}
		f.clips[name] = c.path
		m.Clip = &farClip{name, c.at, c.n, c.mute}
	}
	f.shown, f.shows = append(f.shown, s), append(f.shows, f.show)
	if len(f.shown) > 8 {
		f.shown, f.shows = f.shown[1:], f.shows[1:]
	}
	return f.show, f.tellAs(msgShow, m)
}

// picture sends a picture the computer does not have yet, and tells its name. With f.mu held.
func (f *Far) picture(img image.Image) (string, bool) {
	if img == nil {
		return "", true
	}
	if n, ok := f.names[img]; ok {
		return n, true
	}
	var b bytes.Buffer
	var err error
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	} else {
		err = png.Encode(&b, img)
	}
	if err != nil {
		return "", true
	}
	sum := sha256.Sum256(b.Bytes())
	name := hex.EncodeToString(sum[:16])
	if len(f.names) > 60 {
		clear(f.names)
		clear(f.there)
	}
	f.names[img] = name
	if f.there[name] {
		return name, true
	}
	f.there[name] = true
	return name, f.tell(msgImage, append(slices.Clone(sum[:16]), b.Bytes()...))
}

// watch keeps the camera of the computer the same as this one. With f.mu held.
func (f *Far) watch(t *tick) {
	c := t.camera
	if c != f.camera {
		if f.camera != nil {
			old := f.filmed
			old.Closed = true
			f.tellAs(msgCamera, old)
		}
		f.camera, f.filmed = c, farCamera{}
		clear(f.taken)
	}
	if c == nil {
		return
	}
	c.moment(t.n, 0) // it also keeps the delay right
	c.mu.Lock()
	now := farCamera{ID: c.ID, Lag: c.lag, Found: c.found || c.last >= 0, Over: c.over, Closed: c.closed, Shown: c.shown}
	was := f.filmed
	same := was.ID == now.ID && math.Abs(was.Lag-now.Lag) < 0.001 && was.Found == now.Found && was.Over == now.Over && was.Closed == now.Closed && len(was.Shown) == len(now.Shown) && (len(now.Shown) == 0 || was.Shown[len(was.Shown)-1].At == now.Shown[len(now.Shown)-1].At)
	now.Shown = slices.Clone(c.shown)
	takes := slices.Clone(c.takes)
	c.mu.Unlock()
	if !same {
		f.filmed = now
		f.tellAs(msgCamera, now)
	}
	maps.DeleteFunc(f.taken, func(k *take, _ bool) bool { return !slices.Contains(takes, k) })
	for _, k := range takes {
		if f.taken[k] || !k.whole() {
			continue
		}
		f.taken[k] = true
		w := &farTake{f: f, head: binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(nil, uint64(c.ID)), math.Float64bits(k.at))}
		go func() { k.copy(c.ctx, w) }()
	}
}

// farTake sends a recording as it comes.
type farTake struct {
	f    *Far
	head []byte
}

func (w *farTake) Write(b []byte) (int, error) {
	if !w.f.tell(msgPiece, slices.Concat(w.head, []byte{0}, b)) {
		return 0, io.ErrClosedPipe
	}
	return len(b), nil
}

func (w *farTake) Close() error {
	w.f.tell(msgPiece, slices.Concat(w.head, []byte{1}))
	return nil
}

// There is the other side: the computer that draws and encodes.
type There struct {
	Pipe  Pipe
	Codec string
	Newer map[string]string        // see FarHello
	Clip  func(name string) string // where the film of a track can be read from
	Say   func(event string, args ...any)

	mu      sync.Mutex
	jobs    map[uint32]*thereJob
	images  map[string]image.Image
	order   []string
	shows   map[uint32]*shown
	cameras map[int64]*Camera
	Made    atomic.Int64 // pictures
}

type thereJob struct {
	quality Quality
	ticks   chan tick
	stop    context.CancelFunc
}

// FilmsFrom says how the program opens the films: from the server, through an address of this computer.
func FilmsFrom(open func(path string) []string) { filmsFrom = open }

// keep puts aside a picture that came. The server forgets them long before: see picture. One that it sends again, such as the photo
// behind everything, is the last to go.
func (h *There) keep(name string, img image.Image) {
	h.order = slices.DeleteFunc(h.order, func(n string) bool { return n == name })
	if h.order = append(h.order, name); len(h.order) > 200 {
		delete(h.images, h.order[0])
		h.order = h.order[1:]
	}
	h.images[name] = img
}

// Run works for the server until the connection ends.
func (h *There) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	h.jobs, h.images, h.shows, h.cameras = map[uint32]*thereJob{}, map[string]image.Image{}, map[uint32]*shown{}, map[int64]*Camera{}
	out := make(chan []byte, 1024)
	go func() {
		defer stop()
		for {
			select {
			case b := <-out:
				if h.Pipe.Send(ctx, b) != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	send := func(b []byte) bool {
		select {
		case out <- b:
			return true
		case <-ctx.Done():
			return false
		}
	}
	defer func() {
		for _, c := range h.cameras {
			c.Close()
		}
	}()
	for {
		b, err := h.Pipe.Receive(ctx)
		if err != nil {
			return err
		}
		if len(b) < 1 {
			continue
		}
		body := b[1:]
		switch b[0] {
		case msgMake:
			var m farMake
			if err := json.Unmarshal(body, &m); err != nil {
				return err
			}
			if q := m.Quality; min(q.Size.W, q.Size.H) < 16 || max(q.Size.W, q.Size.H) > 4096 || (q.Size.W|q.Size.H)&1 != 0 || q.fps() < 10 || q.fps() > 60 || q.Video < 50 || q.Video > 100000 || m.First < 0 {
				return errors.New("a video that cannot be made")
			}
			h.start(ctx, m, send)
		case msgEnough:
			if len(body) == 4 {
				h.end(binary.BigEndian.Uint32(body))
			}
		case msgImage:
			if len(body) > 16 {
				if c, _, err := image.DecodeConfig(bytes.NewReader(body[16:])); err != nil || c.Width*c.Height > 60e6 {
					continue
				}
				if img, _, err := image.Decode(bytes.NewReader(body[16:])); err == nil {
					h.keep(hex.EncodeToString(body[:16]), img)
				}
			}
		case msgShow:
			var m farShow
			if err := json.Unmarshal(body, &m); err != nil {
				return err
			}
			s := &shown{version: m.Version, look: m.Look, card: m.Card, start: m.Start}
			if x := h.images[m.Photo]; x != nil {
				s.look.Photo = x
			}
			if x := h.images[m.Logo]; x != nil {
				s.look.Logo = x
			}
			if x := h.images[m.Cover]; x != nil {
				s.card.Cover = x
			}
			if c := m.Clip; c != nil {
				s.clip = &located{path: h.Clip(c.Name), at: c.At, n: c.N, mute: c.Mute}
			}
			for _, o := range h.shows { // the same film goes on: see painter.paint
				if o.clip != nil && s.clip != nil && *o.clip == *s.clip {
					s.clip = o.clip
				}
			}
			h.shows[m.ID] = s
			delete(h.shows, m.ID-16)
		case msgCamera:
			var m farCamera
			if err := json.Unmarshal(body, &m); err != nil {
				return err
			}
			c := h.camera(m.ID, send)
			c.mirror(m)
			if m.Closed {
				c.Close()
				delete(h.cameras, m.ID)
			}
		case msgPiece:
			if len(body) < 17 {
				continue
			}
			c := h.camera(int64(binary.BigEndian.Uint64(body)), send)
			c.receive(math.Float64frombits(binary.BigEndian.Uint64(body[8:])), body[17:], body[16] == 1)
		case msgTick:
			t, bars, ok := readTick(body)
			j := h.job(t.Job)
			if !ok || j == nil || h.shows[t.Show] == nil {
				continue
			}
			select {
			case j.ticks <- tick{n: t.N, levels: bars[0], smooth: [2]*[Bands]float32{bars[1], bars[2]}, at: time.Unix(0, t.At), show: h.shows[t.Show], camera: h.cameras[t.Camera]}:
			default: // too much for this computer: the server does it
				h.end(t.Job)
				send(append(binary.BigEndian.AppendUint32([]byte{msgEnd}, t.Job), "too slow"...))
			}
		}
	}
}

func (h *There) camera(id int64, send func([]byte) bool) *Camera {
	c := h.cameras[id]
	if c == nil {
		c = NewCamera(0, func() { send([]byte{msgAgain}) })
		c.ID = id
		h.cameras[id] = c
	}
	return c
}

func (h *There) job(n uint32) *thereJob { h.mu.Lock(); defer h.mu.Unlock(); return h.jobs[n] }

func (h *There) end(n uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if j := h.jobs[n]; j != nil {
		j.stop()
		delete(h.jobs, n)
	}
}

func (h *There) start(ctx context.Context, m farMake, send func([]byte) bool) {
	ctx, stop := context.WithCancel(ctx)
	j := &thereJob{quality: m.Quality, ticks: make(chan tick, 5*FPS), stop: stop}
	h.mu.Lock()
	h.jobs[m.Job] = j
	h.mu.Unlock()
	say := h.Say
	if m.Apart {
		say = func(string, ...any) {}
	}
	say("start", "width", m.Quality.Size.W, "height", m.Quality.Size.H, "fps", m.Quality.fps(), "kbps", m.Quality.Video, "codec", flv.Names[m.Quality.codec()])
	go func() {
		defer stop()
		var said tail
		q := m.Quality
		q.Steady = true // every picture goes through the graphics card: it does not mind
		n := int64(0)
		encoder := h.Codec
		if q.Codec != "" {
			encoder = h.Newer[q.Codec]
		}
		err := q.make(ctx, encoder, false, m.First, j.ticks, &said, func(p pic) bool {
			if p.number >= 0 { // in order, without looking at the time: every one of them comes out
				p.number = m.First + n
				n++
				h.Made.Add(1)
			}
			b := append(make([]byte, 0, 13+len(p.tag)), msgVideo)
			b = binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint32(b, m.Job), uint64(p.number))
			return send(append(b, p.tag...))
		})
		if ctx.Err() == nil {
			why := said.String()
			if why == "" && err != nil {
				why = err.Error()
			}
			say("failed", "said", why)
			send(append(binary.BigEndian.AppendUint32([]byte{msgEnd}, m.Job), why...))
		} else {
			say("stop", "width", m.Quality.Size.W, "height", m.Quality.Size.H)
		}
		h.end(m.Job)
	}()
}

// mirror makes this camera behave as the one of the server.
func (c *Camera) mirror(m farCamera) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.found, c.lag, c.shown, c.over = m.Found, m.Lag, m.Shown, m.Over
	if !m.Found { // nothing to see yet
		c.shown = nil
		c.found = true
	}
}

// receive adds a piece to a recording of the camera of the server.
func (c *Camera) receive(at float64, b []byte, over bool) {
	c.mu.Lock()
	var t *take
	for _, k := range c.takes {
		if k.at == at {
			t = k
		}
	}
	if t == nil && !c.closed {
		t = &take{at: at, born: time.Now(), more: make(chan struct{})}
		if n := len(c.takes); n > 0 {
			c.takes[n-1].end()
		}
		if c.takes = append(c.takes, t); len(c.takes) > 3 {
			c.takes = c.takes[1:]
		}
	}
	c.mu.Unlock()
	if t == nil {
		return
	}
	if len(b) > 0 {
		t.add(b)
	}
	if over {
		t.end()
	}
}
