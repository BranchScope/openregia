package stream

import (
	"bufio"
	"bytes"
	"net"
	"sync"
)

// IceListener accetta anche i vecchi programmi DJ che si presentano con
// "SOURCE /mount ICE/1.0", una versione che il server HTTP di Go rifiuta.
type IceListener struct{ net.Listener }

func (l IceListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &iceConn{Conn: c}, nil
}

type iceConn struct {
	net.Conn
	once sync.Once
	r    *bufio.Reader
	pre  []byte
}

func (c *iceConn) Read(p []byte) (int, error) {
	c.once.Do(func() {
		c.r = bufio.NewReaderSize(c.Conn, 8192)
		line, err := c.r.ReadSlice('\n')
		if err == nil && bytes.HasPrefix(line, []byte("SOURCE ")) {
			c.pre = bytes.Replace(append([]byte(nil), line...), []byte("ICE/1.0"), []byte("HTTP/1.0"), 1)
		} else {
			c.pre = append([]byte(nil), line...)
		}
	})
	if len(c.pre) > 0 {
		n := copy(p, c.pre)
		c.pre = c.pre[n:]
		return n, nil
	}
	return c.r.Read(p)
}
