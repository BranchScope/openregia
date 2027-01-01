package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Past is what an address sent in the last minutes. It stays on the disk, so that whoever listens can go back.
type Past struct {
	Keep time.Duration

	dir   string
	stop  func()
	mu    sync.Mutex
	parts []part // about one per second
	first int64  // the number of the first of them, counting from the beginning
	more  chan struct{}
	ready chan struct{} // closed when the sound of the address is the one to keep
	goes  sync.Once
}

// part is a second or so of sound, inside one of the files.
type part struct {
	from, till time.Time
	title      string
	file       string
	at, size   int64
}

const (
	partLength = time.Second
	fileLength = time.Minute
)

// Rewindable tells whether an address can keep its past: the players start in the middle of an MP3 or AAC stream, not of an Ogg one.
func Rewindable(format string) bool { return format == "mp3" || format == "aac" || format == "aacplus" }

// KeepPast sets aside the last minutes of an address, in a folder of their own. While it does, the address never sleeps.
func (m *Mount) KeepPast(dir string, keep time.Duration, goesOn bool) (*Past, error) {
	var old []part
	if goesOn {
		old = saved(dir)
	}
	if old == nil {
		os.RemoveAll(dir) // of the last time: nobody knows any longer when it was
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p := &Past{Keep: keep, dir: dir, more: make(chan struct{}), ready: make(chan struct{}), parts: old, stop: func() { cancel(); <-done }}
	if !goesOn {
		p.Go()
	}
	m.past.Store(p)
	go func() {
		defer close(done)
		select {
		case <-p.ready:
			p.record(ctx, m)
		case <-ctx.Done():
		}
	}()
	return p, nil
}

// Go starts keeping the sound of the address, for who had to wait: see KeepPast.
func (p *Past) Go() { p.goes.Do(func() { close(p.ready) }) }

// saved reads what Save wrote, once.
func saved(dir string) (out []part) {
	name := filepath.Join(dir, savedName)
	b, err := os.ReadFile(name)
	os.Remove(name)
	var l []savedPart
	if err != nil || json.Unmarshal(b, &l) != nil {
		return nil
	}
	for _, x := range l {
		out = append(out, part{x.From, x.Till, x.Title, filepath.Join(dir, x.File), x.At, x.Size})
	}
	return out
}

const savedName = "parts.json"

type savedPart struct {
	From, Till  time.Time
	Title, File string
	At, Size    int64
}

// Save writes what there is in the files, for the program that comes after this one.
func (p *Past) Save() error {
	p.mu.Lock()
	var l []savedPart
	for _, x := range p.parts {
		l = append(l, savedPart{x.from, x.till, x.title, filepath.Base(x.file), x.at, x.size})
	}
	p.mu.Unlock()
	b, _ := json.Marshal(l)
	return os.WriteFile(filepath.Join(p.dir, savedName), b, 0o600)
}

// Insert adds a piece that was sent by somebody else, before Go.
func (p *Past) Insert(b []byte, till time.Time, title string) {
	p.mu.Lock()
	from := till
	if n := len(p.parts); n > 0 && till.Sub(p.parts[n-1].till) < 2*time.Second {
		from = p.parts[n-1].till
	}
	p.mu.Unlock()
	name := filepath.Join(p.dir, fmt.Sprintf("%d.part", till.Truncate(fileLength).UnixMilli()+1))
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	at, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return
	}
	if _, err = f.Write(b); err == nil {
		p.add(part{from, till, title, name, at, int64(len(b))})
	}
}

// Close forgets everything. Whoever was listening to the past is disconnected, and their player comes back live.
func (p *Past) Close(m *Mount) {
	m.past.CompareAndSwap(p, nil)
	p.stop()
	os.RemoveAll(p.dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	for c := range m.clients {
		if c.ch == nil {
			c.Kick()
		}
	}
}

// Since is the oldest moment one can go back to. ok is false when there is nothing yet.
func (p *Past) Since() (at time.Time, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.parts) == 0 {
		return at, false
	}
	return p.parts[0].from, true
}

