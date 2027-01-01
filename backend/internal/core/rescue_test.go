package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenShows(t *testing.T) {
	a := &App{appState: &appState{Cfg: Config{DataDir: t.TempDir()}}}
	put := func(name, what string, ago time.Duration) {
		t.Helper()
		p := a.Path(name)
		if err := os.MkdirAll(a.Path(name, ".."), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(what), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-ago)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"rec-7-123.mp3", "show-7-123.mkv", "voices-8-x/01 Ada.ogg", "show-7.mp4", "line-abc.mp3", "other"} {
		put("tmp/"+n, "x", 0)
	}
	a.emptyTmp()
	if len(a.cut) != 3 || a.cut[0].show != 7 || a.cut[2].kind != "voices" || a.cut[2].show != 8 {
		t.Error("what the shows left:", a.cut)
	}
	if l, _ := os.ReadDir(a.Path("tmp")); len(l) != 3 {
		t.Error("the rest has to go:", l)
	}
	put("lines/a/line.json", `{"session":7}`, time.Minute) // its DJ may be about to come back
	put("lines/b/line.json", `{"session":8}`, time.Hour)
	if o := a.openShows(); !o[7] || o[8] {
		t.Error("the shows that can go on:", o)
	}
}

func TestFilmFits(t *testing.T) {
	f := &filming{file: filepath.Join(t.TempDir(), "show.mkv")}
	if !f.fits(1) {
		t.Error("it has not begun")
	}
	w, err := os.Create(f.file)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Truncate(2 << 30); err != nil { // nothing is really written
		t.Skip(err)
	}
	if !f.fits(4<<30) || f.fits(2<<30) {
		t.Error("its copy for the storage has to fit too")
	}
}
