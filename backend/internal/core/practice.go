package core

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math"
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

// The practice studio. A new DJ uses the desk of the real one, and the sound stays in their browser: nothing here knows the audio
// engine. What arrives at the end is a recording to hear again, and the voice alone, which is only measured.

const (
	PracticeDays = 30            // then it is deleted
	PracticeMost = 2 * time.Hour // of one practice
	PracticeKept = 30            // of one person
)

const (
	voiceLow     = -27.0 // dBFS, of somebody who talks
	voiceLoud    = -12.0
	voiceGood    = -19.0
	overMusic    = 4.0 // dB that the voice needs over what plays under it
	deadAir      = -55.0
	deadSeconds  = 2.5
	tailSeconds  = 30.0 // the end of a track is made to be talked over
	justSeconds  = 3.0
	practiceRate = 10 // measures per second
)

type sungTrack struct {
	model.PracticeTrack
	Length float64  // of the track
	Sings  *float64 // none: nobody sings, or nobody knows
}

func (a *App) practiceFile(id uint, what string) string { return a.Path("practice", utoa(id)+what) }

// PracticePath is what people hear again.
func (a *App) PracticePath(id uint) string { return a.practiceFile(id, ".mp3") }

// AddPractice takes what a browser recorded: everything together, and the voice alone. It is measured later, one at a time.
func (a *App) AddPractice(p *model.Practice, sound, voice string) error {
	if err := os.MkdirAll(a.Path("practice"), 0o755); err != nil {
		return err
	}
	for _, f := range []string{sound, voice} {
		if i, err := audio.Probe(f); err != nil {
			return i18n.Err("the_recording_cant_be_read")
		} else if i.Duration > PracticeMost.Seconds()+60 {
			return i18n.Err("a_practice_lasts_two_hours_at_most")
		} else if f == sound {
			p.Length = math.Round(i.Duration*10) / 10
		}
	}
	p.State = "measuring"
	if err := a.DB.Create(p).Error; err != nil {
		return err
	}
	if err := errors.Join(os.Rename(sound, a.practiceFile(p.ID, ".sound")), os.Rename(voice, a.practiceFile(p.ID, ".voice"))); err != nil {
		a.DropPractice(p)
		return err
	}
	go a.measurePractices()
	return nil
}

var measuringPractice sync.Mutex

// measurePractices does those that wait, and those that a restart interrupted.
func (a *App) measurePractices() {
	defer caught("practice")
	measuringPractice.Lock()
	defer measuringPractice.Unlock()
	for a.ctx.Err() == nil {
		var p model.Practice
		if a.DB.Where("state = 'measuring'").Order("id").Limit(1).Find(&p).RowsAffected == 0 {
			return
		}
		err := a.measurePractice(&p)
		if a.ctx.Err() != nil {
			return
		}
		p.State = "ready"
		if err != nil {
			slog.Warn("a practice could not be measured", "practice", p.ID, "error", err)
			p.State = "failed"
		}
		if a.DB.Model(&p).Select("State", "Length", "Report").Updates(&p).RowsAffected == 0 { // deleted in the meantime
			a.DropPractice(&p)
		}
		_ = os.Remove(a.practiceFile(p.ID, ".sound"))
		_ = os.Remove(a.practiceFile(p.ID, ".voice"))
		a.Bus.Publish(p.StationID, "practice", map[string]uint{"id": p.ID}, false)
	}
}

func (a *App) measurePractice(p *model.Practice) error {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	sound := a.practiceFile(p.ID, ".sound")
	if err := audio.Convert(sound, a.PracticePath(p.ID), "mp3", 128); err != nil {
		return err
	}
	mix, err := audio.Loud(ctx, sound)
	if err != nil {
		return err
	}
	voice, err := audio.Loud(ctx, a.practiceFile(p.ID, ".voice"))
	if err != nil {
		return err
	}
	r := StudyPractice(mix, voice, a.sungTracks(p))
	p.Report = &r
	return nil
}

