package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// A long recording in installments: an audiobook, a play, a concert. It is divided where it is quiet, or at its chapters, and each
// day a part goes on air at the same hour. On air it is a playlist like any other, with one file in it: after a part was heard the
// file of the next one takes its place.

const (
	SerialDir    = "Installments" // in the music of the station
	SerialParts  = 400
	SerialRecap  = 500 // letters
	SerialLong   = 60 * time.Hour
	serialBreath = 0.9  // seconds between the voice and the part
	serialRest   = 20.0 // when less than this is left, the part was heard
	serialBack   = 6.0  // seconds heard again after an interruption
)

// ---------------------------------------------------------------- where to cut

// quiet is a point where a recording can be cut. cost goes from 0, silence or a chapter, to 1, as loud as the rest.
type quiet struct {
	at, cost float64
	title    string
}

// quietPoints finds the quietest moment of every quarter of a minute. A long pause is better than a short one.
func quietPoints(loud []float32) (out []quiet) {
	const wide, step = 1.2 * audio.Loudness, 15 * audio.Loudness
	if len(loud) < 2*step {
		return nil
	}
	sum := make([]float64, len(loud)+1)
	for i, v := range loud {
		sum[i+1] = sum[i] + float64(v)
	}
	sorted := slices.Clone(loud)
	slices.Sort(sorted)
	usual := max(float64(sorted[len(sorted)*6/10]), 1)
	for a := step / 2; a+step <= len(loud)-step/2; a += step {
		best, level := 0, math.Inf(1)
		for i := a; i < a+step; i += 5 {
			if l := (sum[i+wide/2] - sum[i-wide/2]) / wide; l < level {
				best, level = i, l
			}
		}
		cost := 1 + 20*math.Log10(max(level, usual/400)/usual)/40
		out = append(out, quiet{at: float64(best) / audio.Loudness, cost: max(0, min(cost, 1))})
	}
	return out
}

// keptQuiet leaves out the points that are as loud as the rest, unless there is nothing better for two minutes: short parts need a place to end too.
func keptQuiet(l []quiet, length float64) [][2]float64 {
	out := [][2]float64{}
	round := func(v float64) float64 { return math.Round(v*100) / 100 }
	for i := 0; i < len(l); {
		j, best, any := i, i, false
		for ; j < len(l) && l[j].at < l[i].at+120; j++ {
			if l[j].cost < l[best].cost {
				best = j
			}
			any = any || l[j].cost < 0.75
		}
		for k := i; k < j; k++ {
			if (l[k].cost < 0.75 || !any && k == best) && l[k].at < length-1 {
				out = append(out, [2]float64{round(l[k].at), round(l[k].cost)})
			}
		}
		i = j
	}
	return out
}

// divide chooses where to cut, so that every part lasts about as long as it should. The points are in order.
func divide(points []quiet, length, want float64) []quiet {
	const weight = 0.25 // how much a bad cut counts next to a part that is too long or too short: it must never double one
	all := append(append([]quiet{{}}, points...), quiet{at: length})
	costs, from := make([]float64, len(all)), make([]int, len(all))
	for i := 1; i < len(all); i++ {
		costs[i] = math.Inf(1)
		for j := i - 1; j >= 0; j-- {
			long := (all[i].at - all[j].at) / want
			if long > 3 && costs[i] < math.Inf(1) {
				break
			}
			off := long - 1
			if off < 0 { // a part that is short disappoints more than one that is long
				off *= 1.4
			}
			if c := costs[j] + off*off + weight*all[i].cost; c < costs[i] {
				costs[i], from[i] = c, j
			}
		}
	}
	var cuts []quiet
	for i := from[len(all)-1]; i > 0; i = from[i] {
		cuts = append(cuts, all[i])
	}
	slices.Reverse(cuts)
	return cuts
}

