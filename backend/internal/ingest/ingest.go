// Package ingest takes in the sound and the video of a program such as OBS, in whichever way it sends them: RTMP, SRT or
// WebRTC (WHIP). Nothing is encoded again on the way.
package ingest

import "openregia/internal/flv"

// Piece is a bit of sound or a picture, already written the way the recording wants it.
type Piece struct {
	At    int64 // thousandths of a second, from the beginning
	Video bool
	Key   bool // a complete picture: a recording can start here
	Data  []byte
}

// Feed is who receives it.
type Feed interface {
	Head(b []byte, sound string) // how a recording begins, and the kind of the sound. Again when something changes
	Sound(b []byte)              // the sound alone, ready to go on air
	Piece(p Piece)
}

// tags turns the pieces of RTMP, or of anything that became FLV, into those of a feed.
type tags struct {
	to               Feed
	facts, video, au flv.Tag
	aac              []byte // how the sound is made
	first            int64
	begun            bool
}

func (x *tags) head() {
	b := []byte(flv.Opening)
	for _, t := range []flv.Tag{x.facts, x.video, x.au} {
		b = append(b, t...)
	}
	kind := "audio/aac"
	if x.au == nil {
		kind = ""
	}
	x.to.Head(b, kind)
}

func (x *tags) put(t flv.Tag) {
	if len(t) < 17 {
		return
	}
	body := t.Content()
	if t.Kind() == flv.Facts {
		x.facts = t.Moved(0)
		return
	}
	if !x.begun {
		x.begun, x.first = true, t.At()
	}
	at := max(0, t.At()-x.first)
	switch t.Kind() {
	case flv.Sound:
		if body[0]>>4 != 10 { // only AAC, which is what every program sends
			return
		}
		if body[1] == 0 {
			if string(x.aac) != string(body[2:]) {
				x.aac, x.au = append([]byte(nil), body[2:]...), t.Moved(0)
				x.head()
			}
			return
		}
		if h := adts(x.aac, len(body)-2); h != nil {
			x.to.Sound(append(h, body[2:]...))
		}
		x.to.Piece(Piece{At: at, Data: t.Moved(at)})
	case flv.Picture:
		setup, key := picture(body)
		if setup {
			if x.video == nil || string(x.video.Content()) != string(body) {
				x.video = t.Moved(0)
				x.head()
			}
			return
		}
		x.to.Piece(Piece{At: at, Video: true, Key: key, Data: t.Moved(at)})
	}
}

// picture tells whether it says how to read the ones that follow, and whether it is complete. The newer codecs (HEVC, AV1)
// say it in another way.
func picture(b []byte) (setup, key bool) {
	if b[0]&0x80 != 0 {
		kind := b[0] & 0x0f
		return kind == 0, b[0]>>4&7 == 1 && (kind == 1 || kind == 3)
	}
	return b[1] == 0 && b[0]&0x0f == 7, b[0]>>4 == 1
}

// adts is what goes before each piece of AAC when nothing else says how to read it.
func adts(conf []byte, n int) []byte {
	if len(conf) < 2 {
		return nil
	}
	kind, rate, ch := conf[0]>>3, conf[0]&7<<1|conf[1]>>7, conf[1]>>3&0x0f
	if rate > 12 || kind == 0 {
		return nil
	}
	if kind > 4 { // the efficient kinds say the plain one inside
		kind = 2
	}
	n += 7
	return []byte{0xff, 0xf1, (kind-1)<<6 | rate<<2 | ch>>2, ch<<6 | byte(n>>11), byte(n >> 3), byte(n<<5) | 0x1f, 0xfc}
}
