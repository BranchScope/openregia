package core

import (
	"os"
	"strings"
	"testing"

	"openregia/internal/model"
)

// trial is OpenRegia with an empty database of its own and one station, for what only a database can prove. It needs a
// server where it can create one, otherwise these tests are skipped:
//
//	DEV_ARGS="--network … -e TEST_DATABASE_URL=postgres://user:password@host:5432/postgres?sslmode=disable" ./dev.sh go test ./internal/core
func trial(t *testing.T) (*App, *Engine) {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("no TEST_DATABASE_URL")
	}
	server, _, err := OpenDB(Config{DatabaseURL: address, DataDir: t.TempDir(), KeyDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	name := "trial_" + strings.ToLower(HashToken(Token(16)))[:12]
	if err := server.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	before, query, _ := strings.Cut(address, "?")
	before = before[:strings.LastIndex(before, "/")+1]
	dir := t.TempDir()
	a, err := New(Config{DatabaseURL: before + name + "?" + query, DataDir: dir, KeyDir: t.TempDir(), CertDir: t.TempDir(), LocalesDir: "../../../locales", SetupCode: "off", DisableEngines: true, HarborBase: 10000})
	t.Cleanup(func() {
		if a != nil {
			a.stop()
			if db, err := a.DB.DB(); err == nil {
				db.Close()
			}
		}
		server.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		if db, err := server.DB(); err == nil {
			db.Close()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	st := &model.Station{Name: "Trial", IsEnabled: true, Timezone: "Europe/Rome", Broadcast: model.DefaultBroadcast()}
	if err := a.CreateStation(st); err != nil {
		t.Fatal(err)
	}
	return a, a.Engine(st.ID)
}

// music puts some tracks in the library of the station, without files.
func (e *Engine) music(t *testing.T, n int, seconds float64) []model.Media {
	t.Helper()
	ms := make([]model.Media, n)
	for i := range ms {
		x := utoa(uint(i + 1))
		ms[i] = model.Media{StorageID: e.st.Load().MediaStorageID, UniqueID: "u" + x, Path: "t/" + x + ".mp3", Title: "Title " + x, Artist: "Artist " + x, SongID: SongID("Artist "+x, "Title "+x), Length: seconds}
	}
	if err := e.app.DB.CreateInBatches(&ms, 500).Error; err != nil {
		t.Fatal(err)
	}
	return ms
}
