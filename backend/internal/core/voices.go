package core

import (
	"archive/zip"
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"time"

	"openregia/internal/model"
	"openregia/internal/rtc"
)

// KeepVoices stores what each person said during a show, one file each, in a single archive. The folder where they were
// written goes away.
func (e *Engine) KeepVoices(session uint, dir string, list []rtc.Voice) {
	defer os.RemoveAll(dir)
	var l model.LiveSession
	if len(list) == 0 || e.app.DB.Preload("Streamer").First(&l, session).Error != nil || time.Since(l.StartedAt) < 10*time.Second {
		return
	}
	who := "show"
	if l.Streamer != nil {
		who = l.Streamer.Username
	}
	base := l.StartedAt.In(e.Loc()).Format("2006-01-02_15-04-05")
	tmp := filepath.Join(dir, "voices.zip")
	err := zipVoices(tmp, base, list)
	if err == nil {
		var fi os.FileInfo
		if fi, err = os.Stat(tmp); err == nil {
			err = e.storeVoices(&l, path.Join(SafeName(who), base+"_voices.zip"), tmp, fi.Size())
		}
	}
	if err != nil {
		slog.Error("voices of the show not saved", "station", e.id, "error", err)
		return
	}
	e.app.Bus.Publish(e.id, "live", nil, false)
}

func (e *Engine) storeVoices(l *model.LiveSession, to, file string, size int64) error {
	d, err := e.app.Driver(e.Station().RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := d.Put(to, file); err != nil {
		return err
	}
	return e.app.DB.Model(l).Updates(map[string]any{"voices_path": to, "voices_size": size}).Error
}

func zipVoices(to, base string, list []rtc.Voice) error {
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for i, v := range list {
		w, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%s_%d_%s%s", base, i+1, cmp.Or(SafeName(v.Name), "voice"), filepath.Ext(v.Path)), Method: zip.Store, Modified: time.Now()})
		if err != nil {
			return err
		}
		in, err := os.Open(v.Path)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
}

// DropVoices deletes them.
func (a *App) DropVoices(st *model.Station, l *model.LiveSession) error {
	if l.VoicesPath == "" {
		return nil
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := d.Delete(l.VoicesPath); err != nil {
		return err
	}
	l.VoicesPath, l.VoicesSize = "", 0
	return a.DB.Model(l).Updates(map[string]any{"voices_path": "", "voices_size": 0}).Error
}
