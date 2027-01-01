package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// A folder with more tracks than the values a query can have.
func TestEach(t *testing.T) {
	a, e := trial(t)
	p := &model.Playlist{StationID: e.id, Name: "Whole", Source: model.SourceSongs}
	a.DB.Create(p)
	if err := a.DB.Exec(`WITH m AS (INSERT INTO media (storage_id, unique_id, path, length) SELECT ?, 'u' || n, 'big/' || n, 200 FROM generate_series(1, 70000) n RETURNING id)
		INSERT INTO playlist_media (playlist_id, media_id, position) SELECT ?, id, id FROM m`, e.st.Load().MediaStorageID, p.ID).Error; err != nil {
		t.Fatal(err)
	}
	var ids []uint
	a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Pluck("id", &ids)
	if n := Each(ids, func(part []uint) *gorm.DB { return a.DB.Where("id IN ?", part).Delete(&model.PlaylistMedia{}) }); len(ids) != 70000 || n != 70000 {
		t.Errorf("%d tracks out of %d", n, len(ids))
	}
}

// A folder that moves keeps its tracks in the playlists that take all the music, and changes those that follow a folder.
func TestMoveLinkedFolder(t *testing.T) {
	a, e := trial(t)
	d, err := a.Driver(e.st.Load().MediaStorageID)
	if err != nil {
		t.Fatal(err)
	}
	ms := e.music(t, 4, 200)
	tmp := filepath.Join(t.TempDir(), "x")
	for i, to := range []string{"Rock/1.mp3", "Rock/2.mp3", "Jazz/3.mp3", "Jazz/4.mp3"} {
		os.WriteFile(tmp, []byte("x"), 0o644)
		if err := d.Put(to, tmp); err != nil {
			t.Fatal(err)
		}
		a.DB.Model(&ms[i]).Update("path", to)
	}
	list := map[string]uint{}
	for name, folder := range map[string]string{"all": "", "rock": "Rock", "jazz": "Jazz", "blues": "Blues"} {
		p := &model.Playlist{StationID: e.id, Name: name, Source: model.SourceSongs}
		a.DB.Create(p)
		a.DB.Create(&model.PlaylistFolder{PlaylistID: p.ID, Path: folder})
		a.SyncFolder(e.st.Load().MediaStorageID, p.ID, folder)
		list[name] = p.ID
	}
	a.AddToPlaylist(list["blues"], []uint{ms[3].ID}, false) // by hand: it stays whatever happens
	a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", list["all"]).Update("pending", false)
	if err := a.MovePath(e.st.Load().MediaStorageID, "Jazz/3.mp3", "Rock/3.mp3"); err != nil {
		t.Fatal(err)
	}
	if err := a.MovePath(e.st.Load().MediaStorageID, "Jazz", "Blues"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]uint{"all": {ms[0].ID, ms[1].ID, ms[2].ID, ms[3].ID}, "rock": {ms[0].ID, ms[1].ID, ms[2].ID}, "jazz": {ms[3].ID}, "blues": {ms[3].ID}} {
		var got []uint
		if a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", list[name]).Order("media_id").Pluck("media_id", &got); !slices.Equal(got, want) {
			t.Errorf("%s: %v instead of %v", name, got, want)
		}
	}
	var again int64
	if a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND pending", list["all"]).Count(&again); again > 0 {
		t.Errorf("%d tracks would play again", again)
	}
}

// A scan that comes while a folder is moving: for a moment the files are in the new place and the library says the old one.
func TestScanDuringMove(t *testing.T) {
	a, e := trial(t)
	id := e.st.Load().MediaStorageID
	d, err := a.Driver(id)
	if err != nil {
		t.Fatal(err)
	}
	ms, old := e.music(t, 4, 200), time.Now().Add(-time.Hour).Truncate(time.Second)
	tmp := filepath.Join(t.TempDir(), "x")
	for i, to := range []string{"Rock/1.mp3", "Rock/2.mp3", "Jazz/3.mp3", "Jazz/4.mp3"} {
		os.WriteFile(tmp, []byte("x"), 0o644) // all the same: a file that moved can't be told from its size and date, as on S3
		if err := d.Put(to, tmp); err != nil {
			t.Fatal(err)
		}
		f, _ := d.Local(to)
		os.Chtimes(f, old, old)
		a.DB.Model(&ms[i]).Updates(map[string]any{"path": to, "size": 1, "mtime": old.Unix()})
	}
	slow := a.DB.Begin() // somebody is using those rows: the library takes its time
	slow.Exec("SELECT 1 FROM media WHERE path LIKE 'Jazz/%' FOR UPDATE")
	moving := make(chan error, 1)
	go func() { moving <- a.MovePath(id, "Jazz", "Blues") }()
	for range 100 {
		if _, err := d.Stat("Blues/3.mp3"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	scanned := make(chan *SyncResult, 1)
	go func() {
		r, err := a.syncStorage(id, false)
		if err != nil && !errors.Is(err, errBusy) {
			t.Error(err)
		}
		scanned <- r
	}()
	time.Sleep(time.Second)
	slow.Rollback()
	if err := <-moving; err != nil {
		t.Error(err)
	}
	if r := <-scanned; r != nil && r.Removed > 0 {
		t.Errorf("the scan took away %d tracks", r.Removed)
	}
	var paths []string
	if a.DB.Model(&model.Media{}).Where("storage_id = ?", id).Order("path").Pluck("path", &paths); !slices.Equal(paths, []string{"Blues/3.mp3", "Blues/4.mp3", "Rock/1.mp3", "Rock/2.mp3"}) {
		t.Errorf("%v", paths)
	}
}
