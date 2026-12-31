package video

import (
	"io"
	"syscall"
)

// roomy makes a pipe as big as the system allows, so that a picture goes through in a couple of steps instead of twenty.
func roomy(p io.Writer) {
	const setPipeSize = 1031 // F_SETPIPE_SZ
	f, ok := p.(syscall.Conn)
	if !ok {
		return
	}
	if c, err := f.SyscallConn(); err == nil {
		_ = c.Control(func(fd uintptr) { _, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, setPipeSize, 1<<20) })
	}
}
