package core

import (
	"log/slog"
	"math"
	"slices"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Mixing like a DJ: the next track has a similar tempo and a key that goes well, and starts on the beat of the one before.
// Nothing is stretched: the sound stays the one of the files.

const (
	sameTempo = 0.04 // two tracks whose tempo differs by more are not put together
	maxDrift  = 0.05 // seconds the beats may move apart by the end of the overlap
)

// tempoGap is how different two tempos are. Twice as fast is the same beat.
func tempoGap(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 1
	}
	g := 1.0
	for _, k := range []float64{0.5, 1, 2} {
		g = min(g, math.Abs(a*k-b)/b)
	}
	return g
}

// goesWith picks the track that goes best after the last one, among the first of the list that may play now.
func (p *planner) goesWith(list []plItem, good func(plItem) bool) (plItem, bool) {
	i := slices.IndexFunc(p.recent, func(h played) bool { return !h.Jingle })
	if i < 0 || p.recent[i].BPM == 0 {
		return plItem{}, false
	}
	last := p.recent[i]
	var best plItem
	least := math.Inf(1)
	seen := 0
	for _, it := range list {
		if it.BPM == 0 || !good(it) {
			continue
		}
		if seen++; seen > 60 {
			break
		}
		gap := tempoGap(last.BPM, it.BPM)
		cost := gap*100 + []float64{0, 0.3, 2}[audio.Near(last.Key, it.Key)] + float64(seen)*0.03 // the order still counts: it keeps things varied
		if gap > sameTempo {
			cost += 20
		}
		if cost < least {
			best, least = it, cost
		}
	}
	return best, best.MediaID != 0
}

func mixNote(it plItem) string {
	return i18n.Note("goes_well_after_the_track_before", "bpm", int(it.BPM+0.5), "key", it.Key)
}

// rememberTempo adds the tempo to the latest plays, for the playlists that mix.
func (e *Engine) rememberTempo(p *planner) {
	songs := []string{}
	for _, h := range p.recent[:min(len(p.recent), 12)] {
		if !h.Jingle && h.SongID != "" {
			songs = append(songs, h.SongID)
		}
	}
	var ms []model.Media
	e.app.DB.Select("song_id", "bpm", "music_key").Where("storage_id = ? AND song_id IN ? AND bpm > 0", e.st.Load().MediaStorageID, append(songs, "")).Find(&ms)
	for i := range p.recent[:min(len(p.recent), 12)] {
		for _, m := range ms {
			if m.SongID == p.recent[i].SongID {
				p.recent[i].BPM, p.recent[i].Key = m.BPM, m.Key
			}
		}
	}
}

// mixPlan is how a track leaves room for another.
type mixPlan struct {
	next  uint    // the track that follows
	out   float64 // where the first one ends
	long  float64 // how long they play together
	start float64 // where the second one starts
}

// planMix puts the beginning of b on a beat of a. ok is false when their beats do not go together.
func planMix(a, b *model.Media, aIn, aOut, bIn, bOut float64) (p mixPlan, ok bool) {
	x, y := a.Beats, b.Beats
	if !x.Steady || !y.Steady || x.OutPeriod <= 0 || y.InPeriod <= 0 || tempoGap(1/x.OutPeriod, 1/y.InPeriod) > sameTempo {
		return p, false
	}
	pb := y.InPeriod
	for pb < x.OutPeriod/1.4 {
		pb *= 2
	}
	for pb > x.OutPeriod*1.4 {
		pb /= 2
	}
	end := min(aOut, x.OutEnd)
	drift := math.Abs(pb - x.OutPeriod)
	for _, n := range []float64{32, 16, 8, 4} {
		long := n * x.OutPeriod
		if long > 15 || long < 1.5 || n*drift > maxDrift || long > (aOut-aIn)/4 || long > (bOut-bIn)/4 {
			continue
		}
		at := x.Out + math.Floor((end-long-x.Out)/x.OutPeriod)*x.OutPeriod
		if at <= aIn || at+long > aOut+0.05 || y.In < bIn-0.05 {
			continue
		}
		return mixPlan{next: b.ID, out: at + long, long: long, start: y.In}, true
	}
	return p, false
}

