package core

import (
	"sync"
	"sync/atomic"
	"testing"
)

// Two people who go back to a moment together, or one who presses twice: everything is written over once.
func TestGoBackOnce(t *testing.T) {
	for range 50 {
		var m Moments
		var began atomic.Int32
		var wg sync.WaitGroup
		gate := make(chan bool)
		for range 8 {
			wg.Go(func() {
				if <-gate; m.claim() {
					began.Add(1)
				}
			})
		}
		close(gate)
		wg.Wait()
		if n := began.Load(); n != 1 {
			t.Fatalf("%d of them began", n)
		}
		for step, ok := range map[MomentsWork]bool{{Step: "writing"}: false, {Step: "done"}: false, {Step: "done", File: "x"}: true, {Step: "failed"}: true} {
			m.going.Store(&step)
			if m.claim() != ok {
				t.Errorf("after %+v: %v", step, !ok)
			}
		}
	}
}