func (p *Past) record(ctx context.Context, m *Mount) {
	awake := time.NewTicker(Rest / 2)
	defer awake.Stop()
	var told time.Time
	for ctx.Err() == nil {
		m.wake(0)
		sound, leave := m.follow(math.MaxInt64) // from now on
		err := p.write(ctx, m, sound, awake.C)
		leave()
		if err != nil { // the disk may be full: what is there gets old all the same, and makes room
			p.expire(time.Now())
			if time.Since(told) > 10*time.Minute {
				told = time.Now()
				slog.Warn("the last minutes of a station cannot be kept", "mount", m.Key, "err", err)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (p *Past) write(ctx context.Context, m *Mount, sound <-chan *chunk, awake <-chan time.Time) error {
	var f *os.File
	var x part
	var data []byte
	var began time.Time
	defer func() {
		if f != nil {
			f.Close()
			if x.at == 0 { // nothing of it can be heard
				os.Remove(f.Name())
			}
		}
	}()
	for {
		var c *chunk
		var ok bool
		select {
		case <-ctx.Done():
			return nil
		case <-awake:
			m.wake(0)
			continue
		case c, ok = <-sound:
			if !ok {
				return nil // too slow, or the address is gone
			}
		}
		starts := c.at.Add(-m.lasts(c))
		if len(data) > 0 && (starts.Sub(x.from) >= partLength || c.title != x.title) {
			if f == nil || time.Since(began) > fileLength {
				if f != nil {
					f.Close()
				}
				var err error
				began = time.Now()
				if f, err = os.Create(filepath.Join(p.dir, fmt.Sprintf("%d.part", began.UnixMilli()))); err != nil {
					return err
				}
				x.at = 0
			}
			n, err := f.Write(data)
			if err != nil {
				return err
			}
			x.file, x.size = f.Name(), int64(n)
			p.add(x)
			x.at, data = x.at+x.size, data[:0]
		}
		if len(data) == 0 {
			x.from, x.title = starts, c.title
		}
		x.till, data = c.at, append(data, c.data...)
	}
}

// lasts tells how long a piece plays, at the quality of the address.
func (m *Mount) lasts(c *chunk) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Duration(float64(len(c.data)) / float64(max(m.Bitrate, 32)*125) * float64(time.Second))
}

func (p *Past) add(x part) {
	p.mu.Lock()
	p.parts = append(p.parts, x)
	close(p.more)
	p.more = make(chan struct{})
	p.mu.Unlock()
	p.expire(x.till)
}

// expire throws away what is too old at a certain moment.
func (p *Past) expire(now time.Time) {
	p.mu.Lock()
	old := map[string]bool{}
	for len(p.parts) > 0 && now.Sub(p.parts[0].from) > p.Keep+fileLength/2 { // a little more than promised: who is at the very beginning stays there
		old[p.parts[0].file] = true
		p.parts = p.parts[1:]
		p.first++
	}
	if len(p.parts) > 0 {
		delete(old, p.parts[0].file)
	}
	p.mu.Unlock()
	for f := range old {
		os.Remove(f)
	}
}

// find gives the number of the part with a moment of the broadcast, or of the first after it.
func (p *Past) find(at time.Time) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, _ := slices.BinarySearchFunc(p.parts, at, func(x part, at time.Time) int { return x.till.Compare(at) })
	return p.first + int64(i)
}

// get gives a part. gone: it is too old. wait: it has not come yet, and that is when to look again.
func (p *Past) get(n int64) (x part, gone bool, wait <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case n < p.first:
		return x, true, nil
	case n >= p.first+int64(len(p.parts)):
		return x, false, p.more
	}
	return p.parts[n-p.first], false, nil
}

func (x part) read() ([]byte, error) {
	f, err := os.Open(x.file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, x.size)
	_, err = f.ReadAt(b, x.at)
	return b, err
}

// play sends the broadcast from a moment on, at the speed it had. Where the station was silent it goes straight on.
func (p *Past) play(ctx context.Context, m *Mount, v *visit, meta Meta) {
	n := p.find(meta.From)
	var end <-chan time.Time
	if meta.MaxDuration > 0 {
		end = time.After(meta.MaxDuration)
	}
	due := time.Now().Add(-time.Duration(max(meta.Burst, 2) * float64(time.Second)))
	for first := true; ; n++ {
		x, gone, wait := p.get(n)
		for wait != nil {
			select {
			case <-wait:
			case <-m.parted:
				v.give(true, meta.From.UnixMilli())
				return
			case <-time.After(SourceGrace):
				return
			case <-v.c.kick:
				return
			case <-ctx.Done():
				return
			}
			x, gone, wait = p.get(n)
		}
		if gone { // it was paused for too long: the player knows where it was, and asks again
			return
		}
		b, err := x.read()
		if err != nil {
			return
		}
		if first {
			v.c.from.Store(x.from.UnixMilli())
			b, first = b[syncOffset(b):], false
		}
		if !v.send(b, x.title) || v.flush() != nil {
			return
		}
		meta.From = x.till
		due = due.Add(x.till.Sub(x.from))
		select {
		case <-time.After(time.Until(due)):
		case <-m.parted:
			v.give(true, x.till.UnixMilli())
			return
		case <-v.c.kick:
			return
		case <-ctx.Done():
			return
		case <-end:
			return
		}
	}
}