// sungTracks adds to what played where the singing starts.
func (a *App) sungTracks(p *model.Practice) []sungTrack {
	var st model.Station
	var ms []model.Media
	ids, out := []uint{}, []sungTrack{}
	for _, t := range p.Tracks {
		ids = append(ids, t.MediaID)
	}
	if a.DB.First(&st, p.StationID).Error != nil {
		return nil
	}
	a.DB.Where("id IN ? AND storage_id = ?", ids, st.MediaStorageID).Find(&ms)
	known := a.SingingOfAll(ms)
	for _, t := range p.Tracks {
		x := sungTrack{PracticeTrack: t}
		if i := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == t.MediaID }); i >= 0 {
			x.Length, x.Sings = ms[i].Length, known[i].At
			if known[i].From == "" {
				x.Length = 0 // nobody knows
			}
		}
		out = append(out, x)
	}
	return out
}

// stretch is a piece of the practice where somebody talks, in measures.
type stretch struct{ from, to int }

// StudyPractice compares everything that was heard with the voice alone. Both are measured audio.Loudness times a second, and both
// recordings begin together.
func StudyPractice(mix, voice []float32, tracks []sungTrack) model.PracticeReport {
	all, said := slower(mix), slower(voice)
	n := len(all)
	said = append(said, make([]float64, max(0, n-len(said)))...)[:n]
	rest := make([]float64, n)
	for i := range rest {
		rest[i] = math.Sqrt(max(0, all[i]*all[i]-said[i]*said[i]))
	}
	r := model.PracticeReport{Voices: picture(said), Music: picture(rest), Points: []model.PracticePoint{}}
	add := func(kind string, from, long, db float64, title string) {
		r.Points = append(r.Points, model.PracticePoint{Kind: kind, At: tenth(from), For: tenth(long), DB: tenth(db), Title: title})
	}
	gate := talkGate(said)
	talks := talkStretches(said, gate)
	var power, count float64
	for _, t := range talks {
		var own, under, heard float64
		for i := t.from; i < t.to; i++ {
			if said[i] > gate {
				own, under, heard = own+said[i]*said[i], under+rest[i]*rest[i], heard+1
			}
		}
		power, count = power+own, count+heard
		level, music := decibels(math.Sqrt(own/heard)), decibels(math.Sqrt(under/heard))
		switch at, long := seconds(t.from), seconds(t.to-t.from); {
		case level < voiceLow:
			add("low", at, long, voiceGood-level, "")
		case level > voiceLoud:
			add("loud", at, long, level-voiceGood, "")
		case level-music < overMusic:
			add("covered", at, long, level-music, "")
		}
	}
	r.Talk = tenth(count / practiceRate)
	if count > 0 {
		r.Voice = tenth(decibels(math.Sqrt(power / count)))
	}
	unknown := map[uint]bool{}
	for _, t := range tracks {
		if t.Sings == nil {
			if t.Length == 0 {
				unknown[t.MediaID] = true
			}
			continue
		}
		sings := max(t.From, t.From+*t.Sings-t.At)
		until := min(t.To, t.From+t.Length-t.At-tailSeconds)
		began := *t.Sings >= t.At // the beginning of the singing was heard
		for _, x := range talks {
			over, first := 0, -1
			for i := max(x.from, int(sings*practiceRate)+2); i < min(x.to, int(until*practiceRate)); i++ {
				if said[i] > gate {
					over++
					if first < 0 {
						first = i
					}
				}
			}
			end := seconds(x.to)
			switch {
			case seconds(over) >= 0.5:
				add("sung", seconds(first), seconds(over), 0, t.Title)
			case began && seconds(x.from) >= t.From-10 && end > t.From && end <= sings+0.5 && sings-end <= justSeconds && sings < t.To:
				add("just", seconds(x.from), max(0, sings-end), 0, t.Title)
			}
		}
	}
	r.Unknown = len(unknown)
	r.Points = append(r.Points, silences(all)...)
	slices.SortStableFunc(r.Points, func(x, y model.PracticePoint) int { return int(math.Round((x.At - y.At) * 10)) })
	return r
}

