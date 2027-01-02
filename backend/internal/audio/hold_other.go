//go:build !linux

package audio

import "os"

// hold is only needed on the server, which runs Linux.
func hold(*os.Process, bool) {}
