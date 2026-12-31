package stream

import (
	"context"
	"slices"
	"time"
)

// partHold is how long a piece waits before it leaves: by then it is known whether it still belongs to the part.
const partHold = 2 * time.Second

// part gives a listener only what goes on air between two moments, and then lets them go. The second one is not known until
// it comes, so everything leaves a little later than usual.
func (h *Hub) part(ctx context.Context, m *Mount, v *visit, meta Meta) {
	c := v.c
	c.ch = make(chan *chunk, clientBuffer)
	from, to := meta.Part()
	asked := time.Now()
	start := m.wake(meta.Burst)
	m.mu.Lock()
	first := m.tail(meta.Burst)
	if start > 0 {
		first = slices.DeleteFunc(slices.Clone(m.ring), func(b *chunk) bool { return b.till <= start })
	}
	head := m.head
	m.clients[c] = struct{}{}
	m.mu.Unlock()
	h.changes.Add(1)
	if isOgg(v.kind) && len(head) > 0 && !v.send(head, "") {
		return
	}
	wait := time.NewTimer(SourceGrace)
	defer wait.Stop()
	for begun := false; ; {
		var b *chunk
		if len(first) > 0 {
			b, first = first[0], first[1:]
		} else {
			wait.Reset(SourceGrace)
			select {
			case b = <-c.ch:
			case <-c.kick:
				return
			case <-ctx.Done():
				return
			case <-wait.C:
				return
			}
		}
		if b.till > 0 && b.till <= start || !b.at.After(from) {
			continue
		}
		if left := time.Until(b.at.Add(partHold)); left > 0 {
			wait.Reset(left)
			select {
			case <-c.kick:
				return
			case <-ctx.Done():
				return
			case <-wait.C:
			}
		}
		if time.Since(asked) > partHold/4 {
			from, to = meta.Part()
			asked = time.Now()
		}
		if from.IsZero() || !to.IsZero() && b.at.After(to) {
			return
		}
		data := b.data
		if !begun {
			begun = true
			c.from.Store(b.at.Add(-time.Duration(float64(len(data)) / float64(m.bytes(1)) * float64(time.Second))).UnixMilli())
			if !isOgg(v.kind) {
				data = data[syncOffset(data):]
			}
		}
		if !v.send(data, b.title) || len(first) == 0 && v.rc.Flush() != nil {
			return
		}
	}
}

// Starts is the moment of the broadcast the first second a listener received belongs to. Zero: nothing yet.
func (c *Client) Starts() time.Time {
	if ms := c.from.Load(); ms > 0 {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}