// SerialDivide makes the parts of a recording.
func SerialDivide(s *model.Serial) []model.SerialPart {
	var cuts []quiet
	marks := slices.DeleteFunc(slices.Clone(s.Marks), func(m model.SerialMark) bool { return m.At < 1 || m.At > s.Length-1 })
	if s.Chapters && len(s.Marks) > 0 {
		for _, m := range marks {
			cuts = append(cuts, quiet{at: m.At, title: m.Title})
		}
	} else {
		for _, m := range marks {
			cuts = append(cuts, quiet{at: m.At, title: m.Title})
		}
		for _, q := range s.Quiet { // those far from a chapter: near one, the chapter is better
			if !slices.ContainsFunc(marks, func(m model.SerialMark) bool { return math.Abs(m.At-q[0]) < 90 }) {
				cost := q[1]
				if len(marks) > 0 {
					cost = 0.5 + cost/2
				}
				cuts = append(cuts, quiet{at: q[0], cost: cost})
			}
		}
		slices.SortFunc(cuts, func(a, b quiet) int { return cmp.Compare(a.at, b.at) })
		cuts = divide(cuts, s.Length, float64(max(s.Minutes, 1)*60))
	}
	first := ""
	if len(s.Marks) > 0 && s.Marks[0].At < 1 {
		first = s.Marks[0].Title
	}
	out := []model.SerialPart{{Title: first}}
	for _, c := range cuts[:min(len(cuts), SerialParts-1)] {
		out[len(out)-1].To = c.at
		out = append(out, model.SerialPart{From: c.at, Title: c.title})
	}
	out[len(out)-1].To = s.Length
	return out
}

// fileChapters reads those written in a file.
func fileChapters(ctx context.Context, file string) []model.SerialMark {
	out := []model.SerialMark{}
	b, err := audio.Command(ctx, "ffprobe", slices.Concat([]string{"-v", "error", "-show_chapters", "-of", "json"}, audio.In(file))...).Output()
	var f struct {
		Chapters []struct {
			Start string            `json:"start_time"`
			Tags  map[string]string `json:"tags"`
		} `json:"chapters"`
	}
	if err != nil || json.Unmarshal(b, &f) != nil {
		return out
	}
	for _, c := range f.Chapters {
		if at, err := strconv.ParseFloat(c.Start, 64); err == nil && len(out) < SerialParts && (len(out) == 0 || at > out[len(out)-1].At) {
			out = append(out, model.SerialMark{At: at, Title: short(OneLine(c.Tags["title"]), 120)})
		}
	}
	return out
}

// serialFile is the whole recording, on this disk.
func (a *App) serialFile(s *model.Serial) (string, *model.Media, error) {
	var m model.Media
	if a.DB.Where("storage_id = ?", a.Engine(s.StationID).Station().MediaStorageID).First(&m, s.MediaID).Error != nil {
		return "", nil, i18n.Err("title_is_not_in_your_music_anymore", "title", s.Title)
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return "", nil, err
	}
	file, err := fetch(d, m.Path, 30*time.Minute)
	if err != nil {
		return "", nil, i18n.Err("title_cannot_be_read", "title", s.Title)
	}
	return file, &m, nil
}

var serialsAtWork sync.Mutex // one thing at a time: these are long

// lookAtSerial finds the chapters and the quiet points, and makes the first parts.
func (a *App) lookAtSerial(s *model.Serial) error {
	ctx, cancel := context.WithTimeout(audio.Behind(a.ctx), time.Hour)
	defer cancel()
	file, m, err := a.serialFile(s)
	if err != nil {
		return err
	}
	s.Marks = fileChapters(ctx, file)
	loud, err := audio.Loud(ctx, file)
	if err != nil {
		return err
	}
	s.Length = min(float64(len(loud))/audio.Loudness, cmp.Or(m.Length, math.Inf(1)))
	s.Quiet = keptQuiet(quietPoints(loud), s.Length)
	s.Parts, s.State, s.Error = SerialDivide(s), "ready", ""
	return a.DB.Model(s).Select("Marks", "Quiet", "Length", "Parts", "State", "Error").Updates(s).Error
}

// ---------------------------------------------------------------- what goes on air

