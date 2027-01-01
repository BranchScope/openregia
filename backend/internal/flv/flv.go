// Package flv reads the pieces of a live video, the way RTMP carries them.
package flv

import "io"

// Opening is how a stream with sound and pictures begins.
const Opening = "FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00"

const (
	Sound   = 8
	Picture = 9
	Facts   = 18
)

// The codecs of the pictures.
const (
	H264 = "h264"
	HEVC = "hevc"
	AV1  = "av1"
)

// Names are how people call them.
var Names = map[string]string{H264: "H.264", HEVC: "HEVC", AV1: "AV1"}

// FourCC are the names of the newer codecs in Enhanced RTMP, which carries them: https://github.com/veovera/enhanced-rtmp
var FourCC = map[string]string{HEVC: "hvc1", AV1: "av01"}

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

// newer tells whether it is a picture in one of the newer codecs. Its first byte then says what comes: 0 how to read the pictures,
// 1 and 3 a picture, the others something about them.
func (t Tag) newer() bool { return t.Kind() == Picture && len(t) >= 20 && t[11]&0x80 != 0 }

// Codec is the one of a picture. Empty: one that nobody here knows.
func (t Tag) Codec() string {
	if !t.newer() {
		return H264
	}
	for name, code := range FourCC {
		if string(t[12:16]) == code {
			return name
		}
	}
	return ""
}

// Setup tells whether it says how to read what comes next, instead of being sound or a picture.
func (t Tag) Setup() bool {
	if t.newer() {
		return t[11]&0x0f == 0
	}
	return t.Kind() == Facts || (t.Kind() == Sound || t.Kind() == Picture) && len(t) > 16 && t[12] == 0
}

// Shown tells whether it is a picture, and not something about the pictures.
func (t Tag) Shown() bool {
	if t.newer() {
		return t[11]&0x0f == 1 || t[11]&0x0f == 3
	}
	return t.Kind() == Picture && len(t) > 16 && t[12] == 1
}

// Whole tells whether it is a complete picture, from which the video can start.
func (t Tag) Whole() bool { return t.Shown() && t[11]>>4&7 == 1 }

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
