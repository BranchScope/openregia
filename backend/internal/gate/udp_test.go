package gate

import (
	"net"
	"testing"
	"time"
)

// Many who only knock, and never come in, do not keep out who has something to send, nor send away who is already in.
func TestStrangersLeaveRoom(t *testing.T) {
	srt, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) // it answers to everybody, and sends an acknowledgment for what it gets
	if err != nil {
		t.Fatal(err)
	}
	defer srt.Close()
	go func() {
		b := make([]byte, 2048)
		for {
			n, from, err := srt.ReadFromUDP(b)
			if err != nil {
				return
			}
			if b[0]&0x80 == 0 {
				copy(b, []byte{0x80, 2, 0, 0})
			}
			_, _ = srt.WriteToUDP(b[:n], from)
		}
	}()
	u, err := Listen("127.0.0.1:0", func() string { return srt.LocalAddr().String() })
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	go func() {
		b := make([]byte, 2048)
		for {
			if _, _, err := u.ReadFromUDPAddrPort(b); err != nil {
				return
			}
		}
	}()
	call := func() *net.UDPConn {
		c, err := net.DialUDP("udp", nil, u.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		_, _ = c.Write(append([]byte{0x80, 0, 0, 0}, make([]byte, 60)...))
		return c
	}
	answers := func(c *net.UDPConn) bool {
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		_, err := c.Read(make([]byte, 2048))
		return err == nil
	}
	in := call()
	if !answers(in) {
		t.Fatal("nobody answers")
	}
	_, _ = in.Write(make([]byte, 100)) // the first piece of a video
	if !answers(in) {
		t.Fatal("the video does not get in")
	}
	for range 3 * mostPeers {
		answers(call())
	}
	if !answers(call()) {
		t.Error("the strangers took every place")
	}
	if _, _ = in.Write(make([]byte, 100)); !answers(in) {
		t.Error("who was in was sent away")
	}
}
