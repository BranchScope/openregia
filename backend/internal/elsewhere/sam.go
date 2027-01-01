package elsewhere

import (
	"bufio"
	"cmp"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"

	"openregia/internal/i18n"
)

// SAM Broadcaster keeps everything in a database, MySQL or Firebird: the tracks in songlist, the categories in category, and which track
// is in which category in categorylist. They come as SQL, as the CSV files of its own export, or as XML.

var samTables = map[string][]string{
	"songlist":     {"id", "filename", "songtype", "duration", "artist", "title", "xfade"},
	"category":     {"id", "name", "parentid", "itemindex"},
	"categorylist": {"songid", "categoryid", "sortid"},
}

func readSAM(files []File) (*Found, error) {
	d := tables{}
	for _, f := range files {
		r, err := os.Open(f.Path)
		if err != nil {
			return nil, err
		}
		head := make([]byte, 4096)
		n, _ := io.ReadFull(r, head)
		_, _ = r.Seek(0, io.SeekStart)
		t := strings.TrimSpace(strings.TrimPrefix(string(head[:n]), "\uFEFF"))
		switch {
		case strings.HasPrefix(t, "<"):
			err = readXML(plain(r), d)
		case strings.EqualFold(path.Ext(f.Name), ".csv"):
			err = readCSV(plain(r), f.Name, d)
		default:
			err = readSQL(bufio.NewReaderSize(plain(r), 1<<20), d)
		}
		r.Close()
		if err != nil {
			return nil, i18n.Err("the_file_name_could_not_be_read", "name", clip(f.Name))
		}
	}
	if len(d["songlist"]) == 0 {
		return nil, i18n.Err("no_songlist_of_sam_in_it")
	}
	return fromSAM(d)
}

func (d tables) put(name string, r row) error {
	if len(d[name]) >= maxRows {
		return errTooMany
	}
	d[name] = append(d[name], r)
	return nil
}

var errTooMany = errors.New("too many rows")

func fromSAM(d tables) (*Found, error) {
	out := &Found{Program: "SAM Broadcaster"}
	index, kind := map[string]int{}, map[string]string{}
	others := 0
	for _, r := range d["songlist"] {
		if r["filename"] == "" {
			continue
		}
		index[r["id"]], kind[r["id"]] = len(out.Tracks), strings.ToUpper(r["songtype"])
		t := Track{Path: strings.ReplaceAll(r["filename"], "\\", "/"), Title: r["title"], Artist: r["artist"], Length: r.num("duration") / 1000}
		if q, err := url.ParseQuery(strings.Trim(r["xfade"], "&")); err == nil { // thousandths of a second
			x := row{}
			for k, v := range q {
				x[k] = v[0]
			}
			if v := x.num("i"); v > 0 { // where the introduction ends
				t.Vocals = seconds(v / 1000)
			}
			if v := x.num("x"); v > 0 && x["xf"] == "1" { // where the next one begins
				t.StartNext = seconds(v / 1000)
			}
			delete(x, "i")
			delete(x, "ge")
			delete(x, "xf")
			delete(x, "x")
			if len(x) > 0 {
				others++
			}
		}
		out.Tracks = append(out.Tracks, t)
	}
	names, up := map[string]string{}, map[string]string{}
	for _, r := range d["category"] {
		names[r["id"]], up[r["id"]] = strings.TrimSpace(r["name"]), r["parentid"]
	}
	full := func(id string) string {
		s := names[id]
		for range 8 {
			if id = up[id]; names[id] == "" {
				break
			}
			s = names[id] + " › " + s
		}
		return s
	}
	in := map[string][]row{}
	for _, r := range d["categorylist"] {
		in[r["categoryid"]] = append(in[r["categoryid"]], r)
	}
	placed := map[string]bool{}
	jingle := func(id string) bool { return kind[id] == "J" || kind[id] == "I" } // jingles, and the names of the station
	slices.SortStableFunc(d["category"], func(a, b row) int { return cmp.Compare(a.num("itemindex"), b.num("itemindex")) })
	for _, c := range d["category"] {
		l := in[c["id"]]
		if len(l) == 0 || names[c["id"]] == "" {
			continue
		}
		slices.SortStableFunc(l, func(a, b row) int { return cmp.Compare(a.num("sortid"), b.num("sortid")) })
		x := List{Name: full(c["id"]), Kind: "category", Jingles: true}
		for _, r := range l {
			if i, ok := index[r["songid"]]; ok {
				x.Tracks, placed[r["songid"]] = append(x.Tracks, i), true
				x.Jingles = x.Jingles && jingle(r["songid"])
			}
		}
		if x.Jingles = x.Jingles && len(x.Tracks) > 0; len(out.Lists) < MaxLists {
			out.Lists = append(out.Lists, x)
		}
	}
	rest := List{Name: "Jingles (SAM)", Kind: "category", Jingles: true}
	for _, r := range d["songlist"] {
		if i, ok := index[r["id"]]; ok && jingle(r["id"]) && !placed[r["id"]] {
			rest.Tracks = append(rest.Tracks, i)
		}
	}
	if len(rest.Tracks) > 0 {
		out.Lists = append(out.Lists, rest)
	}
	if len(d["category"]) == 0 {
		out.note(i18n.Note("sam_without_its_categories"))
	}
	if others > 0 {
		out.note(i18n.Note("other_points_of_sam_n", "n", others))
	}
	out.note(i18n.Note("sam_schedule_is_not_in_it"))
	return out, nil
}

