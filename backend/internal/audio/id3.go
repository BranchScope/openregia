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

// id3Words puts the words of a song in the place ID3 has for them, and takes away the ones that were elsewhere. It is for the files
// that ffmpeg has just written: a simple header, version 3.
func id3Words(p, lang, words string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	var h [10]byte
	if _, err := io.ReadFull(f, h[:]); err != nil || string(h[:3]) != "ID3" || h[3] != 3 || h[5] != 0 {
		return err
	}
	b := make([]byte, synchsafe(h[6:10]))
	if _, err := io.ReadFull(f, b); err != nil {
		return err
	}
	var out []byte
	for len(b) > 10 && b[0] != 0 {
		size := int(binary.BigEndian.Uint32(b[4:8]))
		if size < 0 || size > len(b)-10 {
			break
		}
		frame := b[:10+size]
		b = b[10+size:]
		if id := string(frame[:4]); id == "USLT" {
			continue
		} else if id == "TXXX" {
			if v := id3Text(frame[10:]); len(v) > 0 && IsWords(v[0]) {
				continue
			}
		}
		out = append(out, frame...)
	}
	if words != "" {
		body := append([]byte{1}, lang...)
		body = append(body, 0xff, 0xfe, 0, 0, 0xff, 0xfe) // no title, then the words, in UTF-16
		for _, u := range utf16.Encode([]rune(words)) {
			body = binary.LittleEndian.AppendUint16(body, u)
		}
		out = append(out, "USLT"...)
		out = binary.BigEndian.AppendUint32(out, uint32(len(body)))
		out = append(append(out, 0, 0), body...)
	}
	out = append(out, make([]byte, 1024)...) // some room, for the programs that write in place
	if len(out) >= 1<<28 {
		return nil
	}
	n := len(out)
	h[6], h[7], h[8], h[9] = byte(n>>21&0x7f), byte(n>>14&0x7f), byte(n>>7&0x7f), byte(n&0x7f)
	t, err := os.Create(p + ".id3")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(append(h[:], out...))
	if err == nil {
		_, err = io.Copy(t, f)
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	f.Close()
	return os.Rename(t.Name(), p)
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
