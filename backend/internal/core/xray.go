package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"slices"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/xray"
)

// The X-ray of the files: each track is decoded once, in the background, to find those with something wrong. What else has to be
// known about it (the volume, the fingerprint for the doubles, the waveform) is found out in the same pass.

const (
	XrayOnce   = "once"   // the tracks there are now
	XrayAlways = "always" // and those that will arrive
	waves      = 1600     // points of a waveform
)

// Xray is how the search is going.
type Xray struct {
	Mode    string  `json:"mode"`
	Done    int64   `json:"done"`
	Total   int64   `json:"total"`
	Left    float64 `json:"left"`    // seconds. 0: nobody knows yet
	Waiting bool    `json:"waiting"` // the processor has more urgent things to do
}

type ray struct {
	since   time.Time
	done    int64
	waiting bool
}

var raying syncState

var errLater = errors.New("the processor is needed elsewhere")

func (a *App) XrayOf(storage uint) Xray {
	var l model.StorageLocation
	a.DB.Select("id", "xray").First(&l, storage)
	x := Xray{Mode: l.Xray}
	a.DB.Model(&model.Media{}).Where(huntable, storage).Count(&x.Total)
	a.DB.Model(&model.Media{}).Where(huntable, storage).Where("id IN (SELECT media_id FROM media_xrays)").Count(&x.Done)
	raying.mu.Lock()
	defer raying.mu.Unlock()
	if r := a.rays[storage]; r != nil {
		if x.Waiting = r.waiting; x.Done > r.done && !r.since.IsZero() {
			x.Left = time.Since(r.since).Seconds() / float64(x.Done-r.done) * float64(x.Total-x.Done)
		}
	}
	return x
}

// SetXray turns the search on or off. It returns at once.
func (a *App) SetXray(storage uint, mode string) error {
	if err := a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Update("xray", mode).Error; err != nil || mode == "" {
		return err
	}
	go a.Jobs.app.takeXrays(storage) // not part of what the person did: there is nothing to put back
	return nil
}

func (a *App) resumeXrays() {
	defer caught("xray")
	var ids []uint
	a.DB.Model(&model.StorageLocation{}).Where("xray <> ''").Order("id").Pluck("id", &ids)
	for _, id := range ids {
		a.takeXrays(id)
	}
}

func (a *App) takeXrays(storage uint) {
	defer caught("xray")
	if !raying.lock(storage) {
		return
	}
	defer raying.unlock(storage)
	r := &ray{}
	raying.mu.Lock()
	if a.rays == nil {
		a.rays = map[uint]*ray{}
	}
	a.rays[storage] = r
	raying.mu.Unlock()
	defer func() { raying.mu.Lock(); delete(a.rays, storage); raying.mu.Unlock() }()
	mode := ""
	wanted := func() bool {
		mode = ""
		a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Pluck("xray", &mode)
		return mode != "" && a.ctx.Err() == nil
	}
	set := func(f func()) { raying.mu.Lock(); f(); raying.mu.Unlock() }
	for last := uint(0); wanted(); {
		var ms []model.Media
		if err := a.DB.Omit("lyrics").Where(huntable, storage).Where("id > ? AND NOT EXISTS (SELECT 1 FROM media_xrays x WHERE x.media_id = media.id)", last).Order("id").Limit(100).Find(&ms).Error; err != nil {
			return
		}
		if len(ms) == 0 {
			break
		}
		if r.since.IsZero() {
			x := a.XrayOf(storage)
			set(func() { r.since, r.done = time.Now(), x.Done })
		}
		for i := 0; i < len(ms); {
			for since := time.Now(); !a.calm(); {
				set(func() { r.waiting = true })
				select {
				case <-time.After(5 * time.Second):
				case <-a.ctx.Done():
				}
				if !wanted() {
					return
				}
				if a.calm() {
					set(func() { r.waiting, r.since = false, r.since.Add(time.Since(since)) }) // the wait says nothing about how long it takes
				}
			}
			err := a.xrayOne(&ms[i])
			if errors.Is(err, errLater) {
				continue
			}
			if err != nil { // the storage does not answer: it is for another time
				if a.ctx.Err() == nil {
					slog.Warn("x-rays", "file", ms[i].Path, "err", err)
				}
				return
			}
			last = ms[i].ID
			if i++; i%10 == 0 && !wanted() {
				return
			}
		}
		for _, s := range a.storageStations(storage) {
			a.Bus.Publish(s, "media", nil, false)
		}
	}
	if mode == XrayOnce && a.ctx.Err() == nil {
		a.DB.Model(&model.StorageLocation{}).Where("id = ? AND xray = ?", storage, XrayOnce).Update("xray", "")
	}
}

