//go:build !windows

package video

import (
	"context"
	"os/exec"
	"strconv"
)

// gentle runs a program that gives way to the sound of the stations: the higher the number, the more.
func gentle(ctx context.Context, by int, program string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "nice", append([]string{"-n", strconv.Itoa(by), program}, args...)...)
}
