//go:build !linux

package video

import "io"

func roomy(io.Writer) {}
