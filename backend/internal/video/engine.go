package video

import (
	"bufio"
	"context"
	"encoding/binary"
	"image"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/audio"
	"openregia/internal/rate"
)

// threads is as many as the picture needs: every one of them costs a little more work.
func (s Size) threads() int {
	switch n := s.W * s.H; {
	case n <= 1280*720:
		return 2
	case n <= 1920*1080:
		return 4
	}
	return max(4, min(runtime.NumCPU(), 12))
}

// Quality is what one encoder makes. Every output with the same quality shares the encoder.
type Quality struct {
	Size    Size
	Video   int  // kbps
	Audio   int  // kbps
	Seconds bool // every second stands on its own: see gop
	Steady  bool // always the same weight, even when the picture hardly moves: what some platforms ask for
	Rate    int  // of the sound. 0: the one it already has
}

// gop is the distance between two complete pictures, in frames. Telegram, the calls and the public page hand the
// video out in pieces of one second.
func (q Quality) gop() int {
	if q.Seconds {
		return FPS
	}
	return 2 * FPS
}

// burst is how much the encoder may send at once, in kbits. Where every second travels on its own, one that weighs
// much more than the others arrives late.
func (q Quality) burst() int {
	if q.Seconds {
		return q.Video / 2
	}
	return q.Video * 3 / 2
}

// Output is a place that receives the video.
type Output struct {
	ID      string
	Quality Quality
	URL     string // rtmp:// or rtmps://, key included
	Dir     string // or a folder, for HLS
	File    string // or a file. When it exists already the rest goes in another one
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
	Log    *slog.Logger

	mu       sync.Mutex
	look     Look
	card     Card
	clip     *Clip
	camera   *Camera
	version  int // grows when look, card or clip change
	outputs  map[string]*push
	leaving  map[string]*push // the last one that was closed, by output
	encoders map[Quality]*encoder
	song     Song
	beats    beats
	cancel   context.CancelFunc
	done     chan struct{}
}

func (e *Engine) Show(l Look, c Card, clip *Clip) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.look, e.card, e.clip = l, c, clip
	e.version++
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
		used[o.Quality] = true
		if e.encoders[o.Quality] == nil {
			e.encoders[o.Quality] = e.newEncoder(o.Quality)
		}
		if e.outputs[o.ID] == nil {
			e.outputs[o.ID] = newPush(o, e.encoders[o.Quality], e.Log, e.leaving[o.ID])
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
		out[id] = Flow{State: p.state(), Quality: p.out.Quality, Sent: p.sent.Read(), Times: p.times.Load()}
	}
	return out
}

type EncoderFlow struct {
	Quality Quality      `json:"-"`
	Sent    rate.Reading `json:"sent"`
	Late    int64        `json:"late"` // frames skipped because the processor could not keep up
}

func (e *Engine) Encoders() []EncoderFlow {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []EncoderFlow{}
	for q, x := range e.encoders {
		if x.asleep.Load() {
			continue
		}
		out = append(out, EncoderFlow{Quality: q, Sent: x.sent.Read(), Late: x.late.Load()})
	}
	slices.SortFunc(out, func(a, b EncoderFlow) int { return b.Quality.Video - a.Quality.Video })
	return out
}

// ---------------------------------------------------------------- sound

