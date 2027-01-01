package core

import (
	"os/exec"
	"strings"
	"testing"

	"openregia/internal/model"
)

// A backup goes back on a later version, whose tables it has never seen, and not on an earlier one.
func TestRestoreAcrossVersions(t *testing.T) {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		t.Skip("it needs pg_dump, which is in the image of the program")
	}
	a, e := trial(t)
	m := e.music(t, 3, 200)
	_, file, err := a.archive(false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE of_tomorrow (id bigint PRIMARY KEY, media_id bigint REFERENCES media(id))",
		`CREATE TABLE "Odd name" (id bigint)`,
		"INSERT INTO of_tomorrow VALUES (1, " + utoa(m[0].ID) + ")",
		"UPDATE media SET title = 'after the backup'",
	} {
		if err := a.DB.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := Version
	defer func() { Version = now }()
	Version = "1.2.3" // an earlier program
	err = Restore(a.Cfg, file, &Asker{})
	if err == nil || !strings.Contains(err.Error(), "update OpenRegia first") {
		t.Errorf("an earlier version took it: %v", err)
	}
	var n int64
	if a.DB.Model(&model.Media{}).Where("title = 'after the backup'").Count(&n); n != 3 {
		t.Errorf("something was touched: %d", n)
	}
	Version = now
	if err := Restore(a.Cfg, file, &Asker{}); err != nil {
		t.Fatal(err)
	}
	if db, err := a.DB.DB(); err == nil {
		db.SetMaxIdleConns(0) // open connections remember the old tables
	}
	if a.DB.Model(&model.Media{}).Where("title <> 'after the backup'").Count(&n); n != 3 {
		t.Errorf("tracks that came back: %d", n)
	}
	var left []string
	if a.DB.Raw("SELECT tablename FROM pg_tables WHERE tablename IN ('of_tomorrow', 'Odd name')").Scan(&left); len(left) > 0 {
		t.Errorf("tables of the later version are still there: %v", left)
	}
}
