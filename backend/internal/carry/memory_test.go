//go:build unix

package carry

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"net"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"time"
	"weak"
)

// pair is a line between the two programs.
func pair(t *testing.T) (a, b *net.UnixConn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, to := range []**net.UnixConn{&a, &b} {
		f := os.NewFile(uintptr(fds[i]), "")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		*to = c.(*net.UnixConn)
	}
	return
}

// minutes is a stock of three minutes, with something in every part of it.
func minutes() *Stock {
	s := &Stock{Station: "radio", Main: "radio/a", Began: time.Now(), Reels: map[string]*Reel{}, Lives: map[string][][]byte{}, CallsAt: time.Now()}
	for i := range 3 {
		s.Marks = append(s.Marks, time.Duration(i+1)*time.Minute)
	}
	for _, name := range []string{"radio/a", "radio/b"} {
		r := &Reel{Head: name, Before: []Piece{{At: -time.Second, Data: []byte("before")}}, Opens: map[int][]byte{1: []byte("o")}}
		for i := range 180 {
			r.Pieces = append(r.Pieces, Piece{At: time.Duration(i) * time.Second, Data: bytes.Repeat([]byte{byte(i)}, 64<<10), Title: fmt.Sprint(i)})
		}
		r.Marks = []int{60, 120, 180}
		s.Reels[name] = r
	}
	for i := range 90 {
		s.Files = append(s.Files, File{Path: fmt.Sprint("/hls/", i), From: time.Duration(2*i) * time.Second, Data: bytes.Repeat([]byte{1}, 100<<10)})
	}
	for i := range 9000 {
		s.Lives["1"], s.Calls = append(s.Lives["1"], []byte{byte(i), 1}), append(s.Calls, []byte{byte(i), 2})
	}
	return s
}

func TestAStockTravelsInParcels(t *testing.T) {
	var b bytes.Buffer
	s, to := minutes(), gob.NewEncoder(&b)
	if err := s.send(to); err != nil {
		t.Fatal(err)
	}
	_ = to.Encode(&Stock{})
	from := gob.NewDecoder(&b)
	got, err := receiveStock(from)
	if err != nil {
		t.Fatal(err)
	}
	s.Began, s.CallsAt, got.Began, got.CallsAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	if !reflect.DeepEqual(s, got) {
		t.Error("something got lost on the way")
	}
	if end, err := receiveStock(from); err != nil || end.Station != "" {
		t.Error("the end of the list is not understood", err)
	}
}

func TestAStockIsMadeShorter(t *testing.T) {
	s := minutes()
	all := s.Size()
	s.Shorten(all)
	if s.Size() != all {
		t.Error("it was short enough")
	}
	s.Shorten(all * 3 / 4) // it ends at the second minute, where a track does
	if r := s.Reels["radio/a"]; len(s.Marks) != 2 || len(r.Pieces) != 120 || len(r.Marks) != 2 || len(s.Files) != 60 || len(s.Lives["1"]) < 5900 || len(s.Lives["1"]) > 6100 || len(s.Calls) < 5990 || len(s.Calls) > 6000 || s.Size() > all*3/4 {
		t.Error(s.Marks, len(r.Pieces), r.Marks, len(s.Files), len(s.Lives["1"]), len(s.Calls), s.Size(), all)
	}
	s.Shorten(1)
	if s.Length() < stockLeast-time.Second || len(s.Marks) != 1 {
		t.Error("a minute has to stay", s.Length(), s.Marks)
	}
}

