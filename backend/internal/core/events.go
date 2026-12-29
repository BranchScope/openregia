package core

import (
	"encoding/json"
	"sync"
)

// Event viaggia verso i browser collegati. Public indica se può vederlo anche chi non è autenticato.
type Event struct {
	Station uint
	Type    string
	Data    json.RawMessage
	Public  bool
}

type Bus struct {
	mu   sync.RWMutex
	subs map[chan Event]struct{}
}

func NewBus() *Bus { return &Bus{subs: map[chan Event]struct{}{}} }

func (b *Bus) Subscribe() (chan Event, func()) {
	ch := make(chan Event, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

func (b *Bus) Publish(station uint, typ string, data any, public bool) {
	j, err := json.Marshal(data)
	if err != nil {
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs {
		select {
		case ch <- Event{station, typ, j, public}:
		default: // un browser bloccato non deve rallentare la radio
		}
	}
}
