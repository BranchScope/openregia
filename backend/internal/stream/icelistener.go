package stream

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"net"
	"sync"
)

// IceListener makes the oldest encoders understandable to net/http: they write "SOURCE /point ICE/1.0"
// instead of "HTTP/1.0". Only the first line of the connection is corrected. With Secure the same port speaks HTTPS too:
// who calls says it with the first byte.
type IceListener struct {
	net.Listener
	Secure *tls.Config
}

func (l IceListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &iceConn{Conn: c, secure: l.Secure}, nil
}

type iceConn struct {
	net.Conn
	secure *tls.Config
	once   sync.Once
	r      *bufio.Reader
	pre    []byte
}

const tlsHello = 0x16 // how every TLS connection begins, and no HTTP request

// begin looks at how the connection starts. Nobody writes before having read a request, so Conn can still change here.
func (c *iceConn) begin() {
	c.r = bufio.NewReaderSize(c.Conn, 8192)
	if c.secure != nil {
		if b, err := c.r.Peek(1); err == nil && b[0] == tlsHello {
			c.Conn = tls.Server(&readAhead{c.Conn, c.r}, c.secure)
			c.r = bufio.NewReaderSize(c.Conn, 8192)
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
	if len(c.pre) > 0 {
		n := copy(p, c.pre)
		c.pre = c.pre[n:]
		return n, nil
	}
	return c.r.Read(p)
}

// readAhead is a connection whose first bytes have already been read.
type readAhead struct {
	net.Conn
	r *bufio.Reader
}

func (c *readAhead) Read(p []byte) (int, error) { return c.r.Read(p) }