// What an update prepared goes when OpenRegia has taken everybody back, or when the next one brings its own.
func TestTheCarrierLetsGo(t *testing.T) {
	p := &Porter{}
	gone := func(s weak.Pointer[Stock]) bool {
		for range 20 {
			if runtime.GC(); s.Value() == nil {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	put := func() weak.Pointer[Stock] {
		s := minutes()
		if !p.Put(s) {
			t.Fatal("there is room")
		}
		return weak.Make(s)
	}
	first := put()
	second := put()
	if !gone(first) {
		t.Error("the one of the update before is still in the memory")
	}
	a, b := pair(t)
	defer a.Close()
	defer b.Close()
	p.giveBack(a, back{Station: "radio", Mark: 1})
	if !gone(second) {
		t.Error("everybody went back, and it is still in the memory")
	}
	big := &Stock{Station: "big", Files: []File{{Data: make([]byte, StockRoom)}}}
	if p.Put(big) {
		t.Error("there is no room for this")
	}
}

// Who leaves while their connection changes hands has no address any more.
func TestWhoHasLeftIsNotHandedOver(t *testing.T) {
	a, b := pair(t)
	defer a.Close()
	defer b.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, left := range []bool{true, false} {
		they, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if left {
			_ = they.(*net.TCPConn).SetLinger(0)
			they.Close()
			time.Sleep(50 * time.Millisecond)
		}
		if err := pass(a, keep, Listener{}, c.(*net.TCPConn)); err != nil {
			t.Fatal(err)
		}
		_, _, with, err := take(b, make([]byte, longest))
		if err != nil || left != (with == nil) {
			t.Error(left, with, err)
		}
		if with != nil {
			if with.RemoteAddr() == nil {
				t.Error("nobody knows who it is")
			}
			with.Close()
		}
		c.Close()
		they.Close()
	}
}

type comesFrom struct {
	net.Conn
	at string
}

func (c comesFrom) RemoteAddr() net.Addr {
	a, _ := net.ResolveTCPAddr("tcp", c.at)
	return a
}

// The limit of who waits belongs to the visitor, not to the proxy they come through.
func TestWhoWaitsIsTheVisitor(t *testing.T) {
	for _, c := range []struct {
		door   byte
		at     string
		proxy  bool
		head   map[string]string
		want   string
		saying string
	}{
		{WebDoor, "172.18.0.4:1", false, map[string]string{"X-Real-IP": "203.0.113.7", "X-Forwarded-For": "203.0.113.7"}, "203.0.113.7", "through our nginx"},
		{WebDoor, "172.18.0.4:1", true, map[string]string{"X-Real-IP": "10.0.0.9", "X-Forwarded-For": "203.0.113.7, 10.0.0.9"}, "203.0.113.7", "another proxy, then ours"},
		{WebDoor, "172.18.0.4:1", true, map[string]string{"X-Real-IP": "198.51.100.1", "X-Forwarded-For": "203.0.113.7, 198.51.100.1"}, "203.0.113.7", "a proxy on another server"},
		{WebDoor, "172.18.0.4:1", false, map[string]string{"X-Real-IP": "162.158.0.1", "Cf-Connecting-Ip": "203.0.113.7", "X-Forwarded-For": "203.0.113.7, 162.158.0.1"}, "203.0.113.7", "Cloudflare"},
		{WebDoor, "172.18.0.4:1", false, map[string]string{"X-Real-IP": "198.51.100.1", "X-Forwarded-For": "203.0.113.7, 198.51.100.1"}, inside, "a proxy nobody told us about"},
		{WebDoor, "172.18.0.4:1", false, map[string]string{"X-Real-IP": "172.18.0.1", "X-Forwarded-For": "172.18.0.1"}, inside, "Docker hides the addresses"},
		{StreamDoor, "203.0.113.7:1", false, map[string]string{"X-Real-IP": "1.1.1.1"}, "203.0.113.7", "straight to the door, with a fake header"},
		{StreamDoor, "172.18.0.1:1", false, nil, inside, "Docker hides the addresses, straight to the door"},
	} {
		r := &request{Request: &http.Request{Header: http.Header{}}}
		for k, v := range c.head {
			r.Header.Set(k, v)
		}
		if got := r.from(c.door, comesFrom{at: c.at}, c.proxy); got != c.want {
			t.Errorf("%s: %q, want %q", c.saying, got, c.want)
		}
	}
	if got := (*request)(nil).from(StreamDoor, comesFrom{at: "203.0.113.7:1"}, false); got != "203.0.113.7" {
		t.Error("who says nothing:", got)
	}
}
