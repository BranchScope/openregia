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
	"slices"
	"time"

	"openregia/internal/model"
	"openregia/internal/rtc"
)

// KeepVoices stores what each person said during a show, one file each, in a single archive. Then the folders where they were
// written go away: there is more than one if the program ended and began again during the show.
func (e *Engine) KeepVoices(session uint) {
	if e.app.ctx.Err() != nil { // the show may go on after the restart: see rescue
		return
	}
	dirs, _ := filepath.Glob(e.app.Path("tmp", "voices-"+utoa(session)+"-*"))
	var list []rtc.Voice
	var moments []byte // what was thrown away before anybody heard it
	for _, d := range dirs {
		list = append(list, rtc.Found(d)...)
		b, _ := os.ReadFile(filepath.Join(d, silenced))
		moments = append(moments, b...)
	}
	list = slices.DeleteFunc(list, func(v rtc.Voice) bool {
		err := hush(e.app.ctx, v.Path, string(moments))
		if err != nil {
			slog.Error("a voice of the show is not kept: what was thrown away is still in it", "station", e.id, "error", err)
		}
		return err != nil
	})
	var l model.LiveSession
	if len(list) > 0 && e.app.DB.Preload("Streamer").First(&l, session).Error == nil && time.Since(l.StartedAt) >= 10*time.Second {
		who := "show"
		if l.Streamer != nil {
			who = l.Streamer.Username
		}
		base := l.StartedAt.In(e.Loc()).Format("2006-01-02_15-04-05")
		tmp := filepath.Join(dirs[0], "voices.zip")
		err := zipVoices(tmp, base, list)
		if err == nil {
			err = e.app.keep(leftover{e.id, l.ID, "voices", path.Join(SafeName(who), base+"_voices.zip")}, tmp)
		}
		if err != nil {
			slog.Error("voices of the show not saved", "station", e.id, "error", err)
			e.app.later(cutFile{"voices", session, dirs[0]})
			return
		}
	}
	for _, d := range dirs {
		os.RemoveAll(d)
	}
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
	if err := a.Discard(st.RecordingsStorageID, d, l.VoicesPath); err != nil {
		return err
	}
	l.VoicesPath, l.VoicesSize = "", 0
	return a.DB.Model(l).Updates(map[string]any{"voices_path": "", "voices_size": 0}).Error
}
