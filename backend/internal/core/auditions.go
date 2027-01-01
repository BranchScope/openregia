package core

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The listening test. What leaves the server is a file of ten seconds, cut once: the track itself has no address on the public page.

const (
	AuditionSeconds = 10
	MaxAuditions    = 10                  // open together: more than that nobody hears
	auditionFew     = 10                  // votes: with less than this nothing is said
	auditionKept    = 30 * 24 * time.Hour // the single votes, after the test. The totals stay
)

// Verdict is what can be honestly said of some votes: few when there are too few of them, yes or no when most people would still
// say so if many others voted (95 times out of 100, as for the error of a poll), split otherwise.
func Verdict(yes, no int) string {
	n := float64(yes + no)
	if n < auditionFew {
		return "few"
	}
	const z = 1.96
	p := float64(yes) / n
	middle, error := p+z*z/2/n, z*math.Sqrt(p*(1-p)/n+z*z/4/n/n)
	switch low, high := (middle-error)/(1+z*z/n), (middle+error)/(1+z*z/n); {
	case low > 0.5:
		return "yes"
	case high < 0.5:
		return "no"
	}
	return "split"
}

// PassageOf suggests where the ten seconds begin: at the piece that people remember.
func (a *App) PassageOf(ctx context.Context, m *model.Media) float64 {
	from, err := a.HookOf(ctx, m, AuditionSeconds)
	if err != nil {
		slog.Warn("the refrain was not found", "file", m.Path, "err", err)
		return a.plainPassage(m)
	}
	return max(0, min(from, m.Length-AuditionSeconds))
}

// plainPassage needs no listening: where somebody starts to sing, when that is known, or a third of the way in.
func (a *App) plainPassage(m *model.Media) float64 {
	from := m.Length / 3
	if s := a.SingingOf(m); s.At != nil {
		from = *s.At
	}
	return math.Floor(max(0, min(from, m.Length-AuditionSeconds)))
}

var cutting sync.Mutex // one at a time

func (a *App) auditionFile(clip string) string { return a.Path("auditions", clip+".mp3") }

