package vault

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"

	"gorm.io/gorm/schema"
)

// Column makes GORM seal and open the fields marked with `serializer:secret`: a text, or anything else as JSON.
//
// Careful: with GORM, Update("column", value) and Updates(map) skip it. Use Select("Field").Updates(&struct), or the
// value stays readable until the next start.
type Column struct{ *Vault }

const Serializer = "secret"

// lockedKey is where a locked map keeps its sealed text, so that saving it changes nothing.
const lockedKey = "enc1"

// Place is what a secret of the database is sealed for.
func Place(f *schema.Field) string { return f.Schema.Table + "." + f.DBName }

func (c Column) Scan(ctx context.Context, f *schema.Field, dst reflect.Value, db any) error {
	var s string
	switch x := db.(type) {
	case nil:
	case string:
		s = x
	case []byte:
		s = string(x)
	default:
		return fmt.Errorf("%s: unexpected %T", Place(f), db)
	}
	v := reflect.New(f.FieldType)
	if f.FieldType.Kind() == reflect.String {
		v.Elem().SetString(c.read(Place(f), s))
	} else if s != "" {
		var in string
		if json.Unmarshal([]byte(s), &in) == nil { // sealed: a text, inside of the JSON
			s = c.read(Place(f), in)
			if Locked(s) {
				b, _ := json.Marshal(map[string]string{lockedKey: s})
				s = string(b)
			}
		}
		if err := json.Unmarshal([]byte(s), v.Interface()); err != nil {
			return fmt.Errorf("%s: %w", Place(f), err)
		}
	}
	f.ReflectValueOf(ctx, dst).Set(v.Elem())
	return nil
}

// read opens a secret. One that somebody changed by hand must not stop the radio: it stays closed.
func (c Column) read(place, s string) string {
	t, err := c.Vault.Open(place, s)
	if err != nil {
		slog.Error("a secret does not open", "where", place, "err", err)
		return s
	}
	return t
}

func (c Column) Value(_ context.Context, f *schema.Field, _ reflect.Value, value any) (any, error) {
	if s, ok := value.(string); ok {
		return c.Seal(Place(f), s), nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	s := string(b)
	if s == "null" || s == "{}" || s == "[]" {
		return s, nil
	}
	if m, ok := value.(map[string]string); ok && Locked(m[lockedKey]) {
		s = m[lockedKey]
	}
	b, err = json.Marshal(c.Seal(Place(f), s))
	return string(b), err
}

// LockedMap is Locked for what is kept as a map.
func LockedMap(m map[string]string) bool { return Locked(m[lockedKey]) }
