// Package onpaper puts the settings of a station in a text that people can read, and takes them back from it. What has a number in
// the database has its name here, and what nobody else should read is left out. The models say how, in the tag `file`:
//
//	file:"-"             left out
//	file:"time"          HHMM becomes "07:30", also in a list
//	file:"day"           1 becomes mon
//	file:"hours"         the hours of the week, day by day
//	file:"path"          a list of things of which only the path counts
//	file:"url"           an address, left out when it could open something: see Open
//	file:"playlist"      the name of a playlist. Also dj, announcement, podcast, track, station, integration, live, clock, place
//	file:"step"          the same, of what an automation acts on
//	file:"set"           a list whose order means nothing
//	file:"own"           it only means something in the station it comes from
//	file:"name=rotation" how it is called, when the API does not show it
//
// Secrets, what is worked out each time and the moments when something happened are left out without a tag.
package onpaper

import (
	"reflect"
	"slices"
	"strings"
	"time"
)

// Pair is a line of the text, Tree all of them in their order.
type Pair struct {
	Key   string
	Value any // string, bool, int, float64, Time, Left, Tree, []any
}
type Tree []Pair

// Left is something that there is, and that the text does not tell.
type Left struct{}

// Time is an hour of the day. Without quotes some programs would read 07:30 as a number.
type Time string

func (t Tree) Get(key string) any {
	for _, p := range t {
		if p.Key == key {
			return p.Value
		}
	}
	return nil
}

// Book knows who is who.
type Book interface {
	Name(kind string, id uint) string // empty: there is none
	ID(kind, name string) uint        // 0: there is none
	Same() bool                       // the text comes from this same station
}

var days = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// names are the kinds of what has a name of its own.
var names = []string{"playlist", "dj", "announcement", "podcast", "track", "station", "integration", "live", "clock", "place"}

// steps is what each step of an automation acts on.
var steps = map[string]string{"track": "track", "announcement": "announcement", "playlist_on": "playlist", "playlist_off": "playlist", "podcast": "podcast", "integration": "integration", "live_on": "live", "live_off": "live"}

type field struct {
	i          int
	json, name string
	kind       string
}

// without is what belongs to the database and not to the settings.
var without = []string{"ID", "StationID", "UUID", "GUID", "ArtAt", "StorageID"}

func fields(t reflect.Type) []field {
	var out []field
	for i := range t.NumField() {
		f := t.Field(i)
		tag, orm := f.Tag.Get("file"), f.Tag.Get("gorm")
		k := f.Type
		if k.Kind() == reflect.Pointer {
			k = k.Elem()
		}
		if tag == "-" || orm == "-" || strings.Contains(orm, "serializer:secret") || k == reflect.TypeFor[time.Time]() || slices.Contains(without, f.Name) && (tag == "" && f.Type.Kind() != reflect.String || f.Name == "UUID" || f.Name == "GUID") {
			continue
		}
		x := field{i: i, kind: tag}
		x.json, _, _ = strings.Cut(f.Tag.Get("json"), ",")
		if x.name = x.json; strings.HasPrefix(tag, "name=") {
			x.name, x.kind = tag[len("name="):], ""
		} else if x.json == "" || x.json == "-" {
			continue
		}
		if x.kind == "step" {
			x.name = "what"
		} else if slices.Contains(names, x.kind) {
			x.name = strings.TrimSuffix(x.name, "_id")
		}
		out = append(out, x)
	}
	return out
}

// Of writes down something of the station.
func Of(v any, b Book) Tree {
	return object(reflect.Indirect(reflect.ValueOf(v)), b)
}

func object(v reflect.Value, b Book) Tree {
	t := Tree{}
	for _, f := range fields(v.Type()) {
		kind := f.kind
		if kind == "step" {
			kind = steps[v.FieldByName("Do").String()]
		}
		t = append(t, Pair{f.name, value(v.Field(f.i), kind, b)})
	}
	return t
}

func value(v reflect.Value, kind string, b Book) any {
	if slices.Contains(names, kind) {
		return named(v, kind, b)
	}
	switch kind {
	case "time":
		if v.Kind() == reflect.Slice {
			l := []any{}
			for i := range v.Len() {
				l = append(l, value(v.Index(i), kind, b))
			}
			return l
		}
		n := int(v.Int())
		return Time(two(n/100) + ":" + two(n%100))
	case "day":
		if v.Kind() == reflect.Int {
			if n := int(v.Int()); n >= 1 && n <= 7 {
				return days[n-1]
			}
			return ""
		}
		l := []any{}
		for i := range v.Len() {
			if n := int(v.Index(i).Int()); n >= 1 && n <= 7 {
				l = append(l, days[n-1])
			}
		}
		return l
	case "hours":
		return hours(v.Interface().([]int))
	case "path":
		l := []any{}
		for i := range v.Len() {
			p := v.Index(i).FieldByName("Path").String()
			if p == "" {
				p = "/" // all the music
			}
			l = append(l, p)
		}
		slices.SortFunc(l, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		return l
	case "set":
		l := value(v, "", b).([]any)
		slices.SortStableFunc(l, func(a, b any) int { return strings.Compare(Show(a), Show(b)) })
		return l
	case "url":
		if v.Kind() == reflect.String {
			if !Open(v.String()) {
				return Left{}
			}
			return v.String()
		}
		for i := range v.Len() {
			if !Open(v.Index(i).String()) {
				return Left{}
			}
		}
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return v.Bool()
	case reflect.Int, reflect.Int64:
		return int(v.Int())
	case reflect.Uint:
		return int(v.Uint())
	case reflect.Float64:
		return v.Float()
	case reflect.Struct:
		return object(v, b)
	case reflect.Slice, reflect.Array:
		l := []any{}
		for i := range v.Len() {
			l = append(l, value(v.Index(i), "", b))
		}
		return l
	case reflect.Map:
		t := Tree{}
		for _, k := range v.MapKeys() {
			t = append(t, Pair{k.String(), value(v.MapIndex(k), "", b)})
		}
		slices.SortFunc(t, func(a, b Pair) int { return strings.Compare(a.Key, b.Key) })
		return t
	}
	return ""
}

func named(v reflect.Value, kind string, b Book) any {
	if v.Kind() == reflect.Slice {
		l := []any{}
		for i := range v.Len() {
			if s := b.Name(kind, uint(v.Index(i).Uint())); s != "" {
				l = append(l, s)
			}
		}
		return l
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	return b.Name(kind, uint(v.Uint()))
}

func two(n int) string { return string([]byte{byte('0' + n/10%10), byte('0' + n%10)}) }

// Map changes every text, wherever it is.
func (t Tree) Map(f func(string) any) {
	for i := range t {
		t[i].Value = mapped(t[i].Value, f)
	}
}

func mapped(v any, f func(string) any) any {
	switch x := v.(type) {
	case string:
		return f(x)
	case Tree:
		x.Map(f)
	case []any:
		for i := range x {
			y := mapped(x[i], f)
			if _, left := y.(Left); left { // a list is whole, or it is not there: one that came back shorter would be another one
				return y
			}
			x[i] = y
		}
	}
	return v
}