// xrayOne stops halfway when the processor is needed for something else.
func (a *App) xrayOne(m *model.Media) error {
	ctx, stop := context.WithCancelCause(a.ctx)
	defer stop(nil)
	go func() {
		t := time.NewTicker(vitalEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !a.calm() {
					stop(errLater)
				}
			}
		}
	}()
	start := time.Now()
	_, err := a.XrayNow(ctx, m)
	if errors.Is(context.Cause(ctx), errLater) {
		return errLater
	}
	if d, e := a.Driver(m.StorageID); e == nil && !d.IsLocal() {
		time.Sleep(time.Since(start) / 2)
	}
	return err
}

// XrayNow looks at one track.
func (a *App) XrayNow(ctx context.Context, m *model.Media) (*model.MediaXray, error) {
	a.measuring.Lock() // one at a time in the whole server, together with the tempo and the doubles
	defer a.measuring.Unlock()
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return nil, err
	}
	p, err := d.Local(m.Path)
	if err != nil {
		if _, e := d.Stat(m.Path); errors.Is(e, fs.ErrNotExist) { // the next scan of the library finds out
			return nil, nil
		}
		return nil, err
	}
	a = a.Jobs.app
	if _, err := a.examine(ctx, m, p, false); err != nil {
		return nil, err
	}
	var x model.MediaXray
	return &x, a.DB.First(&x, m.ID).Error
}

// wantsXray tells whether somebody asked for the X-rays of these files, and this one has none yet.
func (a *App) wantsXray(m *model.Media) bool {
	var n int64
	a.DB.Raw("SELECT count(*) FROM storage_locations WHERE id = ? AND xray <> '' AND NOT EXISTS (SELECT 1 FROM media_xrays WHERE media_id = ?)", m.StorageID, m.ID).Scan(&n)
	return n > 0 && !IsVoice(m.Path)
}

// examine decodes a track once, for everything that is still missing. Without an error, its X-ray is written.
func (a *App) examine(ctx context.Context, m *model.Media, p string, analysis bool) (*audio.Examined, error) {
	w := audio.Wish{Analysis: analysis}
	var hunted int64
	a.DB.Raw("SELECT count(*) FROM storage_locations WHERE id = ? AND doubles <> '' AND NOT EXISTS (SELECT 1 FROM media_sounds WHERE media_id = ?)", m.StorageID, m.ID).Scan(&hunted)
	w.Print = hunted > 0 && (analysis || m.Analyzed) && !IsVoice(m.Path)
	if _, err := os.Stat(a.waveformPath(m)); err != nil {
		w.Points = waves
	}
	x, err := audio.Examine(a.aside(ctx), p, m.Length, w)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Info("x-ray", "file", m.Path, "err", err)
		x = &audio.Examined{Format: &audio.Format{}, Faults: []xray.Fault{{Kind: xray.Broken}}}
	}
	r := model.MediaXray{MediaID: m.ID, Faults: x.Faults, Codec: x.Format.Codec, Kbps: x.Format.Kbps, Lossless: x.Format.Lossless, LookedAt: time.Now()}
	for _, f := range x.Faults {
		if n := slices.Index(xray.Kinds, f.Kind) + 1; r.Worst == 0 || n < r.Worst {
			r.Worst = n
		}
	}
	if e := a.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "media_id"}}, DoUpdates: clause.AssignmentColumns([]string{"faults", "worst", "codec", "kbps", "lossless", "looked_at"})}).Create(&r).Error; e != nil {
		return nil, e
	}
	if len(x.Wave) > 0 {
		b, _ := json.Marshal(x.Wave)
		_ = os.WriteFile(a.waveformPath(m), b, 0o644)
	}
	if w.Print && err == nil {
		if x.Analysis != nil {
			m.AutoCueIn, m.AutoCueOut = &x.Analysis.CueIn, &x.Analysis.CueOut
		}
		if e := a.keepSound(m, x.Print, x.Format, x.Top, nil); e != nil {
			return nil, e
		}
	}
	return x, nil
}

// Rayed is a track with what was found in it.
type Rayed struct {
	model.Media
	Xray model.MediaXray `gorm:"-" json:"xray"`
	Play *[2]float64     `gorm:"-" json:"play"` // what is left of it without the silence in the middle
}

