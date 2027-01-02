package core

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// withoutDump puts something else in place of pg_dump, which is only in the image of the program.
func withoutDump(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "nice"), []byte("#!/bin/sh\nfor f; do :; done; echo 'SELECT 1;' > \"$f\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// A backup takes its time, and in the meantime somebody deletes a track: the rest has to be in there all the same.
func TestBackupGoesOnWithoutAFileThatIsGone(t *testing.T) {
	dir := t.TempDir()
	withoutDump(t)
	a := &App{appState: &appState{Cfg: Config{DataDir: dir, DatabaseURL: "postgres://x:y@127.0.0.1/z"}, ctx: t.Context()}}
	for _, d := range []string{"tmp", "art"} {
		if err := os.Mkdir(a.Path(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, size := range map[string]int64{"1": 300 << 20, "2": 10, "3": 10} {
		f, err := os.Create(a.Path("art", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	go func() {
		for {
			if l, _ := filepath.Glob(a.Path("tmp", "*.tar.gz")); len(l) > 0 {
				if fi, err := os.Stat(l[0]); err == nil && fi.Size() > 0 { // the first one is going in
					os.Remove(a.Path("art", "2"))
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()
	_, file, err := a.archive(false, false)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for r := tar.NewReader(gz); ; {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, h.Name)
	}
	if len(got) != 3 || got[1] != "art/1" || got[2] != "art/3" {
		t.Fatal(got)
	}
}
