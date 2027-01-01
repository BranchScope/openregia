package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaiting(t *testing.T) {
	a := &App{appState: &appState{Cfg: Config{DataDir: t.TempDir()}}}
	if len(a.waiting()) != 0 || a.waits(7, "recording") {
		t.Error("nothing has been left behind yet")
	}
	put := func(name string, x leftover, file bool) {
		t.Helper()
		n := a.Path(waitingDir, name)
		b, _ := json.Marshal(x)
		if err := os.MkdirAll(filepath.Dir(n), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(n+".json", b, 0o600); err != nil {
			t.Fatal(err)
		}
		if file {
			if err := os.WriteFile(n+".file", []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	rec := leftover{1, 7, "recording", "mary/a.mp3"}
	put("2-b", rec, true)
	put("1-a", rec, true)
	put("3-c", leftover{1, 7, "video", "mary/a.mp4"}, true)
	put("4-d", leftover{1, 8, "recording", "mary/b.mp3"}, false) // it has just been written: its file is about to come
	put("5-e", leftover{1, 9, "recording", "mary/c.mp3"}, false)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(a.Path(waitingDir, "5-e.json"), old, old); err != nil {
		t.Fatal(err)
	}
	w := a.waiting()
	if len(w) != 2 || len(w[rec]) != 2 || filepath.Base(w[rec][1]) != "2-b" {
		t.Error("the last one has to be the good one:", w)
	}
	if !a.waits(7, "video") || a.waits(8, "recording") {
		t.Error("who is waiting?")
	}
	if _, err := os.Stat(a.Path(waitingDir, "4-d.json")); err != nil {
		t.Error("too early to give up on it")
	}
	if _, err := os.Stat(a.Path(waitingDir, "5-e.json")); err == nil {
		t.Error("nothing is behind it")
	}
	if forget(w[rec]); len(a.waiting()) != 1 {
		t.Error("they have arrived")
	}
}
