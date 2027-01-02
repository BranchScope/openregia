package core

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The box of effects: sounds made by OpenRegia, which a station takes one by one. Nothing is written until somebody asks for it.

// EffectsDir holds those that were taken. They are files like the others, but "all the music" does not play them by itself.
const EffectsDir = "Effects"

// BoxName is what each one is called, in the order of audio.Box.
var BoxName = map[string]string{
	"applause": i18n.Key("box_applause"), "applause_short": i18n.Key("box_short_applause"), "ovation": i18n.Key("box_ovation"), "laughs": i18n.Key("box_laughs"), "chuckles": i18n.Key("box_chuckles"),
	"cheer": i18n.Key("box_cheer"), "aww": i18n.Key("box_aww"), "ooh": i18n.Key("box_ooh"), "boo": i18n.Key("box_boo"), "crickets": i18n.Key("box_crickets"),
	"ding": i18n.Key("box_ding"), "ding_dong": i18n.Key("box_ding_dong"), "chimes": i18n.Key("box_chimes"), "church_bell": i18n.Key("box_church_bell"), "school_bell": i18n.Key("box_school_bell"),
	"sleigh_bells": i18n.Key("box_sleigh_bells"), "gong": i18n.Key("box_gong"),
	"ta_da": i18n.Key("box_ta_da"), "rimshot": i18n.Key("box_rimshot"), "drum_roll": i18n.Key("box_drum_roll"), "sad_trombone": i18n.Key("box_sad_trombone"), "right": i18n.Key("box_right"), "wrong": i18n.Key("box_wrong"),
	"winner": i18n.Key("box_winner"), "suspense": i18n.Key("box_suspense"), "news_flash": i18n.Key("box_news_flash"), "sparkle": i18n.Key("box_sparkle"), "countdown": i18n.Key("box_countdown"),
	"whoosh": i18n.Key("box_whoosh"), "riser": i18n.Key("box_riser"), "boom": i18n.Key("box_boom"), "thunder": i18n.Key("box_thunder"), "boing": i18n.Key("box_boing"), "pop": i18n.Key("box_pop"),
	"slide_up": i18n.Key("box_slide_up"), "slide_down": i18n.Key("box_slide_down"), "referee": i18n.Key("box_referee"), "air_horn": i18n.Key("box_air_horn"), "cash": i18n.Key("box_cash"), "clock": i18n.Key("box_clock"),
	"heartbeat": i18n.Key("box_heartbeat"), "phone": i18n.Key("box_phone"), "scratch": i18n.Key("box_scratch"), "typewriter": i18n.Key("box_typewriter"),
	"bed_news": i18n.Key("box_bed_news"), "bed_calm": i18n.Key("box_bed_calm"), "bed_bright": i18n.Key("box_bed_bright"),
}

var boxing sync.Mutex // one at a time: each takes a second of a processor, once

// BoxFile is the sound on this disk, made now if it is the first time.
func (a *App) BoxFile(ctx context.Context, id string) (string, error) {
	if BoxName[id] == "" {
		return "", i18n.Err("this_sound_is_not_in_the_box")
	}
	to := a.Path("cache", "box", id+"-1.flac") // another number when it is made in another way
	boxing.Lock()
	defer boxing.Unlock()
	now := time.Now()
	if os.Chtimes(to, now, now) == nil {
		return to, nil
	}
	wav, flac := to+".wav", to+".new.flac"
	defer os.Remove(wav)
	defer os.Remove(flac)
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), audio.RenderBox(id, wav)); err != nil {
		return "", err
	}
	if b, err := audio.Command(ctx, "ffmpeg", "-v", "error", "-y", "-i", wav, "-c:a", "flac", flac).CombinedOutput(); err != nil {
		slog.Error("a sound of the box was not made", "sound", id, "error", err, "said", string(b))
		return "", err
	}
	return to, os.Rename(flac, to)
}

// BoxPath is where a sound of the box goes in the music of a station: the same in every language.
func BoxPath(id string) string { return EffectsDir + "/" + id + ".flac" }

// TakeFromBox puts a sound in the music of a station. Who has it already gets the same one.
func (a *App) TakeFromBox(ctx context.Context, st *model.Station, id string) (*model.Media, error) {
	src, err := a.BoxFile(ctx, id)
	if err != nil {
		return nil, err
	}
	name, dst := a.T(BoxName[id]), BoxPath(id)
	var m model.Media
	if a.DB.Where("storage_id = ? AND path = ?", st.MediaStorageID, dst).First(&m).Error == nil {
		return &m, nil
	}
	tmp := a.Path("tmp", Token(8)+".flac")
	defer os.Remove(tmp)
	if b, err := audio.Command(ctx, "ffmpeg", "-v", "error", "-y", "-i", src, "-c:a", "copy", "-metadata", "title="+name, "-metadata", "artist="+st.Name, tmp).CombinedOutput(); err != nil {
		slog.Error("a sound of the box was not copied", "sound", id, "error", err, "said", string(b))
		return nil, err
	}
	got, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return nil, err
	}
	zero := 0.0
	got.CueIn, got.CueOut = &zero, &got.Length // its silences are wanted
	return got, a.DB.Model(got).Select("CueIn", "CueOut").Updates(got).Error
}

// Boxed finds a sound in the list.
func Boxed(id string) *audio.Boxed {
	i := slices.IndexFunc(audio.Box, func(b audio.Boxed) bool { return b.ID == id })
	if i < 0 {
		return nil
	}
	return &audio.Box[i]
}

// standsApart says that a track is not music to be played by itself: the voices, the finished pieces of the editing desk, the effects.
func standsApart(p string) bool {
	return IsVoice(p) || strings.HasPrefix(p, ReelDir+"/") || strings.HasPrefix(p, EffectsDir+"/")
}
