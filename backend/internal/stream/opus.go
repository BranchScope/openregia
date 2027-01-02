package stream

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"openregia/internal/audio"
)

// Opus is the sound of a station as the calls want it: encoded once for all of them, straight from the master, at the
// most that Opus can hold. The program of the calls sends these packets as they are: nothing is compressed a second time.
type Opus struct {
	Master func() *Mount

	mu   sync.Mutex
	stop context.CancelFunc // nil while it sleeps
	head []byte             // the two pages every Ogg stream begins with
	last []Said             // the pages of the last moments
	hz   Hz                 // of the sound they were made from
	out  map[chan Said]struct{}
	left time.Time // when the last one went away
}

// Said is a page of the sound for the calls. The ones at the beginning of the file, with no sound, have no number.
type Said struct {
	Page []byte
	At   time.Time // when it is on air
	N    int64     // its place in the broadcast, in pieces of 20 milliseconds: the count goes on after an update
}

// Packet is what there is in the page.
func (s Said) Packet() []byte { return s.Page[27+int(s.Page[26]):] }

const (
	opusRate    = 48000
	opusKbps    = 510              // the most a packet of 20 milliseconds can hold, and every one is filled
	opusReserve = 2                // seconds that whoever arrives receives at once
	opusPages   = opusReserve * 50 // one packet per page
	opusRest    = 10 * time.Second
	opusEvery   = 50 // packets a second: every encoder begins at a multiple of their samples
	// OpusLead is how much the sound that comes out is later than the one that went in.
	OpusLead = 312 * time.Second / opusRate
)

// OpusFilter brings the samples of the master to the rate of Opus without touching anything a person can hear.
const OpusFilter = "aresample=filter_size=64:cutoff=0.98"

// OpusArgs are the settings of the encoder for the calls.
func OpusArgs() []string { return opusArgs(opusKbps) }

func opusArgs(kbps int) []string {
	return []string{"-c:a", "libopus", "-b:a", strconv.Itoa(kbps) + "k", "-vbr", "off", "-application", "audio", "-frame_duration", "20", "-compression_level", "10", "-ar", strconv.Itoa(opusRate), "-ac", "2"}
}

// Join gives the pages of an endless Ogg file. The channel closes when the station stops, or if whoever reads falls behind.
func (o *Opus) Join() (<-chan Said, func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stop == nil {
		m := o.Master()
		if m == nil {
			return nil, nil, errors.New("there is no sound")
		}
		ctx, cancel := context.WithCancel(context.Background())
		o.stop, o.head, o.last, o.out = cancel, nil, nil, map[chan Said]struct{}{}
		go o.run(ctx, cancel, m)
	}
	ch := make(chan Said, 10*50)
	if o.head != nil {
		ch <- Said{Page: o.head}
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
	// Without "nobuffer": it throws away the first 4096 samples, and what is in each packet would not be what its number says.
	args := []string{"-v", "error", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", m.Hz().String(), "-ac", "2", "-i", "pipe:0", "-af", OpusFilter}
	cmd := exec.CommandContext(ctx, "ffmpeg", append(append(args, OpusArgs()...), "-page_duration", "20000", "-flush_packets", "1", "-f", "ogg", "pipe:1")...)
	together(cmd)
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
	m.wake(opusReserve)
	sound, leave := m.follow(max(m.position()-m.Hz().Of(opusReserve), 0))
	clock := opusClock{hz: m.Hz()}
	o.mu.Lock()
	o.hz = clock.hz
	o.mu.Unlock()
	go func() {
		skip := int64(-1)
		defer cancel()
		defer leave()
		for {
			select {
			case c, ok := <-sound:
				if !ok {
					return
				}
				if c.till == 0 || len(c.data)%masterBlock != 0 { // its header
					continue
				}
				if skip < 0 {
					step := clock.step()
					skip = (step - c.begins()%step) % step
					clock.start((c.begins() + skip) / step)
				}
				n := min(skip, int64(len(c.data)/masterBlock))
				skip -= n
				clock.heard(c.at, c.till)
				b := c.data[n*masterBlock:]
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
		if p, err = readPage(r); err == nil {
			s := Said{Page: p[:len(p):len(p)]}
			if n > 1 {
				s.N, s.At = clock.of(int64(n - 2))
			}
			if !o.share(s, n < 2) {
				break
			}
		}
	}
	cancel()
	_ = cmd.Wait()
	if errors.Is(err, io.EOF) || ctx.Err() != nil {
		return nil
	}
	return err
}

// opusClock knows when each packet is on air. The sound arrives in pieces, some of them late: the ones that were not tell the time.
type opusClock struct {
	hz    Hz
	mu    sync.Mutex
	first int64        // the number of the first packet
	zero  [2]time.Time // when sample 0 of the broadcast was on air, as the last seconds say
	since time.Time
}

// step is how many samples there are in a packet.
func (c *opusClock) step() int64 { return int64(c.hz.Num() / opusEvery) }

func (c *opusClock) start(first int64) { c.mu.Lock(); c.first = first; c.mu.Unlock() }

func (c *opusClock) heard(at time.Time, till int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	zero := at.Add(-c.hz.Time(till))
	if zero.Sub(c.zero[0]) > 250*time.Millisecond { // the station was silent for a while
		c.zero = [2]time.Time{}
	}
	if c.zero[0].IsZero() || at.Sub(c.since) > 4*time.Second { // the two clocks are not the same: what was true long ago is not any more
		c.zero[1], c.zero[0], c.since = c.zero[0], zero, at
	}
	if zero.Before(c.zero[0]) {
		c.zero[0] = zero
	}
}

func (c *opusClock) of(packet int64) (n int64, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	zero := c.zero[0]
	if old := c.zero[1]; !old.IsZero() && old.Before(zero) && zero.Sub(old) < 200*time.Millisecond {
		zero = old
	}
	n = c.first + packet
	return n, zero.Add(time.Duration(n)*(time.Second/opusEvery) - OpusLead)
}

// OpusNumber is the first packet that begins at a place of the broadcast or later, and where that is.
func OpusNumber(pos int64, hz Hz) (n, at int64) {
	step := int64(hz.Num() / opusEvery)
	n = (pos + step - 1) / step
	return n, n * step
}

// When tells when a place of the broadcast is on air, as the packets for the calls say. Zero: nobody is listening to them.
func (o *Opus) When(pos int64) (at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if n := len(o.last); o.stop != nil && n > 0 {
		s := o.last[n-1]
		at = s.At.Add(OpusLead + o.hz.Time(pos-s.N*int64(o.hz.Num()/opusEvery)))
	}
	return
}

// OpusPackets encodes some samples of the master in packets for the calls.
func OpusPackets(ctx context.Context, kbps int, hz Hz, pcm []byte) (out [][]byte, err error) {
	cmd := audio.Command(ctx, "ffmpeg", append(append([]string{"-v", "error", "-f", "s16le", "-ar", hz.String(), "-ac", "2", "-i", "pipe:0", "-af", OpusFilter}, opusArgs(kbps)...), "-page_duration", "20000", "-f", "ogg", "pipe:1")...)
	cmd.Stdin = bytes.NewReader(pcm)
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	r := bufio.NewReader(bytes.NewReader(b))
	for n := 0; ; n++ {
		p, err := readPage(r)
		if err != nil {
			break
		}
		if n > 1 {
			out = append(out, Said{Page: p}.Packet())
		}
	}
	return out, nil
}

// share hands a page to everybody. false: nobody has been there for a while.
func (o *Opus) share(p Said, head bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if head {
		o.head = append(o.head[:len(o.head):len(o.head)], p.Page...)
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
