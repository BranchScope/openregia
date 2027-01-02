package carry

import (
	"encoding/gob"
	"encoding/json"
	"iter"
	"math"
	"slices"
	"strings"
	"time"
)

// Stock is what the listeners of a station hear while OpenRegia is being replaced. OpenRegia prepares all of it before leaving: this
// program only knows when each thing is due, and nothing about radios.
type Stock struct {
	Station string    // the short name: the first part of the addresses
	Main    string    // the reel of who does not choose one
	Began   time.Time // everything below counts from here
	Reels   map[string]*Reel
	Files   []File
	Lives   map[string][][]byte // the sound of each live video while the card is on, one piece of AAC after the other
	Marks   []time.Duration     // the moments between two tracks: the sound can change hands here
	Note    json.RawMessage     // what OpenRegia writes to itself

	Voiced  time.Time // the moment of the broadcast when the first piece of Lives is on air. Zero: Began
	Calls   [][]byte  // the sound of the calls: pieces of Opus, one every 20 milliseconds
	CallsAt time.Time // when the first one is on air
	CallsN  int64     // its number in the broadcast, as in Voice.Say
	Spare   bool      // nothing was prepared: this is the music of a Spare
	More    bool      // on its way: the rest of it follows, see send
}

// StockRoom is how much memory all the stocks can take: OpenRegia makes them shorter when they would not fit.
const StockRoom = 160 << 20

// LivesRoom is the same for the pictures of the lives that wait for their moment.
const LivesRoom = 96 << 20

// Ceiling is how much memory the carrier takes at most: all this, the waiting music, and something to work with. Near it, what is not
// needed any more goes at once.
const Ceiling = (StockRoom + SpareRoom + LivesRoom) * 6 / 5

// Size is how much memory it takes.
func (s *Stock) Size() (n int) {
	for _, r := range s.Reels {
		n += r.size()
	}
	for _, x := range s.Files {
		n += len(x.Data) + 96
	}
	for _, l := range s.Lives {
		n += size(l)
	}
	return n + size(s.Calls)
}

func (r *Reel) size() (n int) {
	for _, l := range [][]Piece{r.Before, r.Pieces} {
		for _, x := range l {
			n += len(x.Data) + 64
		}
	}
	return
}

const stockLeast = time.Minute // an update takes less than this

// Shorten takes away the last minutes of it, until it takes no more than that. It ends where the sound can change hands.
func (s *Stock) Shorten(most int) {
	size, length := s.Size(), s.Length()
	if size <= most || length <= stockLeast {
		return
	}
	end := max(time.Duration(float64(length)*float64(most)/float64(size)), stockLeast)
	for _, m := range slices.Backward(s.Marks) {
		if m <= end && m >= stockLeast {
			end = m
			break
		}
	}
	n := len(s.Marks)
	for n > 0 && s.Marks[n-1] > end {
		n--
	}
	s.Marks = s.Marks[:n]
	for _, r := range s.Reels {
		r.Pieces = slices.Clone(r.Pieces[:r.at(end)]) // a copy, or what goes would stay in the memory
		r.Marks = r.Marks[:min(n, len(r.Marks))]
		for i := range r.Opens {
			if i >= len(r.Pieces) {
				delete(r.Opens, i)
			}
		}
	}
	s.Files = slices.DeleteFunc(s.Files, func(f File) bool { return f.From >= end })
	share := float64(end) / float64(length)
	for id, l := range s.Lives {
		s.Lives[id] = slices.Clone(l[:int(float64(len(l))*share)])
	}
	if k := int(s.Began.Add(end).Sub(s.CallsAt) / (20 * time.Millisecond)); len(s.Calls) > k {
		s.Calls = slices.Clone(s.Calls[:max(k, 0)])
	}
}

const parcel = 4 << 20 // how much of a stock travels at once: whoever writes or reads it has as much again in the memory

// send writes it a parcel at a time.
func (s *Stock) send(to *gob.Encoder) error {
	first := *s
	first.Reels, first.Files, first.Lives, first.Calls, first.More = nil, nil, nil, nil, true
	if err := to.Encode(&first); err != nil {
		return err
	}
	for name, r := range s.Reels {
		x := *r
		x.Pieces = nil
		for part := range parcels(r.Pieces, func(p Piece) int { return len(p.Data) }) {
			x.Pieces = part
			if err := to.Encode(&Stock{Reels: map[string]*Reel{name: &x}, More: true}); err != nil {
				return err
			}
			x = Reel{}
		}
	}
	for part := range parcels(s.Files, func(f File) int { return len(f.Data) }) {
		if err := to.Encode(&Stock{Files: part, More: true}); err != nil {
			return err
		}
	}
	for id, l := range s.Lives {
		for part := range parcels(l, func(b []byte) int { return len(b) }) {
			if err := to.Encode(&Stock{Lives: map[string][][]byte{id: part}, More: true}); err != nil {
				return err
			}
		}
	}
	for part := range parcels(s.Calls, func(b []byte) int { return len(b) }) {
		if err := to.Encode(&Stock{Calls: part, More: true}); err != nil {
			return err
		}
	}
	return to.Encode(&Stock{})
}

// parcels cuts a list where enough has gathered. There is always one, perhaps with nothing in it.
func parcels[T any](l []T, weight func(T) int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		from, n := 0, 0
		for i, x := range l {
			if n += weight(x); n >= parcel && i < len(l)-1 {
				if !yield(l[from : i+1]) {
					return
				}
				from, n = i+1, 0
			}
		}
		yield(l[from:])
	}
}

