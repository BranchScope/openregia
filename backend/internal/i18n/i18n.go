// Package i18n translates the texts the server shows to people.
//
// The code is written in English and the translations live in locales/<language>.json at the
// root of the repository, shared with the interface. Placeholders are filled in the order
// they appear in the English text, and a translation can move them around:
//
//	i18n.Err("The playlist “{name}” has {n} tracks", p.Name, n)
//
// Anything without a translation stays in English.
package i18n

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// CookieName holds the language chosen in the interface, so that downloads and
// server-rendered pages follow it too.
const CookieName = "openregia-lang"

type forms map[string]string

var (
	single = map[string]map[string]string{} // language → English → translation
	plural = map[string]map[string]forms{}
	codes  = []string{"en"}
	hole   = regexp.MustCompile(`\{(\w+)\}`)
	note   = regexp.MustCompile(`\|[^|]*$`)
)

// Load reads the language files. A broken file is skipped: English always works.
func Load(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		code := strings.TrimSuffix(filepath.Base(f), ".json")
		raw, err := os.ReadFile(f)
		var sections map[string]json.RawMessage
		if err == nil {
			err = json.Unmarshal(raw, &sections)
		}
		if err != nil {
			slog.Warn("language file not readable", "file", f, "err", err)
			continue
		}
		one, many := map[string]string{}, map[string]forms{}
		for name, sec := range sections {
			var texts map[string]json.RawMessage
			if strings.HasPrefix(name, "_") || json.Unmarshal(sec, &texts) != nil {
				continue
			}
			for en, v := range texts {
				var s string
				var p forms
				if json.Unmarshal(v, &s) == nil {
					if s != "" {
						one[en] = s
					}
				} else if json.Unmarshal(v, &p) == nil {
					many[en] = p
				}
			}
		}
		single[code], plural[code] = one, many
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
}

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

// T translates a text and fills its placeholders.
func T(lang, text string, args ...any) string {
	s, ok := single[lang][text]
	if !ok {
		s = note.ReplaceAllString(text, "")
	}
	return fill(lang, text, s, args)
}

// Plural is T for texts that change with a number; n fills {n}, args the other placeholders.
func Plural(lang string, n int, one, many string, args ...any) string {
	s := many
	if n == 1 {
		s = one
	}
	if f := plural[lang][one]; f != nil {
		if x := f[category(lang, n)]; x != "" {
			s = x
		} else if x = f["other"]; x != "" {
			s = x
		}
	}
	s = strings.ReplaceAll(s, "{n}", fmt.Sprint(n))
	return fill(lang, strings.ReplaceAll(one, "{n}", ""), s, args)
}

// Key marks a text translated later, when its language is known.
func Key(text string) string { return text }

// Keys marks a list of texts translated later, such as the column names of a CSV file.
func Keys(texts ...string) []string { return texts }

func fill(lang, en, s string, args []any) string {
	if len(args) == 0 {
		return s
	}
	vals := map[string]string{}
	for _, m := range hole.FindAllStringSubmatch(en, -1) {
		if _, seen := vals[m[1]]; !seen && len(vals) < len(args) {
			vals[m[1]] = show(lang, args[len(vals)])
		}
	}
	return hole.ReplaceAllStringFunc(s, func(h string) string {
		if v, ok := vals[h[1:len(h)-1]]; ok {
			return v
		}
		return h
	})
}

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
	Text string
	Args []any
}

func Err(text string, args ...any) error { return &Message{text, args} }

func (m *Message) Error() string { return m.In("en") }

func (m *Message) In(lang string) string { return T(lang, m.Text, m.Args...) }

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

// Note packs a text and its values into a string that can be stored and translated when read.
func Note(text string, args ...any) string {
	if len(args) == 0 && strings.HasPrefix(text, mark) {
		return text
	}
	list := []string{text}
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
	args := make([]any, len(list)-1)
	for i, a := range list[1:] {
		args[i] = a
	}
	return T(lang, list[0], args...)
}

// Pack turns an error into a string that can be stored, like Note.
func Pack(err error) string {
	if m, ok := err.(*Message); ok {
		return Note(m.Text, m.Args...)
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

// category follows the CLDR plural rules for whole numbers of the languages that differ
// from the common "one / other".
func category(lang string, n int) string {
	base, _, _ := strings.Cut(lang, "-")
	d, h := n%10, n%100
	switch base {
	case "ja", "ko", "zh", "vi", "th", "id", "ms":
		return "other"
	case "fr", "pt", "hi", "fa":
		if n < 2 {
			return "one"
		}
	case "ru", "uk", "be", "sr", "hr", "bs":
		switch {
		case d == 1 && h != 11:
			return "one"
		case d >= 2 && d <= 4 && (h < 12 || h > 14):
			return "few"
		case base == "sr" || base == "hr" || base == "bs":
			return "other"
		}
		return "many"
	case "pl":
		switch {
		case n == 1:
			return "one"
		case d >= 2 && d <= 4 && (h < 12 || h > 14):
			return "few"
		}
		return "many"
	case "cs", "sk":
		if n >= 2 && n <= 4 {
			return "few"
		}
	case "ro":
		if n != 1 && (n == 0 || h > 0 && h < 20) {
			return "few"
		}
	case "ar":
		switch {
		case n == 0:
			return "zero"
		case n == 2:
			return "two"
		case h >= 3 && h <= 10:
			return "few"
		case h >= 11:
			return "many"
		}
	}
	if n == 1 {
		return "one"
	}
	return "other"
}