// mixFor tells where a track of a playlist that mixes starts and ends, how long it plays together with the next one, and
// with the one before. Call it with e.mu held.
func (e *Engine) mixFor(q *model.QueueItem, m *model.Media, in, out float64) (start, end, long, after float64) {
	start, end = in, out
	if e.overlap(false) == 0 { // whoever turned the crossfades off wants none
		return
	}
	if e.mixes == nil || len(e.mixes) > 50 {
		e.mixes = map[uint]mixPlan{}
	}
	rows := e.rows()
	i := slices.IndexFunc(rows, func(r model.QueueItem) bool { return r.ID == q.ID })
	if i > 0 { // the one before is already on its way
		if p, ok := e.mixes[rows[i-1].ID]; ok && p.next == m.ID && rows[i-1].Sent {
			start, after = p.start, p.long
		}
	} else if i == 0 && e.now != nil {
		if p, ok := e.mixes[e.now.QID]; ok && p.next == m.ID {
			start, after = p.start, p.long
		}
	}
	if i < 0 || i+1 >= len(rows) || rows[i+1].MediaID == nil || q.IsJingle || rows[i+1].IsJingle || q.PlaylistID == nil || rows[i+1].PlaylistID == nil {
		return
	}
	var mixing int64
	if e.app.DB.Model(&model.Playlist{}).Where("id IN ? AND mix", []uint{*q.PlaylistID, *rows[i+1].PlaylistID}).Count(&mixing); mixing == 0 || *q.PlaylistID != *rows[i+1].PlaylistID && mixing < 2 {
		return
	}
	var next model.Media
	if e.app.DB.First(&next, *rows[i+1].MediaID).Error != nil {
		return
	}
	nIn, nOut := cues(&next, e.st.Load().Broadcast)
	if p, ok := planMix(m, &next, start, out, nIn, nOut); ok {
		e.mixes[q.ID] = p
		end, long = p.out, p.long
	}
	return
}

// ---------------------------------------------------------------- tempo and key

// needTempo tells which tracks have to be measured: those of the playlists that mix, and all of them where a rule asks
// for a tempo.
const needTempo = `NOT m.measured AND m.analyzed AND m.length > 30 AND (
	EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.mix AND p.is_enabled)
	OR EXISTS (SELECT 1 FROM playlists p JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = m.storage_id AND p.is_enabled AND p.smart @> '{"enabled":true,"rules":[{"field":"bpm"}]}'))`

// measureLater queues a track, if anybody needs its tempo.
func (a *App) measureLater(id uint) {
	var n int64
	if a.DB.Table("media AS m").Where("m.id = ? AND "+needTempo, id).Count(&n); n > 0 {
		a.Jobs.Measure(id)
	}
}

// MeasureMissing queues all of those a playlist needs.
func (a *App) MeasureMissing() {
	if len(a.Jobs.measure) > 0 {
		return
	}
	var ids []uint
	a.DB.Table("media AS m").Where(needTempo).Limit(5000).Pluck("m.id", &ids)
	for _, id := range ids {
		a.Jobs.Measure(id)
	}
}

func (j *Jobs) Measure(id uint) {
	select {
	case j.measure <- id:
	default:
	}
}

func (a *App) measureMedia(id uint) {
	a.measuring.Lock() // one at a time, whatever the number of processors: nobody is in a hurry
	defer a.measuring.Unlock()
	var m model.Media
	if a.DB.First(&m, id).Error != nil || m.Measured {
		return
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return
	}
	p, err := d.Local(m.Path)
	if err != nil {
		return
	}
	start := time.Now()
	in, out := cues(&m, model.BroadcastConfig{AutoCue: true})
	up := &model.Media{Measured: true}
	if t, err := audio.Measure(p, in, out); err == nil {
		up.BPM, up.Key = t.BPM, t.Key
		up.Beats = model.MediaBeats{In: t.In, InPeriod: t.InPeriod, Out: t.Out, OutPeriod: t.OutPeriod, OutEnd: t.OutEnd, Steady: t.Steady}
	} else {
		slog.Info("no tempo", "file", m.Path, "why", err)
	}
	a.DB.Model(&m).Select("Measured", "BPM", "Key", "Beats").Updates(up)
	if !d.IsLocal() { // the connection breathes too
		time.Sleep(time.Since(start) / 2)
	}
}