// receiveStock puts the parcels together again.
func receiveStock(from *gob.Decoder) (*Stock, error) {
	s := &Stock{}
	if err := from.Decode(s); err != nil {
		return nil, err
	}
	for more := s.More; more; {
		x := Stock{}
		if err := from.Decode(&x); err != nil {
			return nil, err
		}
		for name, r := range x.Reels {
			if was := s.Reels[name]; was != nil {
				was.Pieces = append(was.Pieces, r.Pieces...)
				continue
			}
			if s.Reels == nil {
				s.Reels = map[string]*Reel{}
			}
			s.Reels[name] = r
		}
		for id, l := range x.Lives {
			if s.Lives == nil {
				s.Lives = map[string][][]byte{}
			}
			s.Lives[id] = append(s.Lives[id], l...)
		}
		s.Files, s.Calls, more = append(s.Files, x.Files...), append(s.Calls, x.Calls...), x.More
	}
	s.More = false
	return s, nil
}

// Reserve is how much of what has just been on air goes to who arrives now.
const Reserve = 6 * time.Second

// Reel is the sound of an address, already encoded.
type Reel struct {
	Head   string  // what answers who arrives now
	Titled string  // the same for who wants the titles too. Empty: there are none
	Before []Piece // the last seconds before all this, for who arrives at the beginning
	Pieces []Piece
	Opens  map[int][]byte // pieces that begin with something a player needs: who starts from a later one gets it first
	Marks  []int          // the piece that begins at each of the marks of the stock
}

// Piece is a bit of sound, which goes out all together.
type Piece struct {
	At    time.Duration
	Data  []byte
	Title string
}

// File answers an address from a moment to another.
type File struct {
	Path  string
	Type  string
	From  time.Duration
	Until time.Duration // zero: to the end
	Mark  int64         // of a list that grows: a player may ask to wait for the one with this number
	Data  []byte
}

// voice is the sound of a live video from a moment of the broadcast on.
func (s *Stock) voice(id string, rate int, at time.Time) [][]byte {
	v, from := s.Lives[id], s.Voiced
	if len(v) == 0 {
		return nil
	}
	if from.IsZero() {
		from = s.Began
	}
	n := int(math.Round(at.Sub(from).Seconds() * float64(rate) / 1024))
	return v[min(max(n, 0), len(v)):]
}

// Length is how long it lasts.
func (s *Stock) Length() (d time.Duration) {
	for _, r := range s.Reels {
		if n := len(r.Pieces); n > 1 {
			d = max(d, 2*r.Pieces[n-1].At-r.Pieces[n-2].At)
		}
	}
	for _, f := range s.Files {
		d = max(d, f.From)
	}
	return d
}

// opening is what comes before a piece for who starts from there.
func (r *Reel) opening(n int) []byte {
	last := -1
	for i := range r.Opens {
		if i <= n && i > last {
			last = i
		}
	}
	if last < 0 || last == n {
		return nil
	}
	return r.Opens[last]
}

// at finds the first piece that is due at a moment or later.
func (r *Reel) at(d time.Duration) int {
	n, _ := slices.BinarySearchFunc(r.Pieces, d, func(p Piece, d time.Duration) int { return int(p.At - d) })
	return n
}

const patience = 3 * time.Second // for a file that is about to be there

// Find returns what an address says now, and how long to wait if it is about to say something. nil: nothing.
func (s *Stock) Find(path string, mark int64) (f *File, wait time.Duration) {
	now := time.Since(s.Began)
	for i := range s.Files {
		x := &s.Files[i]
		if x.Path != path || x.Until > 0 && x.Until <= now || mark > 0 && x.Mark < mark {
			continue
		}
		if f == nil || x.From < f.From {
			f = x
		}
	}
	if f == nil {
		return nil, 0
	}
	if wait = f.From - now; wait > patience {
		return nil, 0
	}
	return f, max(wait, 0)
}

// direct tells whether an address is one of the reels, without what comes before on the web.
func (s *Stock) direct(path string) bool {
	return len(path) > 1 && s.Reels[path[1:]] != nil
}

// About tells whether an address belongs to this station.
func (s *Stock) About(path string) bool {
	if s.direct(path) {
		return true
	}
	for _, p := range []string{"/listen/", "/hls/"} {
		if rest, ok := strings.CutPrefix(path, p); ok {
			name, _, _ := strings.Cut(rest, "/")
			return name == s.Station
		}
	}
	return slices.ContainsFunc(s.Files, func(f File) bool { return f.Path == path })
}

// Listener is somebody who listens, on the way from one program to the other.
type Listener struct {
	Station string          `json:"station"`
	Mount   string          `json:"mount"` // station/mount: the name of the reel
	Titled  bool            `json:"titled"`
	Titles  Titles          `json:"titles"`
	Bytes   int64           `json:"bytes"`
	New     bool            `json:"new"`   // arrived while OpenRegia was away
	Since   time.Time       `json:"since"` // for those
	Asked   []byte          `json:"asked"` // the request, for those
	Held    bool            `json:"held"`  // they wait in silence: no reel is for them
	Note    json.RawMessage `json:"note"`  // what OpenRegia knows of them
}
