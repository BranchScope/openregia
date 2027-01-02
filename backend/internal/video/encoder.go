package video

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/flv"
	"openregia/internal/rate"
)

type encoder struct {
	q     Quality
	away  func() (Look, Card, int)
	ticks chan tick
	stop  context.CancelFunc
	late  atomic.Int64
	long  time.Duration // see longest
	log   *slog.Logger
	// While nobody receives, nothing is drawn: a platform that refuses the video must not keep a processor busy.
	asleep atomic.Bool // changes with mu held
	wake   chan struct{}
	// A computer somewhere else may make the pictures: see split.go.
	helper  func() *Far
	expects *atomic.Bool
	by      atomic.Pointer[Far] // the one that is making them
	apart   atomic.Bool         // the work is divided
	again   atomic.Pointer[context.CancelFunc]
	count   uint64       // see Engine.Count
	ahead   func() bool  // the video runs: see Engine.Ahead
	back    time.Time    // see Engine.Back
	made    atomic.Int64 // while the work is divided, the moment of the last picture that left

	mu    sync.Mutex
	sent  rate.Meter
	out   map[chan []byte]*receiver
	head  map[byte][]byte // what a receiver must know before anything else, by type of tag
	heard *heard
}

// silent is how a stream with pictures alone begins.
const silent = "FLV\x01\x01\x00\x00\x00\x09\x00\x00\x00\x00"

// heard are the samples of the last pictures of a run, for who wants a sound made on its own.
type heard struct {
	pcm    [][]byte
	places []int64 // of each, in the broadcast. Below zero: nobody knows
	first  int64   // the number of the oldest
	base   int64   // the time of picture 0, in milliseconds. -1: it has not come out yet
}

// since gives the samples from that moment on. It is where a second begins, so a step begins there too.
func (p *heard) since(at int64) ([][]byte, bool) {
	n := int64(math.Round(float64(at-p.base)*FPS/1000)) - p.first
	if n < 0 || n > int64(len(p.pcm)) {
		return nil, false // it never happens: the encoder holds less than what is kept
	}
	return p.pcm[n:], true
}

type receiver struct {
	going bool        // it received its first complete picture
	marks bool        // it wants to know where the complete pictures are in the broadcast
	pcm   chan []byte // where the samples that go with the pictures end up, for who does not take the sound that comes along
}

// remembered is how many pictures the samples are kept for: many more than those inside the encoder.
const remembered = 8 * FPS

func (x *encoder) close() { x.stop() }

func (x *encoder) join() (chan []byte, func()) { return x.receive(&receiver{}) }

// joinMarked is for the carrier: see Moment there.
func (x *encoder) joinMarked() (chan []byte, func()) { return x.receive(&receiver{marks: true}) }

// joinPlain gives the pictures alone, and the samples from the first of them on. The moments come along.
func (x *encoder) joinPlain() (pictures, pcm chan []byte, leave func()) {
	r := &receiver{pcm: make(chan []byte, 20*FPS), marks: true}
	pictures, leave = x.receive(r)
	return pictures, r.pcm, leave
}

func (x *encoder) receive(r *receiver) (chan []byte, func()) {
	ch := make(chan []byte, 1536) // 20 seconds, for a network that stops and starts again
	x.mu.Lock()
	x.out[ch] = r
	x.mu.Unlock()
	select {
	case x.wake <- struct{}{}:
	default:
	}
	return ch, func() {
		x.mu.Lock()
		x.drop(ch)
		x.mu.Unlock()
	}
}

// drop sends a receiver away. With mu held.
func (x *encoder) drop(ch chan []byte) {
	r := x.out[ch]
	if r == nil {
		return
	}
	delete(x.out, ch)
	close(ch)
	if r.pcm != nil {
		close(r.pcm)
	}
}

