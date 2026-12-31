package stream

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Quality is one of those a player moves between by itself.
type Quality struct {
	Name string
	Kbps int
}

// HLS makes the pieces of the automatic quality while somebody asks for them. The number of a piece comes from its place in the
// broadcast, so it is the one it would have had if the encoders had never stopped, and all the qualities agree on it.
type HLS struct {
	Key       string // of the station
	Lazy      *Lazy
	Seconds   float64 // of a piece
	List      int     // pieces in the list
	Qualities []Quality

	mu     sync.Mutex
	asked  time.Time
	cancel context.CancelFunc
	pieces map[string][]*hlsPiece
	news   chan struct{} // closed when there is a new piece
}

type hlsPiece struct {
	number int64
	data   []byte
}

// frames is how many fit in a piece.
func (h *HLS) frames() int64 {
	return max(int64(math.Round(h.Seconds*masterRate/1024)), 1)
}

// Reserve is how many seconds of the master it needs set aside: a player starts three pieces before the live moment.
func (h *HLS) Reserve() float64 { return float64(h.frames()*1024)/masterRate*4 + 1 }

// Stop turns the encoders off.
func (h *HLS) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancel != nil {
		h.cancel()
		h.cancel, h.pieces = nil, nil
	}
}

func (h *HLS) wake() { // with mu held
	h.asked = time.Now()
	if h.cancel != nil {
		return
	}
	master := h.Lazy.Master()
	if master == nil || !master.Online() {
		return
	}
	var ctx context.Context
	ctx, h.cancel = context.WithCancel(context.Background())
	h.pieces, h.news = map[string][]*hlsPiece{}, make(chan struct{})
	long := h.frames() * 1024
	// From the first piece that is whole among what is set aside. At least three: they are the reserve of a player.
	first := (max(master.oldest()+preroll*2048, master.position()-4*long) + long - 1) / long
	for _, q := range h.Qualities {
		go h.encode(ctx, q, first, long)
	}
	go func() {
		t := time.NewTicker(Rest / 10)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			h.mu.Lock()
			alone := time.Since(h.asked) > Rest
			h.mu.Unlock()
			if alone && ctx.Err() == nil {
				h.Stop()
				return
			}
		}
	}()
}

func (h *HLS) encode(ctx context.Context, q Quality, number, long int64) {
	next, count := number*long, int64(0)
	var piece []byte
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 5*time.Second) {
		began := time.Now()
		err := h.Lazy.pour(ctx, q.Kbps, next, func(b []byte, samples int, p place) bool {
			next = p.pos + int64(samples)
			if count == 0 {
				piece = append(make([]byte, 0, int(float64(q.Kbps*125)*h.Seconds*1.1)+256), id3(number*long, p.title)...)
			}
			piece = append(piece, b...)
			if count += int64(samples); count < long {
				return true
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			if ctx.Err() != nil {
				return false
			}
			l := append(h.pieces[q.Name], &hlsPiece{number, piece})
			h.pieces[q.Name] = l[max(0, len(l)-h.List-4):] // a few more than in the list, for who is slow
			close(h.news)
			h.news = make(chan struct{})
			number, count = number+1, 0
			return true
		})
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			wait = 100 * time.Millisecond
		}
		slog.Warn("the encoder of the automatic quality stopped: starting it again", "quality", q.Name, "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}

// id3 opens every piece: when it begins, in the time of an MPEG stream, and what is playing.
func id3(sample int64, title string) []byte {
	tag := func(name string, b []byte) []byte {
		h := append([]byte(name), 0, 0, 0, 0, 0, 0)
		n := len(b)
		h[4], h[5], h[6], h[7] = byte(n>>21&127), byte(n>>14&127), byte(n>>7&127), byte(n&127)
		return append(h, b...)
	}
	at := binary.BigEndian.AppendUint64([]byte("com.apple.streaming.transportStreamTimestamp\x00"), uint64(sample/masterRate*90000+sample%masterRate*90000/masterRate)&(1<<33-1))
	all := tag("PRIV", at)
	if title != "" {
		all = append(all, tag("TIT2", append([]byte{3}, title...))...)
	}
	n := len(all)
	return append([]byte{'I', 'D', '3', 4, 0, 0, byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}, all...)
}

// File returns a playlist or a piece, waking the encoders if they sleep. nil: there is no such file.
func (h *HLS) File(name string) []byte {
	base, ext, _ := strings.Cut(name, ".")
	if name == "live.m3u8" {
		h.mu.Lock()
		h.wake() // by the time the player asks for a quality, its pieces are ready
		h.mu.Unlock()
		return h.master()
	}
	if ext == "m3u8" {
		for _, q := range h.Qualities {
			if q.Name == base {
				return h.list(base)
			}
		}
		return nil
	}
	i := strings.LastIndex(base, "_")
	if i < 0 || ext != "aac" {
		return nil
	}
	n, err := strconv.ParseInt(base[i+1:], 10, 64)
	if err != nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wake()
	for _, p := range h.pieces[base[:i]] {
		if p.number == n {
			return p.data
		}
	}
	return nil
}

func (h *HLS) master() []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	for _, q := range h.Qualities {
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS=\"mp4a.40.2\"\n%s.m3u8\n", q.Kbps*1000, q.Name)
	}
	return []byte(b.String())
}

const readyWithin = 8 * time.Second

func (h *HLS) list(quality string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	late := time.After(readyWithin)
	for h.wake(); len(h.pieces[quality]) < 3; h.wake() { // the first listener waits for what the encoder does in an instant
		if h.cancel == nil {
			return nil
		}
		news := h.news
		h.mu.Unlock()
		ok := true
		select {
		case <-news:
		case <-late:
			ok = false
		}
		h.mu.Lock()
		if !ok {
			break
		}
	}
	l := h.pieces[quality]
	if len(l) == 0 {
		return nil
	}
	l = l[max(0, len(l)-h.List):]
	long := float64(h.frames()*1024) / masterRate
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n", int(math.Ceil(long-0.5)), l[0].number)
	for _, p := range l {
		fmt.Fprintf(&b, "#EXTINF:%.5f,\n%s_%d.aac\n", long, quality, p.number)
	}
	return []byte(b.String())
}

// Kbps measures the pieces of a quality. asleep: nobody asks for them.
func (h *HLS) Kbps(quality string) (kbps int, asleep bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	size := 0
	for _, p := range h.pieces[quality] {
		size += len(p.data)
	}
	if n := len(h.pieces[quality]); n > 0 {
		kbps = int(float64(size) * 8 / 1000 / (float64(int64(n)*h.frames()*1024) / masterRate))
	}
	return kbps, h.cancel == nil
}
