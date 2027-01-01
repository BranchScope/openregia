package core

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The opening of an address: a sound whoever connects hears before the station. It goes out as it is, so it has to be in
// the format and at the quality of its address: the name of the file says which ones they are.

var introKind = regexp.MustCompile(`-(mp3|aac|aacplus)-\d+(-48000)?$`)

// HasIntro tells whether an address can have an opening. What is inside Ogg, and FLAC, has a beginning of its own that no
// other sound can come before.
func HasIntro(format string) bool { return format == "mp3" || format == "aac" || format == "aacplus" }

// IntroPath is where a new opening of an address goes.
func (a *App) IntroPath(m *model.Mount, hz stream.Hz) string {
	return a.introFiles(m) + "-" + Token(6) + introKindOf(m, hz)
}

func (a *App) introFiles(m *model.Mount) string {
	return a.Path("stations", utoa(m.StationID), "intro-"+utoa(m.ID))
}

// DropIntro takes away the openings an address had, in all their formats, apart from the one it has now.
func (a *App) DropIntro(m *model.Mount, now string) {
	l, _ := filepath.Glob(a.introFiles(m) + "-*")
	for _, f := range append(l, a.introFiles(m)) {
		if f != now {
			a.discardLocal(f)
		}
	}
}

// introFits tells whether the opening of an address, if it has one, can go out as it is.
func introFits(m model.Mount, hz stream.Hz) bool {
	return m.IntroPath == "" || !HasIntro(m.Format) || strings.HasSuffix(m.IntroPath, introKindOf(&m, hz))
}

func introKindOf(m *model.Mount, hz stream.Hz) string {
	return fmt.Sprintf("-%s-%d", m.Format, m.Bitrate) + atRate(hz)
}

// fitIntros makes again the openings of the addresses that changed format or quality. The ones they had stay, for when
// somebody goes back.
func (e *Engine) fitIntros(mounts []model.Mount, hz stream.Hz) {
	e.fitting.Lock()
	defer e.fitting.Unlock()
	done := false
	for _, m := range mounts {
		if introFits(m, hz) {
			continue
		}
		to := introKind.ReplaceAllString(m.IntroPath, "") + introKindOf(&m, hz)
		if _, err := os.Stat(to); err != nil {
			if err := audio.Convert(m.IntroPath, to+".tmp", m.Format, m.Bitrate, "-ar", hz.String()); err != nil {
				os.Remove(to + ".tmp")
				slog.Warn("the opening of an address was not made again", "station", e.id, "mount", m.Name, "err", err)
				continue
			}
			if err := os.Rename(to+".tmp", to); err != nil {
				continue
			}
		}
		e.app.DB.Model(&model.Mount{}).Where("id = ? AND intro_path = ?", m.ID, m.IntroPath).Update("intro_path", to)
		done = true
	}
	if done {
		e.Reload()
	}
}

// copyIntros gives the addresses of a copied station the openings of the original.
func (a *App) copyIntros(from, to uint) {
	var l []model.Mount
	a.DB.Where("station_id = ? AND intro_path <> ''", from).Find(&l)
	for _, o := range l {
		var m model.Mount
		if a.DB.Where("station_id = ? AND name = ?", to, o.Name).First(&m).Error != nil {
			continue
		}
		if f := a.introFiles(&m) + "-" + Token(6) + introKind.FindString(o.IntroPath); copyFile(o.IntroPath, f) {
			a.DB.Model(&m).Update("intro_path", f)
		}
	}
}
