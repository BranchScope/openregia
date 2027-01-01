package model

import (
	"reflect"
	"testing"
)

// What goes through the tables (the settings file, the undo) reads what is behind each pointer.
func TestAllArePointers(t *testing.T) {
	for _, m := range All() {
		if x := reflect.TypeOf(m); x.Kind() != reflect.Pointer || x.Elem().Kind() != reflect.Struct {
			t.Errorf("%T", m)
		}
	}
}
