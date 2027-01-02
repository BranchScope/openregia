package core

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"openregia/internal/model"
)

// While a voice is being made the tracks that were just uploaded wait: the voice has only a few seconds, and nobody is in a hurry for them.
func TestTracksWaitForTheVoice(t *testing.T) {
	a, e := trial(t)
	d, err := a.Driver(e.Current().MediaStorageID)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "a.mp3")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=40", tmp).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	if err := d.Put("a.mp3", tmp); err != nil {
		t.Fatal(err)
	}
	m := model.Media{StorageID: e.Current().MediaStorageID, UniqueID: Token(12), Path: "a.mp3", Title: "A", Length: 40}
	if err := a.DB.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	measured := func() bool {
		var x model.Media
		a.DB.First(&x, m.ID)
		return x.Analyzed && x.Loudness != nil
	}
	a.speech.mu.Lock()
	a.speech.jobs = map[int]*speechJob{1: {ID: 1}}
	a.speech.mu.Unlock()
	over := make(chan struct{})
	go func() { a.analyzeMedia(m.ID); close(over) }()
	select {
	case <-over:
		t.Error("it did not wait")
	case <-time.After(3 * time.Second):
	}
	a.speech.mu.Lock()
	clear(a.speech.jobs)
	a.speech.mu.Unlock()
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("it is still waiting")
	}
	if !measured() {
		t.Error("it was not measured")
	}
}

// A few tracks are measured together. Many of them go one at a time.
func TestManyTracksGoOneAtATime(t *testing.T) {
	a, _ := trial(t)
	j := newJobs(a)
	first, second := j.turn(), j.turn()
	first()
	second()
	for id := range uint(manySongs) {
		j.Analyze(id + 1)
	}
	first = j.turn()
	next := make(chan func(), 1)
	go func() { next <- j.turn() }()
	select {
	case <-next:
		t.Fatal("two together")
	case <-time.After(300 * time.Millisecond):
	}
	first()
	select {
	case done := <-next:
		done()
	case <-time.After(3 * time.Second):
		t.Fatal("the next one did not begin")
	}
}
