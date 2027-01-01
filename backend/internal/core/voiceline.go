package core

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"openregia/internal/carry"
	"openregia/internal/stream"
)

// The calls take the sound of a station from the carrier, and not from here: it goes on while this program is replaced, or if it
// falls. This is what sends it there, encoded once for all the calls, while there is one that is turned on.

// voiceline is the sound of a station on its way to the calls.
type voiceline struct {
	mu     sync.Mutex
	wanted time.Time // the last time that the program of the bots was told about a call
	on     bool
}

const (
	unwanted  = 30 * time.Second // after this long nobody asks for it any more
	voiceKbps = 256              // of what is prepared for when this program is away: it stays in memory
)

// talk sends the sound to the carrier for as long as it is asked again. key is what the calls know to find it.
func (e *Engine) talk(key string) {
	l := &e.line
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wanted = time.Now()
	if l.on || e.app.doors.Load() == nil {
		return
	}
	l.on = true
	go func() {
		defer func() { l.mu.Lock(); l.on = false; l.mu.Unlock() }()
		e.safely(func() { e.keepCalls(key) })
	}()
}

// talks tells whether a call wants the sound.
func (e *Engine) talks() bool {
	e.line.mu.Lock()
	defer e.line.mu.Unlock()
	return time.Since(e.line.wanted) < unwanted
}

func (e *Engine) keepCalls(key string) {
	for e.talks() {
		if err := e.sendCalls(key); err != nil {
			slog.Debug("the sound for the calls", "station", e.id, "err", err)
		}
		select {
		case <-e.quit:
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (e *Engine) sendCalls(key string) error {
	e.Arouse(e.app.ctx, true)
	sound, stop, err := e.opus.Join()
	if err != nil {
		return err
	}
	defer stop()
	v, err := carry.Speak(e.Current().ShortName, key)
	if err != nil {
		return err
	}
	defer v.Close()
	check := time.NewTicker(5 * time.Second)
	defer check.Stop()
	for {
		select {
		case s, ok := <-sound:
			if !ok {
				return nil
			}
			if s.At.IsZero() { // the beginning of the file
				continue
			}
			if err := v.Say(s.At, s.N, s.Packet()); err != nil {
				return err
			}
		case <-check.C:
			if !e.talks() {
				return nil
			}
		case <-e.quit:
			return nil
		}
	}
}

// prepareCalls is the sound of the next minutes for the calls.
func (e *Engine) prepareCalls(ctx context.Context, t *stream.Tape, till, end int64, s *carry.Stock) {
	if !e.talks() {
		return
	}
	n, from := stream.OpusNumber(till, t.Hz())
	calls, err := stream.OpusPackets(ctx, voiceKbps, t.Hz(), t.Samples(from, end))
	if err != nil {
		slog.Warn("the calls will be silent for a moment", "station", e.id, "err", err)
		return
	}
	at := e.opus.When(from)
	if at.IsZero() {
		at = t.When(from)
	}
	s.Calls, s.CallsN, s.CallsAt = calls, n, at.Add(-stream.OpusLead)
}
