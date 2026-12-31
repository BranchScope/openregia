package stream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Opus is the sound of a station as the calls want it: encoded once for all of them, straight from the master, at the
// most that Opus can hold. The program of the calls sends these packets as they are: nothing is compressed a second time.
type Opus struct {
	Master func() *Mount

	mu   sync.Mutex
	stop context.CancelFunc // nil while it sleeps
	head []byte             // the two pages every Ogg stream begins with
	last [][]byte           // the pages of the last moments
	out  map[chan []byte]struct{}
	left time.Time // when the last one went away
}

const (
	opusRate    = 48000
	opusKbps    = 510              // the most a packet of 20 milliseconds can hold, and every one is filled
	opusReserve = 2                // seconds that whoever arrives receives at once
	opusPages   = opusReserve * 50 // one packet per page
	opusRest    = 10 * time.Second
)

// OpusFilter brings the samples of the master to the rate of Opus without touching anything a person can hear.
const OpusFilter = "aresample=filter_size=64:cutoff=0.98"

// OpusArgs are the settings of the encoder for the calls.
func OpusArgs() []string {
	return []string{"-c:a", "libopus", "-b:a", strconv.Itoa(opusKbps) + "k", "-vbr", "off", "-application", "audio", "-frame_duration", "20", "-compression_level", "10", "-ar", strconv.Itoa(opusRate), "-ac", "2"}
}

// Join gives the pages of an endless Ogg file. The channel closes when the station stops, or if whoever reads falls behind.
func (o *Opus) Join() (<-chan []byte, func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stop == nil {
		m := o.Master()
		if m == nil {
			return nil, nil, errors.New("there is no sound")
		}
		ctx, cancel := context.WithCancel(context.Background())
		o.stop, o.head, o.last, o.out = cancel, nil, nil, map[chan []byte]struct{}{}
		go o.run(ctx, cancel, m)
	}
	ch := make(chan []byte, 10*50)
	if o.head != nil {
		ch <- o.head
	}
	for _, p := range o.last {
		ch <- p
	}
	o.out[ch] = struct{}{}
	return ch, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if _, ok := o.out[ch]; ok {
			delete(o.out, ch)
			close(ch)
			o.left = time.Now()
		}
	}, nil
}

func (o *Opus) run(ctx context.Context, cancel func(), m *Mount) {
	err := o.encode(ctx, cancel, m)
	cancel()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.out) > 0 && err != nil {
		slog.Warn("the sound for the calls stopped", "error", err)
	}
	for ch := range o.out {
		close(ch)
	}
	o.stop, o.out = nil, nil
}

func (o *Opus) encode(ctx context.Context, cancel func(), m *Mount) error {
	args := []string{"-v", "error", "-fflags", "+nobuffer", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", strconv.Itoa(masterRate), "-ac", "2", "-i", "pipe:0", "-af", OpusFilter}
	cmd := exec.CommandContext(ctx, "ffmpeg", append(append(args, OpusArgs()...), "-page_duration", "20000", "-flush_packets", "1", "-f", "ogg", "pipe:1")...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sound, leave := m.TapFrom(opusReserve)
	go func() {
		defer cancel()
		defer leave()
		for {
			select {
			case b, ok := <-sound:
				if !ok {
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
			case <-time.After(30 * time.Second): // the station stopped
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	r := bufio.NewReaderSize(out, 1<<16)
	for n := 0; err == nil; n++ {
		var p []byte
		if p, err = readPage(r); err == nil && !o.share(p[:len(p):len(p)], n < 2) {
			break
		}
	}
	cancel()
	_ = cmd.Wait()
	if errors.Is(err, io.EOF) || ctx.Err() != nil {
		return nil
	}
	return err
}

// share hands a page to everybody. false: nobody has been there for a while.
func (o *Opus) share(p []byte, head bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if head {
		o.head = append(o.head[:len(o.head):len(o.head)], p...)
	} else if o.last = append(o.last, p); len(o.last) > opusPages {
		o.last = o.last[1:]
	}
	for ch := range o.out {
		select {
		case ch <- p:
		default:
			delete(o.out, ch)
			close(ch)
			o.left = time.Now()
		}
	}
	return len(o.out) > 0 || time.Since(o.left) < opusRest
}
