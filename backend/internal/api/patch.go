package api

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"time"

	"openregia/internal/core"
)

// What only the server writes: who somebody is, whose something is, and where files are on the disk.
var protected = map[string]bool{"id": true, "uuid": true, "station_id": true, "created_at": true, "storage_id": true, "unique_id": true, "guid": true,
	"intro_path": true, "fallback_path": true, "recording_path": true, "media_path": true}

// patch applies only the fields present in the JSON. Lists are replaced, nested
// structures are updated field by field.
func patch(dst any, body []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return bad("invalid_data")
	}
	v := reflect.ValueOf(dst).Elem()
	t := v.Type()
	for i := range t.NumField() {
		tag, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		raw, ok := m[tag]
		if !ok || tag == "" || tag == "-" || protected[tag] {
			continue
		}
		f := v.Field(i)
		if f.Kind() == reflect.Struct && f.Type() != reflect.TypeOf(time.Time{}) {
			if err := patch(f.Addr().Interface(), raw); err != nil {
				return err
			}
			continue
		}
		f.SetZero()
		if err := json.Unmarshal(raw, f.Addr().Interface()); err != nil {
			return bad("the_field_name_isnt_valid", "name", tag)
		}
		tidy(f)
	}
	return nil
}

// tidy takes control characters away from every text just received.
func tidy(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		if s := core.Clean(v.String()); s != v.String() && v.CanSet() {
			v.SetString(s)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			tidy(v.Elem())
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() != reflect.Uint8 {
			for i := range v.Len() {
				tidy(v.Index(i))
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				tidy(v.Field(i))
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if x := v.MapIndex(k); x.Kind() == reflect.String {
				v.SetMapIndex(k, reflect.ValueOf(core.Clean(x.String())).Convert(x.Type()))
			}
		}
	}
}

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

// derived names what is worked out each time and never saved, like how long a playlist is: who sends it back did not change it.
func derived(t reflect.Type) (names []string) {
	for i := range t.NumField() {
		if f := t.Field(i); f.Tag.Get("gorm") == "-" {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			names = append(names, name)
		}
	}
	return names
}

var secretKey = regexp.MustCompile(`(?i)pass|secret|token|key|hash`)

func diff(before, after map[string]any) map[string]any {
	out := map[string]any{}
	for k, n := range after {
		o := before[k]
		if reflect.DeepEqual(o, n) {
			continue
		}
		if secretKey.MatchString(k) || k == "config" {
			out[k] = "changed"
			continue
		}
		if a, ok := o.(map[string]any); ok {
			if b, ok := n.(map[string]any); ok {
				for kk, vv := range diff(a, b) {
					out[k+"."+kk] = vv
				}
				continue
			}
		}
		out[k] = []any{o, n}
	}
	return out
}