func seconds(measures int) float64 { return float64(measures) / practiceRate }
func tenth(v float64) float64      { return math.Round(v*10) / 10 }
func decibels(v float64) float64   { return 20 * math.Log10(max(v, 1)/32768) }

// slower turns the measures of audio.Loud into practiceRate a second.
func slower(l []float32) []float64 {
	const per = audio.Loudness / practiceRate
	out := make([]float64, 0, len(l)/per+1)
	for p := range slices.Chunk(l, per) {
		e := 0.0
		for _, v := range p {
			e += float64(v) * float64(v)
		}
		out = append(out, math.Sqrt(e/float64(len(p))))
	}
	return out
}

// talkGate is how loud the microphone has to be to say that somebody talks: 10 dB over its own noise, which is heard in the pauses.
func talkGate(said []float64) float64 {
	on := slices.DeleteFunc(slices.Clone(said), func(v float64) bool { return decibels(v) < -75 }) // the microphone was closed
	if len(on) == 0 {
		return math.Inf(1)
	}
	slices.Sort(on)
	noise := decibels(on[len(on)/10])
	if noise > voiceLow-10 { // never a pause
		noise = -55
	}
	return math.Pow(10, min(max(noise+10, -55), -40)/20) * 32768
}

// talkStretches joins what is said without long pauses. A cough is not talking.
func talkStretches(said []float64, gate float64) (out []stretch) {
	for i, v := range said {
		if v <= gate {
			continue
		}
		if k := len(out) - 1; k >= 0 && i-out[k].to <= practiceRate {
			out[k].to = i + 1
		} else {
			out = append(out, stretch{i, i + 1})
		}
	}
	return slices.DeleteFunc(out, func(x stretch) bool { return x.to-x.from < practiceRate/2 })
}

// silences are those between the first sound and the last one.
func silences(all []float64) (out []model.PracticePoint) {
	last := -1
	for i, v := range all {
		if decibels(v) < deadAir {
			continue
		}
		if long := seconds(i - last - 1); last >= 0 && long >= deadSeconds {
			out = append(out, model.PracticePoint{Kind: "silence", At: seconds(last + 1), For: tenth(long)})
		}
		last = i
	}
	return
}

// picture keeps the loudest measure of each of up to 600 pieces, from -60 dB (0) to full scale (100).
func picture(l []float64) []int {
	out := []int{}
	for p := range slices.Chunk(l, max(1, (len(l)+599)/600)) {
		out = append(out, int(math.Round(max(0, decibels(slices.Max(p))+60)/60*100)))
	}
	return out
}

// DropPractice deletes a practice with its recording, for good: it is the voice of a person.
func (a *App) DropPractice(p *model.Practice) {
	a.DB.Delete(&model.Practice{}, p.ID)
	for _, x := range []string{".mp3", ".sound", ".voice"} {
		_ = os.Remove(a.practiceFile(p.ID, x))
	}
}

// DropPractices does it for all those of a person or of a station.
func (a *App) DropPractices(where string, v any) {
	var l []model.Practice
	a.DB.Select("id").Where(where, v).Find(&l)
	for i := range l {
		a.DropPractice(&l[i])
	}
}

// tendPractices deletes the old ones, and the recordings left without a row.
func (a *App) tendPractices() {
	a.DropPractices("created_at < ?", time.Now().AddDate(0, 0, -PracticeDays))
	files, err := os.ReadDir(a.Path("practice"))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	for _, f := range files {
		var n int64
		id := strings.TrimSuffix(f.Name(), filepath.Ext(f.Name()))
		if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour && a.DB.Model(&model.Practice{}).Where("id = ?", id).Count(&n).Error == nil && n == 0 {
			_ = os.Remove(a.Path("practice", f.Name()))
		}
	}
}
