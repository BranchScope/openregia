package core

import (
	"fmt"
	"io/fs"
	"slices"
	"syscall"
	"testing"

	"openregia/internal/model"
	"openregia/internal/storage"
)

type files struct {
	storage.Driver
	err  map[string]error
	asks int
}

func (f *files) Stat(p string) (storage.Info, error) {
	f.asks++
	return storage.Info{Path: p}, f.err[p]
}

// Only a file that is certainly not there takes its track away.
func TestLost(t *testing.T) {
	ms := []model.Media{{ID: 1, Path: "there"}, {ID: 2, Path: "gone"}, {ID: 3, Path: "closed"}, {ID: 4, Path: "gone too"}}
	d := &files{err: map[string]error{"gone": fmt.Errorf("stat: %w", fs.ErrNotExist), "gone too": fs.ErrNotExist, "closed": &fs.PathError{Err: syscall.EACCES}}}
	if ids, ok := lost(d, ms); !ok || !slices.Equal(ids, []uint{2, 4}) {
		t.Errorf("%v %v", ids, ok)
	}
	d = &files{err: map[string]error{"gone": fs.ErrNotExist, "closed": syscall.EIO}} // it stopped answering halfway
	if ids, ok := lost(d, ms); ok || !slices.Equal(ids, []uint{2}) || d.asks != 3 {
		t.Errorf("%v %v, asked %d times", ids, ok, d.asks)
	}
}
