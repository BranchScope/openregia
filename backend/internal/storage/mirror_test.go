package storage

import (
	"io/fs"
	"syscall"
	"testing"
)

type saying struct {
	Driver
	err error
}

func (s saying) Stat(p string) (Info, error) { return Info{Path: p}, s.err }

// The second copy may not have a file yet: when the first storage does not answer, nobody can say that the file is gone.
func TestMirrorDoesNotSayGone(t *testing.T) {
	for _, x := range []struct {
		first, second error
		ok, gone      bool
	}{
		{nil, fs.ErrNotExist, true, false},
		{fs.ErrNotExist, nil, false, true},
		{syscall.EIO, nil, true, false},
		{syscall.EIO, fs.ErrNotExist, false, false},
	} {
		_, err := (&mirrored{Driver: saying{err: x.first}, copy: saying{err: x.second}}).Stat("a.mp3")
		if (err == nil) != x.ok || Missing(err) != x.gone {
			t.Errorf("first: %v, second: %v → %v", x.first, x.second, err)
		}
	}
}
