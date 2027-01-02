package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// Comparing every table of the database with the ones of this version takes seconds, and while it lasts nobody can enter. So what the
// tables look like is written in the database itself: when it is what this version wants there is nothing to compare. An update does
// the work before, while the version on air is still answering: see Prepare.

const (
	shapeRow = "tables"
	soonWait = 8 * time.Second // the version on air looks every five
)

// shape changes when something in the tables of this version does.
func shape() string {
	h := sha256.New()
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, d := range b.Deps {
			if strings.HasPrefix(d.Path, "gorm.io/") { // it decides what a field becomes
				fmt.Fprintln(h, d.Path, d.Version)
			}
		}
	}
	seen := map[reflect.Type]bool{}
	var write func(t reflect.Type)
	write = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		fmt.Fprintln(h, t)
		for i := range t.NumField() {
			f := t.Field(i)
			fmt.Fprintln(h, f.Name, f.Type, f.Tag)
			write(f.Type)
		}
	}
	for _, m := range model.All() {
		write(reflect.TypeOf(m))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// shaped tells whether the tables are already what this version wants.
func shaped(db *gorm.DB, want string) bool {
	if !db.Migrator().HasTable(&model.SettingRow{}) {
		return false
	}
	var row model.SettingRow
	var have string
	return db.Limit(1).Find(&row, "key = ?", shapeRow).RowsAffected > 0 && json.Unmarshal(row.Value, &have) == nil && have == want
}

// Prepare changes the tables for this version while the one before is still on air, so that afterwards this one starts at once. The
// changes only add something, and the other version goes on without noticing. If it cannot be done now, it is done at the start.
func Prepare(cfg Config) error {
	// Who is in the control panel is told that it is about to close, and has these seconds to finish what they are doing.
	told := time.Now().Add(soonWait)
	if os.WriteFile(filepath.Join(updatesDir(), soonFile), []byte(Version), 0o644) == nil {
		defer func() { time.Sleep(time.Until(told)) }()
	}
	db, _, err := OpenDB(cfg)
	if err != nil {
		return err
	}
	if s, err := db.DB(); err == nil {
		defer s.Close()
		s.SetMaxOpenConns(1) // what follows is for this connection
	}
	began := time.Now()
	if shaped(db, shape()) {
		return nil
	}
	// A change waits for who is using the table, and who comes after waits for the change: never for long.
	if err := db.Exec(`SET lock_timeout = '2s'`).Error; err != nil {
		return err
	}
	for n := range 5 {
		if err = Migrate(db); err == nil {
			slog.Info("the tables are ready for the new version", "took", time.Since(began).Round(time.Millisecond))
			return nil
		}
		time.Sleep(time.Duration(n+1) * 500 * time.Millisecond)
	}
	return err
}