// serialSays is what the voice says before a part.
func (a *App) serialSays(s *model.Serial) string {
	if s.Voice == "" || s.Next >= len(s.Parts) {
		return ""
	}
	lang := "en"
	if v, ok := FindVoice(s.Voice); ok {
		lang = i18n.Match(v.Lang)
	}
	p := s.Parts[s.Next]
	say := []string{i18n.T(lang, "title_part_n_of_total_said", "title", strings.TrimRight(s.Title, ". "), "n", s.Next+1, "total", len(s.Parts))}
	if p.Title != "" {
		say = append(say, strings.TrimRight(p.Title, ". ")+".")
	}
	if s.At > 0 {
		say = append(say, i18n.T(lang, "it_goes_on_from_where_it_stopped"))
	} else if s.Next > 0 && s.Parts[s.Next-1].Recap != "" {
		say = append(say, i18n.T(lang, "what_happened_before"), s.Parts[s.Next-1].Recap)
	}
	return strings.Join(say, " ")
}

// serialKey tells what the file is made of.
func (a *App) serialKey(s *model.Serial, says string) string {
	p := s.Parts[s.Next]
	return HashToken(fmt.Sprintf("1|%d|%d|%.2f|%.2f|%.2f|%s|%g|%s|%s|%s", s.MediaID, s.Next, s.At, p.From, p.To, s.Voice, s.Speed, says, s.Title, p.Title))[:24]
}

// airPiece is a piece of a recording, with what a voice says before it.
type airPiece struct {
	voice, says string
	speed       float64
	src         string
	from, long  float64
	fade        float64 // seconds, at the end
	level       string  // the filter that brings it to the loudness of the station
}

// airPiece makes the file, and tells how long the voice is. Without the voice the piece goes on air anyway.
func (e *Engine) airPiece(ctx context.Context, p airPiece, out string) (lead float64, err error) {
	args, graph, last, n := []string{"-v", "error", "-y"}, "", "[part]", 0
	if p.says != "" && p.voice != "" && e.app.BotsOn() {
		voice, err := e.speak(ctx, p.voice, p.says, p.speed)
		if err != nil {
			slog.Warn("a piece goes on air without its voice", "station", e.id, "error", err)
		} else if i, err := audio.Probe(voice); err == nil {
			lead = i.Duration + serialBreath
			args = append(args, audio.In(voice)...)
			graph = fmt.Sprintf("[0:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,loudnorm=I=%.1f:TP=-1.5:LRA=11,aresample=48000,apad=pad_dur=%.2f[voice];", showTarget(e.Station().Broadcast), serialBreath)
			n++
		}
	}
	args = append(append(args, "-ss", fmt.Sprintf("%.3f", p.from), "-t", fmt.Sprintf("%.3f", p.long)), audio.In(p.src)...)
	graph += fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,%s,aresample=48000,afade=t=in:d=0.2,afade=t=out:st=%.2f:d=%.2f[part]", n, p.level, max(0, p.long-p.fade), p.fade)
	if n > 0 {
		graph, last = graph+";[voice][part]concat=n=2:v=0:a=1[all]", "[all]"
	}
	if b, err := audio.Command(ctx, "ffmpeg", append(args, "-filter_complex", graph, "-map", last, "-map_metadata", "-1", "-map_chapters", "-1", "-ac", "2", "-c:a", "libmp3lame", "-b:a", "192k", out)...).CombinedOutput(); err != nil {
		return 0, fmt.Errorf("%w: %s", err, short(string(bytes.TrimSpace(b)), 300))
	}
	return lead, nil
}

