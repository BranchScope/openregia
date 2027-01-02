package video

import (
	"bytes"
	"context"
	"errors"
	"time"

	"openregia/internal/flv"
)

// The newer codecs, HEVC and AV1, weigh half for a picture that looks almost the same. Only a computer with a graphics card makes
// them: this server would be too slow. When the computer goes away the live goes on in H.264, which this server can make. A connection
// with a platform keeps its codec from the beginning to the end, because none of them says that it takes another one halfway: the old
// one says goodbye and a new one begins, and whoever watches waits for a couple of seconds.
//
// Going back costs them the same, so it happens when the live starts again, or after the computer has been there for a while.

var (
	settled = 10 * time.Minute // how long a computer has to be there before the live goes back to the codec it had, longer every time
	arrival = 10 * time.Second // how long a live that begins waits for a computer that is about to come
	returns = time.Minute      // the same, while the card is on air: OpenRegia has just started again, and the connection is still there
)

// changed is what send says when the live has to go on with another codec.
const changed = "changed"

// begun is an encoder that somebody wants to receive. When it has started already there are also its pieces, from the first one.
type begun struct {
	x      *encoder
	pieces chan []byte
	leave  func()
	first  []byte
}

// begin starts receiving from an encoder. Nothing if it does not manage in time.
func (x *encoder) begin(ctx context.Context, limit time.Duration) *begun {
	b := &begun{x: x}
	b.pieces, b.leave = x.joinMarked()
	select {
	case p, ok := <-b.pieces:
		if ok {
			b.first = p
			return b
		}
	case <-time.After(limit):
	case <-ctx.Done():
	}
	b.leave()
	return nil
}

// choice is what a live that asked for a newer codec has to remember from one connection to the next.
type choice struct {
	x       *encoder // the one of that codec
	on      *encoder // the one that this connection gets, once it is decided
	next    *begun   // what the next connection sends
	falls   int      // how many times it had to do without
	again   time.Time
	since   time.Time // when it began on this connection
	refused int       // connections that the platform closed before showing anything, one after the other
	never   bool
}

// able tells whether a computer can make it now.
func (c *choice) able() bool { f := c.x.helper(); return f != nil && f.makesIt(c.x.q) }

func (c *choice) fell() {
	c.falls++
	c.again = time.Now().Add(time.Duration(min(c.falls, 6)) * settled)
}

// back tells whether it is worth interrupting the live to go back to it.
func (c *choice) back() bool {
	if c.never || time.Now().Before(c.again) || !c.able() {
		return false
	}
	f := c.x.helper()
	return f != nil && time.Since(f.Since) > settled
}

// choose decides which encoder a connection gets. was is the codec that the platform has been receiving on it since before OpenRegia
// started again, if there is one.
func (c *choice) choose(ctx context.Context, plain *encoder, was string) *begun {
	wait := time.Duration(0)
	switch {
	case c.next != nil:
		next := c.next
		c.next = nil
		return next
	case was == flv.H264: // the computer was away already: no reason to interrupt it now
		c.fell()
		return &begun{x: plain}
	case c.never || time.Now().Before(c.again):
		return &begun{x: plain}
	case was != "":
		wait = returns
	case c.falls == 0:
		wait = arrival
	}
	for end := time.Now().Add(wait); ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
		if c.able() {
			c.since = time.Now()
			return &begun{x: c.x}
		}
		if !c.x.expects.Load() || time.Now().After(end) {
			break
		}
	}
	if wait > 0 && ctx.Err() == nil {
		c.fell()
	}
	return &begun{x: plain}
}

// lost tells whether the encoder that the platform was receiving has nobody to make it any more. Then it gets the other one ready.
func (c *choice) lost(ctx context.Context, x, plain *encoder) bool {
	if x != c.x || x.by.Load() != nil { // it was only too slow for the platform
		return false
	}
	if time.Since(c.since) > 6*settled {
		c.falls = 0
	}
	c.fell()
	c.next = plain.begin(ctx, opening)
	return true
}

// comeBack waits for the moment to go back to the newer codec, and gets it ready before interrupting anything.
func (c *choice) comeBack(ctx context.Context, to chan<- *begun) {
	defer close(to)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if !c.back() {
			continue
		}
		if b := c.x.begin(ctx, 2*opening); b != nil {
			c.since = time.Now()
			to <- b
			return
		}
		if ctx.Err() == nil {
			c.fell()
		}
	}
}

// ended counts the connections with the newer codec that did not last. After two it is H.264 for a while, and if later it goes the same
// way there is no point in insisting. When H.264 does not last either the codec has nothing to do with it.
func (c *choice) ended(lasted bool) {
	switch {
	case c.on == nil:
	case lasted && c.on == c.x:
		c.refused = 0
	case c.on == c.x:
		if c.refused++; c.refused%2 == 0 {
			c.fell()
			c.never = c.refused >= 4
		}
	case !lasted && c.refused > 0:
		c.refused, c.never, c.again = 0, false, time.Time{}
	}
}

// forget lets go of a connection that is over, and of what was ready for one that did not come.
func (c *choice) forget() {
	c.on = nil
	if c.next != nil {
		c.next.leave()
		c.next = nil
	}
}

// card makes a couple of seconds of video that the platform sees while OpenRegia is away. In a newer codec it comes from the same
// computer that makes the live: it is read the same way, so the platform does not notice.
func (x *encoder) card(ctx context.Context, look Look, c Card) ([]byte, error) {
	if x.q.Codec == "" {
		b, err := x.q.still(ctx, preview(x.q.Size, look, c))
		if err == nil && x.apart.Load() {
			b = withHeads(b)
		}
		return b, err
	}
	f := x.by.Load()
	h, err := x.q.heading(ctx)
	if f == nil || err != nil {
		return nil, errors.Join(errAway, err)
	}
	x.mu.Lock()
	setup := flv.Tag(x.head[flv.Picture])
	x.mu.Unlock()
	l := newTrail()
	defer l.end()
	s := &shown{look: look, card: c}
	for n := range int64(4 * FPS) { // some more: an encoder looks ahead before it lets the first ones go
		l.add(tick{n: n, at: c.Started, show: s, apart: true})
	}
	m := f.makes(ctx, x.q, l, 0, true)
	defer m.stop()
	var out bytes.Buffer
	for end := time.After(20 * time.Second); ; {
		select {
		case p, ok := <-m.pics:
			switch {
			case !ok:
				return nil, errAway
			case p.number >= int64(2*x.q.fps()):
				out.Write(h.silence)
				return out.Bytes(), nil
			case p.number >= 0:
				out.Write(p.tag)
			case setup != nil && !bytes.Equal(p.tag.Content(), setup.Content()):
				return nil, errors.New("the card is not like the live")
			}
		case <-end:
			return nil, errors.New("the card did not arrive")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
