package audio

import (
	"os"
	"syscall"
)

// hold makes a program stand still, or go on from where it was.
func hold(p *os.Process, still bool) {
	s := syscall.SIGCONT
	if still {
		s = syscall.SIGSTOP
	}
	_ = p.Signal(s)
}
