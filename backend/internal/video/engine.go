package video

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"maps"
	"math"
	"os/exec"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/audio"
	"openregia/internal/rate"
	"openregia/internal/stream"
)

// Output is a place that receives the video.
type Output struct {
	ID      string
	Station string // its short name
	Quality Quality
	URL     string // rtmp:// or rtmps://, key included
	Dir     string // or a folder, for HLS
	File    string // or a file. When it exists already the rest goes in another one
	Opus    bool   // the calls want this sound: they send it as it is
	Secret  string // hidden from messages
}

type Status string

const (
	Connecting Status = "connecting"
	OnAir      Status = "on_air"
	Failed     Status = "error"
)

type State struct {
	Status Status    `json:"status"`
	Error  string    `json:"error,omitempty"` // what ffmpeg said
	Since  time.Time `json:"since"`

	Instead string `json:"instead,omitempty"` // why H.264 goes out in place of the codec the live asked for: no "computer" makes it, or the "platform" did not take it
}

// Clip is the video of a track.
type Clip struct {
	Path    string
	Started time.Time
	Length  float64
	Start   float64 // where the track begins inside the file
	Sound   bool    // its picture is not wanted: only the position matters, for the lyrics
}

// Engine makes the video of one station, as long as somebody needs it.
type Engine struct {
	// Listen starts following the sound of the station. It returns the pieces as they come, the format, and a way to stop.
	Listen func() (sound <-chan []byte, format string, stop func(), ok bool)
	// Follow is the same for plain samples with their place in the broadcast, from one of them on: see stream.Mount. Listen is for when
	// there are none.
	Follow  func(from int64) (sound <-chan stream.Stretch, stop func(), ok bool)
	Count   uint64            // says which count those places belong to. It is the same after an update
	Shelves map[string]*Shelf // the pieces of each output with a folder. The program before this one may have left some
	Back    time.Time         // when this program took the place of another one, which was making the same videos
	Log     *slog.Logger

	mu       sync.Mutex
	look     Look
	card     Card
	clip     *Clip
	camera   *Camera
	version  int  // grows when look, card or clip change
	pause    Card // what the platforms show while OpenRegia is away
	looks    int  // grows when the look or that card change
	outputs  map[string]*push
	leaving  map[string]*push // the last one that was closed, by output
	encoders map[Quality]*encoder
	song     Song
	beats    beats
	cancel   context.CancelFunc
	done     chan struct{}
	far      *Far // the computer that makes the videos, if there is one
	expects  atomic.Bool
	placed   atomic.Bool          // the sound that arrives has its place
	tape     atomic.Pointer[Tape] // the video runs ahead with this
}

func (e *Engine) Show(l Look, c Card, clip *Clip) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !reflect.DeepEqual(l, e.look) {
		e.looks++
	}
	e.look, e.card, e.clip = l, c, clip
	e.version++
}

// Pause sets the card that the platforms show while OpenRegia is started again.
func (e *Engine) Pause(c Card) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pause.Title != c.Title || e.pause.Artist != c.Artist {
		e.pause = c
		e.looks++
	}
}

func (e *Engine) away() (Look, Card, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.look, e.pause, e.looks
}

// Film shows a camera in the video, or no longer with nil.
func (e *Engine) Film(c *Camera) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.camera = c
}