// makeSerial makes the file of the part that comes.
func (a *App) makeSerial(s *model.Serial) error {
	ctx, cancel := context.WithTimeout(audio.Behind(a.ctx), time.Hour)
	defer cancel()
	e := a.Engine(s.StationID)
	st := e.Station()
	file, m, err := a.serialFile(s)
	if err != nil {
		return err
	}
	says := a.serialSays(s)
	key := a.serialKey(s, says)
	p := s.Parts[s.Next]
	from, long := p.From+s.At, p.To-p.From-s.At
	target := showTarget(st.Broadcast)
	gain := 0.0
	if m.Loudness != nil {
		gain = max(-24, min(target-*m.Loudness, 24))
	}
	tmp := a.Path("tmp", "serial-"+Token(8)+".mp3")
	defer os.Remove(tmp)
	lead, err := e.airPiece(ctx, airPiece{voice: s.Voice, says: says, speed: s.Speed, src: file, from: from, long: long, fade: 1, level: fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false", gain)}, tmp)
	if err != nil {
		return err
	}
	f, err := a.keepSerialFile(s, m, &st, tmp)
	if err != nil {
		return err
	}
	var now model.Serial
	if a.DB.First(&now, s.ID).Error != nil { // deleted meanwhile
		return nil
	}
	now.FileID, now.FileLength, now.Lead, now.Made, now.Mute, now.MadeAt, now.State, now.Error = &f.ID, f.Length, lead, key, says != "" && lead == 0, new(time.Now()), "ready", ""
	if err := a.DB.Model(&now).Select("FileID", "FileLength", "Lead", "Made", "Mute", "MadeAt", "State", "Error").Updates(&now).Error; err != nil {
		return err
	}
	e.logf("Part %d of %q is ready: %s", s.Next+1, s.Title, time.Duration(f.Length*float64(time.Second)).Round(time.Second))
	return a.airSerial(&now) // somebody may have changed the hour meanwhile
}

// keepSerialFile puts the part with the music, in the place of the one before.
func (a *App) keepSerialFile(s *model.Serial, src *model.Media, st *model.Station, tmp string) (*model.Media, error) {
	d, err := a.Driver(st.MediaStorageID)
	if err != nil {
		return nil, err
	}
	var old model.Media
	dst := ""
	if s.FileID != nil && a.DB.Where("storage_id = ?", st.MediaStorageID).First(&old, *s.FileID).Error == nil {
		dst = old.Path
	} else if dst, err = FreeName(d, path.Join(SerialDir, SafeName(s.Title)+".mp3")); err != nil {
		return nil, err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return nil, err
	}
	zero := 0.0
	m.Title = a.T("title_part_n_of_total", "title", s.Title, "n", s.Next+1, "total", len(s.Parts))
	if t := s.Parts[s.Next].Title; t != "" {
		m.Title += " – " + t
	}
	m.Artist, m.Artists, m.Album = src.Artist, src.Artists, s.Title
	m.SongID, m.CueIn, m.CueOut = SongID(m.Artist, m.Title), &zero, &m.Length // its silences are wanted
	return m, a.DB.Model(m).Select("Title", "Artist", "Artists", "Album", "SongID", "CueIn", "CueOut").Updates(m).Error
}

// airSerial writes the hour in the schedule, or takes it away from there. It is a playlist like any other: so the calendar, the
// public page, the rehearsal and the statistics know it.
func (a *App) airSerial(s *model.Serial) error {
	var pl model.Playlist
	have := s.PlaylistID != nil && a.DB.Where("station_id = ?", s.StationID).First(&pl, *s.PlaylistID).Error == nil
	if !s.IsOn || s.FileID == nil || s.Next >= len(s.Parts) {
		if have {
			a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.ScheduleItem{})
			a.DB.Model(&pl).Update("is_enabled", false) // without times it would play at any hour
			a.Engine(s.StationID).MarkDirty()
		}
		return nil
	}
	if !have {
		pl = model.Playlist{StationID: s.StationID, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Color: "#7a5195", Weight: 25, PerSongs: 5, PerMinutes: 30, Interrupt: true, CreatedAt: time.Now()}
	}
	pl.Name, pl.IsEnabled = s.Title, true
	if err := a.DB.Omit("Schedule", "Folders").Save(&pl).Error; err != nil {
		return err
	}
	end := (s.Time/100*60 + s.Time%100 + int(s.FileLength/60) + 1) % (24 * 60)
	it := model.ScheduleItem{PlaylistID: &pl.ID, StartTime: s.Time, EndTime: end/60*100 + end%60, StartDate: s.Begins, Days: append([]int{}, s.Days...), LoopOnce: true}
	var was []model.ScheduleItem
	var in []model.PlaylistMedia
	a.DB.Where("playlist_id = ?", pl.ID).Find(&was)
	a.DB.Where("playlist_id = ?", pl.ID).Find(&in)
	if len(was) == 1 && was[0].StartTime == it.StartTime && was[0].StartDate == it.StartDate && slices.Equal(was[0].Days, it.Days) && len(in) == 1 && in[0].MediaID == *s.FileID {
		// Only the length changed: a slot that is on must not begin again.
		a.DB.Model(&was[0]).Update("end_time", it.EndTime)
		a.Engine(s.StationID).MarkDirty()
		return nil
	}
	a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.ScheduleItem{})
	a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.PlaylistMedia{})
	s.PlaylistID = &pl.ID
	for _, x := range []any{&model.PlaylistMedia{PlaylistID: pl.ID, MediaID: *s.FileID}, &it} {
		if err := a.DB.Create(x).Error; err != nil {
			return err
		}
	}
	if err := a.DB.Model(s).Select("PlaylistID").Updates(s).Error; err != nil {
		return err
	}
	// The slot of today may be on already: it begins with the next one.
	a.DB.Model(&pl).Update("queue_reset_at", time.Now())
	a.Engine(s.StationID).MarkDirty()
	return nil
}

