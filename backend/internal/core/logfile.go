package core

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// The log of the audio engine: it starts again from an empty file when it gets long, and keeps the one before.

type rotating struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	n    int64
	part []byte
}

// Lines that Liquidsoap keeps repeating and that would hide the useful ones.
var logNoise = [][]byte{[]byte("[server:3]"), []byte("Content type is "), []byte("content-type for ")}

func (r *rotating) filter(b []byte) []byte {
	r.part = append(r.part, b...)
	var out []byte
	for {
		i := bytes.IndexByte(r.part, 0x0a)
		if i < 0 {
			break
		}
		line := r.part[:i+1]
		r.part = r.part[i+1:]
		if !slices.ContainsFunc(logNoise, func(n []byte) bool { return bytes.Contains(line, n) }) {
			out = append(out, line...)
		}
	}
	return out
}

func (r *rotating) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := len(b)
	if b = r.filter(b); len(b) == 0 {
		return size, nil
	}
	if r.f == nil || r.n > r.max {
		if r.f != nil {
			r.f.Close()
			_ = os.Rename(r.path, r.path+".1")
		}
		_ = os.MkdirAll(filepath.Dir(r.path), 0o755)
		f, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return size, nil
		}
		r.f, r.n = f, 0
		if fi, err := f.Stat(); err == nil {
			r.n = fi.Size()
		}
	}
	n, _ := r.f.Write(b)
	r.n += int64(n)
	return size, nil
}
