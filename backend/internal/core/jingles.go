package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// The jingle factory: a sentence, a voice, some music and a sound become a track of the library. The sentence can say {tagline} and
// {station}: when one of them changes, the jingles that say it are made again in the same files, so that nothing else has to change.

const jingleDir = "Jingles"

// JingleWords is what a jingle says now.
func (e *Engine) JingleWords(j *model.Jingle) (string, error) {
	st := e.st.Load()
	tagline := strings.TrimSpace(st.Branding.Tagline)
	if tagline == "" && strings.Contains(j.Text, "{tagline}") {
		return "", i18n.Err("write_the_tagline_first")
	}
	return strings.TrimSpace(strings.NewReplacer("{tagline}", tagline, "{station}", st.Name).Replace(j.Text)), nil
}

// HearJingle makes the sound of a jingle, and nothing else: a WAV that is kept for a while.
func (e *Engine) HearJingle(ctx context.Context, j *model.Jingle) (string, error) {
	words, err := e.JingleWords(j)
	if err != nil {
		return "", err
	}
	bed := e.under(j.BedID)
	if j.BedID != nil && bed.file == "" {
		return "", i18n.Err("the_music_under_the_voice_is_gone")
	}
	voice, err := e.speak(ctx, j.Voice, words, j.Speed)
	if err != nil {
		return "", err
	}
	x := audio.Jingle{Voice: voice, Bed: bed.file, BedFrom: j.BedFrom, BedGain: bed.gain, Tone: j.Tone, Effect: j.Effect}
	id := sha256.Sum256([]byte(fmt.Sprintf("jingle 1|%+v", x)))
	to := e.app.Path("cache", "speech", hex.EncodeToString(id[:12])+".wav")
	if _, err := os.Stat(to); err == nil {
		now := time.Now()
		_ = os.Chtimes(to, now, now)
		return to, nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	tmp := to + "." + Token(4) + ".wav"
	defer os.Remove(tmp)
	if err := x.Make(ctx, tmp); err != nil {
		return "", err
	}
	return to, os.Rename(tmp, to)
}

// MakeJingle puts the sound in the library. The first time it is a new track; then it takes the place of the one that is there.
func (a *App) MakeJingle(ctx context.Context, j *model.Jingle) error {
	e := a.Engine(j.StationID)
	st := e.st.Load()
	words, err := e.JingleWords(j)
	if err != nil {
		return err
	}
	wav, err := e.HearJingle(ctx, j)
	if err != nil {
		return err
	}
	var m model.Media
	if j.MediaID != nil {
		a.DB.Where("storage_id = ?", st.MediaStorageID).Limit(1).Find(&m, *j.MediaID)
	}
	tmp := a.Path("tmp", Token(8)+".mp3")
	defer os.Remove(tmp)
	if err := (audio.Jingle{}).Save(ctx, wav, tmp, j.Name, st.Name); err != nil {
		return err
	}
	if m.ID != 0 && strings.EqualFold(filepath.Ext(m.Path), ".mp3") {
		if err := a.Overwrite(m.StorageID, m.Path, tmp); err != nil {
			return err
		}
		if _, err := a.ImportFile(m.StorageID, m.Path); err != nil {
			return err
		}
		// What people wrote about the track stays, with a new name for the jingle too. The points they put on the old sound mean
		// nothing on this one.
		var was model.Jingle
		if a.DB.Limit(1).Find(&was, j.ID).RowsAffected > 0 && was.Name != j.Name {
			m.Title = j.Name
		}
		m.SongID = SongID(m.Artist, m.Title)
		m.CueIn, m.CueOut, m.StartNext, m.Vocals = nil, nil, nil, nil
		if err := a.DB.Model(&m).Select("title", "artist", "artists", "album", "genre", "year", "label", "composer", "isrc", "lyrics", "song_id", "cue_in", "cue_out", "start_next", "vocals").Updates(&m).Error; err != nil {
			return err
		}
		if err := a.SaveTags(&m, true); err != nil {
			return err
		}
	} else {
		d, err := a.Driver(st.MediaStorageID)
		if err != nil {
			return err
		}
		to, err := FreeName(d, storage.Clean(jingleDir+"/"+SafeName(j.Name)+".mp3"))
		if err != nil {
			return err
		}
		x, err := a.StoreUpload(st.MediaStorageID, to, tmp)
		if err != nil {
			return err
		}
		m = *x
		a.DB.Exec("DELETE FROM playlist_media pm USING playlist_folders f WHERE f.playlist_id = pm.playlist_id AND f.path = '' AND pm.from_folder AND pm.media_id = ?", m.ID) // not a song: see dropJingles
	}
	a.analyzeMedia(m.ID) // at once: on air it would end where the old one ended
	j.MediaID, j.Said = &m.ID, words
	a.storageChanged(m.StorageID)
	return nil
}

// ---------------------------------------------------------------- all together

// Making is how it is going, when the jingles of a station are made again together.
type Making struct {
	Going  bool            `json:"going"`
	Done   int             `json:"done"`
	Total  int             `json:"total"`
	Failed map[uint]string `json:"failed"` // by jingle: why
}

var making struct {
	sync.Mutex
	of map[uint]*Making
}

func MakingOf(station uint) Making {
	making.Lock()
	defer making.Unlock()
	if m := making.of[station]; m != nil {
		x := *m
		x.Failed = map[uint]string{}
		for k, v := range m.Failed {
			x.Failed[k] = v
		}
		return x
	}
	return Making{Failed: map[uint]string{}}
}

// ForgetFailed is for a jingle that was put right, or deleted.
func ForgetFailed(j *model.Jingle) {
	making.Lock()
	defer making.Unlock()
	if m := making.of[j.StationID]; m != nil {
		delete(m.Failed, j.ID)
	}
}

// Jingles lists those of a station, with what they would say now.
func (e *Engine) Jingles() []*model.Jingle {
	var l []*model.Jingle
	e.app.DB.Where("station_id = ?", e.id).Order("name, id").Find(&l)
	e.LookAt(l)
	return l
}

// LookAt says which ones have to be made again.
func (e *Engine) LookAt(l []*model.Jingle) {
	for _, j := range l {
		w, err := e.JingleWords(j)
		j.Words, j.Next = j.Said, ""
		if j.Old = err == nil && w != j.Said; j.Old {
			j.Next = w
		}
	}
}

// RemakeJingles makes again those that say something else by now, one after the other, in the background. It is one change: it can be
// put back with one button.
func (a *App) RemakeJingles(station uint, user *model.User) error {
	var todo []*model.Jingle
	for _, j := range a.Engine(station).Jingles() {
		if j.Old && j.MediaID != nil {
			todo = append(todo, j)
		}
	}
	making.Lock()
	defer making.Unlock()
	if making.of == nil {
		making.of = map[uint]*Making{}
	}
	if m := making.of[station]; m != nil && m.Going {
		return i18n.Err("the_jingles_are_already_being_made")
	}
	m := &Making{Going: true, Total: len(todo), Failed: map[uint]string{}}
	making.of[station] = m
	ctx, change := WithChange(a.ctx, "station:media")
	with := a.With(ctx)
	go func() {
		defer caught("jingles")
		for _, j := range todo {
			one, cancel := context.WithTimeout(ctx, 4*time.Minute)
			err := with.MakeJingle(one, j)
			cancel()
			if err == nil {
				err = with.DB.Model(j).Select("media_id", "said").Updates(j).Error
			}
			making.Lock()
			m.Done++
			if err != nil {
				slog.Warn("jingle not made again", "jingle", j.ID, "err", err)
				m.Failed[j.ID] = i18n.Pack(err)
			}
			making.Unlock()
		}
		making.Lock()
		m.Going = false
		making.Unlock()
		with.Closed(change, user, i18n.Note("the_jingles_were_made_again"), station)
		a.Bus.Publish(station, "media", nil, false)
	}()
	return nil
}
