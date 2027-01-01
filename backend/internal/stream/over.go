package stream

import (
	"context"
	"encoding/binary"
	"math"
	"slices"
	"sync"
	"time"
)

// Over is the sound of a station with a voice over it: that of an interpreter, who hears the station and talks. Each sample of the
// voice comes with the place in the broadcast that they were hearing while they said it, so the two stay together whatever the
// network does. What one hears is a little behind the station: that is how long the voice has to arrive. Without a voice it is the
// station, sample by sample.
type Over struct {
	mu     sync.Mutex
	users  int
	end    context.CancelFunc
	m      *Mount // what one hears
	hz     Hz     // that of the station
	under  float64
	voice  []float32 // not heard yet, one channel at the rate of the station
	first  int64     // the place of the first one
	spoken []span    // when they talk
	loud   float64   // how loud they usually are
	late   int64     // samples that came when their moment had passed
	gain   float64   // of the station, now
}

type span struct{ from, till int64 }

const (
	OverRate  = 24000           // samples a second of the voice and of what the interpreter hears, one channel
	OverLate  = 2 * time.Second // how far behind the station it is
	overSoon  = 0.25            // the station goes down this long before a word, in seconds
	overStays = 1               // and stays down this long after it, in seconds
	overVoice = 0.14            // how loud the voice is brought to, about -17 dB
	overFaint = 0.006           // below it nobody is talking
)

// Lower says how much is left of the station under the voice, from 0 to 1.
func (o *Over) Lower(left float64) { o.mu.Lock(); o.under = left; o.mu.Unlock() }

// Open gives something that can be followed like the master, until close.
func (o *Over) Open(master *Mount) (m *Mount, close func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.users++; o.users == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		o.end, o.gain = cancel, 1
		o.voice, o.spoken = nil, nil
		master.mu.Lock()
		o.m = &Mount{ctype: Master, Bitrate: master.Bitrate, keep: master.keep}
		o.hz = master.Hz()
		o.m.hz.Store(int64(o.hz))
		for _, c := range master.ring {
			if time.Since(c.at) < OverLate {
				break
			}
			o.m.ring, o.m.ringSize, o.m.pos = append(o.m.ring, c), o.m.ringSize+len(c.data), c.till
		}
		if len(o.m.ring) == 0 && len(master.ring) > 0 {
			o.m.pos = master.ring[0].begins()
		} else if len(master.ring) == 0 {
			o.m.pos = master.pos
		}
		master.mu.Unlock()
		go o.play(ctx, master, o.m)
	}
	return o.m, sync.OnceFunc(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.users--; o.users == 0 {
			o.end()
			o.m = nil
		}
	})
}

// play goes along with the station, a little behind.
func (o *Over) play(ctx context.Context, master, out *Mount) {
	from := out.position()
	for ctx.Err() == nil {
		if hz := master.Hz(); hz != out.Hz() {
			o.mu.Lock()
			o.hz, o.voice, o.spoken = hz, nil, nil // their places were others
			o.mu.Unlock()
			out.mu.Lock()
			out.tune(hz)
			out.mu.Unlock()
		}
		sound, stop := master.follow(from)
		for open := true; open; {
			select {
			case <-ctx.Done():
				open = false
			case c, ok := <-sound:
				if open = ok; !ok { // too far behind: from here on
					continue
				}
				select {
				case <-time.After(time.Until(c.at.Add(OverLate))):
				case <-ctx.Done():
					open = false
					continue
				}
				x := *c
				x.data = o.over(c)
				from = c.till
				out.mu.Lock()
				out.pos = c.till
				out.lead(&x)
				out.aside(&x)
				out.mu.Unlock()
			}
		}
		stop()
	}
}

// over is a piece of the station with what is said at that moment.
func (o *Over) over(c *chunk) []byte {
	o.mu.Lock()
	defer o.mu.Unlock()
	from, till := c.begins(), c.till
	for len(o.spoken) > 0 && o.spoken[0].till <= from {
		o.spoken = o.spoken[1:]
	}
	if len(o.spoken) == 0 && o.gain == 1 && len(o.voice) == 0 {
		return c.data
	}
	b, n := slices.Clone(c.data), 0
	second := float64(o.hz.Num())
	k := 1.0
	if o.loud > 0 { // a phone far from the mouth, or one too close
		k = min(max(overVoice/o.loud, 0.4), 5)
	}
	for p := from; p < till; p++ {
		want := 1.0
		for n < len(o.spoken) && o.spoken[n].till <= p {
			n++
		}
		if n < len(o.spoken) && o.spoken[n].from <= p {
			want = o.under
		}
		if o.gain > want { // down in a quarter of a second, up in a whole one
			o.gain = max(want, o.gain-(1-o.under)/(overSoon*second))
		} else if o.gain < want {
			o.gain = min(want, o.gain+(1-o.under)/second)
		}
		v := 0.0
		if i := p - o.first; i >= 0 && i < int64(len(o.voice)) {
			v = float64(o.voice[i]) * k
		}
		for x := (p - from) * masterBlock; x < (p-from+1)*masterBlock; x += 2 {
			binary.LittleEndian.PutUint16(b[x:], uint16(soft(float64(int16(binary.LittleEndian.Uint16(b[x:])))/32768*o.gain+v)))
		}
	}
	if gone := till - o.first; gone > 0 && len(o.voice) > 0 {
		gone = min(gone, int64(len(o.voice)))
		o.voice, o.first = o.voice[gone:], o.first+gone
	}
	return b
}

