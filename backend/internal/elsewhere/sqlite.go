package elsewhere

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// A reader of SQLite files, as they are described at sqlite.org/fileformat.html: whole tables, from the first row to the last, and
// nothing else. The file comes from outside, so nothing in it is believed: every page is read once at most, and every size has a limit.

const (
	sqliteMagic = "SQLite format 3\x00"
	maxPayload  = 4 << 20 // of a row. Mixxx keeps its waveforms elsewhere
	maxRows     = 2_000_000
)

var errSQLite = errors.New("sqlite: the file is damaged")

type sqlite struct {
	f      io.ReaderAt
	page   int // size of a page
	usable int
	pages  int64
	enc    uint32
	seen   map[uint32]bool
	rows   int
}

func openSQLite(f io.ReaderAt, size int64) (*sqlite, error) {
	h := make([]byte, 100)
	if _, err := f.ReadAt(h, 0); err != nil || string(h[:16]) != sqliteMagic {
		return nil, errSQLite
	}
	s := &sqlite{f: f, page: int(binary.BigEndian.Uint16(h[16:])), enc: binary.BigEndian.Uint32(h[56:])}
	if s.page == 1 {
		s.page = 65536
	}
	s.usable = s.page - int(h[20])
	if s.page < 512 || s.page&(s.page-1) != 0 || s.usable < 480 {
		return nil, errSQLite
	}
	s.pages = size / int64(s.page)
	return s, nil
}

func (s *sqlite) read(n uint32) ([]byte, error) {
	if n == 0 || int64(n) > s.pages || s.seen[n] {
		return nil, errSQLite
	}
	s.seen[n] = true
	b := make([]byte, s.page)
	if _, err := s.f.ReadAt(b, int64(n-1)*int64(s.page)); err != nil {
		return nil, errSQLite
	}
	return b, nil
}

// varint reads a number of one to nine bytes. n is 0 when it does not fit.
func varint(b []byte) (v int64, n int) {
	var u uint64
	for i := range min(len(b), 9) {
		if i == 8 {
			return int64(u<<8 | uint64(b[i])), 9
		}
		u = u<<7 | uint64(b[i]&0x7f)
		if b[i] < 0x80 {
			return int64(u), i + 1
		}
	}
	return 0, 0
}

// walk goes through a table in the order of its rows.
func (s *sqlite) walk(root uint32, depth int, each func(id int64, payload []byte)) error {
	b, err := s.read(root)
	if err != nil || depth > 30 {
		return errSQLite
	}
	h := b
	if root == 1 {
		h = b[100:]
	}
	kind, cells := h[0], int(binary.BigEndian.Uint16(h[3:]))
	at := h[8:]
	if kind == 5 {
		at = h[12:]
	} else if kind != 13 {
		return errSQLite
	}
	if len(at) < cells*2 {
		return errSQLite
	}
	for i := range cells {
		p := int(binary.BigEndian.Uint16(at[i*2:]))
		if p+4 > s.usable {
			return errSQLite
		}
		c := b[p:s.usable]
		if kind == 5 {
			if err := s.walk(binary.BigEndian.Uint32(c), depth+1, each); err != nil {
				return err
			}
			continue
		}
		size, n := varint(c)
		id, m := varint(c[n:])
		if n == 0 || m == 0 || size < 0 {
			return errSQLite
		}
		if s.rows++; s.rows > maxRows {
			return errSQLite
		}
		if size > maxPayload {
			continue
		}
		row, err := s.payload(c[n+m:], int(size))
		if err != nil {
			return err
		}
		each(id, row)
	}
	if kind == 5 {
		return s.walk(binary.BigEndian.Uint32(h[8:]), depth+1, each)
	}
	return nil
}

// payload puts a row together: what does not fit in its page goes on in others.
func (s *sqlite) payload(c []byte, size int) ([]byte, error) {
	local := size
	if most := s.usable - 35; size > most {
		least := (s.usable-12)*32/255 - 23
		if local = least + (size-least)%(s.usable-4); local > most {
			local = least
		}
	}
	if len(c) < local {
		return nil, errSQLite
	}
	if local == size {
		return c[:size], nil
	}
	if len(c) < local+4 {
		return nil, errSQLite
	}
	out := append(make([]byte, 0, size), c[:local]...)
	for next := binary.BigEndian.Uint32(c[local:]); len(out) < size; {
		b, err := s.read(next)
		if err != nil {
			return nil, err
		}
		next = binary.BigEndian.Uint32(b)
		out = append(out, b[4:4+min(size-len(out), s.usable-4)]...)
	}
	return out, nil
}

