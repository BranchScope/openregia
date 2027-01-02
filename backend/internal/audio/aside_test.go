package audio

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// A program that can wait stands still while the processor is needed, then it goes on and nothing is lost.
func TestAside(t *testing.T) {
	var needed atomic.Bool
	needed.Store(true)
	type end struct {
		out string
		err error
	}
	over := make(chan end, 1)
	go func() {
		out, _, err := run(Aside(t.Context(), needed.Load), "sh", "-c", "sleep 0.3; echo done")
		over <- end{string(out), err}
	}()
	select {
	case e := <-over:
		t.Fatal("it went on all the same: ", e)
	case <-time.After(1500 * time.Millisecond):
	}
	needed.Store(false)
	select {
	case e := <-over:
		if e.err != nil || e.out != "done\n" {
			t.Error(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it is still there")
	}

	needed.Store(true) // who stands still can be stopped
	ctx, stop := context.WithCancel(t.Context())
	go func() {
		_, _, err := run(Aside(ctx, needed.Load), "sleep", "60")
		over <- end{"", err}
	}()
	time.Sleep(300 * time.Millisecond)
	stop()
	select {
	case e := <-over:
		if e.err == nil {
			t.Error("it ended by itself")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nobody can stop it")
	}
}
