// Package rate measures how much data goes through a point, second by second.
package rate

import (
	"sync"
	"time"
)

const seconds = 61 // the last minute, and the second in progress

// Meter is ready to use as it is.
type Meter struct {
	mu    sync.Mutex
	first int64 // the second it started
	total int64
	at    [seconds]int64
	bytes [seconds]int64
}

func (m *Meter) Add(n int) { m.add(n, time.Now().Unix()) }

func (m *Meter) add(n int, now int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.first == 0 {
		m.first = now
	}
	i := now % seconds
	if m.at[i] != now {
		m.at[i], m.bytes[i] = now, 0
	}
	m.bytes[i] += int64(n)
	m.total += int64(n)
}

// Reading is what a meter says.
type Reading struct {
	Kbps  int   `json:"kbps"`  // over the last ten seconds
	Peak  int   `json:"peak"`  // kilobytes in the heaviest second of the last minute
	Total int64 `json:"total"` // bytes
}

func (m *Meter) Read() Reading { return m.read(time.Now().Unix()) }

func (m *Meter) read(now int64) Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := Reading{Total: m.total}
	if m.first == 0 || m.first >= now {
		return r
	}
	span := min(now-m.first, 10) // the second in progress does not count
	sum := int64(0)
	for i, at := range m.at {
		if at >= now || at < now-seconds+1 {
			continue
		}
		if at >= now-span {
			sum += m.bytes[i]
		}
		r.Peak = max(r.Peak, int(m.bytes[i]/1024))
	}
	r.Kbps = int(sum * 8 / 1000 / span)
	return r
}