// reached tells where a serial goes on, after so many seconds of its file were heard.
func reached(s *model.Serial, heard float64) (next int, at float64) {
	if heard >= s.FileLength-serialRest || s.Next >= len(s.Parts) {
		return s.Next + 1, 0
	}
	p := s.Parts[s.Next]
	got := s.At + heard - s.Lead - serialBack
	if got <= s.At {
		return s.Next, s.At
	}
	for i := len(s.Quiet) - 1; i >= 0; i-- { // from the last pause, if it is close
		if q := s.Quiet[i][0] - p.From; q <= got && q > got-45 && q > s.At {
			return s.Next, q
		}
	}
	return s.Next, math.Round(got*100) / 100
}

// serialPlaying tells whether the file is on air, about to be, or waits for a live show to end.
func (a *App) serialPlaying(s *model.Serial) (yes bool) {
	if s.FileID == nil {
		return false
	}
	e := a.Engine(s.StationID)
	is := func(o *OnAir) bool { return o != nil && o.MediaID != nil && *o.MediaID == *s.FileID }
	e.locked(func() { yes = is(e.now) || is(e.paused) })
	return yes || a.DB.Select("id").Where("station_id = ? AND media_id = ? AND sent", s.StationID, *s.FileID).Limit(1).Find(&model.QueueItem{}).RowsAffected == 1
}

// serialFresh tells whether the file is the one that has to go on air.
func (a *App) serialFresh(s *model.Serial) bool {
	if s.MadeAt == nil || s.FileID == nil || s.Next >= len(s.Parts) || s.Made != a.serialKey(s, a.serialSays(s)) {
		return false
	}
	if s.Mute && a.BotsOn() && time.Since(*s.MadeAt) > 20*time.Minute { // the voice is back
		return false
	}
	return a.DB.Select("id").Limit(1).Find(&model.Media{}, *s.FileID).RowsAffected == 1
}

// followSerial looks whether the part that was ready has been on air, and goes on to the next one.
func (a *App) followSerial(s *model.Serial) (moved bool) {
	if s.FileID == nil || s.MadeAt == nil {
		return false
	}
	var h model.SongHistory
	if a.DB.Where("station_id = ? AND media_id = ? AND started_at > ?", s.StationID, *s.FileID, *s.MadeAt).Order("started_at DESC").Limit(1).Find(&h).RowsAffected == 0 {
		return false
	}
	heard := s.FileLength // a restart may have left it without an end
	if h.EndedAt != nil {
		heard = h.EndedAt.Sub(h.StartedAt).Seconds()
	} else if time.Since(h.StartedAt).Seconds() < s.FileLength {
		return false
	}
	s.Next, s.At = reached(s, heard)
	s.LastAt, s.MadeAt = &h.StartedAt, nil // that turn has been counted
	if s.Next >= len(s.Parts) {
		s.IsOn = false
	}
	a.DB.Model(s).Select("Next", "At", "LastAt", "MadeAt", "IsOn").Updates(s)
	a.Bus.Publish(s.StationID, "serials", nil, false)
	return true
}

// serialRetry is how long a serial that could not go on waits before it tries again.
const serialRetry = 10 * time.Minute

// TendSerials runs every minute: it goes on with those that are on, and does what was asked.
func (a *App) TendSerials() {
	if !serialsAtWork.TryLock() {
		return
	}
	defer serialsAtWork.Unlock()
	var ids []uint
	a.DB.Model(&model.Serial{}).Where("is_on OR state IN ('dividing', 'making') OR playlist_id IN (SELECT id FROM playlists WHERE is_enabled)").Order("id").Pluck("id", &ids)
	for _, id := range ids {
		var s model.Serial // read now: the one before may have taken an hour
		if a.DB.First(&s, id).Error == nil {
			a.tendSerial(&s)
		}
		if a.ctx.Err() != nil {
			return
		}
	}
}

