package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/url"
	"slices"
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
	Low       bool    // each piece is given out in bits, as they are ready: who listens is about three seconds behind
	Qualities []Quality
	Always    bool    // also when nobody asks: who comes first does not wait
	Aside     float64 // seconds a phone stays behind, so that it has something to play when the line drops. Zero: nobody does

	end    int64 // the place where the sound ends. Zero: it never does. See Bake
	turn   int   // how many times the sound has changed its rate
	mu     sync.Mutex
	asked  time.Time
	cancel context.CancelFunc
	pieces map[string][]*hlsPiece
	open   map[string]*hlsPiece // the one being made, with Low
	heads  map[string][]byte    // what to know before the first piece, with Low, by file name
	lists  map[string][]byte    // the playlists as they are now
	news   chan struct{}        // closed when there is something new
	shift  map[string]int64     // samples between where the next piece begins and where its number says: the sound had stopped for a while
	reach  map[string]int64     // the sample of the broadcast each quality has got to
}

type hlsPiece struct {
	number int64
	data   []byte
	began  time.Time // when its first sample was on air
	pos    int64     // the place of that sample in the broadcast
	hz     Hz
	turn   int // of the HLS, when it was made
	bits   [][]byte

	local  *Local // part of it is not the same for everybody
	others map[int]*hlsPiece
}

const (
	bitFrames = 32 // of AAC: about three quarters of a second
	bitHold   = 3  // how many bits a player stays behind: what the standard asks for
)

// frames is how many fit in a piece.
func (h *HLS) frames() int64 { return h.framesAt(h.Lazy.hz()) }
func (h *HLS) framesAt(hz Hz) int64 {
	if h.Low {
		return max(int64(math.Round(h.Seconds*float64(hz.Num())/1024/bitFrames)), 2) * bitFrames
	}
	return max(int64(math.Round(h.Seconds*float64(hz.Num())/1024)), 1)
}

// Reserve is how many seconds of the master it needs set aside: a player starts three pieces before the live moment.
func (h *HLS) Reserve() float64 { return h.Lazy.hz().Sec(h.frames()*1024)*float64(h.back()) + 1 }

// back is how many pieces are made of what has already been on air, when somebody comes.
func (h *HLS) back() int64 {
	if h.Aside == 0 {
		return 4
	}
	return int64(h.Aside/h.Lazy.hz().Sec(h.frames()*1024)) + 4
}

// window is how many pieces are kept. After a tunnel, who stays behind has to find what it missed.
func (h *HLS) window() int {
	if h.Aside == 0 {
		return h.List
	}
	return max(h.List, int(h.back()*5/2))
}

// StayAwake turns the encoders on, if they have to be on all the time.
func (h *HLS) StayAwake() {
	if h.Always {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.wake()
	}
}

// Stop turns the encoders off.
func (h *HLS) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancel != nil {
		h.cancel()
		h.cancel, h.pieces, h.open, h.heads, h.lists, h.shift, h.reach = nil, nil, nil, nil, nil, nil, nil
	}
}

