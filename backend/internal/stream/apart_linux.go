package stream

import (
	"os/exec"
	"syscall"
)

// together makes a program end with this one, however this one ends.
func together(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }
