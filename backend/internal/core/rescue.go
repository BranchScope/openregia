package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// A show writes its recording, its video and its voices in tmp, with its number in their names. When the program ends in the middle
// of it, for an update or a power cut, they are still there at the next start.

type cutFile struct {
	kind string // rec, show, voices
	show uint
	path string
}

var cutName = regexp.MustCompile(`^(rec|show|voices)-(\d+)-`)

// emptyTmp throws away what is temporary, except what the shows left there.
func (a *App) emptyTmp() {
	l, _ := os.ReadDir(a.Path("tmp"))
	for _, f := range l {
		p := a.Path("tmp", f.Name())
		if m := cutName.FindStringSubmatch(f.Name()); m != nil {
			n, _ := strconv.ParseUint(m[2], 10, 0)
			a.cut = append(a.cut, cutFile{m[1], uint(n), p})
			continue
		}
		os.RemoveAll(p)
	}
}

// later leaves something for the next round of rescue: the disk is full, perhaps.
func (a *App) later(c ...cutFile) {
	a.cutting.Lock()
	defer a.cutting.Unlock()
	a.cut = append(a.cut, c...)
}

// rescue sends to the storage what the shows left in tmp. One that its DJ can still go on with waits for the end.
func (a *App) rescue() {
	if a.behind() { // see sendWaiting
		return
	}
	a.cutting.Lock()
	list := a.cut
	a.cut = nil
	a.cutting.Unlock()
	if len(list) == 0 {
		return
	}
	open := a.openShows()
	a.later(slices.DeleteFunc(list, func(c cutFile) bool {
		if open[c.show] {
			return false
		}
		var l model.LiveSession
		if err := a.DB.Preload("Streamer").First(&l, c.show).Error; errors.Is(err, gorm.ErrRecordNotFound) { // somebody has deleted it
			os.RemoveAll(c.path)
			return true
		} else if err != nil {
			return false
		}
		if l.Streamer == nil {
			l.Streamer = &model.Streamer{Username: "show"}
		}
		switch e := a.Engine(l.StationID); c.kind {
		case "rec":
			return e.saveRecording(&l, l.Streamer, c.path, filepath.Ext(c.path)[1:]) == nil
		case "show":
			e.keepShow(&l, l.Streamer)
		case "voices":
			e.KeepVoices(l.ID)
		}
		return true
	})...)
}

// openShows are the ones over a shaky line that have given a sign of life in the last minutes.
func (a *App) openShows() map[uint]bool {
	out := map[uint]bool{}
	files, _ := filepath.Glob(a.Path("lines", "*", "line.json"))
	for _, p := range files {
		var s lineState
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		a.lines.Lock()
		busy := a.lines.m[filepath.Base(filepath.Dir(p))] != nil
		a.lines.Unlock()
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &s) == nil && (busy || time.Since(fi.ModTime()) < lineForgets) {
			out[s.Session] = true
		}
	}
	return out
}