func (h *HLS) wake() { // with mu held
	h.asked = time.Now()
	if h.cancel != nil {
		return
	}
	master := h.Lazy.Master()
	if master == nil || !master.Online() || master.Resting() {
		return
	}
	var ctx context.Context
	ctx, h.cancel = context.WithCancel(context.Background())
	if h.pieces == nil { // or they come from before: see Seed
		h.pieces = map[string][]*hlsPiece{}
	}
	if h.shift == nil {
		h.shift = map[string]int64{}
	}
	h.news = make(chan struct{})
	if h.heads == nil {
		h.heads = map[string][]byte{}
	}
	h.open, h.lists, h.reach = map[string]*hlsPiece{}, map[string][]byte{}, map[string]int64{}
	hz := h.Lazy.hz()
	long := h.framesAt(hz) * 1024
	for _, q := range h.Qualities { // the rate has changed while nobody was encoding
		if l := h.pieces[q.Name]; len(l) > 0 && l[len(l)-1].turn == h.turn && l[len(l)-1].hz.Num() != hz.Num() {
			h.turnOver()
			break
		}
	}
	// From the first piece that is whole among what is set aside. At least three: they are the reserve of a player.
	first := (max(master.oldest()+preroll*2048, master.position()-h.back()*long) + long - 1) / long
	for _, q := range h.Qualities {
		from := first
		if l := h.pieces[q.Name]; len(l) > 0 {
			last := l[len(l)-1]
			next := last.number + 1
			switch at := next*long + h.shift[q.Name]; {
			case last.turn != h.turn && time.Since(last.began) < time.Minute:
				from, h.shift[q.Name] = next, (first-next)*long
			case last.turn == h.turn && at >= first*long && at <= (first+int64(h.window()))*long: // it goes on from there
				from = next
			default:
				delete(h.pieces, q.Name)
				delete(h.shift, q.Name)
			}
		}
		go h.encode(ctx, q, hz, h.turn, from, from*long+h.shift[q.Name])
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

func (h *HLS) encode(ctx context.Context, q Quality, hz Hz, turn int, number, next int64) {
	count, long := int64(0), h.framesAt(hz)*1024
	var piece *hlsPiece
	var bit [][]byte
	var own bits // those of the versions
	var x *Local
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 5*time.Second) {
		if h.Lazy.hz() != hz {
			h.turned(ctx)
			return
		}
		began := time.Now()
		err := h.Lazy.pour(ctx, q.Kbps, next, func(b []byte, samples int, p place) bool {
			if h.Lazy.hz() != hz {
				return false
			}
			next = p.pos + int64(samples)
			if count == 0 {
				piece = &hlsPiece{number: number, began: p.at.Add(-hz.Time(int64(samples))), pos: p.pos, hz: hz, turn: turn}
				if !h.Low {
					piece.data = append(make([]byte, 0, int(float64(q.Kbps*125)*h.Seconds*1.1)+256), id3(number*long, hz, p.title)...)
				}
			}
			count += int64(samples)
			if y := h.local(); y != nil {
				x = y
				before := bit
				if !h.Low {
					before = nil
				}
				own.add(x, x.Versions, h.Lazy.Kind(), q.Kbps, before, b, p.pos, samples)
			}
			if h.Low {
				if bit = append(bit, b); len(bit) == bitFrames {
					title := ""
					if len(piece.bits) == 0 {
						title = p.title
					}
					n := number*long/1024/bitFrames + int64(len(piece.bits))
					one := mp4Piece(uint32(n), hz, n*bitFrames*1024, bit, title)
					theirs := map[int][]byte{}
					for v, l := range own {
						theirs[v] = mp4Piece(uint32(n), hz, n*bitFrames*1024, l, title)
					}
					h.mu.Lock()
					if ctx.Err() != nil {
						h.mu.Unlock()
						return false
					}
					if k := headOf(q.Name, turn); h.heads[k] == nil {
						h.heads[k] = mp4Head(b)
					}
					for v := range own {
						piece.other(x, v)
					}
					for v, o := range piece.others {
						if theirs[v] == nil {
							theirs[v] = one
						}
						o.bits = append(o.bits, theirs[v])
					}
					piece.bits = append(piece.bits, one)
					h.open[q.Name] = piece
					if count < long {
						h.told(q.Name, next)
					}
					h.mu.Unlock()
					bit, own = nil, nil
				}
			} else {
				for v := range own {
					piece.other(x, v)
				}
				for v, o := range piece.others {
					if l := own[v]; len(l) > 0 {
						o.data = append(o.data, l[len(l)-1]...)
					} else {
						o.data = append(o.data, b...)
					}
				}
				own = nil
				piece.data = append(piece.data, b...)
			}
			if count < long {
				return true
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			if ctx.Err() != nil {
				return false
			}
			if h.Low {
				piece.data = bytes.Join(piece.bits, nil)
				for _, o := range piece.others {
					o.data = bytes.Join(o.bits, nil)
				}
				delete(h.open, q.Name)
			}
			l := append(h.pieces[q.Name], piece)
			if h.end == 0 {
				l = l[max(0, len(l)-h.window()-4):] // a few more than in the list, for who is slow
			}
			h.pieces[q.Name] = l
			h.told(q.Name, next)
			number, count = number+1, 0
			h.shift[q.Name] = next - number*long
			return h.end == 0 || next+long <= h.end
		})
		if ctx.Err() != nil || h.end > 0 && next-count+long > h.end {
			return
		}
		if h.Lazy.hz() != hz {
			continue
		}
		if len(bit) > 0 { // it goes on from the first frame that has not gone out
			next -= int64(len(bit)) * 1024
			count -= int64(len(bit)) * 1024
			bit, own = nil, nil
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

// headOf names what comes before the pieces of a quality.
func headOf(quality string, turn int) string {
	if turn == 0 {
		return quality + "_init.mp4"
	}
	return fmt.Sprintf("%s_init%d.mp4", quality, turn)
}

// turned: the sound comes at another rate now. What people have stays in the list, and the next pieces follow it: whoever asks for them
// turns the encoders on again. All the qualities go on from the same number.
func (h *HLS) turned(ctx context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil { // another quality was here first
		return
	}
	h.cancel()
	h.cancel, h.open, h.lists = nil, nil, nil
	h.turnOver()
	close(h.news)
	h.news = make(chan struct{})
}

// turnOver begins another turn after what people have. With mu held.
func (h *HLS) turnOver() {
	last := int64(math.MaxInt64)
	for _, q := range h.Qualities {
		n := int64(0)
		if l := h.pieces[q.Name]; len(l) > 0 {
			n = l[len(l)-1].number
		}
		last = min(last, n)
	}
	for q, l := range h.pieces {
		if l = slices.DeleteFunc(l, func(p *hlsPiece) bool { return p.number > last }); len(l) > 0 {
			h.pieces[q] = l
		} else {
			delete(h.pieces, q)
		}
	}
	if l := h.pieces[h.Qualities[0].Name]; len(l) == 0 || l[len(l)-1].turn == h.turn {
		h.turn++
	} else { // it changed twice, and nothing came in between
		for _, q := range h.Qualities {
			delete(h.heads, headOf(q.Name, h.turn))
		}
	}
}

// Inherit takes what people have from the one of before, when something else in the settings has changed: the next pieces follow it.
func (h *HLS) Inherit(o *HLS) {
	if h.Seconds != o.Seconds || h.Low != o.Low {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.turn, h.heads, h.pieces, h.shift = o.turn, maps.Clone(o.heads), map[string][]*hlsPiece{}, map[string]int64{}
	for _, q := range h.Qualities {
		if l := o.pieces[q.Name]; len(l) > 0 {
			h.pieces[q.Name], h.shift[q.Name] = slices.Clone(l), o.shift[q.Name]
		}
	}
}

func (h *HLS) told(quality string, reach int64) { // with mu held
	h.reach[quality] = reach
	delete(h.lists, quality)
	delete(h.lists, quality+asideList)
	close(h.news)
	h.news = make(chan struct{})
}

func id3Size(n int) []byte {
	return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
}

func id3Tag(name string, b []byte) []byte {
	return append(append(append([]byte(name), id3Size(len(b))...), 0, 0), b...)
}

func id3All(tags ...[]byte) []byte {
	all := bytes.Join(tags, nil)
	return append(append([]byte{'I', 'D', '3', 4, 0, 0}, id3Size(len(all))...), all...)
}

// id3 opens every piece: when it begins, in the time of an MPEG stream, and what is playing.
func id3(sample int64, hz Hz, title string) []byte {
	rate := int64(hz.Num())
	at := id3Tag("PRIV", binary.BigEndian.AppendUint64([]byte("com.apple.streaming.transportStreamTimestamp\x00"), uint64(sample/rate*90000+sample%rate*90000/rate)&(1<<33-1)))
	if title == "" {
		return id3All(at)
	}
	return id3All(at, id3Tag("TIT2", append([]byte{3}, title...)))
}

// File returns a playlist or a piece, waking the encoders if they sleep. nil: there is no such file. A player that wants to
// be close to the live moment asks for what is not there yet, and the answer comes when it is.
func (h *HLS) File(ctx context.Context, name string, ask url.Values) []byte {
	b, _ := h.FileFor(ctx, "", name, ask)
	return b
}

// FileFor is the same for a listener. local: for others it may be different.
func (h *HLS) FileFor(ctx context.Context, ip, name string, ask url.Values) (b []byte, local bool) {
	base, ext, _ := strings.Cut(name, ".")
	if name == "live.m3u8" {
		h.mu.Lock()
		h.wake() // by the time the player asks for a quality, its pieces are ready
		h.mu.Unlock()
		return h.master(ask.Get("aside") != ""), false
	}
	if ext == "m3u8" {
		for _, q := range h.Qualities {
			if q.Name == base {
				return h.list(ctx, base, ask), false
			}
		}
		return nil, false
	}
	i := strings.LastIndex(base, "_")
	if i < 0 {
		return nil, false
	}
	quality := base[:i]
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wake()
	if h.Low {
		return h.bit(ctx, ip, quality, base[i+1:], ext)
	}
	n, err := strconv.ParseInt(base[i+1:], 10, 64)
	if err != nil || ext != "aac" {
		return nil, false
	}
	for _, p := range h.pieces[quality] {
		if p.number == n {
			p, local = p.of(ip)
			return p.data, local
		}
	}
	return nil, false
}

func (h *HLS) local() *Local {
	if m := h.Lazy.Master(); m != nil {
		return m.local()
	}
	return nil
}

// bit finds a part of a piece ("120.3"), a whole one ("120") or what comes before all of them ("init"). With mu held.
func (h *HLS) bit(ctx context.Context, ip, quality, name, ext string) (data []byte, local bool) {
	if strings.HasPrefix(name, "init") && ext == "mp4" {
		name = quality + "_" + name + ".mp4"
		if name == headOf(quality, h.turn) {
			h.until(ctx, readyWithin, func() bool { return h.heads[name] != nil })
		}
		return h.heads[name], false
	}
	n, err := strconv.ParseInt(name, 10, 64)
	part, isPart := -1, false
	if s, ok := strings.CutSuffix(ext, ".m4s"); ok {
		isPart = true
		if part, err = strconv.Atoi(s); part < 0 {
			return nil, false
		}
	} else if ext != "m4s" {
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	find := func() []byte {
		for _, p := range h.pieces[quality] {
			if p.number == n {
				p, local = p.of(ip)
			}
			switch {
			case p.number != n:
			case isPart && part >= len(p.bits):
			case isPart:
				return p.bits[part]
			default:
				return p.data
			}
		}
		if p := h.open[quality]; p != nil && p.number == n && isPart && part < len(p.bits) {
			p, local = p.of(ip)
			return p.bits[part]
		}
		return nil
	}
	if b := find(); b != nil || !isPart || int64(part) >= h.frames()/bitFrames {
		return b, local
	}
	if m, k := h.last(quality); m == 0 || n != m && (n != m+1 || part > 0) || n == m && part != k+1 { // only the next one is worth waiting for
		return nil, false
	}
	h.until(ctx, 3*time.Second, func() bool { return find() != nil })
	data = find()
	return data, local
}

// last is the number of the last piece that has something in it, and of its last part. With mu held.
func (h *HLS) last(quality string) (piece int64, part int) {
	if p := h.open[quality]; p != nil {
		return p.number, len(p.bits) - 1
	}
	if l := h.pieces[quality]; len(l) > 0 {
		return l[len(l)-1].number, len(l[len(l)-1].bits) - 1
	}
	return 0, 0
}

// close tells whether the encoder has finished going through what was set aside. With mu held.
func (h *HLS) close(quality string) bool {
	master := h.Lazy.Master()
	if !h.Low || master == nil {
		return true
	}
	return h.reach[quality]+bitFrames*1024 > master.position()-master.Hz().Of(.25)
}

// caught tells whether it is at the last whole piece. With mu held.
func (h *HLS) caught(quality string) bool {
	master := h.Lazy.Master()
	return master == nil || h.reach[quality] > master.position()-2*h.Long()
}

// until waits for something to come true. With mu held.
func (h *HLS) until(ctx context.Context, most time.Duration, ok func() bool) bool {
	late := time.NewTimer(most)
	defer late.Stop()
	for h.wake(); !ok(); h.wake() {
		if h.cancel == nil {
			return false
		}
		news := h.news
		h.mu.Unlock()
		over := false
		select {
		case <-news:
		case <-late.C:
			over = true
		case <-ctx.Done():
			over = true
		}
		h.mu.Lock()
		if over {
			return ok()
		}
	}
	return true
}

func (h *HLS) master(aside bool) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:")
	if h.Low {
		b.WriteString("9\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	} else {
		b.WriteString("3\n")
	}
	more := ""
	if aside && h.Aside > 0 {
		more = "?aside=1"
	}
	for _, q := range h.Qualities {
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS=\"mp4a.40.2\"\n%s.m3u8%s\n", q.Kbps*1000, q.Name, more)
	}
	return []byte(b.String())
}

const readyWithin = 8 * time.Second

// asideList marks, among the playlists, the one of who stays behind.
const asideList = " aside"

func (h *HLS) list(ctx context.Context, quality string, ask url.Values) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	aside, key, close := h.Aside > 0 && ask.Has("aside"), quality, h.close
	if aside {
		key, close = quality+asideList, h.caught
	}
	h.until(ctx, readyWithin, func() bool { return len(h.pieces[quality]) >= 3 && close(quality) }) // the first listener waits for what the encoder does in an instant
	if n, err := strconv.ParseInt(ask.Get("_HLS_msn"), 10, 64); err == nil && h.Low && !aside {
		part, err := strconv.Atoi(ask.Get("_HLS_part"))
		if err != nil {
			part = int(h.frames()/bitFrames) - 1 // the whole piece
		}
		if m, _ := h.last(quality); m > 0 && n <= m+2 {
			h.until(ctx, 3*time.Second, func() bool { m, k := h.last(quality); return m > n || m == n && k >= part })
		}
	}
	if b := h.lists[key]; b != nil {
		return b
	}
	b := h.write(quality, aside)
	if b != nil && h.lists != nil {
		h.lists[key] = b
	}
	return b
}

func (h *HLS) write(quality string, aside bool) []byte { // with mu held
	l := h.pieces[quality]
	if len(l) == 0 {
		return nil
	}
	list, low := h.List, h.Low && !aside
	if aside {
		list = h.window()
	}
	l = l[max(0, len(l)-list):]
	hz := h.Lazy.hz()
	long, bit := hz.Sec(h.frames()*1024), max(hz.Sec(bitFrames*1024), l[len(l)-1].hz.Sec(bitFrames*1024))
	var b strings.Builder
	version := 3
	if h.Low {
		version = 9
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:%d\n#EXT-X-TARGETDURATION:%d\n", version, int(math.Ceil(long-0.5)))
	if low {
		fmt.Fprintf(&b, "#EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD=YES,PART-HOLD-BACK=%.3f\n#EXT-X-PART-INF:PART-TARGET=%.5f\n", bit*bitHold, bit)
	}
	if aside { // where to begin from
		fmt.Fprintf(&b, "#EXT-X-START:TIME-OFFSET=-%.3f\n", min(h.Aside, long*float64(len(l)-1)))
	}
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n", l[0].number)
	turn := l[0].turn
	if turn > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", turn)
	}
	head := func() {
		if h.Low {
			fmt.Fprintf(&b, "#EXT-X-MAP:URI=\"%s\"\n", headOf(quality, turn))
		}
	}
	head()
	follow := func(now int) { // a player has to know where the rate changes: it would go on with the one of before, out of tune
		if turn != now {
			turn = now
			b.WriteString("#EXT-X-DISCONTINUITY\n")
			head()
		}
	}
	when := func(p *hlsPiece) {
		fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", p.began.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	parts := func(p *hlsPiece) {
		for i := range p.bits {
			fmt.Fprintf(&b, "#EXT-X-PART:DURATION=%.5f,INDEPENDENT=YES,URI=\"%s_%d.%d.m4s\"\n", p.hz.Sec(bitFrames*1024), quality, p.number, i)
		}
	}
	for i, p := range l {
		follow(p.turn)
		when(p)
		long := p.hz.Sec(h.framesAt(p.hz) * 1024)
		if !h.Low {
			fmt.Fprintf(&b, "#EXTINF:%.5f,\n%s_%d.aac\n", long, quality, p.number)
			continue
		}
		if low && i >= len(l)-3 {
			parts(p)
		}
		fmt.Fprintf(&b, "#EXTINF:%.5f,\n%s_%d.m4s\n", long, quality, p.number)
	}
	if low {
		n, k := l[len(l)-1].number+1, 0
		follow(h.turn)
		if p := h.open[quality]; p != nil && p.number == n {
			when(p)
			parts(p)
			k = len(p.bits)
		}
		fmt.Fprintf(&b, "#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"%s_%d.%d.m4s\"\n", quality, n, k)
	}
	return []byte(b.String())
}

// Long is how many samples there are in a piece.
func (h *HLS) Long() int64 { return h.frames() * 1024 }

// Began says when the first sample of the broadcast was on air, in milliseconds. The sound reaches us late at times and never
// early, so the earliest answer among what is set aside is the right one.
func (h *HLS) Began() (ms float64, ok bool) {
	m := h.Lazy.Master()
	if m == nil || !m.Online() {
		return 0, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.ring {
		if at := float64(c.at.UnixMicro())/1000 - float64(c.till)*1000/float64(m.Hz().Num()); c.till > 0 && (!ok || at < ms) {
			ms, ok = at, true
		}
	}
	return ms, ok
}

// Places are the samples where the pieces begin, for those that are not where their number says.
func (h *HLS) Places() map[string]map[int64]int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]map[int64]int64{}
	note := func(q string, p *hlsPiece) {
		if p != nil && p.turn == h.turn && p.pos != 0 && p.pos != p.number*h.Long() {
			if out[q] == nil {
				out[q] = map[int64]int64{}
			}
			out[q][p.number] = p.pos
		}
	}
	for q, l := range h.pieces {
		for _, p := range l {
			note(q, p)
		}
	}
	for q, p := range h.open {
		note(q, p)
	}
	return out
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
		kbps = int(float64(size) * 8 / 1000 / h.Lazy.hz().Sec(int64(n)*h.frames()*1024))
	}
	return kbps, h.cancel == nil
}
