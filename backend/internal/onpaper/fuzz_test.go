package onpaper

import (
	"reflect"
	"testing"

	"openregia/internal/model"
)

// noBook knows nobody.
type noBook struct{}

func (noBook) Name(string, uint) string { return "" }
func (noBook) ID(string, string) uint   { return 0 }
func (noBook) Same() bool               { return false }

func FuzzPaper(f *testing.F) {
	f.Add([]byte("name: Radio\nbroadcast:\n  queue_length: 3\n"))
	f.Add([]byte("a: &x [1]\nb: *x\n<<: *x\n"))
	f.Fuzz(func(_ *testing.T, b []byte) {
		if n, err := Parse(b); err == nil && n != nil {
			Read(reflect.TypeFor[model.Station](), n, noBook{})
			Read(reflect.TypeFor[model.Playlist](), n, noBook{})
		}
	})
}