// values reads the columns of a row as text. What is NULL, or not text nor a number, is not there.
func (s *sqlite) values(b []byte, want func(i int) string, put func(name, v string)) {
	head, n := varint(b)
	if n == 0 || head < int64(n) || head > int64(len(b)) {
		return
	}
	types, body := b[n:head], b[head:]
	for i := 0; len(types) > 0; i++ {
		t, n := varint(types)
		if n == 0 || t < 0 {
			return
		}
		types = types[n:]
		size := int64(0)
		switch {
		case t >= 12:
			size = (t - 12) / 2
		case t >= 1 && t <= 7:
			size = [...]int64{0, 1, 2, 3, 4, 6, 8, 8}[t]
		}
		if size > int64(len(body)) {
			return
		}
		v := body[:size]
		body = body[size:]
		name := want(i)
		if name == "" || t == 0 || t >= 12 && t%2 == 0 {
			continue
		}
		switch {
		case t >= 13:
			put(name, s.text(v))
		case t == 7:
			put(name, strconv.FormatFloat(math.Float64frombits(binary.BigEndian.Uint64(v)), 'f', -1, 64))
		case t == 8 || t == 9:
			put(name, strconv.FormatInt(t-8, 10))
		case t <= 6:
			x := int64(int8(v[0]))
			for _, c := range v[1:] {
				x = x<<8 | int64(c)
			}
			put(name, strconv.FormatInt(x, 10))
		}
	}
}

func (s *sqlite) text(b []byte) string {
	if s.enc < 2 {
		return strings.ToValidUTF8(string(b), "")
	}
	var order binary.ByteOrder = binary.LittleEndian
	if s.enc == 3 {
		order = binary.BigEndian
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[i*2:])
	}
	return string(utf16.Decode(u))
}

// tables reads the ones that are wanted, each with the columns that are wanted. Names are in small letters.
func (s *sqlite) tables(want map[string][]string) (tables, error) {
	out := tables{}
	type place struct {
		name string
		root uint32
		cols []string
		id   int // the column that is the number of the row
	}
	var list []place
	s.seen = map[uint32]bool{}
	names := []string{"type", "name", "tbl_name", "rootpage", "sql"}
	err := s.walk(1, 0, func(_ int64, b []byte) {
		r := row{}
		s.values(b, func(i int) string { return at(names, i) }, func(k, v string) { r[k] = v })
		name := strings.ToLower(r["name"])
		if r["type"] == "table" && want[name] != nil {
			cols, id := columns(r["sql"])
			root, _ := strconv.ParseUint(r["rootpage"], 10, 32)
			list = append(list, place{name, uint32(root), cols, id})
		}
	})
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		s.seen = map[uint32]bool{}
		err := s.walk(p.root, 0, func(id int64, b []byte) {
			r := row{}
			if p.id >= 0 {
				r[p.cols[p.id]] = strconv.FormatInt(id, 10)
			}
			s.values(b, func(i int) string {
				if c := at(p.cols, i); has(want[p.name], c) {
					return c
				}
				return ""
			}, func(k, v string) { r[k] = v })
			out[p.name] = append(out[p.name], r)
		})
		if err != nil {
			return nil, err
		}
		if out[p.name] == nil {
			out[p.name] = []row{}
		}
	}
	return out, nil
}

func at(l []string, i int) string {
	if i < len(l) {
		return l[i]
	}
	return ""
}

// columns reads the names out of a CREATE TABLE, in small letters. id is the one that stands for the number of the row, or -1.
func columns(sql string) (names []string, id int) {
	id = -1
	_, sql, _ = strings.Cut(sql, "(")
	depth, quote, from := 0, byte(0), 0
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		name, rest := s, ""
		if end := strings.IndexByte("\"`[", s[0]); end >= 0 {
			name, rest, _ = strings.Cut(s[1:], string("\"`]"[end]))
		} else if i := strings.IndexAny(s, " \t\r\n"); i > 0 {
			name, rest = s[:i], s[i:]
			if has([]string{"PRIMARY", "UNIQUE", "CHECK", "FOREIGN", "CONSTRAINT"}, strings.ToUpper(name)) {
				return
			}
		}
		if f := strings.Fields(strings.ToUpper(rest)); len(f) >= 3 && f[0] == "INTEGER" && f[1] == "PRIMARY" && strings.HasPrefix(f[2], "KEY") {
			id = len(names)
		}
		names = append(names, strings.ToLower(name))
	}
	sql = withoutNotes(sql)
	for i := range len(sql) {
		switch c := sql[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth == 0:
			add(sql[from:i])
			return names, id
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			add(sql[from:i])
			from = i + 1
		}
	}
	return names, id
}

// withoutNotes takes away what follows two dashes. No name has them.
func withoutNotes(s string) string {
	l := strings.Split(s, "\n")
	for i := range l {
		l[i], _, _ = strings.Cut(l[i], "--")
	}
	return strings.Join(l, "\n")
}
