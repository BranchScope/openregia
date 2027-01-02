package mqtt

import (
	"bufio"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// broker answers at the other end of a pipe, and says what it receives.
func broker(t *testing.T, code byte) (net.Conn, chan string, net.Conn) {
	us, they := net.Pipe()
	t.Cleanup(func() { us.Close(); they.Close() })
	heard := make(chan string, 20)
	go func() {
		r := bufio.NewReader(they)
		for {
			kind, b, err := packet(r)
			if err != nil {
				close(heard)
				return
			}
			heard <- string(rune('0'+kind>>4)) + string(b)
			if kind>>4 == 1 {
				they.Write([]byte{0x20, 2, 0, code})
			}
		}
	}()
	return us, heard, they
}

func TestTalk(t *testing.T) {
	c, heard, they := broker(t, 0)
	got := make(chan Message, 5)
	x, err := Dial(c, Hello{ID: "me", User: "u", Password: "secret", Topic: "r/status", Last: "offline"}, func(m Message) { got <- m })
	if err != nil {
		t.Fatal(err)
	}
	if h := <-heard; !strings.Contains(h, "MQTT\x04\xe6") || !strings.HasSuffix(h, "\x00\x08r/status\x00\x07offline\x00\x01u\x00\x06secret") {
		t.Errorf("hello: %q", h)
	}
	long := strings.Repeat("a", 300) // its length takes two bytes
	if x.Publish("r/title", long, true) != nil || x.Subscribe("r/+/press") != nil {
		t.Fatal("it does not leave")
	}
	if h := <-heard; h != "3\x00\x07r/title"+long {
		t.Errorf("publish: %q", h)
	}
	if h := <-heard; h != "8\x00\x01\x00\x09r/+/press\x00" {
		t.Errorf("subscribe: %q", h)
	}
	they.Write([]byte("\x31\x0d\x00\x06r/skipPRESS"))
	if m := <-got; m != (Message{"r/skip", "PRESS", true}) {
		t.Errorf("message: %+v", m)
	}
	they.Write([]byte("\x30\x04\x00\x09r/")) // shorter than it says
	select {
	case <-x.Done():
	case <-time.After(time.Second):
		t.Error("a broken message goes unnoticed")
	}
}

func TestRefused(t *testing.T) {
	for code, want := range map[byte]error{4: ErrPassword, 5: ErrPassword, 2: ErrRefused} {
		c, _, _ := broker(t, code)
		if _, err := Dial(c, Hello{ID: "me"}, nil); !errors.Is(err, want) {
			t.Errorf("%d: %v", code, err)
		}
	}
	us, they := net.Pipe()
	go func() { b := make([]byte, 100); they.Read(b); they.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n")) }()
	if _, err := Dial(us, Hello{ID: "me"}, nil); err == nil {
		t.Error("a web server passes for a broker")
	}
}
