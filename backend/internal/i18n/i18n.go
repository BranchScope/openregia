// Package i18n translates the texts the server shows to people.
//
// The code names each text with an id, and the texts live in locales/<language>.json at the
// root of the repository, shared with the interface. Values are given by name, so every
// language can put them where it needs them:
//
//	"the_playlist_name_has_n_tracks": "The playlist “{name}” has {n} tracks"
//	i18n.Err("the_playlist_name_has_n_tracks", "name", p.Name, "n", n)
//
// A text without a translation is shown in the fallback language of the file, then in English.
package i18n

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// CookieName holds the language chosen in the interface, so that downloads and
// server-rendered pages follow it too.
const CookieName = "openregia-lang"

type language struct {
	texts    map[string]string            // id → text
	plurals  map[string]map[string]string // id → form → text
	fallback string
}

var (
	langs  = map[string]*language{}
	codes  = []string{"en"}
	legacy = map[string]string{} // English text → id: until version 1.1 the database kept the text
	hole   = regexp.MustCompile(`\{(\w+)\}`)
)

// Load reads the language files. A broken file is skipped.
func Load(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	read := make([]*language, len(files))
	var wg sync.WaitGroup
	for i, f := range files { // all together: everybody is waiting for the start
		wg.Go(func() { read[i] = readFile(f) })
	}
	wg.Wait()
	for i, f := range files {
		code, l := codeOf(f), read[i]
		if l == nil {
			continue
		}
		langs[code] = l
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	if en := langs["en"]; en != nil {
		for id, s := range en.texts {
			legacy[s] = id
		}
	}
}

func codeOf(file string) string { return strings.TrimSuffix(filepath.Base(file), ".json") }

func readFile(f string) *language {
	raw, err := os.ReadFile(f)
	var sections map[string]json.RawMessage
	if err == nil {
		err = json.Unmarshal(raw, &sections)
	}
	if err != nil {
		slog.Warn("language file not readable", "file", f, "err", err)
		return nil
	}
	l := &language{texts: map[string]string{}, plurals: map[string]map[string]string{}, fallback: "en"}
	for name, sec := range sections {
		if name == "_fallback" {
			_ = json.Unmarshal(sec, &l.fallback)
		}
		var texts map[string]json.RawMessage
		if strings.HasPrefix(name, "_") || json.Unmarshal(sec, &texts) != nil {
			continue
		}
		for id, v := range texts {
			var s string
			var forms map[string]string
			if json.Unmarshal(v, &s) == nil {
				if s != "" {
					l.texts[id] = s
				}
			} else if json.Unmarshal(v, &forms) == nil && forms[form(codeOf(f), 2)] != "" {
				l.plurals[id] = forms
			}
		}
	}
	return l
}

// find looks for a text in a language and then in its fallbacks.
func find(lang, id string) (string, bool) {
	for range 4 {
		l := langs[lang]
		if l == nil {
			break
		}
		if s, ok := l.texts[id]; ok {
			return s, true
		}
		if lang == "en" {
			break
		}
		lang = l.fallback
	}
	if en := langs["en"]; en != nil {
		s, ok := en.texts[id]
		return s, ok
	}
	return "", false
}

// Languages are the codes of those available.
func Languages() []string { return codes }

// Match returns the available language closest to the requested one, or "".
func Match(want string) string {
	want, _, _ = strings.Cut(strings.TrimSpace(want), ";")
	if slices.Contains(codes, want) {
		return want
	}
	if base, _, ok := strings.Cut(want, "-"); ok && slices.Contains(codes, base) {
		return base
	}
	return ""
}

// Lang returns the language of a request: explicit choice first, then the browser's.
func Lang(r *http.Request) string {
	if l := Match(r.Header.Get("X-Language")); l != "" {
		return l
	}
	if l := Match(r.URL.Query().Get("lang")); l != "" {
		return l
	}
	if c, err := r.Cookie(CookieName); err == nil {
		if l := Match(c.Value); l != "" {
			return l
		}
	}
	for _, l := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		if l = Match(l); l != "" {
			return l
		}
	}
	return "en"
}

// T returns a text in a language. Values follow as name, value, name, value…
func T(lang, id string, args ...any) string {
	s, ok := find(lang, id)
	if !ok {
		s = id
	}
	return fill(lang, s, args)
}

// Plural returns the form of a text that goes with n: "1 hour", "2 hours". How n is written is up to the caller, in args.
func Plural(lang string, n float64, id string, args ...any) string {
	for l := lang; ; {
		x := langs[l]
		if x == nil {
			if l == "en" {
				return id
			}
			l = "en"
			continue
		}
		if f := x.plurals[id]; f != nil {
			s := f[form(l, n)]
			if s == "" {
				s = f["other"]
			}
			return fill(lang, s, args)
		}
		if l == "en" {
			return id
		}
		l = x.fallback
	}
}

// form is the plural form a language uses for n, by the rules of Unicode CLDR that the browsers follow too.
// A number with decimals takes the form of 2 where the browsers would ask for one more form, which the files do not have.
func form(lang string, n float64) string {
	i, whole := int(math.Abs(n)), n == math.Trunc(n)
	few := i%10 >= 2 && i%10 <= 4 && (i%100 < 12 || i%100 > 14)
	switch base, _, _ := strings.Cut(lang, "-"); base {
	case "ja", "zh", "ko", "th", "vi", "id":
		return "other"
	case "fr", "pt":
		if i < 2 {
			return "one"
		}
	case "ro":
		switch {
		case whole && i == 1:
			return "one"
		case !whole || i == 0 || i%100 > 0 && i%100 < 20:
			return "few"
		}
	case "pl", "ru", "uk":
		switch {
		case !whole || few:
			return "few"
		case i == 1 || base != "pl" && i%10 == 1 && i%100 != 11:
			return "one"
		}
		return "many"
	default:
		if n == 1 {
			return "one"
		}
	}
	return "other"
}

