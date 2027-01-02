//go:build !unix

package carry

import (
	"io"
	"net"
	"time"
)

// Porter is not here: connections change hands only on the systems of the servers.
type Porter struct{}

func (p *Porter) voice(Order, time.Time) func() []byte { return nil }

func (p *Porter) serve(c net.Conn, _ io.Reader, _ byte, _ []byte) { c.Close() }