func (a *App) tendSerial(s *model.Serial) {
	tell := func() { a.Bus.Publish(s.StationID, "serials", nil, false) }
	switch {
	case s.State == "dividing":
		if err := a.lookAtSerial(s); err != nil && a.ctx.Err() == nil {
			slog.Warn("a recording could not be divided", "station", s.StationID, "serial", s.ID, "error", err)
			a.DB.Model(s).Updates(map[string]any{"state": "failed", "error": Explain(err)})
		}
		tell()
		return
	case a.serialPlaying(s):
		return
	case !s.IsOn: // turned off while it was making a part, or by putting a change back
		a.DB.Model(s).Update("state", "ready")
		_ = a.airSerial(s)
		tell()
		return
	}
	if a.followSerial(s) && !s.IsOn {
		_ = a.airSerial(s)
		tell()
		a.tellSerial(s, func(lang, station string) string {
			return i18n.T(lang, "title_has_come_to_its_end", "title", s.Title, "station", station)
		})
		return
	}
	if s.Next >= len(s.Parts) || a.serialFresh(s) || s.State == "failed" && time.Since(s.UpdatedAt) < serialRetry {
		return
	}
	first := s.State != "failed"
	a.DB.Model(s).Update("state", "making")
	tell()
	if err := a.makeSerial(s); err != nil && a.ctx.Err() == nil {
		slog.Warn("a part could not be made", "station", s.StationID, "serial", s.ID, "error", err)
		a.DB.Model(s).Updates(map[string]any{"state": "failed", "error": Explain(err)})
		a.DB.Model(&model.Playlist{}).Where("id = ?", s.PlaylistID).Update("is_enabled", false) // rather nothing than the part of yesterday
		a.Engine(s.StationID).MarkDirty()
		if first {
			a.tellSerial(s, func(lang, station string) string {
				return i18n.T(lang, "the_next_part_of_title_is_not_ready", "title", s.Title, "station", station)
			})
		}
	}
	tell()
}

// tellSerial writes to who looks after the schedule.
func (a *App) tellSerial(s *model.Serial, what func(lang, station string) string) {
	st := a.Engine(s.StationID).Station()
	page := a.URL("/station/" + st.UUID + "/installments")
	a.Tell(s.StationID, "playlists", func(lang string) string {
		return "📖 " + what(lang, st.Name) + "\n\n" + page
	})
}

// SerialDates are when the next part goes on air, and the last one.
func (a *App) SerialDates(s *model.Serial) (next, last *time.Time) {
	left := len(s.Parts) - s.Next
	if a.serialPlaying(s) {
		left--
	}
	e := a.Engine(s.StationID)
	now := time.Now().In(e.Loc())
	l := serialTimes(s, now.Add(time.Second), left)
	if ahead := slices.DeleteFunc(slices.Clone(e.Seasons()), func(x model.Season) bool { return !x.To.After(now) }); len(ahead) > 0 {
		l = serialTimesIn(s, ahead, now, left)
	}
	if !s.IsOn || len(l) == 0 {
		return nil, nil
	}
	return &l[0], &l[len(l)-1]
}

// serialTimes are the next n times of a serial.
func serialTimes(s *model.Serial, from time.Time, n int) []time.Time {
	if n <= 0 {
		return nil
	}
	if d, err := time.ParseInLocation(time.DateOnly, s.Begins, from.Location()); err == nil && d.After(from) {
		from = d
	}
	l := castTimes(&model.Newscast{Times: []int{s.Time}, Days: s.Days}, from, from.AddDate(0, 0, 7*n+1))
	return l[:min(n, len(l))]
}

