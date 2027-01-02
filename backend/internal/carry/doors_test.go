//go:build linux

package carry

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type house struct {
	p    *Porter
	web  net.Listener
	in   chan net.Conn
	back chan back2
	all  chan string
}

type back2 struct {
	l Listener
	c net.Conn
}

func build(t *testing.T) *house {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CARRIER_DOORS", filepath.Join(dir, "doors.sock"))
	t.Setenv("CARRIER", filepath.Join(dir, "lives.sock"))
	h := &house{p: &Porter{}, in: make(chan net.Conn, 8), back: make(chan back2, 8), all: make(chan string, 8)}
	at, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: doorSocket(), Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	lives, err := net.Listen("unix", socket())
	if err != nil {
		t.Fatal(err)
	}
	if h.web, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	go h.p.Serve(at)
	go (&Server{Porter: h.p}).Serve(lives)
	go h.p.Answer(WebDoor, h.web)
	t.Cleanup(func() { at.Close(); lives.Close(); h.web.Close() })
	return h
}

func (h *house) app(t *testing.T) *Doors {
	t.Helper()
	d, err := Knock()
	if err != nil {
		t.Fatal(err)
	}
	go d.Run(Visitors{In: func(_ byte, c net.Conn) { h.in <- c }, Back: func(l Listener, c net.Conn) { h.back <- back2{l, c} }, All: func(s string) { h.all <- s }})
	t.Cleanup(d.Close)
	if err := d.Attach(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	return d
}

func sound(n int) *Stock {
	s := &Stock{Station: "demo", Main: "demo/a", Began: time.Now(), Marks: []time.Duration{time.Second}, Note: json.RawMessage(`{"x":1}`)}
	r := &Reel{Head: "HTTP/1.1 200 OK\r\nX: plain\r\n\r\n", Titled: "HTTP/1.1 200 OK\r\nicy-metaint: 16000\r\n\r\n", Opens: map[int][]byte{0: []byte("<open>")}}
	for i := range n {
		r.Pieces = append(r.Pieces, Piece{At: time.Duration(i) * 100 * time.Millisecond, Data: fmt.Appendf(nil, "[%03d]", i)})
	}
	r.Marks = []int{10}
	s.Reels = map[string]*Reel{"demo/a": r}
	s.Files = []File{{Path: "/hls/demo/x.m3u8", Mark: 5003, Until: 400 * time.Millisecond, Data: []byte("old")}, {Path: "/hls/demo/x.m3u8", Mark: 5004, From: 400 * time.Millisecond, Data: []byte("new")}}
	return s
}

func TestWhoKnocksGetsIn(t *testing.T) {
	h := build(t)
	h.app(t)
	c, err := net.Dial("tcp", h.web.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "GET /api/x HTTP/1.1\r\nHost: x\r\n\r\n")
	in := <-h.in
	if in.RemoteAddr().String() != c.LocalAddr().String() {
		t.Error("the address of who came in got lost:", in.RemoteAddr())
	}
	q, err := http.ReadRequest(bufio.NewReader(in))
	if err != nil || q.URL.Path != "/api/x" {
		t.Fatal(q, err)
	}
	io.WriteString(in, "HTTP/1.0 200 OK\r\n\r\nhello")
	in.Close()
	if b, _ := io.ReadAll(c); !strings.HasSuffix(string(b), "hello") {
		t.Errorf("%q", b)
	}
}

// A listener goes through the whole journey, and hears every piece once.
func TestTheSoundGoesOnWithoutOpenRegia(t *testing.T) {
	h := build(t)
	d := h.app(t)
	c, err := net.Dial("tcp", h.web.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	in := <-h.in
	io.WriteString(in, "live ")
	s := sound(40)
	s.Reels["demo/a"].Before = []Piece{{At: -7 * time.Second, Data: []byte("[old]")}, {At: -time.Second, Data: []byte("[before]")}}
	if err := Store(s); err != nil {
		t.Fatal(err)
	}
	if err := d.Keep(Listener{Station: "demo", Mount: "demo/a", Note: json.RawMessage(`{"id":7}`)}, in.(*net.TCPConn)); err != nil {
		t.Fatal(err)
	}
	in.Close()
	d.Close() // OpenRegia is gone
	time.Sleep(300 * time.Millisecond)

	// Somebody new, and who listens by pieces.
	n, _ := net.Dial("tcp", h.web.Addr().String())
	fmt.Fprint(n, "GET /listen/demo/a?tag=z HTTP/1.1\r\nHost: x\r\nIcy-MetaData: 1\r\n\r\n")
	r, err := http.Get("http://" + h.web.Addr().String() + "/hls/demo/x.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r, _ = http.Get("http://" + h.web.Addr().String() + "/hls/demo/x.m3u8?_HLS_msn=5&_HLS_part=4")
	b2, _ := io.ReadAll(r.Body)
	if string(b) != "old" || string(b2) != "new" {
		t.Errorf("%q %q", b, b2)
	}

	d = h.app(t)
	all, err := Stored()
	if err != nil || len(all) != 1 || string(all[0].Note) != `{"x":1}` || len(all[0].Reels["demo/a"].Pieces) != 40 {
		t.Fatal(all, err)
	}
	// While its listeners are still away, somebody who wants something else goes through.
	go http.Get("http://" + h.web.Addr().String() + "/api/y")
	(<-h.in).Close()
	if err := d.GiveBack("demo", 0); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		x := <-h.back
		if time.Since(s.Began) < 850*time.Millisecond-early {
			t.Error("too early", time.Since(s.Began))
		}
		if x.l.New && !bytes.Contains(x.l.Asked, []byte("tag=z")) || !x.l.New && string(x.l.Note) != `{"id":7}` {
			t.Errorf("%+v", x.l)
		}
		io.WriteString(x.c, " live")
		x.c.Close()
	}
	if <-h.all != "demo" {
		t.Error("the end was not told")
	}
	want := "live [000][001][002][003][004][005][006][007][008][009] live"
	if got, _ := io.ReadAll(c); string(got) != want {
		t.Errorf("%q", got)
	}
	got, _ := io.ReadAll(n)
	if !strings.Contains(string(got), "icy-metaint") || !strings.HasSuffix(string(got), "\r\n\r\n[before][000][001][002][003][004][005][006][007][008][009] live") {
		t.Errorf("%q", got)
	}
	if len(h.p.Stocks()) != 0 {
		t.Error("the stock is still there")
	}
}

func TestNobodyComesBack(t *testing.T) {
	h := build(t)
	d := h.app(t)
	c, _ := net.Dial("tcp", h.web.Addr().String())
	in := <-h.in
	s := sound(130)
	s.Began = s.Began.Add(-12500 * time.Millisecond) // almost over
	if Store(s) != nil {
		t.Fatal()
	}
	_ = d.Keep(Listener{Station: "demo", Mount: "demo/a"}, in.(*net.TCPConn))
	in.Close()
	d.Close()
	_ = c.SetReadDeadline(time.Now().Add(1200 * time.Millisecond))
	got, _ := io.ReadAll(c)
	if !strings.Contains(string(got), "[129][010][011]") { // from the first change of track
		t.Errorf("%q", got)
	}
}

func TestWhoHasNoSoundWaits(t *testing.T) {
	h := build(t)
	d := h.app(t)
	_, _ = net.Dial("tcp", h.web.Addr().String())
	in := <-h.in
	_ = d.Keep(Listener{Station: "demo", Mount: "demo/relay", Note: json.RawMessage(`3`)}, in.(*net.TCPConn))
	in.Close()
	d.Close()
	time.Sleep(100 * time.Millisecond)
	d = h.app(t)
	_ = d.GiveHeld("demo")
	select {
	case x := <-h.back:
		if string(x.l.Note) != "3" || !x.l.Held {
			t.Errorf("%+v", x.l)
		}
	case <-time.After(time.Second):
		t.Fatal("they never came back")
	}
}

// While the card is on air the sound of the station goes on, piece after piece, from where it should be by then.
func TestCardWithSound(t *testing.T) {
	var v [][]byte
	for i := range 1000 {
		v = append(v, []byte{0xAF, 1, byte(i >> 8), byte(i)})
	}
	p := &Porter{}
	p.Put(&Stock{Station: "demo", Began: time.Now().Add(-2 * time.Second), Lives: map[string][][]byte{"7": v}})
	if p.voice(Order{ID: "8", Rate: 48000}, time.Now()) != nil {
		t.Fatal("a live that is not there has a sound")
	}
	first := func(at time.Time) int {
		b := p.voice(Order{ID: "7", Rate: 48000}, at)()
		if b == nil {
			return -1
		}
		return int(b[2])<<8 | int(b[3])
	}
	if n := first(time.Now()); n < 92 || n > 95 {
		t.Fatalf("after two seconds it starts from piece %d", n)
	}
	if n := first(time.Now().Add(-time.Hour)); n != 0 {
		t.Fatal("before the beginning there is nothing")
	}
	if p.voice(Order{ID: "7", Rate: 48000}, time.Now().Add(time.Hour)) != nil {
		t.Fatal("it never ends")
	}
	// The spare music comes after it, round and round.
	p.PutSpare(&Spare{Station: "demo", Lives: map[int][][]byte{48000: {{1}, {2}}}})
	say := p.voice(Order{ID: "7", Rate: 48000, Station: "demo"}, time.Now().Add(19*time.Second))
	got := ""
	for range 60 {
		if b := say(); len(b) == 1 {
			got += string(rune('0' + b[0]))
		}
	}
	if !strings.HasPrefix(got, "1212") {
		t.Fatalf("%q", got)
	}
}
