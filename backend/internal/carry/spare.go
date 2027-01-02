package carry

import "time"

// Spare is what a station plays when OpenRegia is away and nothing was prepared: it crashed, or it is late. OpenRegia makes it when it
// has nothing better to do, and sends another one only when something in it changes. It goes round and round.
type Spare struct {
	Station string
	Main    string // the reel of who does not choose one
	Stamp   string // what it was made from
	Long    time.Duration
	Reels   map[string]*Reel // by address
	Lives   map[int][][]byte // for the live videos: pieces of AAC, by samples per second
	Calls   [][]byte         // for the calls: pieces of Opus, one every 20 milliseconds
}

// SpareRoom is how much memory all of them can take: OpenRegia makes them shorter when the stations are many.
const SpareRoom = 64 << 20

// Size is how much memory it takes.
func (s *Spare) Size() (n int) {
	for _, r := range s.Reels {
		for _, x := range r.Pieces {
			n += len(x.Data) + 64
		}
	}
	for _, l := range s.Lives {
		n += size(l)
	}
	return n + size(s.Calls)
}

func size(l [][]byte) (n int) {
	for _, b := range l {
		n += len(b) + 32
	}
	return n
}

// Notice is the page people see when OpenRegia has been away for some seconds. It is ready in advance, as everything here.
type Notice struct {
	Stamp string
	Page  string                       // HTML, with {{names}} in the place of what changes
	Faces map[string]Face              // of each station, by its short name. The one without a name is for every other address
	Words map[string]map[string]string // by language
	Then  map[string]string            // the language that comes after one which has not all the words
	Proxy bool                         // there is another proxy before ours, and it tells who is asking
}

// Face is what a station looks like there.
type Face struct {
	Name   string
	Accent string
	Logo   string // the address of a picture, with the picture inside
	Lang   string // for who comes with a language that is not there
	Said   string // the words of the station, in the place of ours
	Listen string // the address of the sound. Empty: there is none
}
