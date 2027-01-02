package carry

import (
	"encoding/binary"
	"time"

	"openregia/internal/flv"
)

// A live changes hands twice in an update, and the two that make it do not know each other: what they have in common is the
// broadcast. So each of them says, among its pictures, which moment of it is on: then the second one goes on exactly where the first
// one ended, and who watches sees and hears one thing only.

// Moment is the place of a picture in the broadcast.
type Moment struct {
	At time.Duration // since the count of the broadcast began
	Of uint64        // which count: it starts again when OpenRegia stopped without leaving anything ready. 0: nobody knows
}

const momentName = "openregia"

// Tag puts it among the pieces of a video. It ends at the carrier: the platforms do not see it.
func (m Moment) Tag(at int64) flv.Tag {
	b := append(make([]byte, 0, 32), momentName...)
	b = binary.BigEndian.AppendUint64(b, uint64(m.At))
	return tag(flv.Facts, at, binary.BigEndian.AppendUint64(b, m.Of))
}

// ReadMoment is what a piece of a video says with it, if it is one of these.
func ReadMoment(t flv.Tag) (m Moment, ok bool) {
	if t.Kind() != flv.Facts || len(t) != 11+len(momentName)+16+4 || string(t[11:11+len(momentName)]) != momentName {
		return m, false
	}
	b := t[11+len(momentName):]
	return Moment{time.Duration(binary.BigEndian.Uint64(b)), binary.BigEndian.Uint64(b[8:])}, true
}

// known is a moment of the broadcast together with the time it has in a video.
type known struct {
	at int64
	Moment
}

// when is the moment of the broadcast at another time of the same video.
func (k known) when(at int64) time.Duration {
	return k.At + time.Duration(at-k.at)*time.Millisecond
}

// place is the time of a moment in this video. ok is false when the two do not count from the same beginning.
func (k known) place(m Moment) (at int64, ok bool) {
	if k.Of == 0 || k.Of != m.Of {
		return 0, false
	}
	return k.at + (m.At - k.At).Round(time.Millisecond).Milliseconds(), true
}

// recent are the last pictures a platform received, from a complete one on. They are all it takes to go on: shown again and again they
// are the station as it was a moment ago, still moving, whoever made them and in whatever codec.
type recent struct {
	list   [][]byte
	starts []int // where the complete ones are
	size   int
}

// heavy is how many bytes of them are kept, when one group is not already more than that.
const heavy = 24 << 20

// add keeps a picture. enough is how many of them are worth keeping.
func (r *recent) add(t flv.Tag, enough int) {
	if t.Whole() {
		for len(r.starts) > 1 && (len(r.list)-r.starts[1] >= enough || r.size > heavy) {
			r.forget(r.starts[1])
		}
		r.starts = append(r.starts, len(r.list))
	} else if len(r.list) == 0 {
		return
	}
	r.list, r.size = append(r.list, t.Content()), r.size+len(t)
}

func (r *recent) forget(n int) {
	for _, b := range r.list[:n] {
		r.size -= len(b) + 15
	}
	r.list = append(r.list[:0], r.list[n:]...)
	clear(r.list[len(r.list):cap(r.list)])
	r.starts = append(r.starts[:0], r.starts[1:]...)
	for i := range r.starts {
		r.starts[i] -= n
	}
}

// again is what to repeat: at least a second, if there is one.
func (r *recent) again(second int) [][]byte {
	if n := len(r.starts); n > 1 && len(r.list)-r.starts[n-1] >= 2*second { // the last group is enough, and nearer
		return r.list[r.starts[n-1]:]
	}
	return r.list
}