// AuditionClip is the file with the ten seconds. It is made the first time, and again on a server that comes from a copy.
func (a *App) AuditionClip(ctx context.Context, x *model.Audition) (string, error) {
	to := a.auditionFile(x.Clip)
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	cutting.Lock()
	defer cutting.Unlock()
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	var m model.Media
	if err := a.DB.First(&m, x.MediaID).Error; err != nil {
		return "", err
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return "", err
	}
	src, err := d.Local(m.Path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	gain := 0.0
	if m.Loudness != nil {
		gain = max(-24, min(-16-*m.Loudness, 12))
	}
	tmp := to + "." + Token(4) + ".mp3"
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := audio.Passage(ctx, src, tmp, x.Start, AuditionSeconds, gain); err != nil {
		slog.Warn("no passage for the listening test", "file", m.Path, "err", err)
		return "", i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	return to, os.Rename(tmp, to)
}

// seekRefrains gives a better passage to the tests that were there before PassageOf listened to the tracks, where nobody chose it.
func (a *App) seekRefrains() {
	var l []model.Audition
	a.DB.Preload("Media").Where("open AND NOT sought").Find(&l)
	for _, x := range l {
		if x.Media == nil {
			continue
		}
		was := x.Clip
		if x.Start == a.plainPassage(x.Media) {
			start := x.Start
			x.Start, x.Clip = a.PassageOf(audio.Behind(context.Background()), x.Media), Token(12)
			if _, err := a.AuditionClip(context.Background(), &x); err != nil {
				x.Start, x.Clip = start, was
			}
		}
		a.DB.Model(&x).Where("clip = ?", was).Updates(map[string]any{"start": x.Start, "clip": x.Clip, "sought": true})
	}
}

// PublicAudition is a track of the test, as the public page knows it: nothing that leads to the whole of it, and no count of votes.
type PublicAudition struct {
	ID     uint   `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Art    string `json:"art"`
	Clip   string `json:"clip"`
}

// Auditions are those that the public page shows now.
func (e *Engine) Auditions() []PublicAudition {
	st := e.st.Load()
	if !st.Audition.Enabled {
		return nil
	}
	var l []model.Audition
	e.app.DB.Preload("Media").Where("station_id = ? AND open", e.id).Order("id").Limit(MaxAuditions).Find(&l)
	out := []PublicAudition{}
	for _, x := range l {
		if x.Media != nil {
			base := "/api/public/" + st.ShortName
			out = append(out, PublicAudition{x.ID, trackTitle(x.Media), x.Media.Artist, fmt.Sprintf("%s/art/%s?v=%d", base, x.Media.UniqueID, x.Media.ArtAt), base + "/auditions/" + x.Clip})
		}
	}
	return out
}

func trackTitle(m *model.Media) string {
	if m.Title != "" {
		return m.Title
	}
	return strings.TrimSuffix(filepath.Base(m.Path), filepath.Ext(m.Path))
}

// VoteAudition keeps the vote of somebody: a second one takes the place of the first.
func (e *Engine) VoteAudition(id uint, who string, likes bool) error {
	var x model.Audition
	if !e.st.Load().Audition.Enabled || e.app.DB.Where("station_id = ? AND open", e.id).Limit(1).Find(&x, id).RowsAffected == 0 {
		return i18n.Err("this_listening_test_is_over")
	}
	return e.app.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "audition_id"}, {Name: "ip_hash"}}, DoUpdates: clause.AssignmentColumns([]string{"likes"})}).
		Create(&model.AuditionVote{AuditionID: x.ID, IPHash: who, Likes: likes, CreatedAt: time.Now()}).Error
}

// CountAuditions puts the votes of the tests that are open. Those that are over keep the ones they had.
func (a *App) CountAuditions(l []*model.Audition) {
	ids := []uint{0}
	for _, x := range l {
		if x.Open {
			ids = append(ids, x.ID)
		}
	}
	var n []struct {
		AuditionID uint
		Yes, No    int
	}
	a.DB.Raw(`SELECT audition_id, count(*) FILTER (WHERE likes) yes, count(*) FILTER (WHERE NOT likes) no FROM audition_votes WHERE audition_id IN ? GROUP BY 1`, ids).Scan(&n)
	for _, x := range l {
		for _, c := range n {
			if c.AuditionID == x.ID {
				x.Yes, x.No = c.Yes, c.No
			}
		}
		x.Verdict = Verdict(x.Yes, x.No)
	}
}

// CloseAudition ends a test, with what the station decided, if it did.
func (a *App) CloseAudition(x *model.Audition, choice string) error {
	if x.Open {
		a.CountAuditions([]*model.Audition{x})
		now := time.Now()
		x.Open, x.ClosedAt = false, &now
	}
	x.Choice = choice
	return a.DB.Model(x).Select("open", "closed_at", "choice", "yes", "no").Updates(x).Error
}

// tendAuditions forgets the single votes some time after a test, and the passages that belong to nobody.
func (a *App) tendAuditions() {
	files, _ := os.ReadDir(a.Path("auditions"))
	if len(files) == 0 { // never used
		return
	}
	a.DB.Exec("DELETE FROM audition_votes WHERE audition_id IN (SELECT id FROM auditions WHERE NOT open AND closed_at < ?)", time.Now().Add(-auditionKept))
	var clips []string
	if a.DB.Model(&model.Audition{}).Pluck("clip", &clips).Error != nil {
		return
	}
	known := map[string]bool{}
	for _, c := range clips {
		known[c+".mp3"] = true
	}
	for _, f := range files {
		if i, err := f.Info(); err == nil && !known[f.Name()] && time.Since(i.ModTime()) > time.Hour {
			os.Remove(a.Path("auditions", f.Name()))
		}
	}
}