// serialTimesIn are the same with special periods in the middle: they can take it off the air, or give it other times.
func serialTimesIn(s *model.Serial, seasons []model.Season, now time.Time, n int) (out []time.Time) {
	end := (s.Time/100*60 + s.Time%100 + 1) % (24 * 60)
	p := &model.Playlist{ID: deref(s.PlaylistID), IsEnabled: true, Schedule: []model.ScheduleItem{{StartTime: s.Time, EndTime: end/60*100 + end%60, StartDate: s.Begins, Days: s.Days}}}
	wearPlaylist(p, seasons)
	from, to := now, now.AddDate(0, 0, 7*max(n, 0)+7)
	if d, err := time.ParseInLocation(time.DateOnly, s.Begins, now.Location()); err == nil && d.After(from) {
		to = to.Add(d.Sub(from))
	}
	for _, x := range seasons {
		to = to.Add(x.To.Sub(x.From))
	}
	for _, x := range onlyOn(PlaylistSlots(p, from, to)) {
		if len(out) < n && x.Start.After(now) {
			out = append(out, x.Start)
		}
	}
	return out
}

// SetSerial follows a change made by a person.
func (a *App) SetSerial(s *model.Serial) error {
	if !s.IsOn {
		if err := a.airSerial(s); err != nil {
			return err
		}
	} else if a.serialFresh(s) { // only the hour
		return a.airSerial(s)
	}
	go func() { defer caught("serials"); a.TendSerials() }()
	return nil
}

// DropSerial takes it away with the file that goes on air. The whole recording stays.
func (a *App) DropSerial(s *model.Serial) error {
	if err := a.DB.Delete(s).Error; err != nil {
		return err
	}
	if s.PlaylistID != nil {
		a.DB.Where("playlist_id = ?", *s.PlaylistID).Delete(&model.ScheduleItem{})
		a.DB.Where("station_id = ?", s.StationID).Delete(&model.Playlist{}, *s.PlaylistID)
		a.Engine(s.StationID).MarkDirty()
	}
	var m model.Media
	if s.FileID != nil && a.DB.Limit(1).Find(&m, *s.FileID).RowsAffected == 1 && strings.HasPrefix(m.Path, SerialDir+"/") {
		_ = a.DeletePath(m.StorageID, m.Path)
	}
	a.forgetSerialWords(s)
	return nil
}

// ---------------------------------------------------------------- what happened before

func serialWords(s *model.Serial, p model.SerialPart) string {
	return fmt.Sprintf("s%d-%d-%d", s.ID, int(p.From), int(p.To))
}

func (a *App) forgetSerialWords(s *model.Serial) {
	l, _ := os.ReadDir(a.Path("transcripts"))
	for _, f := range l {
		if k, ok := strings.CutSuffix(f.Name(), ".json"); ok && strings.HasPrefix(k, "s"+utoa(s.ID)+"-") {
			a.discardWords(k)
		}
	}
}

// SerialIdea is what can be said of a part, from its own words.
type SerialIdea struct {
	Part int `json:"part"`
	Listening
	Text string `json:"text"`
}

// SerialIdeas tells how it is going with those that were asked for.
func (a *App) SerialIdeas(s *model.Serial) []SerialIdea {
	out := []SerialIdea{}
	for i, p := range s.Parts {
		t, l := a.transcript(serialWords(s, p))
		if t == nil && l.Status == "none" {
			continue
		}
		x := SerialIdea{Part: i, Listening: l}
		if t != nil {
			x.Text = readable(t.Draft(0).Description, SerialRecap)
		}
		out = append(out, x)
	}
	return out
}

// ThinkOfSerial listens to a part, to propose what to say of it.
func (a *App) ThinkOfSerial(s *model.Serial, n int) error {
	p, c := s.Parts[n], *s
	return a.askWords(serialWords(s, p), false, func() (string, func(), error) {
		src, _, err := a.serialFile(&c)
		if err != nil {
			return "", nil, err
		}
		ctx, cancel := context.WithTimeout(audio.Behind(a.ctx), 10*time.Minute)
		defer cancel()
		to := a.Path("tmp", "part-"+Token(8)+".flac")
		if b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y", "-ss", fmt.Sprintf("%.2f", p.From), "-t", fmt.Sprintf("%.2f", p.To-p.From)}, audio.In(src), []string{"-vn", "-map_metadata", "-1", "-ac", "1", "-ar", "16000", "-sample_fmt", "s16", to})...).CombinedOutput(); err != nil {
			_ = os.Remove(to)
			return "", nil, fmt.Errorf("%w: %s", err, short(string(b), 300))
		}
		return to, func() { _ = os.Remove(to) }, nil
	})
}
