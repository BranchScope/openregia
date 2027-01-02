package core

import (
	"io"
	"strings"
	"sync"
	"time"
)

// anteroom is where somebody waits who begins a show while the station is still starting. What they send is read all the same, because it
// is the only way to know that they have given up: otherwise each of their attempts would become a show of its own, and take the place
// of the good one.
type anteroom struct {
	mu    sync.Mutex
	news  sync.Cond
	sound []byte
	waits bool
	over  bool // nobody reads it any more
	err   error
}

const (
	anteMost  = 8 << 20 // bytes of who sends without waiting for an answer
	anteAhead = 64 << 10
)

// awaits is comes for who sends their sound through r. What to read comes back in its place, until leave. here is false if they are gone.
func (e *Engine) awaits(r io.Reader, ctype string) (sound io.Reader, leave func(), here bool) {
	if !e.between() {
		return r, func() {}, true
	}
	x := &anteroom{waits: true}
	x.news.L = &x.mu
	go x.take(r)
	for end := time.Now().Add(engineComes); x.here() && e.between() && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.waits = false
	if ctype == "" || strings.Contains(ctype, "mpeg") || strings.Contains(ctype, "aac") { // it can be understood from anywhere: from now on, and not late
		x.sound = nil
	}
	x.news.Broadcast()
	return x, x.leave, x.err == nil
}

func (x *anteroom) here() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.err == nil }

func (x *anteroom) leave() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.over = true
	x.news.Broadcast()
}

func (x *anteroom) take(r io.Reader) {
	b := make([]byte, 16<<10)
	for {
		n, err := r.Read(b)
		x.mu.Lock()
		x.sound, x.err = append(x.sound, b[:n]...), err
		x.news.Broadcast()
		for !x.over && (x.waits && len(x.sound) > anteMost || !x.waits && len(x.sound) > anteAhead) {
			x.news.Wait()
		}
		over := x.over || err != nil
		x.mu.Unlock()
		if over {
			return
		}
	}
}

func (x *anteroom) Read(b []byte) (int, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for len(x.sound) == 0 && x.err == nil && !x.over {
		x.news.Wait()
	}
	if len(x.sound) == 0 || x.over {
		return 0, io.EOF
	}
	n := copy(b, x.sound)
	if x.sound = x.sound[n:]; len(x.sound) == 0 {
		x.sound = nil
	}
	x.news.Broadcast()
	return n, nil
}

// newest says whether somebody who waited for the station is still at their last attempt: the ones before have been given up.
type newest struct {
	mu   sync.Mutex
	last map[uint]*int
}

// begins counts an attempt. good tells, later, whether another one has come since.
func (x *newest) begins(who uint) (good func() bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.last == nil {
		x.last = map[uint]*int{}
	}
	me := new(int)
	x.last[who] = me
	return func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.last[who] != me {
			return false
		}
		delete(x.last, who)
		return true
	}
}
