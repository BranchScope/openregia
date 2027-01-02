package core

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/klauspost/compress/gzip"
)

// The sounds nobody could make again are in every backup, with the music or without it, and among what the continuous one sends.
func TestDBEveryBackupHasTheSoundsOfTheStation(t *testing.T) {
	a, e := trial(t)
	withoutDump(t)
	id := utoa(e.id)
	want := []string{"art/station/logo.webp", "newscasts/3.flac", "stations/" + id + "/courtesy-abc.mp3", "stations/" + id + "/intro-4-abc-mp3-128"}
	for _, f := range append([]string{"stations/" + id + "/liquidsoap.log", "stations/" + id + "/intro-4-abc-aac-96.tmp", "newscasts/3.wav", "newscasts/3-abcdef.flac", "submissions/" + id + "/1.mp3"}, want...) {
		if err := errors.Join(os.MkdirAll(filepath.Dir(a.Path(f)), 0o755), os.WriteFile(a.Path(f), []byte(f), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	in := func(r io.Reader) (l []string) {
		for tr := tar.NewReader(r); ; {
			h, err := tr.Next()
			if err == io.EOF {
				slices.Sort(l)
				return l
			}
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := io.ReadAll(tr); h.Name != "database.sql" {
				if l = append(l, h.Name); string(b) != h.Name {
					t.Errorf("%s: %q", h.Name, b)
				}
			}
		}
	}
	_, tmp, err := a.archive(false, false)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := in(gz); !slices.Equal(got, want) {
		t.Errorf("backup: %v, want %v", got, want)
	}
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	if err := errors.Join(a.newFiles(tw, time.Now().Add(-time.Minute)), tw.Close()); err != nil {
		t.Fatal(err)
	}
	if got := in(&b); !slices.Equal(got, want) {
		t.Errorf("continuous: %v, want %v", got, want)
	}
}
