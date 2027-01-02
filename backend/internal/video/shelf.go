package video

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/carry"
	"openregia/internal/flv"
)

// The public page and the calls take the video in pieces, one for every complete picture, with a list that grows. ffmpeg only packs them: the
// list is made here, because it has to go on when the encoder starts again, and when a new OpenRegia takes the place of this one. Who
// watches sees one list from the beginning to the end.
//
// Where the times start over there is a mark, and from there on the pieces have another name.

// Shelf are the pieces of a video.
type Shelf struct {
	mu    sync.Mutex
	dir   string
	run   string // how the names of the new ones begin
	named int64  // when that was chosen
	next  int    // the number of the next one
	list  []Leaf // in order. The last one is not finished yet
	first int64  // how many were there before the first of these
	turns int64  // the changes of encoder among them
	stray bool   // the ones that come do not follow the others yet
}

// Leaf is one of them.
type Leaf struct {
	Name string        `json:"name"`
	Long time.Duration `json:"long"` // zero: it is not finished
	Due  time.Time     `json:"due"`  // when it gets in the list
	At   time.Duration `json:"at"`   // where it begins in the broadcast: see carry.Moment
	Of   uint64        `json:"of"`
	Turn bool          `json:"turn"` // it comes from another encoder than the one before

	from int64  // its first picture, in the time of the encoder
	data []byte // when it is not in the folder: the program before this one made it
}

// Left is a shelf on its way to the next OpenRegia.
type Left struct {
	Path  string `json:"path"` // what goes before the names
	Next  int    `json:"next"`
	List  []Leaf `json:"list"`
	First int64  `json:"first"`
	Turns int64  `json:"turns"`
}

const (
	listed = 12 // pieces in the list
	stay   = 20 // how many are kept after they were added to it: somebody may be slow
)

// newShelf is an empty one. It counts from the seconds of today: a player that has seen the pieces of a program that fell must not find
// lower numbers, nor take what comes for a part of that.
func newShelf() *Shelf {
	n := time.Now().Unix() - 1_700_000_000
	return &Shelf{first: n, turns: n}
}

// Restore goes on from a shelf that somebody left, with its files.
func Restore(l Left, file func(name string) []byte) *Shelf {
	s := &Shelf{next: l.Next, first: l.First, turns: l.Turns}
	for _, x := range l.List {
		if x.data = file(x.Name); x.data == nil || x.Long == 0 {
			if len(s.list) > 0 { // no holes
				break
			}
			s.first++
			continue
		}
		s.list = append(s.list, x)
	}
	return s
}

// Shelf are the pieces of an output. nil: nobody asked for them.
func (e *Engine) Shelf(output string) *Shelf {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.Shelves[output]
}

// open gets ready for an encoder, and says how the names of its pieces begin and the number of the first one.
func (s *Shelf) open(dir string) (run string, first int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	if now <= s.named {
		now = s.named + 1
	}
	s.named, s.run = now, "video"+strconv.FormatInt(now, 36)
	if s.dir = dir; len(s.list) > 0 && s.list[len(s.list)-1].Long == 0 {
		s.list = s.list[:len(s.list)-1]
	}
	s.stray = len(s.list) > 0
	return s.run, s.next
}

// begin adds a piece that begins with a complete picture, and closes the one before. due is the moment of that picture.
func (s *Shelf) begin(at int64, m carry.Moment, due time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := Leaf{Name: s.run + "_" + strconv.Itoa(s.next) + ".ts", At: m.At, Of: m.Of, from: at}
	s.next++
	n := len(s.list)
	if s.stray {
		if n = s.follows(m, due); n < 0 { // people have seen it already
			_ = os.Remove(filepath.Join(s.dir, s.run+"_"+strconv.Itoa(s.next-3)+".ts"))
			return
		}
		s.list, s.stray, x.Turn = s.list[:n], false, true
	} else if n > 0 {
		last := &s.list[n-1]
		last.Long, last.Due = time.Duration(at-last.from)*time.Millisecond, due
	}
	s.list = append(s.list, x)
	over := 0
	for over < len(s.list) && s.list[over].Long > 0 && s.list[over].Due.Before(time.Now()) {
		over++
	}
	for ; over > stay; over-- {
		if s.list[0].data == nil {
			_ = os.Remove(filepath.Join(s.dir, s.list[0].Name))
		}
		if s.list[0].Turn {
			s.turns++
		}
		s.list = s.list[1:]
		s.first++
	}
}

