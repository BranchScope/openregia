package stream

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"sync"
	"time"

	"openregia/internal/guard"
)

// IceListener makes the oldest encoders understandable to net/http: they write "SOURCE /point ICE/1.0"
// instead of "HTTP/1.0". Only the first line of the connection is corrected. With Secure the same port speaks HTTPS too:
// who calls says it with the first byte. The same goes for a video program, which speaks RTMP, and for a browser that
// cannot use UDP.
type IceListener struct {
	net.Listener
	Secure *tls.Config
	Video  func(net.Conn)
	Rtc    func(net.Conn)
}

func (l IceListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &iceConn{Conn: c, l: l}, nil
}

type iceConn struct {
	net.Conn
	l     IceListener
	once  sync.Once
	r     *bufio.Reader
	pre   []byte
	taken bool // it went to somebody else: for the web server it is over
}

// How a connection begins when it is not an HTTP request.
const (
	tlsHello  = 0x16
	rtmpHello = 0x03
	rtcHello  = 0x00 // the length of a STUN message, which is short
)

// begin looks at how the connection starts. Nobody writes before having read a request, so Conn can still change here.
func (c *iceConn) begin() {
	c.r = bufio.NewReaderSize(c.Conn, 8192)
	first, err := c.r.Peek(1)
	if err == nil && first[0] == tlsHello && c.l.Secure != nil {
		c.Conn = tls.Server(&readAhead{c.Conn, c.r}, c.l.Secure)
		c.r = bufio.NewReaderSize(c.Conn, 8192)
		first, err = c.r.Peek(1)
	}
	if err == nil {
		to := map[byte]func(net.Conn){rtmpHello: c.l.Video, rtcHello: c.l.Rtc}[first[0]]
		if to != nil {
			c.taken = true
			_ = c.SetDeadline(time.Time{})
			go func() {
				defer guard.Catch("streaming", c)
				to(&readAhead{c.Conn, c.r})
			}()
			return
		}
	}
	line, err := c.r.ReadSlice('\n')
	c.pre = bytes.Clone(line)
	if err == nil && bytes.HasPrefix(line, []byte("SOURCE ")) {
		c.pre = bytes.Replace(c.pre, []byte("ICE/1.0"), []byte("HTTP/1.0"), 1)
	}
}

func (c *iceConn) Read(p []byte) (int, error) {
	c.once.Do(c.begin)
	if c.taken {
		return 0, io.EOF
	}
	if len(c.pre) > 0 {
		n := copy(p, c.pre)
		c.pre = c.pre[n:]
		return n, nil
	}
	return c.r.Read(p)
}

func (c *iceConn) Close() error {
	if c.taken {
		return nil
	}
	return c.Conn.Close()
}

// readAhead is a connection whose first bytes have already been read.
type readAhead struct {
	net.Conn
	r *bufio.Reader
}

func (c *readAhead) Read(p []byte) (int, error) { return c.r.Read(p) }

// Plain is the connection as it comes from outside, if nothing was changed on the way: only such a one can go to another program.
func (c *iceConn) Plain() net.Conn {
	if c.taken || c.r != nil && c.r.Buffered() > 0 {
		return nil
	}
	return c.Conn
}
