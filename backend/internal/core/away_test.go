package core

import (
	"net"
	"testing"

	"openregia/internal/carry"
)

type whoLeft struct{ net.Conn }

func (whoLeft) RemoteAddr() net.Addr { return nil }

// A listener who came during an update, and left before this program took them back, has no address: it must not stop the radio.
func TestAListenerWhoHasLeftIsNotWelcomed(t *testing.T) {
	if g := (&App{}).asks(1, carry.Listener{New: true, Asked: []byte("GET /listen/radio/a.mp3 HTTP/1.1\r\nHost: x\r\n\r\n")}, whoLeft{}); g != nil {
		t.Error("there is nobody", g)
	}
}