// remember sets aside the samples of a picture, and hands them to who wants them plain.
func (x *encoder) remember(p *heard, t tick) {
	pcm := t.pcm
	x.mu.Lock()
	defer x.mu.Unlock()
	if p != x.heard {
		return // another run has begun
	}
	if p.pcm, p.places = append(p.pcm, pcm), append(p.places, t.place); len(p.pcm) > remembered {
		p.pcm, p.places, p.first = p.pcm[1:], p.places[1:], p.first+1
	}
	for ch, r := range x.out {
		if r.pcm != nil && r.going {
			select {
			case r.pcm <- pcm:
			default:
				x.drop(ch)
			}
		}
	}
}

func (x *encoder) run(ctx context.Context) {
	for x.awake(ctx) {
		began := time.Now()
		err := x.encode(ctx)
		if x.asleep.Load() {
			continue
		}
		if ctx.Err() == nil {
			x.log.Info("a video begins again", "after", time.Since(began).Round(time.Millisecond), "ahead", x.ahead())
		}
		if err != nil && ctx.Err() == nil && err != errAway {
			x.log.Error("video encoder", "error", err)
		}
		x.mu.Lock() // whoever was receiving starts over with the new encoder
		for ch := range x.out {
			x.drop(ch)
		}
		x.mu.Unlock()
		wait := 2 * time.Second
		if x.helper() != nil && !x.apart.Load() || time.Since(began) >= x.long { // see divide
			wait = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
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

// divide starts the encoder again, if it is doing all the work by itself while a computer could help.
func (x *encoder) divide() {
	if stop := x.again.Load(); stop != nil && !x.apart.Load() {
		(*stop)()
	}
}

// longest is how long an encoder goes on, and a connection with a platform: after 24 days and 20 hours the times that ffmpeg writes in an
// FLV start again from zero, and who receives the video would take everything that follows for old.
var longest = 24 * 24 * time.Hour

func (x *encoder) encode(outer context.Context) error {
	again, cancel := context.WithTimeout(outer, x.long)
	defer cancel()
	x.again.Store(&cancel)
	defer x.by.Store(nil)
	if x.apart.Store(x.q.Codec != "" || x.expects.Load() || x.helper() != nil); x.apart.Load() {
		return x.encodeApart(again)
	}
	err := x.encodeHere(again)
	if again.Err() != nil {
		return nil
	}
	return err
}

func (x *encoder) encodeHere(outer context.Context) error {
	ctx, cancel := context.WithCancel(outer)
	defer cancel()
	go x.doze(ctx, cancel)
	now := &heard{base: -1}
	x.mu.Lock()
	x.heard = now
	x.mu.Unlock()
	var begins tick // it says where the video begins in the broadcast
	select {
	case begins = <-x.ticks:
	case <-ctx.Done():
		return nil
	}
	s, err := startSender(ctx, x.q.padded(begins.place))
	if err != nil {
		return err
	}
	// Sound and pictures travel on their own: while it starts, ffmpeg wants a lot of one without taking the other.
	pcm, frames := make(chan []byte, 4*FPS), make(chan tick, 2*FPS)
	pad := x.q.padded(begins.place).pad
	same := repeats{fps: x.q.fps()}
	go x.split(ctx, begins, frames, pcm, now)
	go func() {
		defer s.sound.Close()
		_, _ = s.sound.Write(make([]byte, 4*pad))
		for b := range pcm {
			if _, err := s.sound.Write(b); err != nil {
				cancel()
				for range pcm {
				}
			}
		}
	}()
	go func() {
		defer caught()
		defer cancel()
		defer s.pictures.Close()
		x.q.draw(ctx, frames, 0, &same, s.pictures)
	}()
	x.mu.Lock()
	clear(x.head)
	x.mu.Unlock()
	r := bufio.NewReaderSize(s.video, 1<<16)
	if _, err := r.Discard(len(flv.Opening)); err == nil {
		for {
			tag, err := flv.Read(r)
			if err != nil {
				break
			}
			same.pass(tag, x.share)
		}
	}
	cancel() // when one of the two programs ends, so does the other
	err = s.wait()
	if said := s.said.String(); said != "" && outer.Err() == nil && !x.asleep.Load() {
		x.log.Error("video encoder", "said", said)
	}
	return err
}

// split hands the sound and the pictures to who takes care of each.
func (x *encoder) split(ctx context.Context, first tick, frames chan<- tick, pcm chan<- []byte, now *heard) {
	defer close(pcm)
	defer close(frames)
	for t := first; ; {
		select {
		case frames <- t:
		case <-ctx.Done():
			return
		}
		select {
		case pcm <- t.pcm:
			x.remember(now, t)
		case <-ctx.Done():
			return
		}
		select {
		case t = <-x.ticks:
		case <-ctx.Done():
			return
		}
	}
}

// draw makes the pictures and sends them to the encoder, except those that would be the same as the one before. The first
// moment that arrives is the one in which that picture of the video begins.
func (q Quality) draw(ctx context.Context, frames <-chan tick, first int64, same *repeats, to io.Writer) {
	fps := int64(q.fps())
	p := painter{size: q.Size, fps: int(fps)}
	defer p.close()
	if !q.Steady {
		if _, err := to.Write(ivfOpening(q.Size, int(fps))); err != nil {
			return
		}
	}
	var f *frame
	step, n := q.step(first), first
	for now := range frames {
		for ; n*FPS < (step+1)*fps; n++ { // the pictures that begin in this step
			t := now.later(float64(n)/float64(fps) - float64(step)/FPS)
			calm := n%2 == 1 && f != nil && p.calm(&t)
			if calm && !q.Steady {
				same.skip(n - first)
				continue
			}
			if !calm {
				f = p.paint(ctx, &t)
			}
			if !q.Steady {
				if _, err := to.Write(ivfHeading(len(f.pix), n-first)); err != nil {
					return
				}
			}
			if _, err := to.Write(f.pix); err != nil {
				return
			}
		}
		step++
	}
}

// step is the moment in which a picture begins.
func (q Quality) step(picture int64) int64 { return picture * FPS / int64(q.fps()) }

// pictureAt is the first picture that begins in a step.
func (q Quality) pictureAt(step int64) int64 {
	fps := int64(q.fps())
	return (step*fps + FPS - 1) / FPS
}

// The video travels as FLV, which is what RTMP carries: the first thing every platform reads is then complete. It used
// to be an MPEG transport stream, where the format of the sound is known only at the first piece of sound: ffmpeg opened
// the RTMP stream without it, Telegram took 44.1 kHz for granted, and played 48 kHz sound slowed down.
//
// share hands out a piece of the stream. Whoever just joined starts from the first complete picture.
func (x *encoder) share(b flv.Tag) {
	x.sent.Add(len(b))
	x.mu.Lock()
	defer x.mu.Unlock()
	if b.Setup() && hollow(b) {
		return
	}
	if b.Setup() {
		x.head[b.Kind()] = b
	}
	start := b.Whole()
	if start && x.heard != nil && x.heard.base < 0 {
		x.heard.base = b.At()
	}
	var mark flv.Tag
	if start {
		mark = x.marked(b)
	}
	for ch, r := range x.out {
		p := b
		if r.pcm != nil && b.Kind() == flv.Sound {
			continue
		}
		if !r.going {
			if !start || x.head[flv.Sound] == nil || x.head[flv.Picture] == nil {
				continue
			}
			if r.pcm == nil {
				mark := mark
				if !r.marks {
					mark = nil
				}
				p = slices.Concat([]byte(flv.Opening), x.head[flv.Facts], x.head[flv.Picture], x.head[flv.Sound], mark, b)
			} else {
				pcm, ok := x.heard.since(b.At())
				if !ok {
					continue
				}
				for _, s := range pcm {
					r.pcm <- s
				}
				p = slices.Concat([]byte(silent), x.head[flv.Facts], x.head[flv.Picture], mark, b)
			}
			r.going = true
		} else if r.marks && mark != nil {
			select {
			case ch <- mark:
			default:
			}
		}
		select {
		case ch <- p:
		default: // the platform takes it too slowly: better to start over than to send broken pictures
			x.log.Warn("a video goes out too slowly", "ahead", x.ahead())
			x.drop(ch)
		}
	}
}
