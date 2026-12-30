package core

import (
	"sync"
	"sync/atomic"
	"time"
)

// kept holds for a while what was read from the database. What runs all the time reads from here: a station that does
// nothing asks nothing, and one on air goes on when the database is busy or being restarted.
type kept[T any] struct {
	mu    sync.Mutex
	at    time.Time
	value T
	old   atomic.Bool
}

// get returns the value, reading it again when it is older than age or somebody said it changed. After an error it
// gives the last one that is known, and tries again at the next call.
func (k *kept[T]) get(age time.Duration, read func() (T, error)) T {
	k.mu.Lock()
	defer k.mu.Unlock()
	if changed := k.old.Swap(false); changed || k.at.IsZero() || time.Since(k.at) > age {
		if v, err := read(); err != nil {
			k.old.Store(true)
		} else {
			k.value, k.at = v, time.Now()
		}
	}
	return k.value
}

// forget says that the value has changed. It never waits: it can be called with any lock held.
func (k *kept[T]) forget() { k.old.Store(true) }