// Set starts and stops what is needed to serve exactly these outputs. With watched it also follows the sound for the
// devices that draw the video by themselves: see Beats.
func (e *Engine) Set(want []Output, watched bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.outputs == nil {
		e.outputs, e.leaving, e.encoders = map[string]*push{}, map[string]*push{}, map[Quality]*encoder{}
	}
	for id, p := range e.outputs {
		if !slices.Contains(want, p.out) {
			p.close()
			e.leaving[id] = p
			delete(e.outputs, id)
		}
	}
	used := map[Quality]bool{}
	for _, o := range want {
		for _, q := range []Quality{o.Quality.plain(), o.Quality} { // both when it asks for a newer codec: the one nobody takes sleeps
			if used[q] = true; e.encoders[q] == nil {
				e.encoders[q] = e.newEncoder(q)
			}
		}
		if e.outputs[o.ID] == nil {
			var newer *encoder
			if o.Quality.Codec != "" {
				newer = e.encoders[o.Quality]
			}
			var shelf *Shelf
			if o.Dir != "" {
				if shelf = e.Shelves[o.ID]; shelf == nil {
					shelf = newShelf()
				}
				if e.Shelves == nil {
					e.Shelves = map[string]*Shelf{}
				}
				e.Shelves[o.ID] = shelf
			}
			e.outputs[o.ID] = newPush(o, e.encoders[o.Quality.plain()], newer, e.Log, e.leaving[o.ID], shelf)
		}
	}
	for q, x := range e.encoders {
		if !used[q] {
			x.close()
			delete(e.encoders, q)
		}
	}
	switch {
	case (len(want) > 0 || watched) && e.cancel == nil:
		ctx, cancel := context.WithCancel(context.Background())
		e.cancel, e.done = cancel, make(chan struct{})
		go e.run(ctx, e.done)
	case len(want) == 0 && !watched && e.cancel != nil:
		e.cancel()
		e.cancel, e.song = nil, Song{}
	}
}

// Lives are the videos on their way to a platform, with the samples per second of their sound.
func (e *Engine) Lives() map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]int{}
	for id, p := range e.outputs {
		if p.out.URL != "" {
			out[id] = p.out.Quality.rate()
		}
	}
	return out
}

// Leave ends everything here, while the platforms keep the card that says it is coming back.
func (e *Engine) Leave() {
	e.mu.Lock()
	for _, p := range e.outputs {
		p.hold.Store(true)
	}
	e.mu.Unlock()
	e.Close()
}

// Close ends everything, and gives every platform the time to hear it.
func (e *Engine) Close() {
	e.Set(nil, false)
	e.mu.Lock()
	leaving := slices.Collect(maps.Values(e.leaving))
	e.mu.Unlock()
	for _, p := range leaving {
		<-p.gone
	}
}

// Wait gives an output that has just been taken away the time to finish.
func (e *Engine) Wait(id string) {
	e.mu.Lock()
	p := e.leaving[id]
	e.mu.Unlock()
	if p != nil {
		<-p.gone
	}
}

// States tells how each output is doing.
func (e *Engine) States() map[string]State {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]State{}
	for id, p := range e.outputs {
		out[id] = p.state()
	}
	return out
}

// Late counts the frames skipped because the processor could not keep up.
func (e *Engine) Late() (n int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, x := range e.encoders {
		n += x.late.Load()
	}
	return n
}

// Flow is what goes out to one output.
type Flow struct {
	State
	Quality Quality      `json:"-"`
	Sent    rate.Reading `json:"sent"`
	Times   int64        `json:"times"` // connections opened so far
}

// Flows tells what goes to each output, and Encoders how each encoder is doing.
func (e *Engine) Flows() map[string]Flow {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]Flow{}
	for id, p := range e.outputs {
		out[id] = Flow{State: p.state(), Quality: p.sends(), Sent: p.sent.Read(), Times: p.times.Load()}
	}
	return out
}

type EncoderFlow struct {
	Quality Quality      `json:"-"`
	Sent    rate.Reading `json:"sent"`
	Late    int64        `json:"late"`         // frames skipped because the processor could not keep up
	By      string       `json:"by,omitempty"` // the computer that makes it, when it is not this server
}

func (e *Engine) Encoders() []EncoderFlow {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []EncoderFlow{}
	for q, x := range e.encoders {
		if x.asleep.Load() {
			continue
		}
		f := EncoderFlow{Quality: q, Sent: x.sent.Read(), Late: x.late.Load()}
		if by := x.by.Load(); by != nil {
			f.By = by.Name
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b EncoderFlow) int { return b.Quality.Video - a.Quality.Video })
	return out
}

