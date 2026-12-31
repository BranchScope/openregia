// Package flv reads the pieces of a live video, the way RTMP carries them.
package flv

import "io"

// Opening is how a stream with sound and pictures begins.
const Opening = "FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00"

// Silent is how one with pictures alone begins.
const Silent = "FLV\x01\x01\x00\x00\x00\x09\x00\x00\x00\x00"

const (
	Sound   = 8
	Picture = 9
	Facts   = 18
)

// Tag is one piece of sound or one picture: 11 bytes of heading, the content, and 4 bytes with its length.
type Tag []byte

// Read takes the next piece.
func Read(r io.Reader) (Tag, error) {
	var h [11]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	t := make(Tag, 11+int(h[1])<<16+int(h[2])<<8+int(h[3])+4)
	copy(t, h[:])
	_, err := io.ReadFull(r, t[11:])
	return t, err
}

// Split divides a block made of whole pieces. What is left over at the end is dropped.
func Split(b []byte) (out []Tag) {
	for len(b) >= 15 {
		n := 11 + int(b[1])<<16 + int(b[2])<<8 + int(b[3]) + 4
		if n > len(b) {
			break
		}
		out, b = append(out, Tag(b[:n:n])), b[n:]
	}
	return out
}

func (t Tag) Kind() byte { return t[0] & 0x1f }

// Setup tells whether it says how to read what comes next, instead of being sound or a picture.
func (t Tag) Setup() bool {
	return t.Kind() == Facts || (t.Kind() == Sound || t.Kind() == Picture) && len(t) > 16 && t[12] == 0
}

// Whole tells whether it is a complete picture, from which the video can start.
func (t Tag) Whole() bool { return t.Kind() == Picture && !t.Setup() && t[11]>>4 == 1 }

func (t Tag) Content() []byte { return t[11 : len(t)-4] }

// At is its moment, in thousandths of a second.
func (t Tag) At() int64 {
	return int64(t[7])<<24 | int64(t[4])<<16 | int64(t[5])<<8 | int64(t[6])
}

// Moved returns a copy that goes at another moment.
func (t Tag) Moved(at int64) Tag {
	out := append(Tag(nil), t...)
	out[4], out[5], out[6], out[7] = byte(at>>16), byte(at>>8), byte(at), byte(at>>24)
	return out
}