// ---------------------------------------------------------------- CSV

func readCSV(r io.Reader, name string, d tables) error {
	b := bufio.NewReader(r)
	first, _ := b.Peek(4096)
	line, _, _ := strings.Cut(string(first), "\n")
	c := csv.NewReader(b)
	c.LazyQuotes, c.FieldsPerRecord, c.ReuseRecord = true, -1, true
	for _, x := range []rune{';', '\t'} {
		if strings.Count(line, string(x)) > strings.Count(line, string(c.Comma)) {
			c.Comma = x
		}
	}
	head, err := c.Read()
	if err != nil {
		return err
	}
	cols := make([]string, len(head))
	for i, h := range head {
		cols[i] = strings.ToLower(strings.TrimSpace(h))
	}
	table := ""
	switch {
	case has(cols, "filename"):
		table = "songlist"
	case has(cols, "songid") && has(cols, "categoryid"):
		table = "categorylist"
	case has(cols, "name") && has(cols, "parentid"):
		table = "category"
	default:
		return errors.New("unknown columns")
	}
	for {
		l, err := c.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		x := row{}
		for i, v := range l {
			if k := at(cols, i); has(samTables[table], k) {
				x[k] = v
			}
		}
		if err := d.put(table, x); err != nil {
			return err
		}
	}
}

// ---------------------------------------------------------------- XML

// readXML takes the three ways in which a table is written: <table_data name="songlist"><row><field name="artist">, as MySQL does,
// <table name="songlist"><column name="artist">, as phpMyAdmin does, and <songlist><artist>.
func readXML(r io.Reader, d tables) error {
	x := xml.NewDecoder(r)
	x.Strict = false
	x.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // already Unicode: see plain
	table, col, depth := "", "", 0
	var cur row
	var text strings.Builder
	for {
		t, err := x.RawToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if depth++; depth > 100 {
				return errors.New("too deep")
			}
			name := strings.ToLower(t.Name.Local)
			for _, a := range t.Attr {
				if strings.EqualFold(a.Name.Local, "name") {
					name = strings.ToLower(a.Value)
				}
			}
			switch {
			case samTables[name] != nil:
				table, cur = name, row{}
			case name == "row":
				cur = row{}
			case table != "" && has(samTables[table], name):
				col = name
				text.Reset()
			default:
				col = ""
			}
		case xml.CharData:
			if col != "" && text.Len()+len(t) < 1<<16 {
				text.Write(t)
			}
		case xml.EndElement:
			depth--
			if col != "" {
				if cur != nil {
					cur[col] = text.String()
				}
				col = ""
				continue
			}
			if name := strings.ToLower(t.Name.Local); table != "" && len(cur) > 0 && (name == "row" || name == "table" || name == table) {
				if err := d.put(table, cur); err != nil {
					return err
				}
				cur = row{}
			}
		}
	}
}

// ---------------------------------------------------------------- SQL

// readSQL reads the INSERT of the tables that matter, and jumps over the rest. Where names are between `, it is MySQL and a backslash
// says that the next letter is special: elsewhere it is a backslash, as in C:\Music.
func readSQL(r *bufio.Reader, d tables) error {
	cols, mysql := map[string][]string{}, false
	for {
		word, err := sqlWord(r)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch strings.ToUpper(word) {
		case "CREATE", "INSERT":
			kind, _ := sqlWord(r)
			if k := strings.ToUpper(kind); k != "TABLE" && k != "INTO" {
				break
			}
			name, err := sqlWord(r)
			for strings.EqualFold(name, "IF") || strings.EqualFold(name, "NOT") || strings.EqualFold(name, "EXISTS") {
				name, err = sqlWord(r)
			}
			for err == nil { // perhaps with the database before it
				if b, _ := r.Peek(1); len(b) == 0 || b[0] != '.' {
					break
				}
				_, _ = r.ReadByte()
				name, err = sqlWord(r)
			}
			if err != nil {
				return nil
			}
			mysql = mysql || strings.HasPrefix(name, "`")
			name = strings.ToLower(strings.Trim(name, "`\"[]"))
			if samTables[name] == nil {
				break
			}
			if strings.EqualFold(word, "CREATE") {
				body, err := sqlUntil(r)
				if err != nil {
					return err
				}
				cols[name], _ = columns(body)
				continue
			}
			if err := sqlRows(r, name, cols[name], mysql, d); err != nil {
				return err
			}
			continue
		}
		if word != ";" {
			if err := sqlSkip(r, mysql); err != nil {
				return nil
			}
		}
	}
}

