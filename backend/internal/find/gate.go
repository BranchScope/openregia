package find

import (
	"context"
	"sync"
	"time"
)

// gate keeps a calm step with a place that shuts the door to whoever asks too much in a row. The first questions go right
// away, so a person who searches never waits; a whole playlist goes at the speed of the refills.
type gate struct {
	mu   sync.Mutex
	free float64 // questions that can leave now. Under zero: how many are in line
	at   time.Time
	shut time.Time // nothing leaves before then
}

const (
	gateFree  = 10
	gateEvery = 1500 * time.Millisecond
	gateShut  = 15 * time.Minute
)

func (g *gate) enter(ctx context.Context) error {
	wait, err := g.line()
	if err != nil || wait <= 0 {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Now().Before(g.shut) {
		return ErrSlow
	}
	return nil
}

func (g *gate) line() (time.Duration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if now.Before(g.shut) {
		return 0, ErrSlow
	}
	if g.at.IsZero() {
		g.free = gateFree
	}
	g.free = min(gateFree, g.free+float64(now.Sub(g.at))/float64(gateEvery)) - 1
	g.at = now
	return time.Duration(-g.free * float64(gateEvery)), nil
}

// close is for when it says no: asking again right away would only make it worse.
func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shut = time.Now().Add(gateShut)
}

// memory keeps the last answers, so that looking twice for the same thing asks once.
type memory struct {
	mu sync.Mutex
	m  map[string]remembered
}

type remembered struct {
	songs []Song
	next  string
	at    time.Time
}

const (
	memoryMost = 500
	memoryFor  = 6 * time.Hour
)

func (m *memory) get(query string) ([]Song, string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.m[query]
	return append([]Song{}, x.songs...), x.next, ok && time.Since(x.at) < memoryFor
}

func (m *memory) put(query string, songs []Song, next string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil || len(m.m) >= memoryMost {
		m.m = map[string]remembered{}
	}
	m.m[query] = remembered{append([]Song{}, songs...), next, time.Now()}
}
