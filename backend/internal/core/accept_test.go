package core

import (
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// busyDoor has no room for the first who knocks, as when too many files are open. Then it has.
type busyDoor struct {
	net.Listener
	n    int
	open chan struct{}
}

func (d *busyDoor) Addr() net.Addr { return &net.TCPAddr{} }

func (d *busyDoor) Accept() (net.Conn, error) {
	if d.n++; d.n == 1 {
		return nil, &net.OpError{Op: "accept", Err: os.NewSyscallError("accept4", syscall.EMFILE)}
	}
	close(d.open)
	return nil, net.ErrClosed
}

func TestDoorsOpenAgainAfterACrowd(t *testing.T) {
	a := &App{Cfg: Config{DataDir: t.TempDir()}}
	if err := os.Mkdir(a.Path("keys"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, serve := range map[string]func(net.Listener){"Shoutcast": a.ServeShoutcast, "SFTP": func(l net.Listener) { _ = a.ServeSFTP(l) }} {
		d := &busyDoor{open: make(chan struct{})}
		go serve(d)
		select {
		case <-d.open:
		case <-time.After(5 * time.Second):
			t.Errorf("%s: nobody comes in anymore", name)
		}
	}
}
