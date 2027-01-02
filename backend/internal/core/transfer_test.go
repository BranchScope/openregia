package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"openregia/internal/storage"
)

// breaking is a disk with a folder that cannot be read any more.
type breaking struct {
	storage.Driver
	folder string
}

func (b breaking) Stat(p string) (storage.Info, error) {
	if storage.Under(p, b.folder) {
		return storage.Info{}, syscall.EIO
	}
	return b.Driver.Stat(p)
}

// A second copy loses what was deleted from the original, and nothing else: not what was there before, and not what the original cannot
// read for the moment.
func TestTidyCopy(t *testing.T) {
	one, two, list := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "mirrors", "1-2.json")
	src, dst := &storage.Local{Root: one}, &storage.Local{Root: two}
	lay := func(dir string, names ...string) {
		for _, n := range names {
			f := filepath.Join(dir, n)
			if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o755), os.WriteFile(f, []byte(n), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
	}
	files := func(d storage.Driver) (out []string) {
		m, err := walk(t.Context(), d)
		if err != nil {
			t.Fatal(err)
		}
		for p, i := range m {
			if !i.Dir {
				out = append(out, p)
			}
		}
		slices.Sort(out)
		return out
	}
	round := func(src storage.Driver, hide string) error {
		from, _ := walk(t.Context(), src)
		to, _ := walk(t.Context(), dst)
		for p := range from {
			if hide != "" && storage.Under(p, hide) {
				delete(from, p)
			}
		}
		return tidyCopy(src, dst, from, to, list)
	}
	music := []string{"a/1.mp3", "a/2.mp3", "b/3.mp3"}
	lay(one, music...)
	lay(two, music...)
	lay(two, "backups/openregia-data-2026-01-01_04-00-00.tar.gz")
	all := files(dst)
	for range 2 {
		if err := round(src, ""); err != nil || !slices.Equal(files(dst), all) {
			t.Fatalf("what was there already: %v, %v", err, files(dst))
		}
	}
	if err := round(breaking{src, "a"}, "a"); err == nil || !slices.Equal(files(dst), all) {
		t.Errorf("a folder that cannot be read: %v, %v", err, files(dst))
	}
	if err := os.Remove(filepath.Join(one, "b/3.mp3")); err != nil {
		t.Fatal(err)
	}
	if err := round(src, ""); err != nil || !slices.Equal(files(dst), []string{"a/1.mp3", "a/2.mp3", "backups/openregia-data-2026-01-01_04-00-00.tar.gz"}) {
		t.Errorf("one was deleted: %v, %v", err, files(dst))
	}
}

// A move does not end while a track is still only in the old place.
func TestLeftBehind(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b"} {
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, n), 0o755), os.WriteFile(filepath.Join(dir, n, "1.mp3"), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	src, arrived, tracks := &storage.Local{Root: dir}, map[string]storage.Info{"a/1.mp3": {}}, []string{"a/1.mp3", "gone.mp3", "b/1.mp3"}
	var came []string
	bring := func(i storage.Info) error { came = append(came, i.Path); return nil }
	if err := leftBehind(src, arrived, tracks, bring); err != nil || !slices.Equal(came, []string{"b/1.mp3"}) {
		t.Errorf("it brought %v, %v", came, err)
	}
	if leftBehind(breaking{src, "b"}, arrived, tracks, bring) == nil {
		t.Error("one cannot be read, and the move goes on")
	}
	if leftBehind(src, arrived, tracks, func(storage.Info) error { return syscall.EIO }) == nil {
		t.Error("one does not arrive, and the move goes on")
	}
}

// The standby server deletes only what the main one says is not there. An error, or a server that does not answer, is not an answer.
func TestSurelyGone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("path") {
		case "there.mp3":
		case "deleted.mp3":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	src := &peerDriver{cfg: &StandbyConfig{Main: srv.URL}, id: 1}
	if got := surelyGone(src, []string{"broken.mp3", "deleted.mp3", "there.mp3"}); !slices.Equal(got, []string{"deleted.mp3"}) {
		t.Error(got)
	}
	srv.Close()
	if got := surelyGone(src, []string{"deleted.mp3"}); len(got) > 0 {
		t.Error("nobody answered:", got)
	}
}

// outdated is a storage as it was a moment ago: it still lists a file that somebody has deleted.
type outdated struct {
	storage.Driver
	deleted string
}

func (b outdated) Walk(ctx context.Context, fn func(storage.Info) error) error {
	return errors.Join(fn(storage.Info{Path: b.deleted, Size: 1, Mtime: 1}), b.Driver.Walk(ctx, fn))
}

// A track deleted while a library is being copied does not stop the copy of the others.
func TestCopyGoesOn(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(one, "song.mp3"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := &storage.Local{Root: two}
	if _, _, _, err := Bare(Config{DataDir: t.TempDir()}).copyAll(t.Context(), outdated{&storage.Local{Root: one}, "a.mp3"}, dst, &Transfer{}); err != nil {
		t.Error(err)
	}
	if there, err := storage.Exists(dst, "song.mp3"); err != nil || !there {
		t.Error("the others did not arrive:", err)
	}
}
