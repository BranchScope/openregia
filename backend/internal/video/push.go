package video

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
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
	stop  context.CancelFunc
	log   *slog.Logger
	sent  rate.Meter
	times atomic.Int64
	gone  chan struct{} // closed once it left
	hold  atomic.Bool   // it leaves because OpenRegia is about to start again: see carry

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

// onAir is set by the platform, and may have begun before this program did.
func (p *push) onAir(since time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.Status != OnAir {
		p.st = State{Status: OnAir, Since: since}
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
		_ = os.RemoveAll(p.out.Dir)
		if err := os.MkdirAll(p.out.Dir, 0o755); err != nil {
			return err.Error()
		}
		defer os.RemoveAll(p.out.Dir)
		args = append(args, "-f", "hls", "-hls_time", "1", "-hls_list_size", "12", "-hls_delete_threshold", "6", "-hls_flags", "delete_segments+independent_segments+omit_endlist+temp_file",
			"-hls_segment_filename", p.out.Dir+"/video"+strconv.FormatInt(time.Now().Unix(), 36)+"_%d.ts", p.out.Dir+"/video.m3u8")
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
	if sound == nil {
		feed, leave = x.join()
	} else {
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

// held is how long a platform sees the card before the live ends, when OpenRegia does not come back.
const held = 10 * time.Minute

// carry hands the video to who keeps the connection with the platform: see package carry.
func (p *push) carry(ctx context.Context, x *encoder) string {
	l, err := carry.Open(carry.Order{ID: p.out.ID, To: p.out.URL, Hold: int(held.Seconds()), FPS: x.q.fps(), Rate: x.q.rate()})
	if err != nil {
		return err.Error()
	}
	defer l.Leave()
	p.times.Add(1)
	over, stop := context.WithCancel(ctx)
	defer stop()
	said := make(chan string, 1)
	go func() {
		defer stop()
		for e := range l.Events {
			if e.OnAir {
				p.onAir(e.Since)
			}
			if e.Closed {
				said <- cmp.Or(e.Said, "closed")
				return
			}
		}
		said <- "closed"
	}()
	go p.refreshCard(over, x, l)
	for over.Err() == nil { // again when the encoder starts over: the platform does not notice
		if err := p.feed(over, x, l); err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		if l.Apart && p.hold.Load() {
			return ""
		}
		_ = l.Bye()
	}
	select {
	case s := <-said:
		return s
	case <-time.After(6 * time.Second):
		return "closed"
	}
}

// feed gives the video of an encoder to a line, until one of the two ends.
func (p *push) feed(ctx context.Context, x *encoder, l *carry.Line) error {
	pieces, leave := x.join()
	defer leave()
	first := true
	for {
		select {
		case b, ok := <-pieces:
			if !ok {
				return nil
			}
			var err error
			if first {
				err, first = l.Start(b[len(flv.Opening):]), false
			} else {
				err = l.Piece(b)
			}
			p.sent.Add(len(b))
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

// refreshCard keeps ready what the platform shows while OpenRegia is away, with the look the video has now.
func (p *push) refreshCard(ctx context.Context, x *encoder, l *carry.Line) {
	defer caught()
	made := -1
	for wait := 2 * time.Second; ; wait = time.Minute {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		look, card, n := x.away()
		if n == made || card.Title == "" {
			continue
		}
		look.Bars, card.Started = false, time.Now()
		b, err := x.q.still(ctx, preview(x.q.Size, look, card))
		if err != nil {
			p.log.Warn("the card for the updates could not be made", "err", err)
			continue
		}
		if x.apart.Load() {
			b = withHeads(b)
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