// sqlWord reads a word, a name between its marks, or a sign. Notes are jumped over.
func sqlWord(r *bufio.Reader) (string, error) {
	for {
		c, err := r.ReadByte()
		if err != nil {
			return "", io.EOF
		}
		next, _ := r.Peek(1)
		switch {
		case c <= ' ' || c >= 0x80:
			continue
		case c == '-' && len(next) > 0 && next[0] == '-' || c == '#':
			for c != '\n' {
				if c, err = r.ReadByte(); err != nil {
					return "", io.EOF
				}
			}
			continue
		case c == '/' && len(next) > 0 && next[0] == '*':
			for was := byte(0); ; was = c {
				if c, err = r.ReadByte(); err != nil {
					return "", io.EOF
				}
				if was == '*' && c == '/' {
					break
				}
			}
			continue
		case c == '`' || c == '"' || c == '[':
			end := c
			if c == '[' {
				end = ']'
			}
			s := []byte{c}
			for len(s) < 200 {
				if c, err = r.ReadByte(); err != nil {
					return "", io.EOF
				}
				s = append(s, c)
				if c == end {
					break
				}
			}
			return string(s), nil
		case letter(c):
			s := []byte{c}
			for len(s) < 200 {
				b, _ := r.Peek(1)
				if len(b) == 0 || !letter(b[0]) {
					break
				}
				_, _ = r.ReadByte()
				s = append(s, b[0])
			}
			return string(s), nil
		}
		return string(c), nil
	}
}

func letter(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z'
}

// sqlSkip goes to the end of a statement, and is not fooled by a semicolon inside a text.
func sqlSkip(r *bufio.Reader, mysql bool) error {
	for quote := byte(0); ; {
		c, err := r.ReadByte()
		if err != nil {
			return err
		}
		switch {
		case mysql && c == '\\' && (quote == '\'' || quote == '"'):
			_, _ = r.ReadByte()
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == ';':
			return nil
		}
	}
}

func sqlUntil(r *bufio.Reader) (string, error) {
	s, err := r.ReadString(';')
	if len(s) > 1<<20 || err != nil {
		return "", errors.New("no end")
	}
	return s, nil
}

// sqlRows reads (names) VALUES (1,'text',NULL),(…);
func sqlRows(r *bufio.Reader, name string, cols []string, mysql bool, d tables) error {
	word, err := sqlWord(r)
	if err != nil {
		return err
	}
	if word == "(" {
		cols = nil
		for word != ")" {
			if word, err = sqlWord(r); err != nil {
				return err
			}
			if word != "," && word != ")" {
				cols = append(cols, strings.ToLower(strings.Trim(word, "`\"[]")))
			}
		}
		if word, err = sqlWord(r); err != nil {
			return err
		}
	}
	if !strings.EqualFold(word, "VALUES") {
		return sqlSkip(r, mysql)
	}
	var v []byte
	cur, n, text, in := row{}, 0, false, false
	put := func() {
		if k := at(cols, n); has(samTables[name], k) && (text || !strings.EqualFold(string(v), "NULL")) {
			cur[k] = strings.ToValidUTF8(string(v), "")
		}
		n, v, text = n+1, v[:0], false
	}
	for {
		c, err := r.ReadByte()
		if err != nil {
			return err
		}
		switch {
		case !in && c == '(':
			in, cur, n, v = true, row{}, 0, v[:0]
		case !in && c == ';':
			return nil
		case !in:
		case c == '\'':
			text = true
			v = v[:0] // N'…' and _utf8'…'
			for {
				if c, err = r.ReadByte(); err != nil {
					return err
				}
				if c == '\\' && mysql {
					if c, err = r.ReadByte(); err != nil {
						return err
					}
					if x, ok := map[byte]byte{'n': '\n', 'r': '\r', 't': '\t', '0': 0, 'Z': 26, 'b': '\b'}[c]; ok {
						c = x
					}
				} else if c == '\'' {
					if b, _ := r.Peek(1); len(b) == 0 || b[0] != '\'' {
						break
					}
					_, _ = r.ReadByte()
				}
				if v = append(v, c); len(v) > maxPayload {
					return errTooMany
				}
			}
		case c == ',':
			put()
		case c == ')':
			put()
			in = false
			if err := d.put(name, cur); err != nil {
				return err
			}
		case c > ' ' && !text:
			if v = append(v, c); len(v) > maxPayload {
				return errTooMany
			}
		}
	}
}
