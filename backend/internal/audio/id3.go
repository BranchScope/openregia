package audio

import (
	"encoding/binary"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

// id3Artists reads the artists of an MP3. ffmpeg stops at the first one, while ID3 can hold as many as needed: in the
// field of the artist, and in the ARTISTS field that some programs add.
func id3Artists(p string) (artist, artists []string) {
	f, err := os.Open(p)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	var h [10]byte
	if _, err := io.ReadFull(f, h[:]); err != nil || string(h[:3]) != "ID3" || h[3] != 3 && h[3] != 4 {
		return nil, nil
	}
	b := make([]byte, min(synchsafe(h[6:10]), 32<<20))
	n, _ := io.ReadFull(f, b)
	b = b[:n]
	if h[5]&0x40 != 0 && len(b) > 4 { // extended header
		skip := synchsafe(b)
		if h[3] == 3 {
			skip = int(binary.BigEndian.Uint32(b)) + 4
		}
		b = b[min(max(skip, 0), len(b)):]
	}
	for len(b) > 10 && b[0] != 0 {
		size := synchsafe(b[4:8])
		if h[3] == 3 {
			size = int(binary.BigEndian.Uint32(b[4:8]))
		}
		id, body := string(b[:4]), b[10:]
		if size < 0 || size > len(body) {
			break
		}
		body, b = body[:size], body[size:]
		switch id {
		case "TPE1":
			artist = id3Text(body)
		case "TXXX":
			if v := id3Text(body); len(v) > 1 && strings.EqualFold(v[0], "artists") {
				artists = v[1:]
			}
		}
	}
	return artist, artists
}

// synchsafe is how ID3 writes a size: seven bits in every byte.
func synchsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

// id3Text reads the values of a text field, separated by a null.
func id3Text(b []byte) []string {
	if len(b) < 2 {
		return nil
	}
	var s string
	switch kind := b[0]; kind {
	case 0: // Latin-1
		r := make([]rune, len(b)-1)
		for i, c := range b[1:] {
			r[i] = rune(c)
		}
		s = string(r)
	case 1, 2: // UTF-16: every value can start by telling its byte order
		var order binary.ByteOrder = binary.BigEndian
		var u []uint16
		for i := 1; i+1 < len(b); i += 2 {
			switch v := binary.BigEndian.Uint16(b[i:]); {
			case v == 0xfeff:
				order = binary.BigEndian
			case v == 0xfffe:
				order = binary.LittleEndian
			default:
				u = append(u, order.Uint16(b[i:]))
			}
		}
		s = string(utf16.Decode(u))
	default:
		s = string(b[1:])
	}
	out := strings.Split(strings.TrimRight(s, "\x00"), "\x00")
	for i := range out {
		out[i] = strings.TrimSpace(strings.ToValidUTF8(out[i], ""))
	}
	return out
}