// follows finds the place of the first piece of an encoder after those of another one: how many of them stay. Below zero: it comes
// before something that people have already.
func (s *Shelf) follows(m carry.Moment, due time.Time) int {
	seen := 0
	for seen < len(s.list) && s.list[seen].Due.Before(due) {
		seen++
	}
	if seen == 0 || m.Of == 0 || s.list[seen-1].Of != m.Of {
		return seen
	}
	const near = 5 * time.Millisecond
	end := func(i int) time.Duration { return s.list[i].At + s.list[i].Long }
	for i := seen - 1; i < len(s.list); i++ {
		if (end(i) - m.At).Abs() < near {
			return i + 1
		}
	}
	if m.At < end(seen-1) {
		return -1
	}
	return seen
}

// ready are the pieces that can be in the list at a moment. With mu held.
func (s *Shelf) ready(now time.Time) int {
	n := 0
	for n < len(s.list) && s.list[n].Long > 0 && !s.list[n].Due.After(now) {
		n++
	}
	for n > 0 && s.list[n-1].data == nil { // the last one may be a moment away
		if _, err := os.Stat(filepath.Join(s.dir, s.list[n-1].Name)); err == nil {
			break
		}
		n--
	}
	return n
}

// write is the list with the first n pieces. With mu held.
func (s *Shelf) write(n int) []byte {
	if n == 0 {
		return nil
	}
	from := max(0, n-listed)
	turns, long := s.turns, time.Duration(0)
	for _, x := range s.list[:from] {
		if x.Turn {
			turns++
		}
	}
	for _, x := range s.list[from:n] {
		long = max(long, x.Long)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n", int(max(math.Round(long.Seconds()), 1)), s.first+int64(from))
	if turns > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", turns)
	}
	b.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	for _, x := range s.list[from:n] {
		if x.Turn {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s\n", x.Long.Seconds(), x.Name)
	}
	return []byte(b.String())
}

// File is the list, or a piece that is not in the folder. nil: it has to be looked for there.
func (s *Shelf) File(name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.HasSuffix(name, ".m3u8") {
		return s.write(s.ready(time.Now()))
	}
	for _, x := range s.list {
		if x.Name == name {
			return x.data
		}
	}
	return nil
}

// Leave gives all of it to who answers in our place from now on, and to the next OpenRegia. path goes before the names.
func (s *Shelf) Leave(now time.Time, path string) (Left, []carry.File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.ready(now)
	for i := n; i < len(s.list) && s.list[i].Long > 0; i++ { // those that were made ahead
		if _, err := os.Stat(filepath.Join(s.dir, s.list[i].Name)); err != nil && s.list[i].data == nil {
			break
		}
		n = i + 1
	}
	l := Left{path, s.next, s.list[:n:n], s.first, s.turns}
	var out []carry.File
	for i, x := range l.List {
		if x.data == nil {
			x.data, _ = os.ReadFile(filepath.Join(s.dir, x.Name))
		}
		from := max(x.Due.Sub(now), 0)
		out = append(out, carry.File{Path: path + x.Name, Type: "video/mp2t", From: max(from-time.Second, 0), Until: from + 40*time.Second, Data: x.data})
		if i+1 < n && !l.List[i+1].Due.After(now) {
			continue
		}
		f := carry.File{Path: path + "video.m3u8", Type: "application/vnd.apple.mpegurl", From: from, Data: s.write(i + 1)}
		if i+1 < n {
			f.Until = max(l.List[i+1].Due.Sub(now), from)
		}
		out = append(out, f)
	}
	return l, out
}

// empty removes everything.
func (s *Shelf) empty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.RemoveAll(s.dir)
	s.first, s.list = s.first+int64(len(s.list)), nil
}

// fill reads a video on its way to ffmpeg, which packs it, and writes down where the pieces begin.
func (p *push) fill(ctx context.Context, from <-chan []byte) <-chan []byte {
	to := make(chan []byte)
	go func() {
		defer close(to)
		var m carry.Moment
		var late time.Duration
		zero, first := time.Now(), []byte(nil)
		for {
			var b []byte
			var ok bool
			select {
			case b, ok = <-from:
			case <-ctx.Done():
			}
			if !ok {
				return
			}
			tags := b
			begins := first == nil
			if begins {
				first, tags = b[:len(flv.Opening)], b[len(flv.Opening):]
			}
			var out []byte
			for _, t := range flv.Split(tags) {
				if x, ok := carry.ReadMoment(t); ok {
					m = x
					continue
				}
				out = append(out, t...)
				if t.Setup() || t.Kind() != flv.Picture {
					continue
				}
				at := time.Duration(t.At()) * time.Millisecond
				if p.ahead.Load() == 0 {
					if now := time.Since(zero) - at; begins {
						late = now
					} else {
						late += (now - late) / 30
					}
				}
				if t.Whole() {
					p.shelf.begin(t.At(), m, zero.Add(at+late))
					m = carry.Moment{}
				}
			}
			if begins {
				out = append(slices.Clone(first), out...)
			}
			if len(out) == 0 {
				continue
			}
			select {
			case to <- out:
			case <-ctx.Done():
				return
			}
		}
	}()
	return to
}
