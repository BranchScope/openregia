package stream

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// With the disk full the last minutes get old and go away, nothing is left behind, and they start again when there is room.
func TestPastFullDisk(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"a/x": 128})
	m := h.Mount("a/x")
	dir := filepath.Join(t.TempDir(), "past")
	p, err := m.KeepPast(dir, time.Second, false) // and half a minute more: see expire
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(m)
	r, w := io.Pipe()
	stop := make(chan struct{})
	defer close(stop)
	go stamped(t, w, stop)
	go h.Publish(m, "audio/mpeg", r, func() { r.Close() })
	time.Sleep(4 * time.Second)
	room := func(n uint64) {
		t.Helper()
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: math.MaxUint64}); err != nil {
			t.Skip(err)
		}
	}
	defer room(math.MaxUint64)
	room(0)
	if _, ok := p.Since(); !ok {
		t.Fatal("nothing was kept")
	}
	time.Sleep(fileLength/2 + 8*time.Second)
	if at, ok := p.Since(); ok {
		t.Errorf("one can still go back to %v ago", time.Since(at).Round(time.Second))
	}
	if l, _ := os.ReadDir(dir); len(l) > 1 {
		t.Errorf("%d files left behind", len(l))
	}
	room(math.MaxUint64)
	time.Sleep(4 * time.Second)
	if at, ok := p.Since(); !ok || time.Since(at) > 5*time.Second {
		t.Error("it did not start again")
	}
}
