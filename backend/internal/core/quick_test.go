package core

import (
	"os"
	"path/filepath"
	"testing"

	"openregia/internal/model"
)

func TestQuick(t *testing.T) {
	var off quick
	off.open(t.TempDir(), "/data") // not in memory: everything stays where it was
	if d := off.take("/data/hls", 100); d != "/data/hls" || off.at(d) != d {
		t.Fatal(d)
	}

	mem := filepath.Join(t.TempDir(), "mem")
	data := t.TempDir()
	q := quick{dir: mem, room: 1000}
	hls, calls := filepath.Join(data, "stations", "1", "hls"), filepath.Join(data, "stations", "1", "calls")
	put := func(dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(dir, "piece")
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	gone := func(f string) bool { _, err := os.Stat(f); return os.IsNotExist(err) }

	a := q.take(hls, 600)
	if filepath.Dir(a) != mem || q.at(hls) != a {
		t.Fatal("not in memory:", a)
	}
	piece := put(a)
	if q.take(hls, 600) != a || gone(piece) {
		t.Error("asked again, it moves")
	}
	if q.take(calls, 500) != calls {
		t.Error("there was no room for it")
	}
	onDisk := put(calls)
	if q.take(hls, 400) != a || gone(piece) {
		t.Error("smaller, it moves")
	}
	if b := q.take(calls, 500); filepath.Dir(b) != mem || b == a || !gone(onDisk) {
		t.Error("now there is room:", b)
	}
	if q.take(hls, 501) != hls || !gone(piece) {
		t.Error("too big, it goes back to the disk")
	}
	if q.take(calls, 0) != calls {
		t.Error("nothing to keep, nothing in memory")
	}
	q.take(hls, 10)
	q.take(filepath.Join(data, "stations", "12", "hls"), 10)
	q.free(filepath.Join(data, "stations", "1"))
	if len(q.taken) != 1 || q.at(hls) != hls {
		t.Error("station 1 is gone, 12 is not:", q.taken)
	}
}

func TestQuickOpen(t *testing.T) {
	var q quick
	if q.open(quickRoot, t.TempDir()); q.dir == "" {
		t.Skip("no memory folder here")
	}
	defer os.RemoveAll(q.dir)
	if q.room <= 0 {
		t.Error("no room")
	}
	if f := filepath.Join(q.take("/data/hls", 1), "x"); os.MkdirAll(filepath.Dir(f), 0o755) != nil || os.WriteFile(f, nil, 0o600) != nil {
		t.Error("it can't be used")
	}
}

func TestRoomForHLS(t *testing.T) {
	list := []model.HlsStream{{Bitrate: 64}, {Bitrate: 128}, {Bitrate: 320}}
	st := model.Station{EnableHLS: true}
	st.Broadcast.HLSSegment, st.Broadcast.HLSSegments = 4, 6
	if n := roomForHLS(&st, list); n < 512*125*4*10 || n > 6<<20 {
		t.Error(n)
	}
	st.EnableHLS = false
	if roomForHLS(&st, list) != 0 {
		t.Error("off, it takes nothing")
	}
}

func TestRecorder(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "rec.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	r := record(f)
	for range 5000 {
		r.in <- []byte("12345678")
	}
	close(r.in)
	<-r.done
	if fi, err := os.Stat(f.Name()); r.lost || err != nil || fi.Size() != 40000 {
		t.Error(r.lost, fi, err)
	}
	f, _ = os.Open(f.Name()) // cannot be written
	r = record(f)
	for range 5000 {
		r.in <- []byte("x")
	}
	close(r.in)
	if <-r.done; !r.lost {
		t.Error("nobody noticed")
	}
}