// follow keeps the jar full: ffmpeg turns whatever the station sends into plain samples.
func (e *Engine) follow(ctx context.Context, j *jar) {
	for ctx.Err() == nil {
		if sound, format, stop, ok := e.Listen(); ok {
			e.decode(ctx, sound, format, j)
			stop()
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (e *Engine) decode(ctx context.Context, sound <-chan []byte, format string, j *jar) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	from := []string{"-fflags", "nobuffer", "-probesize", "64k", "-analyzeduration", "500000", "-f", format}
	if format == "pcm" { // see stream.Master
		from = []string{"-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", "44100", "-ac", "2"}
	}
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
		for {
			select {
			case b, ok := <-sound:
				if !ok {
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
			case <-time.After(15 * time.Second): // the station stopped: start again with a fresh decoder
				return
			case <-ctx.Done():
				return
			}
		}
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
		j.put(s[:n/2])
		e.beats.put(s[:n/2], time.Now())
	}
	_ = cmd.Wait()
}

// ---------------------------------------------------------------- clock

type tick struct {
	n      int64
	pcm    []byte
	levels *[Bands]float32
	at     time.Time // the moment of the broadcast shown in this frame
	show   *shown
	camera *Camera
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

// position tells how far into its file the track is, in this frame.
func (t *tick) position() float64 {
	if l := t.show.clip; l != nil {
		return l.at + float64(t.n-l.n)/FPS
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
	j, m := &jar{}, &meter{}
	go e.follow(ctx, j)
	start := time.Now()
	pcm := make([]int16, PerTick)
	heard := make([]float32, 0, past*2) // the last seconds of sound, at 4 kHz
	var thin slower
	var show *shown
	var levels *[Bands]float32
	found := make(chan *located, 1)
	var next time.Time // when to look for the position of the video
	tries := 0
	late := float64(reserve) / (Rate * 2) // seconds between the broadcast and this picture
	for n := int64(0); ctx.Err() == nil; n++ {
		time.Sleep(time.Until(start.Add(time.Duration(n) * time.Second / FPS)))
		if time.Since(start.Add(time.Duration(n)*time.Second/FPS)) > 5*time.Second { // the computer was asleep
			start = time.Now().Add(-time.Duration(n) * time.Second / FPS)
		}
		late += (max(j.held(), 0.5) - late) / (3 * FPS)
		j.take(pcm)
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
		if show == nil || show.version != e.version {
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
		for _, x := range e.encoders {
			if !x.asleep.Load() {
				list = append(list, x)
			}
		}
		e.mu.Unlock()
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
		t := tick{n: n, pcm: make([]byte, 2*len(pcm)), levels: levels, at: time.Now().Add(-time.Duration(late * float64(time.Second))), show: show, camera: camera}
		if n%(FPS/2) == 0 {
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

// ---------------------------------------------------------------- encoders

type encoder struct {
	q     Quality
	ticks chan tick
	stop  context.CancelFunc
	late  atomic.Int64
	log   *slog.Logger
	// While nobody receives, nothing is drawn: a platform that refuses the video must not keep a processor busy.
	asleep atomic.Bool // changes with mu held
	wake   chan struct{}

	mu   sync.Mutex
	sent rate.Meter
	out  map[chan []byte]bool // true once it received its first complete picture
	head map[byte][]byte      // what a receiver must know before anything else, by type of tag
}

func (e *Engine) newEncoder(q Quality) *encoder {
	ctx, cancel := context.WithCancel(context.Background())
	x := &encoder{q: q, ticks: make(chan tick, FPS/2), stop: cancel, log: e.Log, out: map[chan []byte]bool{}, head: map[byte][]byte{}, wake: make(chan struct{}, 1)}
	x.asleep.Store(true)
	go x.run(ctx)
	return x
}

func (x *encoder) close() { x.stop() }

func (x *encoder) join() (chan []byte, func()) {
	ch := make(chan []byte, 1536) // 20 seconds, for a network that stops and starts again
	x.mu.Lock()
	x.out[ch] = false
	x.mu.Unlock()
	select {
	case x.wake <- struct{}{}:
	default:
	}
	return ch, func() {
		x.mu.Lock()
		if _, ok := x.out[ch]; ok {
			delete(x.out, ch)
			close(ch)
		}
		x.mu.Unlock()
	}
}

func (x *encoder) run(ctx context.Context) {
	for x.awake(ctx) {
		err := x.encode(ctx)
		if x.asleep.Load() {
			continue
		}
		if err != nil && ctx.Err() == nil {
			x.log.Error("video encoder", "error", err)
		}
		x.mu.Lock() // whoever was receiving starts over with the new encoder
		for ch := range x.out {
			delete(x.out, ch)
			close(ch)
		}
		x.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// awake waits until somebody wants the video.
func (x *encoder) awake(ctx context.Context) bool {
	for ctx.Err() == nil {
		x.mu.Lock()
		if len(x.out) > 0 {
			if x.asleep.Swap(false) {
				for len(x.ticks) > 0 { // from before it fell asleep
					<-x.ticks
				}
			}
			x.mu.Unlock()
			return true
		}
		x.asleep.Store(true)
		x.mu.Unlock()
		select {
		case <-x.wake:
		case <-ctx.Done():
		}
	}
	return false
}

// doze ends the encoder after a few seconds with nobody receiving.
func (x *encoder) doze(ctx context.Context, stop func()) {
	for alone := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		x.mu.Lock()
		if alone++; len(x.out) > 0 {
			alone = 0
		}
		if alone > 4 {
			x.asleep.Store(true)
			x.mu.Unlock()
			stop()
			return
		}
		x.mu.Unlock()
	}
}

func (x *encoder) encode(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go x.doze(ctx, cancel)
	q := x.q
	size, v := strconv.Itoa(q.Size.W)+"x"+strconv.Itoa(q.Size.H), strconv.Itoa(q.Video)+"k"
	gop := strconv.Itoa(q.gop())
	x264, rate := "rc-lookahead=10:mbtree=1", Rate
	// Every picture says when it goes: see repeats.
	input := []string{"-f", "ivf"}
	if q.Steady { // the same weight all the time, so every picture must go through the encoder
		x264 = "rc-lookahead=15:mbtree=1:nal-hrd=cbr:force-cfr=1"
		input = []string{"-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", size, "-framerate", strconv.Itoa(FPS)}
	}
	if q.Rate > 0 {
		rate = q.Rate
	}
	args := append([]string{"-n", "5", "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostats", "-thread_queue_size", "4", "-probesize", "32", "-analyzeduration", "0"}, input...)
	cmd := exec.CommandContext(ctx, "nice", append(args, "-i", "pipe:0",
		"-thread_queue_size", "256", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "-i", "pipe:3",
		"-map", "0:v", "-map", "1:a",
		"-vf", "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709", // what it already is: otherwise ffmpeg converts it
		"-fps_mode", "passthrough", "-enc_time_base:v", "1:"+strconv.Itoa(FPS), "-force_key_frames", "expr:gte(t,n_forced*"+strconv.Itoa(q.gop()/FPS)+")",
		// Looking half a second ahead gives the quality of a slower preset for the price of this one.
		"-c:v", "libx264", "-preset", "superfast", "-x264-params", x264, "-bf", "0", "-profile:v", "high", "-threads", strconv.Itoa(q.Size.threads()), "-g", gop, "-keyint_min", gop, "-sc_threshold", "0",
		"-b:v", v, "-maxrate", v, "-bufsize", strconv.Itoa(q.burst())+"k", "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-c:a", "aac", "-b:a", strconv.Itoa(q.Audio)+"k", "-ar", strconv.Itoa(rate), "-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1")...)
	var said tail
	cmd.Stderr = &said
	video, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	pr, audio, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.ExtraFiles = []*os.File{pr}
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = audio.Close()
		return err
	}
	_ = pr.Close()
	// Sound and pictures travel on their own: while it starts, ffmpeg wants a lot of one without taking the other.
	pcm, frames := make(chan []byte, 4*FPS), make(chan tick, 2*FPS)
	var same repeats
	go func() {
		defer audio.Close()
		for b := range pcm {
			if _, err := audio.Write(b); err != nil {
				cancel()
				for range pcm {
				}
			}
		}
	}()
	go func() {
		defer close(pcm)
		defer close(frames)
		for {
			select {
			case <-ctx.Done():
				return
			case t := <-x.ticks:
				select {
				case frames <- t:
				case <-ctx.Done():
					return
				}
				select {
				case pcm <- t.pcm:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go func() {
		defer caught()
		defer cancel()
		defer video.Close()
		p := painter{size: q.Size}
		defer p.close()
		var f *frame
		write := func(b []byte) bool { _, err := video.Write(b); return err == nil }
		if !q.Steady && !write(ivfOpening(q.Size)) {
			return
		}
		for n := int64(0); ; n++ {
			t, ok := <-frames
			if !ok {
				return
			}
			calm := n%2 == 1 && p.calm(&t)
			if calm && !q.Steady {
				same.skip(n)
				continue
			}
			if !calm {
				f = p.paint(ctx, &t)
			}
			if !q.Steady && !write(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint32(nil, uint32(len(f.pix))), uint64(n))) || !write(f.pix) {
				return
			}
		}
	}()
	x.mu.Lock()
	clear(x.head)
	x.mu.Unlock()
	r := bufio.NewReaderSize(out, 1<<16)
	if _, err := r.Discard(len(opening)); err == nil {
		for {
			tag, err := readTag(r)
			if err != nil {
				break
			}
			same.pass(tag, x.share)
		}
	}
	err = cmd.Wait()
	if s := said.String(); s != "" && ctx.Err() == nil {
		x.log.Error("video encoder", "said", s)
	}
	return err
}

// The video travels as FLV, which is what RTMP carries: the first thing every platform reads is then complete. It used
// to be an MPEG transport stream, where the format of the sound is known only at the first piece of sound: ffmpeg opened
// the RTMP stream without it, Telegram took 44.1 kHz for granted, and played 48 kHz sound slowed down.
const opening = "FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00" // sound and pictures

const (
	soundTag   = 8
	pictureTag = 9
	factsTag   = 18
)

// readTag reads one piece of sound or one picture: 11 bytes of heading, the content, and 4 bytes with its length.
func readTag(r io.Reader) ([]byte, error) {
	var h [11]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	tag := make([]byte, 11+int(h[1])<<16+int(h[2])<<8+int(h[3])+4)
	copy(tag, h[:])
	_, err := io.ReadFull(r, tag[11:])
	return tag, err
}

// share hands out a piece of the stream. Whoever just joined starts from the first complete picture.
func (x *encoder) share(b []byte) {
	x.sent.Add(len(b))
	x.mu.Lock()
	defer x.mu.Unlock()
	kind := b[0] & 0x1f
	setup := kind == factsTag || (kind == soundTag || kind == pictureTag) && len(b) > 16 && b[12] == 0
	if setup {
		x.head[kind] = b
	}
	start := kind == pictureTag && !setup && b[11]>>4 == 1
	for ch, going := range x.out {
		p := b
		if !going {
			if !start || x.head[soundTag] == nil || x.head[pictureTag] == nil {
				continue
			}
			p = slices.Concat([]byte(opening), x.head[factsTag], x.head[pictureTag], x.head[soundTag], b)
			x.out[ch] = true
		}
		select {
		case ch <- p:
		default: // the platform takes it too slowly: better to start over than to send broken pictures
			delete(x.out, ch)
			close(ch)
		}
	}
}

// painter draws the frames of one encoder.
type painter struct {
	size Size
	show *shown
	now  *scene
	wait chan *scene // the next scene, while it is being laid out
	was  *frame      // the picture before the change
	fade int
	mix  *frame
	film *film
	lens *lens
	seen time.Time // since when the camera is there
	with bool      // the scene has room for a moving picture
	cuts []*scaler // the faces that are in it
	held *frame    // the last one, while the scene changes
}

const fadeFrames = 14

// calm tells whether nothing in the picture moves faster than the bars, which change every second frame.
func (p *painter) calm(t *tick) bool {
	if p.now == nil || p.fade > 0 || p.film != nil || p.held != nil || len(p.cuts) > 0 || p.show != t.show || t.camera.soon(t.n).On {
		return false
	}
	return p.now.sheet == nil || !p.now.sheet.moving(t.position())
}

// ivfOpening is the beginning of a stream of plain pictures, each with its own time.
func ivfOpening(s Size) []byte {
	b := []byte("DKIF\x00\x00\x20\x00I420")
	b = binary.LittleEndian.AppendUint16(b, uint16(s.W))
	b = binary.LittleEndian.AppendUint16(b, uint16(s.H))
	b = binary.LittleEndian.AppendUint32(b, FPS)
	b = binary.LittleEndian.AppendUint32(b, 1)
	return binary.LittleEndian.AppendUint64(b, 0)
}

func (p *painter) paint(ctx context.Context, t *tick) *frame {
	changed := false
	if p.show != t.show {
		old := p.show
		p.show = t.show
		if c := t.show.clip; c == nil || old == nil || old.clip != c {
			p.film.close()
			p.film = nil
			if c != nil && !c.mute {
				p.film = newFilm(ctx, c, p.box(), t.n)
			}
		}
		changed = old == nil || old.version != t.show.version
	}
	var pic *frame
	if p.film != nil {
		var end bool
		if pic, end = p.film.at(t.n); end {
			p.film.close()
			p.film, pic = nil, nil
		}
	}
	x, turn := p.filmed(ctx, t)
	var faces *frame
	switch {
	case x != nil && turn.Spot != Large:
		faces = x
		fallthrough
	case x == nil:
		p.seen = time.Time{}
	default:
		if pic = x; p.seen.IsZero() {
			p.seen = t.at
		}
	}
	soon := t.camera.soon(t.n)
	if with := pic != nil || soon.On && soon.Spot == Large; changed || with != p.with {
		p.with = with
		p.layOut(t.show, with)
	}
	early := p.wait
	if p.with && pic == nil && p.now != nil { // the room for the camera is made when its first picture is there
		early = nil
	}
	select {
	case s := <-early:
		if s == nil { // it could not be drawn
			p.wait = nil
			break
		}
		if p.now != nil {
			p.change()
		}
		p.now, p.wait, p.cuts = s, nil, nil
	default:
	}
	if p.now == nil {
		if p.wait != nil { // only for the very first frame
			p.now, p.wait = <-p.wait, nil
		}
		if p.now == nil {
			return newFrame(p.size.W, p.size.H)
		}
	}
	if p.now.clip.Empty() {
		pic = nil
	} else if pic == nil {
		pic = p.held
	}
	p.held = pic
	elapsed := t.at.Sub(p.now.card.Started).Seconds()
	if !p.seen.IsZero() && p.now.card.Length == 0 { // who is speaking is written again when the camera is turned on
		elapsed = min(elapsed, t.at.Sub(p.seen).Seconds())
	}
	p.cut(faces, turn)
	f := p.now.render(elapsed, t.position(), t.levels, pic, func(f *frame) {
		for _, x := range p.cuts {
			x.draw(f, faces)
		}
	})
	if p.fade > 0 {
		p.fade--
		p.mix.mix(f, p.was, 256*p.fade/fadeFrames)
		return p.mix
	}
	return f
}

// change keeps the picture there is, which leaves its place little by little to the next one.
func (p *painter) change() {
	if p.was == nil {
		p.was, p.mix = newFrame(p.size.W, p.size.H), newFrame(p.size.W, p.size.H)
	}
	copy(p.was.pix, p.now.stage.pix)
	p.fade = fadeFrames
}

// cut gets ready to put each face in its place, when they are not where they were.
func (p *painter) cut(faces *frame, t Turn) {
	var list []placed
	if faces != nil {
		list = p.now.places(t, faces.w, faces.h)
	}
	if slices.EqualFunc(list, p.cuts, func(a placed, b *scaler) bool { return a == b.placed }) {
		return
	}
	if len(p.cuts) == 0 && p.wait != nil { // the scene they go in is not here yet
		return
	}
	if !slices.EqualFunc(list, p.cuts, func(a placed, b *scaler) bool { return a.dst == b.dst }) {
		if p.fade == 0 {
			p.change()
		}
		if len(p.cuts) > 0 {
			p.now.wipe()
		}
	}
	p.cuts = nil
	for _, x := range list {
		p.cuts = append(p.cuts, newScaler(x))
	}
}

// box is the room for a moving picture.
func (p *painter) box() image.Rectangle { return p.size.clip(0) }

// clip is the place of a moving picture: everywhere, or across a vertical video at that height.
func (s Size) clip(y int) image.Rectangle {
	if !s.Vertical() {
		return image.Rect(0, 0, s.W, s.H)
	}
	h := s.W * 9 / 16 &^ 1
	y = min(max(y, 0), s.H-h) &^ 1
	return image.Rect(0, y, s.W, y+h)
}

// filmed is the picture of the camera, when it must be seen, and where it goes.
func (p *painter) filmed(ctx context.Context, t *tick) (*frame, Turn) {
	if p.lens != nil && p.lens.cam != t.camera {
		p.lens.close()
		p.lens = nil
	}
	if t.camera == nil {
		return nil, Turn{}
	}
	if p.lens == nil {
		p.lens = newLens(t.camera, p.box())
	}
	at, turn := t.camera.moment(t.n)
	pic := p.lens.picture(ctx, at) // also when nobody sees it: opening a recording takes a while
	if !turn.On {
		return nil, turn
	}
	return pic, turn
}

// layOut prepares the scene aside, so the video never waits for it.
func (p *painter) layOut(s *shown, clip bool) {
	ch, size := make(chan *scene, 1), p.size
	p.wait = ch
	go func() {
		defer close(ch)
		defer caught()
		ch <- newScene(size, &s.look, s.card, clip)
	}()
}

func (p *painter) close() { p.film.close(); p.lens.close() }

// film reads the video of a track, already at the right size, and gives the picture for each frame of the broadcast.
type film struct {
	from   int64 // the frame of the broadcast where the first picture goes
	pics   chan *frame
	last   *frame
	count  int64
	cancel context.CancelFunc
	ended  bool
}

func newFilm(ctx context.Context, c *located, box image.Rectangle, n int64) *film {
	ctx, cancel := context.WithCancel(ctx)
	f := &film{from: n + 2*FPS, pics: make(chan *frame, 6), cancel: cancel} // two seconds to open the file
	at := c.at + float64(f.from-c.n)/FPS
	w, h := strconv.Itoa(box.Dx()), strconv.Itoa(box.Dy())
	cmd := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "5", "ffmpeg", "-v", "error", "-threads", "2", "-ss", strconv.FormatFloat(at, 'f', 3, 64)}, audio.In(c.path), []string{"-map", "0:v:0", "-an", "-sn",
		"-vf", "fps=" + strconv.Itoa(FPS) + ",scale=" + w + ":" + h + ":force_original_aspect_ratio=decrease:force_divisible_by=2:out_color_matrix=bt709:out_range=tv,pad=" + w + ":" + h + ":(ow-iw)/2:(oh-ih)/2,setsar=1",
		"-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1"})...)
	f.read(ctx, cmd, box, nil)
	return f
}

// read starts the program and takes its pictures as they are needed.
func (f *film) read(ctx context.Context, cmd *exec.Cmd, box image.Rectangle, feed func()) {
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		close(f.pics)
		return
	}
	if feed != nil {
		go feed()
	}
	go func() {
		defer func() { close(f.pics); f.cancel(); _ = cmd.Wait() }()
		for {
			p := newFrame(box.Dx(), box.Dy())
			if _, err := io.ReadFull(out, p.pix); err != nil {
				return
			}
			select {
			case f.pics <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
}

// at returns the picture for frame n, nil while it is too early, and whether the video is over.
func (f *film) at(n int64) (pic *frame, end bool) {
	for !f.ended && f.count <= n-f.from {
		select {
		case p, ok := <-f.pics:
			if !ok {
				f.ended = true
				break
			}
			f.last = p
			f.count++
			continue
		default: // not ready yet: the last picture stays a little longer
		}
		break
	}
	if n < f.from {
		return nil, false
	}
	return f.last, f.ended
}

func (f *film) close() {
	if f != nil {
		f.cancel()
	}
}

// ---------------------------------------------------------------- outputs

// push sends the video to one platform, and tries again when the connection breaks.
type push struct {
	out   Output
	stop  context.CancelFunc
	log   *slog.Logger
	sent  rate.Meter
	times atomic.Int64
	gone  chan struct{} // closed once it left

	mu sync.Mutex
	st State
}

// newPush starts sending to a platform, once the push that was there before has left.
func newPush(o Output, x *encoder, log *slog.Logger, before *push) *push {
	ctx, cancel := context.WithCancel(context.Background())
	p := &push{out: o, stop: cancel, log: log, st: State{Status: Connecting, Since: time.Now()}, gone: make(chan struct{})}
	go func() {
		defer close(p.gone)
		if before != nil {
			<-before.gone
		}
		p.run(ctx, x)
	}()
	return p
}

func (p *push) close() { p.stop() }

func (p *push) state() State { p.mu.Lock(); defer p.mu.Unlock(); return p.st }

func (p *push) set(s Status, err string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.Status != s || p.st.Error != err {
		p.st = State{Status: s, Error: err, Since: time.Now()}
	}
}

func (p *push) run(ctx context.Context, x *encoder) {
	wait := 3 * time.Second
	good := time.Now() // the last time it was on air
	for ctx.Err() == nil {
		at := time.Now()
		said := p.send(ctx, x)
		if ctx.Err() != nil {
			return
		}
		wasOn := p.state().Status == OnAir
		if wasOn {
			good = time.Now()
		}
		if wasOn && time.Since(at) > time.Minute {
			wait = 3 * time.Second
		}
		if wasOn && p.out.URL != "" && said != "closed" {
			wait = max(wait, vanished)
		}
		if p.out.Secret != "" {
			said = strings.ReplaceAll(said, p.out.Secret, "…")
		}
		p.set(Failed, said)
		p.log.Warn("video output", "output", p.out.ID, "said", said, "again_in", wait)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		if wait = min(wait*2, time.Minute); time.Since(good) > 30*time.Minute {
			wait = 5 * time.Minute // the live is over there, perhaps, or the key has expired
		}
	}
}

// vanished is how long to stay away after a connection broke. The platform did not hear a goodbye, and keeps the old
// stream for a while (Telegram for 10 seconds): coming back sooner shows an empty picture to everybody.
const vanished = 12 * time.Second

func (p *push) send(ctx context.Context, x *encoder) string {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "1",
		"-f", "flv", "-probesize", "4M", "-analyzeduration", "3M", "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a:0", "-c", "copy"}
	if p.out.Dir != "" {
		_ = os.RemoveAll(p.out.Dir)
		if err := os.MkdirAll(p.out.Dir, 0o755); err != nil {
			return err.Error()
		}
		defer os.RemoveAll(p.out.Dir)
		args = append(args, "-f", "hls", "-hls_time", "1", "-hls_list_size", "12", "-hls_delete_threshold", "6", "-hls_flags", "delete_segments+independent_segments+omit_endlist+temp_file",
			"-hls_segment_filename", p.out.Dir+"/video"+strconv.FormatInt(time.Now().Unix(), 36)+"_%d.ts", p.out.Dir+"/video.m3u8")
	} else if p.out.File != "" {
		to := p.out.File
		if fi, err := os.Stat(to); err == nil && fi.Size() > 0 { // the encoder started again: what is already there is not touched
			return "stopped"
		}
		args = append(args, "-f", "matroska", to)
	} else {
		args = append(args, "-rw_timeout", "20000000", "-flvflags", "no_duration_filesize", "-f", "flv", p.out.URL)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var said tail
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		return err.Error()
	}
	progress, err := cmd.StdoutPipe()
	if err != nil {
		return err.Error()
	}
	// The end of the input makes ffmpeg tell the platform that the stream is over. Killing it does not.
	cmd.Cancel, cmd.WaitDelay = in.Close, 4*time.Second
	if err := cmd.Start(); err != nil {
		return err.Error()
	}
	p.times.Add(1)
	feed, leave := x.join()
	defer leave()
	slow := atomic.Bool{}
	go func() {
		defer in.Close()
		for {
			select {
			case b, ok := <-feed:
				if !ok {
					slow.Store(true)
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
				p.sent.Add(len(b))
			case <-ctx.Done():
				return
			}
		}
	}()
	for sc := bufio.NewScanner(progress); sc.Scan(); {
		k, v, _ := strings.Cut(sc.Text(), "=")
		if n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64); k == "out_time_us" && n > 4_000_000 {
			p.set(OnAir, "")
		}
	}
	err = cmd.Wait()
	switch s := said.String(); {
	case s != "":
		return s
	case slow.Load():
		return "too slow"
	case err != nil:
		return err.Error()
	}
	return "closed"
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
