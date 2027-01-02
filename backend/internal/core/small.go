package core

import (
	"context"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

// A server with 1 GB of memory. OpenRegia, Liquidsoap, PostgreSQL and the system fit in it, but only if none of them takes what it does
// not need, and if the heavy things are done one after the other: an encoder here, a transcription there and the kernel kills somebody,
// most likely whoever is playing the music. SMALL=1 in the .env file, or ./openregia.sh small on.

// Small tells whether this server was said to be a small one.
func Small() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("SMALL")))
	return v != "" && v != "0" && v != "no" && v != "off" && v != "false"
}

// SaveMemory makes this program, and the copies of itself it starts, give memory back sooner. It costs a little of the processor.
func SaveMemory() {
	if !Small() {
		return
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(200 << 20) // not a wall: near it, the cleaning runs more often
	}
}

// upTo is how many things to do together: on a small server always one.
func (a *App) upTo(n int) int {
	if a.Cfg.Small {
		return 1
	}
	return max(1, n)
}

// heavy waits for the turn of a program that wants a lot of memory. On a bigger server nobody waits.
func (a *App) heavy(ctx context.Context) (done func(), err error) {
	if !a.Cfg.Small {
		return func() {}, nil
	}
	select {
	case a.one <- struct{}{}:
		return func() { <-a.one }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// inLine is for the long works that OpenRegia does when it has time. On a small server they come after the tracks that were just uploaded,
// and never two together: the one that finds the place taken tries again in ten minutes.
func (a *App) inLine(fn func()) func() {
	return func() {
		if a.Cfg.Small {
			if a.Jobs.Pending() > 0 || !a.long.TryLock() {
				return
			}
			defer a.long.Unlock()
		}
		fn()
		if a.Cfg.Small {
			runtime.GC()
			debug.FreeOSMemory() // the next one may be Liquidsoap asking for it
		}
	}
}
