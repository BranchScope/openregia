package core

import (
	"log/slog"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Editing a recording from its words: the pieces to take out come from the page, and a second file is made without them. The
// recording itself is never touched.

// EditOf tells how the edited copy of a recording is going.
func (a *App) EditOf(rec uint) Listening {
	a.clips.mu.Lock()
	defer a.clips.mu.Unlock()
	if x := a.clips.edits[rec]; x != nil {
		return *x
	}
	return Listening{Status: "none"}
}

// Edit makes the copy of a recording without some pieces. It goes on by itself: ask EditOf.
func (a *App) Edit(l *model.LiveSession, cuts []audio.Cut) error {
	if l.RecordingPath == "" {
		return i18n.Err("this_show_was_not_recorded")
	}
	a.clips.mu.Lock()
	defer a.clips.mu.Unlock()
	if x := a.clips.edits[l.ID]; x != nil && x.Status != "error" {
		return i18n.Err("wait_until_the_file_is_ready")
	}
	if a.clips.edits == nil {
		a.clips.edits = map[uint]*Listening{}
	}
	x := &Listening{Status: "waiting"}
	a.clips.edits[l.ID] = x
	set := func(status string, p float64) {
		a.clips.mu.Lock()
		x.Status, x.Progress = status, p
		a.clips.mu.Unlock()
	}
	rec := *l
	go func() {
		defer caught("edit")
		defer a.clips.mine()()
		err := a.DB.First(&rec, rec.ID).Error // it may have a cleaned copy by now
		if err == nil {
			err = a.edit(&rec, cuts, set)
		}
		a.clips.mu.Lock()
		defer a.clips.mu.Unlock()
		if err != nil {
			slog.Warn("recording not edited", "recording", rec.ID, "error", err)
			x.Status, x.Error = "error", i18n.Pack(err)
			return
		}
		delete(a.clips.edits, rec.ID)
	}()
	return nil
}

func (a *App) edit(l *model.LiveSession, cuts []audio.Cut, set func(string, float64)) error {
	set("working", 0)
	src, done, err := a.recording(l)
	if err != nil {
		return err
	}
	defer done()
	f, err := audio.ProbeFormat(src)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(a.Path("tmp"), "edited-*."+f.Ext())
	if err != nil {
		return err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := audio.TakeOut(a.ctx, src, tmp.Name(), cuts, func(p float64) { set("working", p) }); err != nil {
		return err
	}
	inf, err := audio.Probe(tmp.Name())
	if err != nil {
		return err
	}
	fi, err := os.Stat(tmp.Name())
	if err != nil {
		return err
	}
	st := a.Engine(l.StationID).Station()
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	to := strings.TrimSuffix(l.RecordingPath, path.Ext(l.RecordingPath)) + "-edited-" + strconv.FormatInt(time.Now().Unix(), 36) + "." + f.Ext()
	if err := d.Put(to, tmp.Name()); err != nil {
		return err
	}
	old := l.EditedPath
	l.EditedPath, l.EditedSize, l.EditedLength, l.Cuts = to, fi.Size(), inf.Duration, cuts
	r := a.DB.Model(l).Where("recording_path <> ''").Select("edited_path", "edited_size", "edited_length", "cuts").Updates(l)
	if r.Error != nil || r.RowsAffected == 0 { // it was deleted in the meantime
		_ = d.Delete(to)
		return r.Error
	}
	if old != "" && old != to { // two edits in the same second have the same name
		_ = a.Discard(st.RecordingsStorageID, d, old)
	}
	return nil
}

// ForgetEdit deletes the edited copy of a recording.
func (a *App) ForgetEdit(st *model.Station, l *model.LiveSession) error {
	if l.EditedPath != "" {
		d, err := a.Driver(st.RecordingsStorageID)
		if err != nil {
			return err
		}
		if err := a.Discard(st.RecordingsStorageID, d, l.EditedPath); err != nil {
			return err
		}
	}
	l.EditedPath, l.EditedSize, l.EditedLength, l.Cuts = "", 0, 0, nil
	return a.DB.Model(l).Select("edited_path", "edited_size", "edited_length", "cuts").Updates(l).Error
}
