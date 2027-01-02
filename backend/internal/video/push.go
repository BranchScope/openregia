package video

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/carry"
	"openregia/internal/flv"
	"openregia/internal/rate"
	"openregia/internal/stream"
)

// push sends the video to one platform, and tries again when the connection breaks.
type push struct {
	out   Output
	newer *choice // when the live asked for a newer codec. Only run touches it, and comeBack while run waits for it
	stop  context.CancelFunc
	log   *slog.Logger
	lead  atomic.Int64 // how far ahead it has run
	sent  rate.Meter
	times atomic.Int64
	gone  chan struct{} // closed once it left
	shelf *Shelf        // of the public page
	hold  atomic.Bool   // it leaves because OpenRegia is about to start again: see carry
	apart atomic.Bool   // who keeps the connection stays when this program goes
	ahead atomic.Int64  // what comes now is ahead of its time, and this is how many bytes of it there is room for: see Engine.Ahead

	mu      sync.Mutex
	st      State
	quality Quality // of what it sends now
}

// newPush starts sending to a platform, once the push that was there before has left. newer is the encoder of the codec that the live
// asked for, when it is not the one of x.
func newPush(o Output, x, newer *encoder, log *slog.Logger, before *push, shelf *Shelf) *push {
	ctx, cancel := context.WithCancel(context.Background())
	p := &push{out: o, stop: cancel, log: log, st: State{Status: Connecting, Since: time.Now()}, quality: x.q, gone: make(chan struct{}), shelf: shelf}
	if newer != nil {
		p.newer = &choice{x: newer}
	}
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

func (p *push) sends() Quality { p.mu.Lock(); defer p.mu.Unlock(); return p.quality }

func (p *push) set(s Status, err string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.Status != s || p.st.Error != err {
		p.st.Status, p.st.Error, p.st.Since = s, err, time.Now()
	}
}

// onAir is set by the platform, and may have begun before this program did.
func (p *push) onAir(since time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.Status != OnAir {
		p.st.Status, p.st.Error, p.st.Since = OnAir, "", since
	}
}

// use says which encoder a connection gets.
func (p *push) use(x *encoder) {
	c := p.newer
	p.log.Info("video output", "output", p.out.ID, "codec", x.q.codec())
	p.mu.Lock()
	defer p.mu.Unlock()
	c.on, p.quality, p.st.Instead = x, x.q, ""
	if x != c.x {
		if p.st.Instead = "computer"; c.never || c.refused > 1 {
			p.st.Instead = "platform"
		}
	}
}

func (p *push) run(ctx context.Context, x *encoder) {
	wait := 3 * time.Second
	good := time.Now() // the last time it was on air
	for ctx.Err() == nil {
		at := time.Now()
		said := p.send(ctx, x)
		if ctx.Err() != nil {
			break
		}
		if said == changed {
			p.set(Connecting, "")
			continue
		}
		wasOn := p.state().Status == OnAir
		if c := p.newer; c != nil {
			if !strings.Contains(said, "Cannot open connection") { // nobody was there to judge the codec
				c.ended(wasOn && time.Since(p.state().Since) > 30*time.Second)
			}
			c.forget()
		}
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
	if p.newer != nil {
		p.newer.forget()
	}
	if p.shelf != nil {
		p.shelf.empty()
	}
}

// vanished is how long to stay away after a connection broke. The platform did not hear a goodbye, and keeps the old
// stream for a while (Telegram for 10 seconds): coming back sooner shows an empty picture to everybody.
const vanished = 12 * time.Second

func (p *push) send(ctx context.Context, x *encoder) string {
	if p.out.URL != "" {
		return p.carry(ctx, x)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "1",
		"-f", "flv", "-probesize", "4M", "-analyzeduration", "3M", "-i", "pipe:0"}
	if p.out.Opus {
		args = append(args, "-thread_queue_size", "1024", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "-i", "pipe:3", "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy")
		args = append(args, stream.OpusArgs()...)
	} else {
		args = append(args, "-map", "0:v:0", "-map", "0:a:0", "-c", "copy")
	}
	if p.out.Dir != "" {
		if err := os.MkdirAll(p.out.Dir, 0o755); err != nil {
			return err.Error()
		}
		// One at every complete picture.
		run, first := p.shelf.open(p.out.Dir)
		args = append(args, "-f", "hls", "-hls_time", "0.5", "-hls_list_size", "12", "-hls_flags", "independent_segments+omit_endlist+temp_file",
			"-start_number", strconv.Itoa(first), "-hls_segment_filename", p.out.Dir+"/"+run+"_%d.ts", p.out.Dir+"/video.m3u8")
	} else {
		to := p.out.File
		if fi, err := os.Stat(to); err == nil && fi.Size() > 0 { // the encoder started again: what is already there is not touched
			return "stopped"
		}
		args = append(args, "-f", "matroska", to)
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
	cmd.Cancel, cmd.WaitDelay = in.Close, 4*time.Second
	var sound *os.File
	if p.out.Opus {
		out, in, err := os.Pipe()
		if err != nil {
			return err.Error()
		}
		defer out.Close()
		cmd.ExtraFiles, sound = []*os.File{out}, in
	}
	if err := cmd.Start(); err != nil {
		if sound != nil {
			_ = sound.Close()
		}
		return err.Error()
	}
	p.times.Add(1)
	var feed, pcm chan []byte
	var leave func()
	switch {
	case sound == nil && p.shelf != nil:
		feed, leave = x.joinMarked()
	case sound == nil:
		feed, leave = x.join()
	default:
		feed, pcm, leave = x.joinPlain()
		go func() {
			defer sound.Close()
			for b := range pcm {
				if _, err := sound.Write(b); err != nil {
					cancel()
					return
				}
			}
		}()
	}
	defer leave()
	slow := atomic.Bool{}
	go func() {
		defer in.Close()
		var pieces <-chan []byte
		if p.shelf != nil {
			pieces = p.fill(ctx, feed)
		} else {
			pieces = p.asDue(ctx, feed)
		}
		for {
			select {
			case b, ok := <-pieces:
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

// held is how long a platform sees the card before the live ends, when OpenRegia does not come back.
const held = 10 * time.Minute

// carry hands the video to who keeps the connection with the platform: see package carry.
func (p *push) carry(ctx context.Context, x *encoder) string {
	l, err := carry.Open(carry.Order{ID: p.out.ID, Station: p.out.Station, To: p.out.URL, Hold: int(held.Seconds()), FPS: x.q.fps(), Rate: x.q.rate()})
	if err != nil {
		return err.Error()
	}
	defer l.Leave()
	p.times.Add(1)
	p.apart.Store(l.Apart)
	defer p.apart.Store(false)
	over, stop := context.WithCancel(ctx)
	defer stop()
	fresh, tire := context.WithCancel(over) // until the connection is too old: see longest
	defer tire()
	said, was := make(chan string, 1), make(chan string, 1)
	go func() {
		defer stop()
		for e := range l.Events {
			if e.Here {
				was <- e.Codec
			}
			if e.OnAir {
				p.onAir(e.Since)
				defer time.AfterFunc(time.Until(e.Since.Add(x.long)), tire).Stop()
			}
			if e.Closed {
				said <- cmp.Or(e.Said, "closed")
				return
			}
		}
		said <- "closed"
	}()
	from, turn := &begun{x: x}, false // turn: the live goes on with another codec, or for another while, on another connection
	var back chan *begun              // the newer codec, when it is time to go back to it
	if c := p.newer; c != nil {
		before := ""
		select {
		case before = <-was:
		case <-over.Done():
		}
		from, c.on = c.choose(over, x, before), nil
		if over.Err() == nil {
			p.use(from.x)
		}
		turn = before != "" && before != from.x.q.codec()
		if from.x != c.x && !turn {
			back = make(chan *begun, 1)
			go c.comeBack(over, back)
			defer func() { // it may have got it ready for nothing
				stop()
				for b := range back {
					b.leave()
				}
			}()
		}
	}
	go p.refreshCard(over, from.x, l)
	for over.Err() == nil && !turn { // again when the encoder starts over: the platform does not notice
		next, err := p.feed(fresh, from, l, back)
		if err != nil {
			break
		}
		if c := p.newer; c != nil {
			if c.next = next; next != nil || c.lost(over, from.x, x) {
				turn = over.Err() == nil
			}
		}
		turn = turn || fresh.Err() != nil && over.Err() == nil
	}
	if from.pieces != nil {
		from.leave()
	}
	if ctx.Err() != nil || turn {
		if l.Apart && p.hold.Load() {
			return ""
		}
		_ = l.Bye()
	}
	select {
	case s := <-said:
		if turn {
			return changed
		}
		return s
	case <-time.After(6 * time.Second):
		return "closed"
	}
}

// feed gives the video of an encoder to a line, until one of the two ends, or until another encoder is ready to take its place.
func (p *push) feed(ctx context.Context, from *begun, l *carry.Line, back <-chan *begun) (*begun, error) {
	now := *from
	*from = begun{x: now.x} // the next time it starts over
	if now.pieces == nil {
		now.pieces, now.leave = now.x.joinMarked()
	}
	defer now.leave()
	started, runs, size := false, false, 0
	var since time.Time // it runs, from that piece on
	var zero int64
	pass := func(b []byte) error {
		p.sent.Add(len(b))
		if room := p.ahead.Load(); room > 0 {
			if !runs {
				runs, since, zero = true, time.Now(), flv.Tag(b).At()
				if err := l.Ahead(); err != nil {
					return err
				}
			}
			if size += len(b); int64(size) > room { // enough: the last pictures repeat
				p.lead.Store(int64(farthest))
				return nil
			}
			p.lead.Store(int64(time.Duration(flv.Tag(b).At()-zero)*time.Millisecond - time.Since(since)))
		}
		if !started {
			started = true
			return l.Start(b[len(flv.Opening):])
		}
		return l.Piece(b)
	}
	if now.first != nil {
		if err := pass(now.first); err != nil {
			return nil, err
		}
	}
	for {
		select {
		case b, ok := <-now.pieces:
			if !ok {
				return nil, nil
			}
			if err := pass(b); err != nil {
				return nil, err
			}
		case b, ok := <-back:
			if ok {
				return b, nil
			}
			back = nil
		case <-ctx.Done():
			return nil, nil
		}
	}
}

// refreshCard keeps ready what the platform shows while OpenRegia is away, with the look the video has now.
func (p *push) refreshCard(ctx context.Context, x *encoder, l *carry.Line) {
	defer caught()
	made := -1
	for wait := 2 * time.Second; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Minute
		look, card, n := x.away()
		if n == made || card.Title == "" {
			continue
		}
		look.Bars, card.Started = false, time.Now()
		b, err := x.card(ctx, look, card)
		if errors.Is(err, errAway) { // it is about to come
			wait = 2 * time.Second
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				p.log.Warn("the card for the updates could not be made", "err", err)
			}
			continue
		}
		if l.Card(b) != nil {
			return
		}
		made = n
	}
}

// still makes a couple of seconds of video out of one picture, with silence.
func (q Quality) still(ctx context.Context, f *frame) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s, err := startSender(ctx, q)
	if err != nil {
		return nil, err
	}
	n := 2 * q.fps()
	go func() {
		defer s.sound.Close()
		silence := make([]byte, 4*PerTick/2)
		for range 2*FPS + FPS/2 { // some more, so that the last pieces are not cut short
			if _, err := s.sound.Write(silence); err != nil {
				return
			}
		}
	}()
	go func() {
		defer s.pictures.Close()
		if !q.Steady {
			_, _ = s.pictures.Write(ivfOpening(q.Size, q.fps()))
		}
		for i := range n {
			if !q.Steady {
				_, _ = s.pictures.Write(ivfHeading(len(f.pix), int64(i)))
			}
			if _, err := s.pictures.Write(f.pix); err != nil {
				return
			}
		}
	}()
	var out bytes.Buffer
	r := bufio.NewReaderSize(s.video, 1<<16)
	if _, err := r.Discard(len(flv.Opening)); err == nil {
		_, _ = io.Copy(&out, r)
	}
	if err := s.wait(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// asDue hands over the pieces of a video as they come and, when it runs ahead, each at its moment: who watches from here knows nothing
// of it. See Engine.Ahead.
func (p *push) asDue(ctx context.Context, from <-chan []byte) <-chan []byte {
	to := make(chan []byte)
	go func() {
		defer close(to)
		var list [][]byte
		var late time.Duration // from the moment of a piece to when it comes, usually
		at := func(b []byte) time.Duration { return time.Duration(flv.Tag(b).At()) * time.Millisecond }
		zero, first := time.Now(), true
		for from != nil || len(list) > 0 {
			var out chan []byte
			var next []byte
			var due <-chan time.Time
			if len(list) > 0 {
				if wait := at(list[0]) + late - time.Since(zero); p.ahead.Load() > 0 && wait > 0 {
					due = time.After(wait)
				} else {
					out, next = to, list[0]
				}
			}
			select {
			case b, ok := <-from:
				switch {
				case !ok:
					from = nil
				case first: // how to read it, and the first picture
					first = false
					select {
					case to <- b:
					case <-ctx.Done():
						return
					}
				default:
					if list = append(list, b); p.ahead.Load() == 0 {
						late += (time.Since(zero) - at(b) - late) / 30
					}
				}
			case out <- next:
				list = list[1:]
			case <-due:
			case <-ctx.Done():
				return
			}
		}
	}()
	return to
}
