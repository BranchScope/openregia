package core

import (
	"context"
	"math"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// The disk fills up in the middle of a show from the browser: the DJ stays on air, and what was recorded until then is good.
func TestLineFullDisk(t *testing.T) {
	// In a process of its own: the limit is of the whole program, and the tests write files too.
	if os.Getenv("FULL_DISK") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLineFullDisk$")
		cmd.Env = append(os.Environ(), "FULL_DISK=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	l := &Line{dir: t.TempDir(), news: make(chan struct{}), e: &Engine{app: &App{appState: &appState{ctx: ctx}}}}
	l.now.Keep = true
	room := func(n uint64) {
		t.Helper()
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: math.MaxUint64}); err != nil {
			t.Skip(err)
		}
	}
	defer room(math.MaxUint64)
	piece := make([]byte, 1000)
	take := func(n int64, begins bool) {
		t.Helper()
		if have, _, err := l.Take(0, n, begins, piece); err != nil || have != n {
			t.Fatalf("piece %d: %d have come, %v", n, have, err)
		}
	}
	size := func(part int, want int64) {
		t.Helper()
		if fi, err := os.Stat(l.partName(part)); err != nil || fi.Size() != want {
			t.Errorf("part %d: %v %v", part, fi, err)
		}
	}
	take(1, true)
	room(2500)
	take(2, false)
	take(3, false)
	room(math.MaxUint64)
	take(4, false) // after a hole it could not be read
	size(1, 2000)
	take(5, true)
	size(2, 1000)
}
