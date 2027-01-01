package carry

import (
	"encoding/json"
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

// voice is the sound of a live video from a moment on.
func (s *Stock) voice(id string, rate int, at time.Time) [][]byte {
	v := s.Lives[id]
	if len(v) == 0 {
		return nil
	}
	n := int(max(at.Sub(s.Began), 0) * time.Duration(rate) / 1024 / time.Second)
	return v[min(n, len(v)):]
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
