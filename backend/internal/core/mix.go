package core

import (
	"log/slog"
	"math"
	"slices"
	"strconv"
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
	beat  bool    // on the beat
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

// joint is how a track of the queue begins and ends on air.
type joint struct {
	in, out float64
	long    *float64 // how long it plays together with the next one, when it was planned
	after   *float64 // and with the one before
	before  float64  // how long the one before wants to play together with this one, planned or not
	voice   bool     // the one before talks over its beginning
	beat    bool     // the two at its end are on the same beat
	beats   bool     // the two at its beginning
}

// planFor decides how a track goes into the next one: as somebody wants it, or on the beat where the playlist mixes. ok is false when
// the crossfade of the station will do. fades is false where the station has none: there one track always waits for the other.
func (e *Engine) planFor(a, b *model.Media, in, out float64, mix, fades bool) (p mixPlan, ok bool) {
	nIn, nOut := cues(b, e.st.Load().Broadcast)
	if x, found := e.fixed()[[2]uint{a.ID, b.ID}]; found && x.Out > in+1 && x.Out <= a.Length+0.05 && x.In < nOut-1 { // the files may have changed since
		p = mixPlan{next: b.ID, out: min(x.Out, a.Length), long: min(x.Long, (x.Out-in)/2, (nOut-x.In)/2), start: max(x.In, 0)}
		if !fades {
			p.long = 0
		}
		return p, true
	}
	if !mix || !fades {
		return p, false
	}
	p, ok = planMix(a, b, in, out, nIn, nOut)
	p.beat = ok
	return
}

// mixFor tells how a track of the queue begins and ends. Call it with e.mu held.
func (e *Engine) mixFor(q *model.QueueItem, m *model.Media, in, out float64) joint {
	j := joint{in: in, out: out}
	if e.mixes == nil || len(e.mixes) > 50 {
		e.mixes = map[uint]mixPlan{}
	}
	delete(e.mixes, q.ID) // what was planned the last time it was asked may not hold any more
	rows := e.rows()
	i := slices.IndexFunc(rows, func(r model.QueueItem) bool { return r.ID == q.ID })
	before := uint(0) // it was annotated just before this one
	if i > 0 {
		before = rows[i-1].ID
	} else if i == 0 && e.now != nil {
		before = e.now.QID
	}
	s := e.spans[before]
	j.before, j.voice = s.long, talksOver(s.media, s.in, s.out)
	if p, ok := e.mixes[before]; ok && p.next == m.ID {
		j.in, j.after, j.beats = p.start, &p.long, p.beat
	}
	fades := e.overlap() > 0
	if i < 0 || i+1 >= len(rows) || rows[i+1].MediaID == nil || !fades && len(e.fixed()) == 0 {
		return j
	}
	mix := false
	if fades && !q.IsJingle && !rows[i+1].IsJingle && q.PlaylistID != nil && rows[i+1].PlaylistID != nil {
		var mixing int64
		e.app.DB.Model(&model.Playlist{}).Where("id IN ? AND mix", []uint{*q.PlaylistID, *rows[i+1].PlaylistID}).Count(&mixing)
		mix = mixing == 2 || mixing == 1 && *q.PlaylistID == *rows[i+1].PlaylistID
	}
	if !mix && len(e.fixed()) == 0 {
		return j
	}
	var next model.Media
	if e.app.DB.First(&next, *rows[i+1].MediaID).Error != nil {
		return j
	}
	if p, ok := e.planFor(m, &next, j.in, out, mix, fades); ok {
		e.mixes[q.ID] = p
		j.out, j.long, j.beat = p.out, &p.long, p.beat
	}
	return j
}

// talksOver tells whether a voice ends over the beginning of what comes after.
func talksOver(m *model.Media, in, out float64) bool {
	return m != nil && m.StartNext != nil && IsVoice(m.Path) && *m.StartNext > in && *m.StartNext < out
}

// sound tells Liquidsoap where a track begins and ends, how it fades and how loud it is. long is how long it will play together with
// the next one.
func (j joint) sound(m *model.Media, b model.BroadcastConfig, jingle bool) (meta [][2]string, long float64) {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	add := func(k, v string) { meta = append(meta, [2]string{k, v}) }
	if j.beat || j.long != nil && *j.long > 0 {
		add("openregia_mix", f(*j.long))
	}
	if j.beats {
		add("openregia_mix_after", f(*j.after))
	}
	if j.in > 0 {
		add("liq_cue_in", f(j.in))
	}
	if j.out < m.Length {
		add("liq_cue_out", f(j.out))
	}
	if j.after != nil && *j.after == 0 { // it waits for the other one to be over: nothing to come out of
		add("liq_fade_in", "0.")
	} else if m.FadeIn != nil {
		add("liq_fade_in", f(*m.FadeIn))
	}
	if m.FadeOut != nil {
		add("liq_fade_out", f(*m.FadeOut))
	}
	long = b.CrossfadeSeconds
	own := 0.0 // how long its beginning stays together with the one before, when it is not as long as its end
	if j.long != nil {
		long = *j.long
		add("liq_cross_duration", f(long))
	} else if m.StartNext != nil && *m.StartNext > j.in && *m.StartNext < j.out {
		long = min(j.out-*m.StartNext, 30)
		add("liq_cross_duration", f(long))
		if jingle && talksOver(m, j.in, j.out) { // what goes under its first words cannot be longer than the part where it talks alone
			add("openregia_talk", f(long))
			own = min(long, *m.StartNext-j.in, max(0.6, b.CrossfadeSeconds))
		}
	} else if jingle || j.out-j.in < 15 { // a jingle must not be eaten by the crossfade
		long = min(0.6, b.CrossfadeSeconds)
		add("liq_cross_duration", f(long))
	}
	// What a track says about its end counts for its beginning too, and so does the crossfade of the station: when the one before
	// wants to be together for longer, it has to be told. Under a voice it is always as long as the voice says.
	if j.voice || (j.after != nil || !jingle && j.out-j.in >= 15) && j.before > min(long, b.CrossfadeSeconds) {
		own = j.before
	}
	if own > 0 {
		add("liq_cross_start_duration", f(own))
	}
	if g, ok := gain(m, b); ok {
		add("liq_amplify", strconv.FormatFloat(g, 'f', 2, 64)+" dB")
	}
	return
}

// ---------------------------------------------------------------- tempo and key

// needTempo tells which tracks have to be measured: those of the playlists that mix, and all of them where a rule asks
// for a tempo.
const needTempo = `NOT m.measured AND m.analyzed AND m.length > 30 AND (
	EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.mix AND (p.is_enabled OR p.season_on))
	OR EXISTS (SELECT 1 FROM playlists p JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = m.storage_id AND (p.is_enabled OR p.season_on) AND p.smart @> '{"enabled":true,"rules":[{"field":"bpm"}]}'))`

// measureLater queues a track, if anybody needs its tempo.
func (a *App) measureLater(id uint) {
	var n int64
	if a.DB.Table("media AS m").Where("m.id = ? AND ("+needTempo+" OR "+needEnergy+")", id).Count(&n); n > 0 {
		a.Jobs.Measure(id)
	}
}

// MeasureMissing queues all of those a playlist needs.
func (a *App) MeasureMissing() {
	defer caught("mix")
	if len(a.Jobs.measure) > 0 {
		return
	}
	var ids []uint
	a.DB.Table("media AS m").Where("("+needTempo+") OR ("+needEnergy+")").Order("m.id").Limit(5000).Pluck("m.id", &ids)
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
	a.giveWay(a.spare)
	var m model.Media
	var wanted int64 // its energy
	a.DB.Table("media AS m").Where("m.id = ? AND "+needEnergy, id).Count(&wanted)
	if a.DB.First(&m, id).Error != nil || m.Measured && wanted == 0 {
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
	energy, t, err := audio.Listen(a.aside(a.ctx), p, in, out, !m.Measured)
	if a.ctx.Err() != nil { // it was stopped halfway: another time
		return
	}
	if wanted > 0 {
		a.keepEnergy(m.ID, energy)
		defer func() { a.pace.Store(time.Since(start).Milliseconds()) }()
	}
	if m.Measured {
		t = nil
	} else if err == nil {
		up.BPM, up.Key = t.BPM, t.Key
		up.Beats = model.MediaBeats{In: t.In, InPeriod: t.InPeriod, Out: t.Out, OutPeriod: t.OutPeriod, OutEnd: t.OutEnd, Steady: t.Steady}
	} else {
		slog.Info("no tempo", "file", m.Path, "why", err)
	}
	if !m.Measured {
		a.DB.Model(&m).Select("Measured", "BPM", "Key", "Beats").Updates(up)
	}
	if !d.IsLocal() { // the connection breathes too
		time.Sleep(time.Since(start) / 2)
	}
}
