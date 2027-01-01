package api

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"openregia/internal/core"
	"openregia/internal/storage"
)

// one is a storage with a single file in it.
type one struct {
	storage.Driver
	file string
	err  error
}

func (o one) Stat(p string) (storage.Info, error) {
	fi, err := os.Stat(o.file)
	if o.err != nil || p != "spot.mp3" {
		return storage.Info{}, errors.Join(o.err, map[bool]error{true: os.ErrNotExist}[o.err == nil])
	}
	return storage.Info{Path: p, Size: fi.Size()}, err
}
func (o one) Local(string) (string, error) { return o.file, nil }

// A file never takes the place of another one without asking, not even when they are equally long or the storage does not answer.
func TestSameName(t *testing.T) {
	file := func(text string) string {
		f := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	d := one{file: file("monday")}
	if !sameFile(d, "spot.mp3", file("monday")) {
		t.Error("the same file again is kept twice")
	}
	for _, x := range []string{"friday", "sunday at ten"} {
		if sameFile(d, "spot.mp3", file(x)) {
			t.Errorf("%q takes the place of another", x)
		}
	}
	if p, err := core.FreeName(d, "spot.mp3"); err != nil || p != "spot (2).mp3" {
		t.Error(p, err)
	}
	d.err = errors.New("no answer")
	if p, err := core.FreeName(d, "spot.mp3"); err == nil {
		t.Errorf("%q passes for free", p)
	}
}
