// Package elsewhere reads what other programs for the radio keep: playlists, times, jingles and cue points. It only reads, and it runs
// nothing of what it finds. Where the music is, and what becomes of all this, is up to who calls.
package elsewhere

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"openregia/internal/i18n"
)

// Track is a track as the other program knows it. Times are in seconds.
type Track struct {
	Path, Title, Artist              string
	Length                           float64
	CueIn, CueOut, StartNext, Vocals *float64
}

func (t *Track) Cued() bool {
	return t.CueIn != nil || t.CueOut != nil || t.StartNext != nil || t.Vocals != nil
}

// Slot is when a list plays. Once: from that time, all of it and only one time. Minute: at that minute of every hour from Start to End.
type Slot struct {
	Start, End int   // HHMM
	Days       []int // 1 is Monday. None: every day
	Date       string
}

// List is a list of tracks: a playlist, a crate, a category.
type List struct {
	Name    string
	Kind    string // playlist, crate, autodj, category, event
	Jingles bool
	On      bool // it was playing there by itself
	Ordered bool
	Cuts    bool // it does not wait for the end of a track
	Tracks  []int
	Slots   []Slot
	Hourly  bool // one track at Minute, in the hours of Slots
	Minute  int
}

type Found struct {
	Program string
	Tracks  []Track
	Lists   []List
	Notes   []string
}

func (f *Found) note(text string) { f.Notes = append(f.Notes, text) }

// File is one of the files that were sent: where it is now, and what it was called.
type File struct{ Path, Name string }

type (
	row    map[string]string
	tables map[string][]row
)

func (r row) num(k string) float64 { n, _ := strconv.ParseFloat(strings.TrimSpace(r[k]), 64); return n }

func has(l []string, s string) bool { return slices.Contains(l, s) }

const (
	maxText  = 64 << 20 // of a list or of the times of RadioBOSS, all together
	MaxLists = 2000
)

var ErrUnknown = errors.New("unknown")

// Read understands by itself which program the files are from. now is the date of today where the radio is, as YYYY-MM-DD.
func Read(files []File, now string) (*Found, error) {
	var lists, times []File
	for _, f := range files {
		head := make([]byte, 64<<10)
		n, err := readHead(f.Path, head)
		if err != nil {
			return nil, err
		}
		head = head[:n]
		ext := strings.ToLower(path.Ext(f.Name))
		text := bytes.TrimLeft(head, "\xef\xbb\xbf \t\r\n")
		low := bytes.ToLower(text)
		switch {
		case bytes.HasPrefix(head, []byte(sqliteMagic)):
			return readMixxx(f.Path)
		case bytes.HasPrefix(low, []byte("[event")) || ext == ".sdl":
			times = append(times, f)
		case ext == ".m3u" || ext == ".m3u8" || ext == ".pls" || bytes.HasPrefix(low, []byte("#extm3u")) || bytes.HasPrefix(low, []byte("[playlist]")):
			lists = append(lists, f)
		case ext == ".sql" || ext == ".xml" || ext == ".csv" || bytes.HasPrefix(low, []byte("<?xml")) || bytes.Contains(low, []byte("insert into")) || bytes.Contains(low, []byte("create table")):
			return readSAM(files)
		default:
			return nil, i18n.Err("file_of_no_known_program", "name", clip(f.Name))
		}
	}
	return readLists(lists, times, now)
}

func readHead(name string, b []byte) (int, error) {
	f, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n, err := io.ReadFull(f, b)
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		err = nil
	}
	return n, err
}

func clip(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}

// plain opens a text in the letters it was written with: Unicode, or those of Windows in the West when it cannot be Unicode.
func plain(r io.Reader) io.Reader {
	b := bufio.NewReaderSize(r, 64<<10)
	head, _ := b.Peek(64 << 10)
	if bytes.HasPrefix(head, []byte{0xff, 0xfe}) || bytes.HasPrefix(head, []byte{0xfe, 0xff}) {
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Reader(b)
	}
	if bytes.HasPrefix(head, []byte("\xef\xbb\xbf")) {
		_, _ = b.Discard(3)
		return b
	}
	whole := head
	for range utf8.UTFMax { // the last letter may have been cut
		if utf8.Valid(whole) {
			return b
		}
		if len(whole) == 0 || len(head) < 64<<10 {
			break
		}
		whole = whole[:len(whole)-1]
	}
	return charmap.Windows1252.NewDecoder().Reader(b)
}

func readText(name string, most int) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(plain(f), int64(most)+1))
	if err == nil && len(b) > most {
		err = i18n.Err("this_file_is_too_large")
	}
	return string(b), err
}

func seconds(v float64) *float64 {
	return new(float64(int64(v*1000+0.5)) / 1000)
}