func fill(lang, s string, args []any) string {
	if len(args) < 2 {
		return s
	}
	return hole.ReplaceAllStringFunc(s, func(h string) string {
		for i := 0; i+1 < len(args); i += 2 {
			if args[i] == h[1:len(h)-1] {
				return show(lang, args[i+1])
			}
		}
		return h
	})
}

// Key marks the id of a text translated later, when its language is known.
func Key(id string) string { return id }

// Keys marks a list of texts translated later, such as the column names of a CSV file.
func Keys(ids ...string) []string { return ids }

func show(lang string, v any) string {
	switch x := v.(type) {
	case error:
		return Error(lang, x)
	case string:
		return Show(lang, x)
	}
	return fmt.Sprint(v)
}

// ---------------------------------------------------------------- errors

// Message is an error written for people.
type Message struct {
	ID   string
	Args []any
}

func Err(id string, args ...any) error { return &Message{id, args} }

func (m *Message) Error() string { return m.In("en") }

func (m *Message) In(lang string) string { return T(lang, m.ID, m.Args...) }

// Unwrap returns the error the message talks about, if any.
func (m *Message) Unwrap() error {
	for _, a := range m.Args {
		if err, ok := a.(error); ok {
			return err
		}
	}
	return nil
}

// Error returns the text of an error in the given language.
func Error(lang string, err error) string {
	if m, ok := err.(interface{ In(string) string }); ok {
		return m.In(lang)
	}
	return err.Error()
}

// ---------------------------------------------------------------- texts kept in the database

const mark = "i18n:"

// Note packs the id of a text and its values into a string that can be stored and translated when read.
func Note(id string, args ...any) string {
	if len(args) == 0 && strings.HasPrefix(id, mark) {
		return id
	}
	list := []string{id}
	for _, a := range args {
		if err, ok := a.(error); ok {
			a = Pack(err)
		}
		list = append(list, fmt.Sprint(a))
	}
	b, _ := json.Marshal(list)
	return mark + string(b)
}

// Clock writes a time of day the way each language does: 2:30 PM or 14:30.
func Clock(t time.Time) string { return Note(clock, t.Format("15:04")) }

const clock = "@clock"

// Show translates a string written by Note. Any other string is returned as it is.
func Show(lang, s string) string {
	raw, ok := strings.CutPrefix(s, mark)
	if !ok {
		return s
	}
	var list []string
	if json.Unmarshal([]byte(raw), &list) != nil || len(list) == 0 {
		return s
	}
	if t, err := time.Parse("15:04", list[len(list)-1]); err == nil && list[0] == clock {
		if lang == "en" {
			return t.Format("3:04 PM")
		}
		return t.Format("15:04")
	}
	id, args := list[0], []any{}
	if _, known := find("en", id); !known && legacy[id] != "" { // written by version 1.1: values in the order of the English text
		names := hole.FindAllStringSubmatch(id, -1)
		id = legacy[id]
		for i, a := range list[1:] {
			if i < len(names) {
				args = append(args, names[i][1], a)
			}
		}
		return T(lang, id, args...)
	}
	for _, a := range list[1:] {
		args = append(args, a)
	}
	return T(lang, id, args...)
}

// Pack turns an error into a string that can be stored, like Note.
func Pack(err error) string {
	if m, ok := err.(*Message); ok {
		return Note(m.ID, m.Args...)
	}
	return err.Error()
}

// JSON translates the strings written by Note inside an encoded JSON document.
func JSON(lang string, doc []byte) []byte {
	start := []byte(`"` + mark + `[`)
	if !bytes.Contains(doc, start) {
		return doc
	}
	var out []byte
	for {
		i := bytes.Index(doc, start)
		if i < 0 {
			return append(out, doc...)
		}
		end := i + 1
		for end < len(doc) && doc[end] != '"' {
			if doc[end] == '\\' {
				end++
			}
			end++
		}
		var s string
		if end >= len(doc) || json.Unmarshal(doc[i:end+1], &s) != nil {
			return append(out, doc...)
		}
		b, _ := json.Marshal(Show(lang, s))
		out, doc = append(append(out, doc[:i]...), b...), doc[end+1:]
	}
}

// DecimalComma tells whether a language writes 1,5 instead of 1.5.
func DecimalComma(lang string) bool {
	base, _, _ := strings.Cut(lang, "-")
	return !slices.Contains([]string{"en", "zh", "ja", "ko", "hi", "th", "he"}, base)
}

// Own is a text only if a language has it, and Then the language that comes after that one.
func Own(lang, id string) string {
	if l := langs[lang]; l != nil {
		return l.texts[id]
	}
	return ""
}

func Then(lang string) string {
	if l := langs[lang]; l != nil && lang != "en" {
		return l.fallback
	}
	return ""
}

// Every goes through the texts in English. For who has to recognize them: see core/helpfile.go.
func Every(fn func(text string)) {
	if en := langs["en"]; en != nil {
		for _, s := range en.texts {
			fn(s)
		}
		for _, forms := range en.plurals {
			for _, s := range forms {
				fn(s)
			}
		}
	}
}
