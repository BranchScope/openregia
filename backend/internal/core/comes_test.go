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

// A program that waits for the station only a few seconds tries again and again: the attempts it has given up are not shows.
func TestShowGivenUpWhileTheStationStarts(t *testing.T) {
	a, e := trial(t)
	dj := e.host(t)
	e.harbor(t, nil)
	e.on.Store(false)
	e.again.Store(true)
	type way func(r io.Reader, closes func(), ready func(*Live) error) error
	for name, goes := range map[string]way{
		"program": func(r io.Reader, closes func(), ready func(*Live) error) error {
			return e.GoLive(dj, "audio/mpeg", "a program", "", r, closes, ready)
		},
		"browser": func(r io.Reader, closes func(), ready func(*Live) error) error {
			return e.GoLiveBrowser(t.Context(), dj, "", 0, r, closes, ready)
		},
		"next": func(r io.Reader, closes func(), ready func(*Live) error) error {
			return e.Relieve(dj, "", 0, r, closes, func() { t.Error("they are ready to take over, and they have left") }, func() {}, ready)
		},
	} {
		in, out := io.Pipe()
		over := make(chan error, 1)
		go func() {
			over <- goes(in, func() { in.Close() }, func(*Live) error { t.Error(name, "is on air, and has left"); return nil })
		}()
		select {
		case err := <-over:
			t.Fatal(name, " did not wait: ", err)
		case <-time.After(300 * time.Millisecond):
		}
		go func() { _, _ = out.Write([]byte("sound")); out.Close() }()
		select {
		case err := <-over:
			if err != nil {
				t.Error(name, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal(name, " has left, and its place is still taken")
		}
	}
	var n int64
	if a.DB.Model(&model.LiveSession{}).Count(&n); n != 0 {
		t.Errorf("%d shows are in the list, and nobody was heard", n)
	}
}

// What is said before the station is there arrives whole, if it cannot be understood from the middle. Otherwise it goes on from now.
func TestAnteroom(t *testing.T) {
	a, e := trial(t)
	a.begun.Store(true)
	for kind, want := range map[string]string{"audio/ogg": "before after", "audio/mpeg": "after"} {
		e.again.Store(true)
		in, out := io.Pipe()
		go func() {
			_, _ = out.Write([]byte("before "))
			time.Sleep(300 * time.Millisecond)
			e.again.Store(false)
			time.Sleep(500 * time.Millisecond)
			_, _ = out.Write([]byte("after"))
			out.Close()
		}()
		r, leave, here := e.awaits(in, kind)
		if b, err := io.ReadAll(r); !here || err != nil || string(b) != want {
			t.Errorf("%s: %q %v %v", kind, b, here, err)
		}
		leave()
	}
}

// Nobody waits for a station that could not start.
func TestShowOfAStationThatCouldNotStart(t *testing.T) {
	_, e := trial(t)
	dj := e.host(t)
	if err := os.MkdirAll(e.ConfigPath(), 0o755); err != nil { // its configuration cannot be written
		t.Fatal(err)
	}
	e.pmu.Lock()
	e.want = true
	err := e.spawn()
	e.pmu.Unlock()
	if err == nil {
		t.Fatal("it started")
	}
	over := make(chan error, 1)
	go func() {
		over <- e.GoLive(dj, "audio/mpeg", "a program", "", strings.NewReader(""), func() {}, nil)
	}()
	select {
	case err := <-over:
		if err == nil {
			t.Error("the show had no answer")
		}
	case <-time.After(3 * time.Second):
		t.Error("they are waiting for nothing")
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

// A video program waits for the station too. If it gives up and tries again, only its last attempt counts.
func TestFeedWhileTheStationStarts(t *testing.T) {
	a, e := trial(t)
	dj := e.host(t)
	a.DB.Model(&model.Station{}).Where("id = ?", e.id).Update("enable_streamers", true)
	e.Reload()
	f, err := a.FeedOf(dj, false)
	if err != nil {
		t.Fatal(err)
	}
	name := e.Current().ShortName
	e.again.Store(true)
	open := func() chan error {
		over := make(chan error, 1)
		go func() {
			_, end, err := a.OpenFeed(name, f.Key, "RTMP", "127.0.0.1:9", func() {})
			if end != nil {
				end()
			}
			over <- err
		}()
		time.Sleep(300 * time.Millisecond)
		return over
	}
	first, second := open(), open()
	select {
	case err := <-first:
		t.Fatal("it did not wait: ", err)
	case err := <-second:
		t.Fatal("it did not wait: ", err)
	default:
	}
	e.on.Store(true)
	e.again.Store(false)
	for _, x := range []struct {
		over chan error
		good bool
	}{{first, false}, {second, true}} {
		select {
		case err := <-x.over:
			if (err == nil) != x.good {
				t.Errorf("good %v: %v", x.good, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no answer")
		}
	}
}

// A program that comes back while OpenRegia is loading its stations is not told that its own does not exist.
func TestStationAskedForBeforeItIsLoaded(t *testing.T) {
	a, e := trial(t)
	a.emu.Lock()
	all := a.engines
	a.engines = map[uint]*Engine{}
	a.emu.Unlock()
	t.Cleanup(func() { a.known.Store(true) })
	found := make(chan *model.Station, 1)
	go func() { found <- a.StationByName(e.Current().ShortName) }()
	time.Sleep(100 * time.Millisecond)
	a.emu.Lock()
	a.engines = all
	a.emu.Unlock()
	if st := <-found; st == nil || st.ID != e.id {
		t.Error("it is not there: ", st)
	}
	a.known.Store(true)
	if start := time.Now(); a.StationByName("nobody") != nil || time.Since(start) > time.Second {
		t.Error("a station that does not exist is looked for a long time")
	}
}
