package core

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestQuicAnswers(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	kind := make(chan string, 1)
	kind <- "quic"
	go func() {
		b := make([]byte, 2000)
		for lost := true; ; {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			k := <-kind
			kind <- k
			switch {
			case n != 1200 || b[0]&0xc0 != 0xc0 || b[5] != 8 || b[14] != 8:
				t.Error("not the beginning of a connection", n, b[:16])
			case k == "quic" && lost:
				lost = false // it asks again
			case k == "quic": // version 0, and the two names of the connection the other way round
				_, _ = c.WriteTo(append(append(append([]byte{0x80, 0, 0, 0, 0, 8}, b[15:23]...), 8), append(b[6:14:14], 0, 0, 0, 1)...), from)
			default:
				_, _ = c.WriteTo([]byte("something else that answers to anybody"), from)
			}
		}
	}()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	if !quicAnswers(ctx, c.LocalAddr().String()) {
		t.Error("it speaks QUIC")
	}
	<-kind
	kind <- "other"
	if quicAnswers(ctx, c.LocalAddr().String()) {
		t.Error("it is another program")
	}
	if quicAnswers(ctx, "127.0.0.1:9") {
		t.Error("nobody is there")
	}
	if port("127.0.0.1:443") != "443" || port("8443") != "8443" {
		t.Error("the port")
	}
}
