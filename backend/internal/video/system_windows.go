package video

import (
	"context"
	"os/exec"
	"syscall"
)

// gentle runs a program that gives way to the others, without a window of its own.
func gentle(ctx context.Context, _ int, program string, args ...string) *exec.Cmd {
	const belowNormal, noWindow = 0x4000, 0x08000000
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: belowNormal | noWindow, HideWindow: true}
	return cmd
}
