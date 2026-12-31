//go:build !linux

package stream

import "os/exec"

// together is only needed on the server, which runs Linux.
func together(*exec.Cmd) {}
