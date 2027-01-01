//go:build !unix

package carry

import (
	"io"
	"net"
	"time"
)

// Porter is not here: connections change hands only on the systems of the servers.
type Porter struct{}

func (p *Porter) voice(string, int, time.Time) [][]byte { return nil }

func (p *Porter) stock(c net.Conn, _ io.Reader, _ byte) { c.Close() }
