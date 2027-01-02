package core

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

// A backup goes back on a later version, whose tables it has never seen, and not on an earlier one.
func TestRestoreAcrossVersions(t *testing.T) {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		t.Skip("it needs pg_dump, which is in the image of the program")
	}
	a, e := trial(t)
	m := e.music(t, 3, 200)
	care := func(v string) { // the notes on the database, with the continuous backup looking at every change
		for _, q := range []string{"DELETE FROM setting_rows WHERE key = '" + careRow + "'", "INSERT INTO setting_rows (key, value) VALUES ('" + careRow + "', '" + v + "')"} {
			if err := a.DB.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	care(`{"cleaned": {"then": 1}}`)
	for _, q := range []string{momentsFunction, "CREATE TRIGGER openregia_changed AFTER INSERT OR UPDATE OR DELETE ON setting_rows FOR EACH ROW EXECUTE FUNCTION openregia_changed('key')"} {
		if err := a.DB.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	_, file, err := a.archive(false, false)
	if err != nil {
		t.Fatal(err)
	}
	care(`{"cleaned": {"now": 1}}`)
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
	var notes string
	if a.DB.Raw("SELECT value::text FROM setting_rows WHERE key = ?", careRow).Scan(&notes); !strings.Contains(notes, "now") {
		t.Errorf("the notes on the database are not those of today: %q", notes)
	}
	var left []string
	if a.DB.Raw("SELECT tablename FROM pg_tables WHERE tablename IN ('of_tomorrow', 'Odd name')").Scan(&left); len(left) > 0 {
		t.Errorf("tables of the later version are still there: %v", left)
	}
}

// The backup of the night: once a day, late if the server was off, and again when it went wrong.
func TestBackupDue(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2027, 1, day, hour, minute, 0, 0, time.Local) }
	for _, c := range []struct {
		now, last time.Time
		failed    bool
		want      bool
	}{
		{at(2, 2, 59), at(1, 3, 0), false, false},
		{at(2, 3, 0), at(1, 3, 0), false, true},
		{at(2, 3, 1), at(2, 3, 0), false, false},
		{at(2, 11, 0), at(1, 3, 0), false, true}, // it was off during the night
		{at(2, 3, 30), at(2, 3, 0), true, false},
		{at(2, 4, 0), at(2, 3, 0), true, true},
		{at(2, 7, 30), at(2, 6, 0), true, true},
		{at(2, 9, 0), at(2, 7, 30), true, false}, // enough: the storage is not coming back by itself
		{at(3, 3, 0), at(2, 7, 30), true, true},
	} {
		s := &Settings{BackupEnabled: true, BackupTime: 300, BackupLast: &c.last}
		if c.failed {
			s.BackupLastError = "no answer"
		}
		if got := backupDue(s, c.now); got != c.want {
			t.Errorf("now %s, last %s, failed %t: %t", c.now.Format("2 15:04"), c.last.Format("2 15:04"), c.failed, got)
		}
	}
	if backupDue(&Settings{BackupTime: 300}, at(2, 4, 0)) {
		t.Error("it is off")
	}
}

// The copy of the continuous backup leaves at the same time as the backup of the day, and somebody may be making one by hand: the one of the
// day waits, and nobody is told that it failed.
func TestBackupWaits(t *testing.T) {
	a := Bare(Config{})
	s := &Settings{BackupEnabled: true} // it was due at midnight
	a.settings.Store(s)
	backupMu.Lock()
	defer backupMu.Unlock()
	defer func() {
		if recover() != nil {
			t.Error("it wrote down that it failed")
		}
	}()
	a.scheduledBackup()
	if s = a.Settings(); s.BackupLast != nil || s.BackupLastError != "" || !backupDue(s, time.Now()) {
		t.Errorf("%v %q", s.BackupLast, s.BackupLastError)
	}
}