// follow keeps the jar full: ffmpeg turns whatever the station sends into plain samples.
func (e *Engine) follow(ctx context.Context, j *jar) {
	next := int64(-1)
	for began := time.Now(); ctx.Err() == nil; {
		if e.Follow != nil {
			from := next
			if from < 0 { // at once all that is needed, and some more to choose where to begin
				from = -3250
			}
			if sound, stop, ok := e.Follow(from); ok {
				next = e.pour(ctx, sound, next, j)
				stop()
				select {
				case <-ctx.Done():
				case <-time.After(100 * time.Millisecond):
				}
				began = time.Now()
				continue
			}
			if time.Since(began) < 5*time.Second { // a station that starts: an address may be there a moment before
				time.Sleep(100 * time.Millisecond)
				continue
			}
		}
		if sound, format, stop, ok := e.Listen(); ok {
			e.listen(ctx, sound, format, j)
			stop()
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (e *Engine) listen(ctx context.Context, sound <-chan []byte, format string, j *jar) {
	better := time.NewTicker(10 * time.Second) // it is only for when the other one is not there
	defer better.Stop()
	stopped := time.NewTimer(15 * time.Second)
	defer stopped.Stop()
	from := []string{"-fflags", "nobuffer", "-probesize", "64k", "-analyzeduration", "500000", "-f", format}
	if rate, ok := strings.CutPrefix(format, "pcm"); ok { // see stream.Master
		from = []string{"-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", cmp.Or(rate, "44100"), "-ac", "2"}
	}
	e.decode(ctx, from, j, -1, func(in io.Writer) {
		for {
			select {
			case b, ok := <-sound:
				if !ok {
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
				stopped.Reset(15 * time.Second)
			case <-better.C:
				if e.Follow == nil {
					continue
				}
				if _, stop, ok := e.Follow(-1); ok {
					stop()
					return
				}
			case <-stopped.C: // the station stopped: start again with a fresh decoder
				return
			case <-ctx.Done():
				return
			}
		}
	})
}

// decode turns what feed writes into the samples of the videos. at is the place of the first one, or -1.
func (e *Engine) decode(ctx context.Context, from []string, j *jar, at int64, feed func(io.Writer)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := append([]string{"-v", "error"}, from...)
	cmd := exec.CommandContext(ctx, "ffmpeg", append(args, "-i", "pipe:0", "-af", "aresample=filter_size=64:cutoff=0.98",
		"-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "-flush_packets", "1", "pipe:1")...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	go func() {
		defer cancel()
		defer in.Close()
		feed(in)
	}()
	e.beats.restart()
	buf, s := make([]byte, 16384), make([]int16, 8192)
	r := bufio.NewReaderSize(out, 65536)
	for {
		n, err := io.ReadAtLeast(r, buf, 4)
		if err != nil {
			break
		}
		for n%4 != 0 { // keep the two channels together
			b, err := r.ReadByte()
			if err != nil {
				break
			}
			buf[n] = b
			n++
		}
		for i := range n / 2 {
			s[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
		}
		j.put(s[:n/2], at)
		if at >= 0 {
			at += int64(n / 4)
		}
		if e.tape.Load() == nil { // otherwise it is for later
			e.beats.put(s[:n/2], time.Now())
		}
	}
	_ = cmd.Wait()
}

type tick struct {
	n      int64
	place  int64 // of its first sample in the broadcast. Below zero: nobody knows
	pcm    []byte
	levels *[Bands]float32
	smooth [2]*[Bands]float32 // where the bars were one step ago and where they are now, for the videos with more pictures
	after  float64            // seconds from the beginning of the step, for the same videos
	at     time.Time          // the moment of the broadcast shown in this frame
	show   *shown
	camera *Camera
	apart  bool // it is not a moment of the broadcast: see encoder.card
}

// shown is what the encoders must draw, until something changes.
type shown struct {
	version int
	look    Look
	card    Card
	start   float64 // where the track begins inside the file
	clip    *located
}

// located is a video whose position was found by comparing its sound with the one on air.
type located struct {
	path string
	at   float64 // seconds into the file at frame n
	n    int64
	mute bool // no picture: see Clip.Sound
}

// later is a moment inside the same step.
func (t tick) later(after float64) tick {
	t.after = after
	t.at = t.at.Add(time.Duration(after * float64(time.Second)))
	return t
}

// picture is the number of the picture of this moment, in a video with so many of them in a second.
func (t *tick) picture(fps int) int64 {
	return int64(math.Floor((float64(t.n)/FPS+t.after)*float64(fps) + 0.01))
}

// bars is how high they are at this moment. With more pictures they move at every one of them.
func (t *tick) bars(fps int) *[Bands]float32 {
	from, to := t.smooth[0], t.smooth[1]
	if fps <= FPS || from == nil {
		return t.levels
	}
	var now [Bands]float32
	for i := range now {
		now[i] = from[i] + (to[i]-from[i])*float32(t.after*FPS)
	}
	return &now
}

// position tells how far into its file the track is, in this frame.
func (t *tick) position() float64 {
	if l := t.show.clip; l != nil {
		return l.at + float64(t.n-l.n)/FPS + t.after
	}
	return t.at.Sub(t.show.card.Started).Seconds() + t.show.start
}

// caught, deferred, keeps a mistake in the video from stopping the whole program: the music goes on.
func caught() {
	if r := recover(); r != nil {
		slog.Error("internal error in the video", "err", r, "stack", string(debug.Stack()))
	}
}

func (e *Engine) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	for e.work(ctx); ctx.Err() == nil; e.work(ctx) { // it ended before its time: see caught
		time.Sleep(time.Second)
	}
}

func (e *Engine) work(ctx context.Context) {
	defer caught()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	j, m, quick := newJar(), &meter{}, &meter{quick: true}
	defer j.run(false)
	go e.follow(ctx, j)
	if e.Follow != nil { // the sound is there at once: the video begins with it, not with silence
		for end := time.Now().Add(3 * time.Second); !j.full() && time.Now().Before(end) && ctx.Err() == nil; {
			time.Sleep(5 * time.Millisecond)
		}
	}
	start := time.Now()
	hurry := start.Add(3 * time.Second) // until then it may run, to keep in reserve only the sound it needs
	var tape *Tape                      // it runs ahead, with this
	pcm := make([]int16, PerTick)
	heard := make([]float32, 0, past*2) // the last seconds of sound, at 4 kHz
	var thin slower
	var show *shown
	var levels *[Bands]float32
	var smooth [2]*[Bands]float32
	found := make(chan *located, 1)
	var next time.Time // when to look for the position of the video
	tries := 0
	late := float64(reserve) / (Rate * 2) // seconds between the broadcast and this picture
	for n := int64(0); ctx.Err() == nil; n++ {
		if was := tape; e.tape.Load() != nil {
			if tape = e.tape.Load(); was == nil {
				j.run(true)
			}
			hurry = time.Time{}
			e.notTooFar(ctx, start, n)
		} else {
			if !hurry.IsZero() && time.Now().Before(hurry) && j.held() > float64(reserve)/(Rate*2)+1.0/FPS {
				start = time.Now().Add(-time.Duration(n) * time.Second / FPS)
			} else {
				hurry = time.Time{}
			}
			time.Sleep(time.Until(start.Add(time.Duration(n) * time.Second / FPS)))
		}
		runs := tape != nil || !hurry.IsZero()
		if time.Since(start.Add(time.Duration(n)*time.Second/FPS)) > 5*time.Second { // the computer was asleep
			start = time.Now().Add(-time.Duration(n) * time.Second / FPS)
		}
		if tape == nil {
			late += (max(j.held(), 0.5) - late) / (3 * FPS)
		}
		place, _ := j.take(pcm)
		m.add(pcm)
		if len(heard) >= past*2 {
			heard = append(heard[:0], heard[len(heard)-past:]...)
		}
		heard = thin.add(pcm, heard)
		if n%2 == 0 { // the bars move 15 times per second: the eye is happy and the encoder works less
			v := m.measure()
			levels = &v
		}
		e.mu.Lock()
		if tape != nil && show != nil {
			if s := tape.scene(place, show, n); s != nil {
				show = s
			}
		} else if show == nil || show.version != e.version {
			old := show
			show = &shown{version: e.version, look: e.look, card: e.card}
			if e.clip != nil {
				show.start = e.clip.Start
			}
			switch {
			case e.clip == nil:
				next = time.Time{}
			case old != nil && old.clip != nil && old.clip.path == e.clip.Path && old.clip.mute == e.clip.Sound && old.card.Started.Equal(e.card.Started):
				show.clip = old.clip // only something around it changed
			default:
				next, tries = time.Now().Add(4*time.Second), 0
			}
		}
		clip, camera := e.clip, e.camera
		list := make([]*encoder, 0, len(e.encoders))
		more := false
		for _, x := range e.encoders {
			if !x.asleep.Load() {
				list = append(list, x)
				more = more || x.q.fps() > FPS
			}
		}
		e.mu.Unlock()
		if more {
			quick.add(pcm)
			v := quick.measure()
			smooth[0], smooth[1] = smooth[1], &v
		}
		if camera != nil && n%(FPS/2) == 0 {
			camera.compare(heard, n)
		}
		if !next.IsZero() && time.Now().After(next) && clip != nil {
			next = time.Time{}
			if tries++; tries <= 4 {
				piece := slices.Clone(heard[max(0, len(heard)-Rate/slow*5/2):])
				go func() {
					defer caught()
					at := locate(ctx, clip, piece, n, time.Since(clip.Started).Seconds()+clip.Start)
					select {
					case found <- at:
					case <-ctx.Done():
					}
				}()
			}
		}
		select {
		case at := <-found:
			if at == nil {
				next = time.Now().Add(5 * time.Second)
			} else if clip != nil && at.path == clip.Path && at.mute == clip.Sound {
				s := *show
				s.clip = at
				show = &s
			}
		default:
		}
		now := time.Now()
		if tape != nil {
			now = start.Add(time.Duration(n) * time.Second / FPS)
		}
		t := tick{n: n, place: place, pcm: make([]byte, 2*len(pcm)), levels: levels, smooth: smooth, at: now.Add(-time.Duration(late * float64(time.Second))), show: show, camera: camera}
		if n%(FPS/2) == 0 && tape == nil {
			if camera != nil {
				camera.place(n, t.at)
			}
			e.mu.Lock()
			e.song = Song{Started: show.card.Started, At: t.at, Position: t.position(), Lyrics: show.card.Lyrics}
			e.mu.Unlock()
		}
		for i, v := range pcm {
			binary.LittleEndian.PutUint16(t.pcm[2*i:], uint16(v))
		}
		for _, x := range list {
			if runs {
				select {
				case x.ticks <- t:
				case <-time.After(opening): // it has stopped
				case <-ctx.Done():
				}
				continue
			}
			select {
			case x.ticks <- t:
			default: // sound and picture skip together, so they stay in step
				x.late.Add(1)
			}
		}
	}
}

// locate compares the last sound on air, which ended at frame n, with the file.
func locate(ctx context.Context, c *Clip, piece []float32, n int64, guess float64) *located {
	from := max(0, guess-9)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-ss", strconv.FormatFloat(from, 'f', 3, 64), "-t", "14"}, audio.In(c.Path),
		[]string{"-map", "0:a:0", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "pipe:1"})...).Output()
	if err != nil {
		return nil
	}
	pcm := make([]int16, len(raw)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	at, score := find(piece, new(slower).add(pcm, nil))
	if score < 0.5 {
		return nil
	}
	return &located{path: c.Path, mute: c.Sound, at: from + float64(at+len(piece))*slow/Rate, n: n}
}

func (e *Engine) newEncoder(q Quality) *encoder {
	ctx, cancel := context.WithCancel(context.Background())
	x := &encoder{q: q, long: longest, away: e.away, helper: e.Helper, expects: &e.expects, count: e.Count, back: e.Back, ahead: func() bool { return e.tape.Load() != nil }, ticks: make(chan tick, FPS/2), stop: cancel, log: e.Log, out: map[chan []byte]*receiver{}, head: map[byte][]byte{}, wake: make(chan struct{}, 1)}
	x.asleep.Store(true)
	go x.run(ctx)
	return x
}

// tail keeps the last lines a program wrote.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	if len(t.b) > 1200 {
		t.b = append(t.b[:0], t.b[len(t.b)-1200:]...)
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
