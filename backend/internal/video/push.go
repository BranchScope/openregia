package video

import (
	"bufio"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/rate"
)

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
