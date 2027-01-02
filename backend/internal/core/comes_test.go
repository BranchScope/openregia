package core

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

// The server starts again when a show from the browser has just begun, and its host is back only for a moment: it was never on air,
// and it is in the list with its recording all the same.
func TestLineCutBeforeItWasOnAir(t *testing.T) {
	a, e := trial(t)
	dj := e.host(t)
	begin := func(id string, pieces int64) *Line {
		t.Helper()
		l, err := e.Line(dj, id, 3, false)
		if err != nil {
			t.Fatal(err)
		}
		l.now.Keep = false // the recording itself needs ffmpeg
		conn, have, _ := l.Join("", 0)
		for n := have + 1; n <= have+pieces; n++ {
			if got, _, err := l.Take(conn, n, n == have+1, []byte("x")); err != nil || got != n {
				t.Fatal(got, err)
			}
		}
		l.State() // it is on the disk
		return l
	}
	again := func(id string) { // what is left when the program begins again
		a.lines.Lock()
		delete(a.lines.m, id)
		a.lines.Unlock()
	}
	show := func() (s model.LiveSession) {
		t.Helper()
		until(t, "the show is in the list", 10*time.Second, func() bool {
			return a.DB.Order("id DESC").Limit(1).Find(&s).RowsAffected == 1 && s.EndedAt != nil
		})
		return s
	}

	id := strings.Repeat("a", 24)
	first := begin(id, 8).now.First
	again(id)
	l := begin(id, 8)
	left := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	l.mu.Lock()
	l.now.First, l.now.Last = l.now.First.Add(-2*time.Hour), left
	l.seen = left.Add(30 * time.Minute) // they came back, and said nothing else
	l.ended = true
	l.mu.Unlock()
	if s := show(); s.StreamerID != dj.ID || s.StartedAt.Sub(first.Add(-2*time.Hour)).Abs() > time.Millisecond || !s.EndedAt.Equal(left) || s.Ending != EndClosed {
		t.Errorf("%+v, it began at %s", s, first)
	}
	a.DB.Where("true").Delete(&model.LiveSession{})

	id = strings.Repeat("b", 24) // the same, and who was live says that it is over
	begin(id, 8)
	again(id)
	l = begin(id, 0)
	l.Over(8)
	l.mu.Lock()
	l.ended = true // there is nothing to put on air
	l.mu.Unlock()
	if s := show(); s.Ending != EndAsked {
		t.Errorf("%+v", s)
	}
	until(t, "nothing is left of it", 5*time.Second, func() bool { _, err := os.Stat(l.dir); return os.IsNotExist(err) })

	a.DB.Where("true").Delete(&model.LiveSession{})
	id = strings.Repeat("c", 24) // one that was refused is not a show
	l = begin(id, 8)
	l.mu.Lock()
	l.why, l.ended, l.seen = io.EOF, true, left
	l.mu.Unlock()
	until(t, "it is forgotten", 5*time.Second, func() bool { _, err := os.Stat(l.dir); return os.IsNotExist(err) })
	var n int64
	if a.DB.Model(&model.LiveSession{}).Count(&n); n != 0 {
		t.Error("a show that was refused is in the list")
	}
}

// Who goes live while the station starts again waits for it, instead of being told that it is off.
func TestShowWhileTheStationStarts(t *testing.T) {
	_, e := trial(t)
	dj := e.host(t)
	e.again.Store(true)
	in, out := io.Pipe()
	ready, over := make(chan struct{}), make(chan error, 1)
	go func() {
		over <- e.GoLive(dj, "audio/mpeg", "a program", "", in, func() { in.Close() }, func(*Live) error { close(ready); return nil })
	}()
	select {
	case err := <-over:
		t.Fatal("it did not wait: ", err)
	case <-time.After(300 * time.Millisecond):
	}
	e.harbor(t, nil)
	e.again.Store(false)
	select {
	case err := <-over:
		t.Fatal(err)
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("it is not on air")
	}
	out.Close()
	if err := <-over; err != nil {
		t.Error(err)
	}
}

// While OpenRegia leaves nobody is told that their show is over: it goes on with the next one.
func TestShowWhileOpenRegiaLeaves(t *testing.T) {
	a, e := trial(t)
	dj := e.host(t)
	l := &Line{Held: 1, e: e, dj: dj, dir: t.TempDir(), news: make(chan struct{}), seen: time.Now()}
	l.now = lineState{Station: e.id, DJ: dj.ID, Hz: 44100}
	l.sound = make([]byte, l.bytes(4))
	a.stop()
	if err := l.Air(nil); err != nil || l.ended || l.State().Error != nil {
		t.Errorf("the host was told that the show is over: %v", l.why)
	}
	closed, over := make(chan struct{}), make(chan error, 1)
	go func() {
		over <- e.GoLive(dj, "audio/mpeg", "a program", "", strings.NewReader(""), func() { close(closed) }, nil)
	}()
	select {
	case <-closed:
	case err := <-over:
		t.Fatal("it had an answer: ", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the connection is still open")
	}
	select {
	case err := <-over:
		t.Error("it had an answer: ", err)
	case <-time.After(200 * time.Millisecond):
	}
}

// The page is opened again while the station starts: only the show of the new one goes on air.
func TestPageOpenedAgainWhileTheStationStarts(t *testing.T) {
	a, e := trial(t)
	dj := e.host(t)
	e.harbor(t, nil)
	e.on.Store(false)
	e.again.Store(true)
	old, err := e.Line(dj, strings.Repeat("d", 24), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	old.mu.Lock()
	old.sound = make([]byte, old.bytes(4))
	old.mu.Unlock()
	over := make(chan error, 1)
	go func() { over <- old.Air(func(*Live) { t.Error("the show of the page that was closed is on air") }) }()
	time.Sleep(300 * time.Millisecond)
	if _, err := e.Line(dj, strings.Repeat("e", 24), 1, false); err != nil {
		t.Fatal(err)
	}
	e.on.Store(true)
	e.again.Store(false)
	select {
	case err := <-over:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it is still there")
	}
	var n int64
	if a.DB.Model(&model.LiveSession{}).Count(&n); n != 0 {
		t.Error("it is in the list")
	}
}
