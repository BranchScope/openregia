package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

// Mark is where a chapter of a file begins, in seconds.
type Mark struct {
	At    float64
	Title string
}

// chapterFrames are the chapters as an MP3 carries them: a table and a frame for each (ID3v2 Chapter Frame Addendum).
func chapterFrames(l []Mark, length float64, version byte) (out []byte) {
	frame := func(to []byte, id string, body []byte) []byte {
		to, n := append(to, id...), uint32(len(body))
		if version == 4 {
			n = syncsafe(n)
		}
		return append(append(binary.BigEndian.AppendUint32(to, n), 0, 0), body...)
	}
	toc, marks := append([]byte("toc\x00"), 3, byte(len(l))), []byte{} // 3: the only table, and in order
	for i, m := range l {
		end := length
		if i+1 < len(l) {
			end = l[i+1].At
		}
		id := fmt.Sprintf("ch%d\x00", i)
		toc = append(toc, id...)
		b := binary.BigEndian.AppendUint32([]byte(id), uint32(m.At*1000))
		b = binary.BigEndian.AppendUint32(b, uint32(max(end, m.At)*1000))
		b = append(b, 255, 255, 255, 255, 255, 255, 255, 255) // the bytes where it begins and ends: not said, the time counts
		t := []byte{1, 255, 254}                              // UTF-16, that both versions have
		for _, c := range utf16.Encode([]rune(m.Title)) {
			t = binary.LittleEndian.AppendUint16(t, c)
		}
		marks = frame(marks, "CHAP", frame(b, "TIT2", t))
	}
	return append(frame(out, "CTOC", toc), marks...)
}

func syncsafe(n uint32) uint32 { return n&0x7f | n<<1&0x7f00 | n<<2&0x7f0000 | n<<3&0x7f000000 }

// ChapterBytes is how much an MP3 grows with its chapters.
func ChapterBytes(l []Mark, length float64) int64 { return int64(len(chapterFrames(l, length, 3))) }

// WithChapters is an MP3 with the chapters in it. The file on the disk is not touched: they come before the tags it has. A file with
// tags of a kind that nobody has written for years stays without.
func WithChapters(f io.ReadSeeker, l []Mark, length float64) (io.ReadSeeker, error) {
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	h := make([]byte, 10)
	if _, err := io.ReadFull(f, h); err != nil {
		return nil, err
	}
	x, version, old := &fronted{body: f, at: -1}, byte(3), uint32(0)
	if string(h[:3]) == "ID3" {
		if h[5] != 0 || h[3] != 3 && h[3] != 4 {
			_, err := f.Seek(0, io.SeekStart)
			return f, err
		}
		version, x.skip = h[3], 10
		old = uint32(h[6])<<21 | uint32(h[7])<<14 | uint32(h[8])<<7 | uint32(h[9])
	}
	frames := chapterFrames(l, length, version)
	x.head = append(binary.BigEndian.AppendUint32([]byte{'I', 'D', '3', version, 0, 0}, syncsafe(old+uint32(len(frames)))), frames...)
	x.size = int64(len(x.head)) + size - x.skip
	return x, nil
}

// fronted is a file with something else in place of its first bytes.
type fronted struct {
	head      []byte
	body      io.ReadSeeker
	skip      int64
	pos, size int64
	at        int64 // where the file under it is
}

func (x *fronted) Read(b []byte) (int, error) {
	if x.pos < int64(len(x.head)) {
		n := copy(b, x.head[x.pos:])
		x.pos += int64(n)
		return n, nil
	}
	if want := x.pos - int64(len(x.head)) + x.skip; x.at != want {
		if _, err := x.body.Seek(want, io.SeekStart); err != nil {
			return 0, err
		}
		x.at = want
	}
	n, err := x.body.Read(b)
	x.pos += int64(n)
	x.at += int64(n)
	return n, err
}

func (x *fronted) Seek(off int64, from int) (int64, error) {
	switch from {
	case io.SeekCurrent:
		off += x.pos
	case io.SeekEnd:
		off += x.size
	}
	if off < 0 {
		return 0, errors.New("before the beginning")
	}
	x.pos = off
	return off, nil
}