// soft leaves a sound as it is, and bends only what would be too loud.
func soft(v float64) int16 {
	if a := math.Abs(v); a > 0.8 {
		v = math.Copysign(0.8+0.2*math.Tanh((a-0.8)/0.2), v)
	}
	return int16(v * 32767)
}

// Say puts a piece of voice in its place. at counts like what Hear hands over.
func (o *Over) Say(at int64, pcm []int16) {
	if len(pcm) == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		return
	}
	hz, rate := o.hz, int64(o.hz.Num())
	from := at * rate / OverRate
	n := (at+int64(len(pcm)))*rate/OverRate - from // the next one begins where this one ends: what is rounded does not add up
	heard := o.m.position()
	if len(o.voice) == 0 {
		o.first = max(from, heard)
	}
	if from > heard+rate*30 { // a place that does not exist yet
		return
	}
	if skip := max(o.first, heard) - from; skip >= n {
		o.late += n
		return
	} else if skip > 0 {
		o.late += skip
	}
	if need := from + n - o.first; need > int64(len(o.voice)) {
		o.voice = append(o.voice, make([]float32, need-int64(len(o.voice)))...)
	}
	e := 0.0
	for i := range n {
		x := max(0, float64(from+i)*OverRate/float64(rate)-float64(at))
		j := int(x)
		a := float64(pcm[min(j, len(pcm)-1)])
		v := (a + (float64(pcm[min(j+1, len(pcm)-1)])-a)*(x-float64(j))) / 32768
		e += v * v
		if p := from + i - o.first; p >= 0 {
			o.voice[p] = float32(v)
		}
	}
	if e = math.Sqrt(e / float64(n)); e < max(overFaint, o.loud/12) {
		return
	}
	if o.loud == 0 {
		o.loud = e
	}
	o.loud += (e - o.loud) * min(1, float64(n)/float64(2*rate))
	s := span{from - hz.Of(overSoon), from + n + hz.Of(overStays)}
	if l := len(o.spoken); l > 0 && o.spoken[l-1].till >= s.from {
		o.spoken[l-1].till = max(o.spoken[l-1].till, s.till)
	} else {
		o.spoken = append(o.spoken, s)
	}
}

// Late is how much of the voice came too late to be heard, since the last time it was asked.
func (o *Over) Late() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := o.late
	o.late = 0
	return o.hz.Time(n)
}

// Hear hands over the sound of the station as it comes, for the interpreter: where each piece begins, counting its own samples
// from the beginning of the broadcast.
func Hear(ctx context.Context, master func() *Mount, to func(at int64, pcm []int16)) {
	for ctx.Err() == nil {
		m := master()
		if m == nil {
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
			continue
		}
		sound, stop := m.follow(m.position())
		for open := true; open; {
			select {
			case <-ctx.Done():
				open = false
			case c, ok := <-sound:
				if open = ok; ok {
					to(smaller(c, m.Hz()))
				}
			}
		}
		stop()
	}
}

// smaller is a piece at OverRate, in one channel.
func smaller(c *chunk, hz Hz) (at int64, out []int16) {
	rate := int64(hz.Num())
	from, n := c.begins(), len(c.data)/masterBlock
	one := func(i int) float64 {
		x := c.data[min(max(i, 0), n-1)*masterBlock:]
		return (float64(int16(binary.LittleEndian.Uint16(x))) + float64(int16(binary.LittleEndian.Uint16(x[2:])))) / 2
	}
	at = (from*OverRate + rate - 1) / rate
	for k := at; k*rate < c.till*OverRate; k++ {
		x := float64(k)*float64(rate)/OverRate - float64(from)
		i := int(x)
		// The sample and its two neighbors: what this rate cannot hold would come back as a whistle.
		a := (one(i-1) + 2*one(i) + one(i+1)) / 4
		b := (one(i) + 2*one(i+1) + one(i+2)) / 4
		out = append(out, int16(a+(b-a)*(x-float64(i))))
	}
	return at, out
}

// behind is how far from the station the sound of an address is.
func (m *Mount) behind(hz Hz) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lazy == nil || m.lazy.Over == nil {
		return 0
	}
	return hz.Of(OverLate.Seconds())
}