// Rayed lists the tracks with something wrong, the worst first.
func (a *App) Rayed(storage uint, kind string, asIs bool, offset, limit int) (list []Rayed, total int64, err error) {
	list = []Rayed{}
	q := a.DB.Table("media_xrays x").Joins("JOIN media m ON m.id = x.media_id").Where("m.storage_id = ? AND x.worst > 0 AND x.as_is = ?", storage, asIs)
	if kind != "" {
		b, _ := json.Marshal([]map[string]string{{"kind": kind}})
		q = q.Where("x.faults @> ?::jsonb", string(b))
	}
	if err = q.Count(&total).Error; err != nil {
		return
	}
	var xs []model.MediaXray
	if err = q.Select("x.*").Order("x.worst, lower(m.artist), lower(m.title), m.id").Offset(offset).Limit(limit).Scan(&xs).Error; err != nil || len(xs) == 0 {
		return
	}
	ids := make([]uint, len(xs))
	for i, x := range xs {
		ids[i] = x.MediaID
	}
	var ms []model.Media
	if err = a.DB.Omit("lyrics").Where("id IN ?", ids).Find(&ms).Error; err != nil {
		return
	}
	for _, x := range xs {
		if i := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == x.MediaID }); i >= 0 {
			list = append(list, Rayed{Media: ms[i], Xray: x, Play: Longest(&ms[i], x.Faults)})
		}
	}
	return
}

// RayCounts says how many tracks have each fault. The ones left as they are go under "as_is".
func (a *App) RayCounts(storage uint) map[string]int64 {
	out := map[string]int64{}
	var rows []struct {
		Kind string
		N    int64
	}
	a.DB.Raw(`SELECT f->>'kind' AS kind, count(DISTINCT x.media_id) AS n FROM media_xrays x JOIN media m ON m.id = x.media_id, jsonb_array_elements(x.faults) f
		WHERE m.storage_id = ? AND x.worst > 0 AND NOT x.as_is GROUP BY 1 UNION ALL
		SELECT CASE WHEN x.as_is THEN 'as_is' ELSE 'all' END, count(*) FROM media_xrays x JOIN media m ON m.id = x.media_id WHERE m.storage_id = ? AND x.worst > 0 GROUP BY x.as_is`, storage, storage).Scan(&rows)
	for _, r := range rows {
		out[r.Kind] = r.N
	}
	return out
}

// LeaveAsIs remembers that some tracks are fine like that, or that they are not after all.
func (a *App) LeaveAsIs(storage uint, ids []uint, asIs bool) (int64, error) {
	r := a.DB.Model(&model.MediaXray{}).Where("media_id IN ? AND media_id IN (SELECT id FROM media WHERE storage_id = ?)", ids, storage).Update("as_is", asIs)
	return r.RowsAffected, r.Error
}

const (
	breath = 0.4 // seconds of silence that stay at the ends of the music
	softly = 4.0 // seconds of fade for a track that ends all of a sudden
)

// Longest is the longest piece of music between the silences, and nil when there are none.
func Longest(m *model.Media, faults []xray.Fault) *[2]float64 {
	from, to := cues(m, model.BroadcastConfig{AutoCue: true})
	best, at, split := [2]float64{}, from, false
	for _, f := range append(slices.Clone(faults), xray.Fault{Kind: xray.Silence, At: to, To: to}) {
		if f.Kind != xray.Silence || f.At > to || f.To <= at && f.At < to {
			continue
		}
		split = split || f.To > f.At
		if f.At-at > best[1]-best[0] {
			best = [2]float64{at, f.At}
		}
		at = f.To
	}
	if !split || best[1] <= best[0] {
		return nil
	}
	if best[0] > from {
		best[0] = max(from, best[0]-breath)
	}
	if best[1] < to {
		best[1] = min(to, best[1]+breath)
	}
	if best[0] == from && best[1] == to { // it was already done
		return nil
	}
	return &[2]float64{math.Round(best[0]*100) / 100, math.Round(best[1]*100) / 100}
}

// Mend does what can be done without touching the file: the points where a track begins and ends, or a fade.
func (a *App) Mend(m *model.Media, kind string) error {
	var x model.MediaXray
	if a.DB.Limit(1).Find(&x, m.ID).RowsAffected == 0 || !slices.ContainsFunc(x.Faults, func(f xray.Fault) bool { return f.Kind == kind }) {
		return errListChanged
	}
	set := map[string]any{}
	switch kind {
	case xray.Silence:
		p := Longest(m, x.Faults)
		if p == nil {
			return errListChanged
		}
		if m.CueIn = &p[0]; p[0] == 0 {
			m.CueIn = nil
		}
		m.CueOut = &p[1]
		if m.StartNext != nil && (*m.StartNext > p[1] || *m.StartNext < p[0]) {
			m.StartNext = nil
		}
		set["cue_in"], set["cue_out"], set["start_next"] = m.CueIn, m.CueOut, m.StartNext
	case xray.Abrupt:
		v := cmp.Or(deref(m.FadeOut), softly)
		m.FadeOut, set["fade_out"] = &v, v
	default:
		return i18n.Err("this_cannot_be_put_right")
	}
	if err := a.DB.Model(m).Updates(set).Error; err != nil || len(x.Faults) > 1 {
		return err
	}
	return a.DB.Model(&x).Update("as_is", true).Error // nothing else is wrong with it
}
