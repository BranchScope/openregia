package core

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/model"
)

// While the storage of the music does not answer, nothing that could not play counts as played.
func TestNextWithoutStorage(t *testing.T) {
	a, e := trial(t)
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("ETag", `"x"`)
		http.ServeContent(w, r, "", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), bytes.NewReader(make([]byte, 1000)))
	}))
	defer srv.Close()
	far := model.StorageLocation{Type: model.StoreMedia, Name: "Far", Adapter: "s3", S3Endpoint: srv.URL, S3Region: "us-east-1", S3Bucket: "music", S3AccessKey: "k", S3SecretKey: "s", S3PathStyle: true}
	a.DB.Create(&far)
	a.DB.Model(&model.Station{}).Where("id = ?", e.id).Updates(map[string]any{"media_storage_id": far.ID, "enable_requests": true})
	e.Reload()
	ms := e.music(t, 60, 180)
	serial := &model.Playlist{StationID: e.id, Name: "Serial", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Weight: 3}
	a.DB.Create(serial)
	for i, m := range ms[:50] {
		a.DB.Create(&model.PlaylistMedia{PlaylistID: serial.ID, MediaID: m.ID, Position: i + 1, Pending: true})
	}
	wish := model.SongRequest{StationID: e.id, MediaID: ms[55].ID, Accepted: true, CreatedAt: time.Now().Add(-time.Hour)}
	a.DB.Create(&wish)
	byHand := e.itemFor(&ms[56], nil)
	byHand.StationID, byHand.Manual, byHand.Position = e.id, true, 1
	a.DB.Create(byHand)
	for range 2 {
		if uri := e.next(); uri != "" {
			t.Fatalf("something to play without a storage: %s", uri)
		}
	}
	if a.DB.First(&wish, wish.ID); wish.PlayedAt != nil {
		t.Error("the request of a listener is gone without having played")
	}
	up.Store(true)
	a.DB.Model(&far).Update("s3_region", "eu-west-1") // a new connection: the old one rests for twenty seconds
	got := ""
	for range 5 {
		uri := e.next()
		for _, m := range ms {
			if strings.Contains(uri, `title="`+m.Title+`"`) {
				got += strings.TrimPrefix(m.Title, "Title ") + " "
			}
		}
	}
	if want := "57 56 1 2 3 "; got != want {
		t.Errorf("when it is back it plays %q instead of %q", got, want)
	}
}
