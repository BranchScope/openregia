package core

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The rotation of a big station: a new track plays so many times a day for some weeks, then less, then it is a classic. Each
// group is like a clock of its own that says "now one of mine"; inside it the turn is of whoever has been waiting longest, and
// what is left over belongs to the classics.

const (
	newestShare = 0.75 // of the time on air, at most, for what is not a classic yet
	newestRow   = 3    // and no more than these one after the other
)

// arrivedSQL is the day a track counts from: the one somebody gave it, or the day it came into the library. A song of some years ago
// is a classic from the start, and so is what was there before the day the station chose. Its value is the year 1970.
const arrivedSQL = `coalesce(rd.since, CASE WHEN m.uploaded_at < ? OR (m.year ~ '^(19|20)[0-9][0-9]' AND left(m.year, 4)::int < extract(year FROM m.uploaded_at) - 1) THEN to_timestamp(0) ELSE m.uploaded_at END)`

// tuned adds to a query what the age and the energy of a track need. Nobody asks for it where both are off.
type tuned struct {
	station uint
	from    time.Time
}

func (t *tuned) cols() string {
	return ", " + arrivedSQL + " AS since, coalesce(me.energy, -1) AS energy"
}

func (t *tuned) joins() string {
	return " LEFT JOIN rotation_dates rd ON rd.media_id = m.id AND rd.station_id = ? LEFT JOIN media_energies me ON me.media_id = m.id"
}

// where leaves only the tracks that are wanted.
func (t *tuned) where(w want) (sql string, args []any) {
	if !w.until.IsZero() {
		sql, args = " AND "+arrivedSQL+" <= ?", []any{t.from, w.until}
	}
	if w.high > 0 {
		sql, args = sql+" AND (coalesce(me.energy, -1) < 0 OR me.energy BETWEEN ? AND ?)", append(args, w.low, w.high)
	}
	return
}

// want is which tracks of a playlist may play. Empty: all of them.
type want struct {
	until     time.Time // arrived by then: the classics
	low, high float64   // energy. Whoever has not been measured is always welcome
	near      float64   // the closest to this energy first, when it is not zero
}

func (w want) fits(it plItem) bool {
	return (w.until.IsZero() || !it.Since.After(w.until)) && (w.high == 0 || it.Energy < 0 || it.Energy >= w.low && it.Energy <= w.high)
}

// distance is how far a track is from the energy that is wanted. One that was not measured is in the middle of the road.
func (w want) distance(it plItem) float64 {
	if it.Energy < 0 {
		return 15
	}
	return math.Abs(it.Energy - w.near)
}

// aging is what the planner knows about the tracks that are not classics yet.
type aging struct {
	groups  []model.RotationGroup
	lists   []*model.Playlist // also those that are on air at other times
	rows    []agingRow
	since   map[string]time.Time // by song
	classic map[uint]bool        // the playlists that have some
	played  map[string]time.Time // when a track was last on air, where that is further back than the planner remembers
}

type agingRow struct {
	Item       plItem `gorm:"embedded"`
	PlaylistID uint
}

// weeks is how long it takes to become a classic.
func weeks(groups []model.RotationGroup) (n int) {
	for _, g := range groups {
		n += g.Weeks
	}
	return
}

// old is the last day of arrival of those that are classics at a moment.
func (a *aging) old(at time.Time) time.Time { return at.AddDate(0, 0, -7*weeks(a.groups)) }

// groupAt tells in which group a track is. -1: it is a classic.
func groupAt(groups []model.RotationGroup, since, at time.Time) int {
	for i, g := range groups {
		if since = since.AddDate(0, 0, 7*g.Weeks); since.After(at) {
			return i
		}
	}
	return -1
}

func (a *aging) group(song string, at time.Time) int {
	if since, ok := a.since[song]; ok {
		return groupAt(a.groups, since, at)
	}
	return -1
}

// hasClassics tells whether a playlist has something besides the new tracks.
func (a *aging) hasClassics(pl uint, at time.Time) bool {
	return a.classic[pl] || slices.ContainsFunc(a.rows, func(r agingRow) bool { return r.PlaylistID == pl && groupAt(a.groups, r.Item.Since, at) < 0 })
}

// paces tells how long it should be between two tracks of each group, whichever they are, and how much everybody has to slow down
// to fit in a day. Zero: the group is empty.
func (a *aging) paces(at time.Time) (every []time.Duration, slower float64) {
	n, long := make([]float64, len(a.groups)), make([]float64, len(a.groups))
	off := map[uint]bool{}
	for _, p := range a.lists {
		off[p.ID] = p.Worn != nil && !p.Worn.At(at).On
	}
	seen, classics := map[uint]bool{}, false
	for id := range a.classic {
		classics = classics || !off[id]
	}
	for _, r := range a.rows {
		if off[r.PlaylistID] {
			continue
		}
		g := groupAt(a.groups, r.Item.Since, at)
		if classics = classics || g < 0; g < 0 || seen[r.Item.MediaID] {
			continue
		}
		seen[r.Item.MediaID] = true
		n[g]++
		long[g] += r.Item.Length
	}
	wanted := 0.0 // seconds a day
	for i, g := range a.groups {
		wanted += long[i] * float64(g.PerDay)
	}
	room := 86400.0
	if classics {
		room *= newestShare
	}
	slower = max(1, wanted/room)
	every = make([]time.Duration, len(a.groups))
	for i, g := range a.groups {
		if n[i] > 0 && g.PerDay > 0 {
			every[i] = time.Duration(slower * float64(24*time.Hour) / n[i] / float64(g.PerDay))
		}
	}
	return
}

// takesAge tells whether a playlist follows the age of its tracks at a moment: not one in order, nor one that plays from the first
// to the last.
func (p *planner) takesAge(pl *model.Playlist, at time.Time) bool {
	if pl.Source != model.SourceSongs || pl.IsJingle || pl.Order == model.OrderSequential {
		return false
	}
	has, active, occ, item := p.scheduled(pl, at)
	return !(has && active && (item.LoopOnce || occ.Point))
}

// newer picks the track whose turn has come, among those of some playlists that are not classics yet. With anyway it does not wait
// for the turn: there is nothing else.
func (p *planner) newer(pls []*model.Playlist, at time.Time, anyway bool) []pick {
	a := p.aging
	if a == nil || len(a.rows) == 0 || p.room(at) > 0 && !anyway {
		return nil
	}
	every, slower := a.paces(at)
	// What each group has played lately.
	row, going := 0, true
	lastOf := make([]time.Time, len(a.groups))
	count := make([]int, len(a.groups))
	for _, h := range p.recent {
		if h.Jingle {
			continue
		}
		g := a.group(h.SongID, h.At)
		if going = going && g >= 0; going {
			row++
		}
		if g < 0 {
			continue
		}
		if lastOf[g].IsZero() {
			lastOf[g] = h.At
		}
		if at.Sub(h.At) < span8(every[g]) {
			count[g]++
		}
	}
	if row >= newestRow && !anyway && len(a.classic) > 0 {
		return nil
	}
	late := make([]float64, len(a.groups))
	patience := make([]float64, len(a.groups)) // 1: it can wait for an artist who has rested. 0: it is so late that anybody will do
	for g, t := range every {
		if t == 0 {
			continue
		}
		// A track rarely begins when it should: who is a little early may go, as long as the count over a longer time is right.
		asked := float64(span8(t)) / float64(t)
		if since := at.Sub(lastOf[g]); lastOf[g].IsZero() {
			late[g] = 2
		} else if since >= max(t/2, t-10*time.Minute) && float64(count[g]) < asked {
			late[g] = float64(since) / float64(t)
			patience[g] = max(0, min(1, 2-late[g]-(asked-float64(count[g]))/2))
		}
	}
	mine := map[uint]*model.Playlist{}
	for _, pl := range pls {
		if p.takesAge(pl, at) {
			mine[pl.ID] = pl
		}
	}
	h := p.lately()
	var best *agingRow
	var most float64
	for i := range a.rows {
		r := &a.rows[i]
		g := groupAt(a.groups, r.Item.Since, at)
		if g < 0 || mine[r.PlaylistID] == nil || late[g] == 0 && !anyway {
			continue
		}
		turn := time.Duration(slower * float64(24*time.Hour) / float64(max(a.groups[g].PerDay, 1)))
		waited := 99.0 // turns
		if t, ok := h.song[r.Item.SongID]; ok {
			waited = min(float64(at.Sub(t))/float64(turn), waited)
		} else if t, ok := a.played[r.Item.SongID]; ok {
			waited = min(float64(at.Sub(t))/float64(turn), waited)
		}
		rest := time.Duration(patience[g] * float64(min(p.dup, turn*6/10)))
		if waited < 0.6 || p.tooClose(r.Item, mine[r.PlaylistID].Mix) || slices.ContainsFunc(r.Item.who(), func(x string) bool {
			t, ok := h.artist[artistKey(x)]
			return ok && x != "" && at.Sub(t) < rest
		}) {
			if !anyway {
				continue
			}
			waited -= 100 // better than silence
		}
		if p.mood != nil && r.Item.Energy >= 0 {
			// It waits for an hour that suits it, but not forever: the longer it has been waiting, the less it matters.
			if far := math.Abs(p.mood.rank(r.Item.Energy) - p.mood.target(at)); far > 25*max(1, waited) {
				if !anyway {
					continue
				}
				waited -= far
			}
		}
		if score := late[g]*1000 + waited; best == nil || score > most {
			best, most = r, score
		}
	}
	if best == nil {
		return nil
	}
	g := groupAt(a.groups, best.Item.Since, at)
	log := []string{i18n.Note("rotation_group_plays_n_times_a_day", "group", groupName(a.groups, g), "n", a.groups[g].PerDay)}
	if p.mood != nil {
		log = append(log, p.mood.note(best.Item, at))
	}
	return []pick{{Playlist: mine[best.PlaylistID], Item: best.Item, Log: log}}
}

// span8 is how far back the plays of a group are counted.
func span8(t time.Duration) time.Duration { return max(time.Hour, min(8*t, 24*time.Hour)) }

// groupName is how people call a group: as they wrote it, or as it is.
func groupName(groups []model.RotationGroup, g int) string {
	switch {
	case g < 0 || g >= len(groups):
		return i18n.Note("rotation_classics")
	case groups[g].Name != "":
		return groups[g].Name
	case g == 0:
		return i18n.Note("rotation_new")
	}
	return i18n.Note("rotation_less_often")
}

// lately is when each song and each artist were last on air, and the song before this one.
type lately struct {
	song, artist map[string]time.Time
	last         string
}

// lately reads the plays once, and then keeps up with remember.
func (p *planner) lately() *lately {
	if p.heard == nil {
		p.heard = &lately{song: map[string]time.Time{}, artist: map[string]time.Time{}}
		for _, x := range slices.Backward(p.recent) {
			p.heard.add(x)
		}
	}
	return p.heard
}

func (h *lately) add(x played) {
	if h.last = x.SongID; x.SongID != "" {
		h.song[x.SongID] = x.At
	}
	for _, a := range x.Artists {
		if a = artistKey(a); a != "" {
			h.artist[a] = x.At
		}
	}
}

// previous is the track that has just played, if there is one: jingles and words do not count.
func (p *planner) previous() *played {
	for i := range p.recent {
		if !p.recent[i].Jingle {
			return &p.recent[i]
		}
	}
	return nil
}

func (p *planner) sameArtist(it plItem) bool {
	h := p.previous()
	return h != nil && slices.ContainsFunc(it.who(), func(a string) bool {
		a = artistKey(a)
		return a != "" && slices.ContainsFunc(h.Artists, func(b string) bool { return artistKey(b) == a })
	})
}

// tooClose tells whether a track may not follow the one before: the same artist, or one that sounds like a copy of it. Where the
// playlist mixes on the beat, the same speed and the same key are what people want.
func (p *planner) tooClose(it plItem, mixes bool) bool {
	return p.sameArtist(it) || p.alike(it, mixes)
}

func (p *planner) alike(it plItem, mixes bool) bool {
	h := p.previous()
	if h == nil {
		return false
	}
	if t := plainTitle(it.Title); t != "" && t == plainTitle(h.Title) { // another version of the same song
		return true
	}
	return !mixes && h.BPM > 0 && h.Energy >= 0 && it.Energy >= 0 && tempoGap(h.BPM, it.BPM) < 0.03 && audio.Near(h.Key, it.Key) == 0 && math.Abs(h.Energy-it.Energy) < 5
}

// plainTitle leaves out what tells a version from another: what is in brackets, or after a dash.
func plainTitle(s string) string {
	s = strings.ToLower(s)
	if i := strings.IndexAny(s, "(["); i > 0 {
		s = s[:i]
	}
	s, _, _ = strings.Cut(s, " - ")
	return strings.TrimSpace(s)
}

// spaced leaves out of a list what may not follow the track before. Strict wants at least another artist, or nothing.
func (p *planner) spaced(pl *model.Playlist, list []plItem, at time.Time) []plItem {
	h := p.lately()
	can := func(it plItem) bool { return p.may(pl, h, it, at) }
	var far, other []plItem
	for _, it := range list {
		if p.sameArtist(it) {
			continue
		}
		if other = append(other, it); !p.alike(it, pl.Mix) {
			far = append(far, it)
		}
	}
	switch {
	case slices.ContainsFunc(far, can):
		return far
	case len(other) > 0 || p.strict:
		return other
	}
	return list
}

// songs are the tracks of a playlist that may play now: where the station has a curve, those that fit the hour, as long as one of
// them can play without breaking a rule.
func (p *planner) songs(pl *model.Playlist, at time.Time, once bool) []plItem {
	w := want{}
	free := !once && !pl.IsJingle && pl.Order != model.OrderSequential
	if p.aging != nil && free {
		w.until = p.aging.old(at)
	}
	again := func() []plItem {
		list := p.items.Pending(pl, 200, w)
		if len(list) == 0 && !once {
			p.items.Reset(pl, at)
			pl.QueueResetAt = at
			list = p.items.Pending(pl, 200, w)
		}
		return list
	}
	if p.mood == nil || !free {
		return again()
	}
	h, target := p.lately(), p.mood.target(at)
	can := func(list []plItem) bool {
		return slices.ContainsFunc(list, func(it plItem) bool { return p.may(pl, h, it, at) && (p.aging == nil || !p.sameArtist(it)) })
	}
	for _, width := range energyWidths {
		w.low, w.high = p.mood.around(target, width)
		list := p.items.Pending(pl, 200, w)
		if !can(list) && p.items.Return(pl, w) { // each height of the curve has a round of its own: nobody waits for the rest of the library
			list = p.items.Pending(pl, 200, w)
		}
		if can(list) {
			return list
		}
	}
	w.low, w.high = 0, 0
	w.near, _ = p.mood.around(target, 0)
	w.near = max(w.near, 0.01)
	return again()
}

// may tells whether a track can play without coming back too soon.
func (p *planner) may(pl *model.Playlist, h *lately, it plItem, at time.Time) bool {
	if !pl.AvoidDuplicates || p.dup <= 0 {
		return it.SongID != h.last
	}
	return p.rested(h.song, it.SongID, at) && !slices.ContainsFunc(it.who(), func(a string) bool { return !p.rested(h.artist, artistKey(a), at) })
}

// rested tells whether enough time has gone by since a song, or an artist, was on air.
func (p *planner) rested(last map[string]time.Time, k string, at time.Time) bool {
	t, ok := last[k]
	return k == "" || !ok || at.Sub(t) >= p.dup
}

// tune gives the planner the age and the energy of the music, when the station uses them.
func (e *Engine) tune(p *planner) {
	st := e.st.Load()
	if !st.Rotation.Enabled && !st.Energy.Enabled {
		return
	}
	db, t := e.app.DB, e.tuned()
	p.items, p.tuned = dbItems{db, t}, t
	if ranks := e.ranksNow(); st.Energy.Enabled && CheckEnergy(&st.Energy) == nil && len(ranks) > 0 {
		p.mood = &mood{st.Energy.Days, ranks, p.loc}
	}
	if st.Rotation.Enabled && len(st.Rotation.Groups) > 0 {
		now := time.Now()
		p.aging = e.agingOf(st.Rotation.Groups, t, now, p.all)
		p.aging.played = map[string]time.Time{}
		if _, slower := p.aging.paces(now); slower > 1 { // so many that the next turn of each is more than a day away
			var rows []struct {
				SongID string
				At     time.Time
			}
			db.Raw(`SELECT song_id, max(started_at) AS at FROM song_histories WHERE station_id = ? AND started_at > ? AND song_id <> '' GROUP BY song_id`, e.id, now.AddDate(0, 0, -30)).Scan(&rows)
			for _, r := range rows {
				p.aging.played[r.SongID] = r.At
			}
		}
	}
	e.rememberSound(p)
}

func (e *Engine) tuned() *tuned {
	t := &tuned{station: e.id}
	if f := e.st.Load().Rotation.From; f != nil {
		t.from = *f
	}
	return t
}

// agingOf reads the music of some playlists. Which ones are on air is not for the database to say: a period or an experiment may
// have put there one that is off as a rule.
func (e *Engine) agingOf(groups []model.RotationGroup, t *tuned, now time.Time, pls []*model.Playlist) *aging {
	a := &aging{groups: groups, lists: pls, since: map[string]time.Time{}, classic: map[uint]bool{}}
	const from = ` FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN media m ON m.id = pm.media_id`
	lists := []uint{0}
	for _, p := range pls {
		lists = append(lists, p.ID)
	}
	const where = ` WHERE p.station_id = ? AND p.id IN ? AND p.source = 'songs' AND NOT p.is_jingle AND p.play_order <> 'sequential' AND m.length > 0 AND `
	old := a.old(now)
	e.app.DB.Raw(`SELECT pm.id AS row_id, pm.playlist_id, m.id AS media_id, m.song_id, m.title, m.artist, m.artists, m.bpm, m.music_key, m.length`+t.cols()+from+t.joins()+where+arrivedSQL+` > ? ORDER BY since DESC, pm.id LIMIT 5000`,
		t.from, e.id, e.id, lists, t.from, old).Scan(&a.rows)
	for _, r := range a.rows {
		a.since[r.Item.SongID] = r.Item.Since
	}
	var ids []uint
	e.app.DB.Raw(`SELECT DISTINCT pm.playlist_id`+from+t.joins()+where+arrivedSQL+` <= ?`, e.id, e.id, lists, t.from, old).Scan(&ids)
	for _, id := range ids {
		a.classic[id] = true
	}
	return a
}

// rememberSound adds to the latest plays how they sound: two that are alike do not go together.
func (e *Engine) rememberSound(p *planner) {
	songs := []string{}
	latest := p.recent[:min(len(p.recent), 12)]
	for i := range latest {
		latest[i].Energy = -1
		if !latest[i].Jingle && latest[i].SongID != "" {
			songs = append(songs, latest[i].SongID)
		}
	}
	var ms []struct {
		SongID string
		Title  string
		BPM    float64 `gorm:"column:bpm"`
		Key    string  `gorm:"column:music_key"`
		Energy float64
	}
	e.app.DB.Raw(`SELECT m.song_id, m.title, m.bpm, m.music_key, coalesce(x.energy, -1) AS energy FROM media m LEFT JOIN media_energies x ON x.media_id = m.id WHERE m.storage_id = ? AND m.song_id IN ?`, e.st.Load().MediaStorageID, append(songs, "")).Scan(&ms)
	for i := range latest {
		for _, m := range ms {
			if m.SongID == latest[i].SongID {
				latest[i].Title, latest[i].BPM, latest[i].Key, latest[i].Energy = m.Title, m.BPM, m.Key, m.Energy
			}
		}
	}
}

// ---------------------------------------------------------------- what people choose and see

// RotationStyles are the ready ones, from the quietest.
var RotationStyles = []model.Rotation{
	{Style: "calm", Groups: []model.RotationGroup{{Weeks: 4, PerDay: 3}, {Weeks: 8, PerDay: 1}}},
	{Style: "big", Groups: []model.RotationGroup{{Weeks: 4, PerDay: 5}, {Weeks: 8, PerDay: 2}}},
	{Style: "hits", Groups: []model.RotationGroup{{Weeks: 3, PerDay: 8}, {Weeks: 6, PerDay: 3}, {Weeks: 12, PerDay: 1}}},
}

// CheckRotation puts the numbers inside their limits.
func CheckRotation(r *model.Rotation) error {
	if r.Enabled && len(r.Groups) == 0 {
		return i18n.Err("the_rotation_needs_a_group")
	}
	if len(r.Groups) > 6 {
		return i18n.Err("at_most_n_groups", "n", 6)
	}
	for i := range r.Groups {
		g := &r.Groups[i]
		if g.Name = Clip(OneLine(g.Name), 60); g.Weeks < 1 || g.Weeks > 104 || g.PerDay < 1 || g.PerDay > 24 {
			return i18n.Err("from_1_to_104_weeks_and_from_1_to_24_plays")
		}
	}
	r.Style = ""
	for _, s := range RotationStyles {
		if slices.EqualFunc(s.Groups, r.Groups, func(a, b model.RotationGroup) bool { return a.Weeks == b.Weeks && a.PerDay == b.PerDay }) {
			r.Style = s.Style
		}
	}
	if r.Groups == nil {
		r.Groups = []model.RotationGroup{}
	}
	return nil
}

// SaveRotation keeps the choice, and has the queue made again with it.
func (e *Engine) SaveRotation(a *App, r model.Rotation) error {
	if err := CheckRotation(&r); err != nil {
		return err
	}
	if err := a.DB.Model(&model.Station{ID: e.id}).Select("Rotation").Updates(&model.Station{Rotation: r}).Error; err != nil {
		return err
	}
	e.Reload()
	e.MarkDirty()
	if r.Enabled {
		go e.app.MeasureMissing()
	}
	return nil
}

// RotationReport is where the music is now.
type RotationReport struct {
	Groups   []GroupReport `json:"groups"`
	Classics int64         `json:"classics"`
	Total    int64         `json:"total"`
	Slower   float64       `json:"slower"` // how many times less than asked each track plays, because there are too many. 1: it all fits
	Tracks   []AgingTrack  `json:"tracks"`
	Measured Measured      `json:"measured"`
}

type GroupReport struct {
	Tracks int     `json:"tracks"`
	Played float64 `json:"played"` // times each one, on average, in the last day
}

type AgingTrack struct {
	MediaID uint      `json:"media_id"`
	Title   string    `json:"title"`
	Artist  string    `json:"artist"`
	Group   int       `json:"group"`
	Until   time.Time `json:"until"`  // when it goes to the next one
	Played  int       `json:"played"` // in the last day
	ByHand  bool      `json:"by_hand"`
}

// Rotating tells in which group each track is, and how much it has played. The groups may be others than those in use: this way
// people see what a choice would do before they make it.
func (e *Engine) Rotating(r model.Rotation) *RotationReport {
	now := time.Now()
	t := &tuned{station: e.id}
	if r.From != nil {
		t.from = *r.From
	}
	a := e.agingOf(r.Groups, t, now, e.playlists())
	out := &RotationReport{Groups: make([]GroupReport, len(r.Groups)), Tracks: []AgingTrack{}}
	_, out.Slower = a.paces(now)
	plays := map[string]int{}
	var rows []struct {
		SongID string
		N      int
	}
	e.app.DB.Raw(`SELECT song_id, count(*) AS n FROM song_histories WHERE station_id = ? AND started_at > ? AND visible GROUP BY song_id`, e.id, now.Add(-24*time.Hour)).Scan(&rows)
	for _, x := range rows {
		plays[x.SongID] = x.N
	}
	var moved []uint
	e.app.DB.Model(&model.RotationDate{}).Where("station_id = ?", e.id).Pluck("media_id", &moved)
	seen := map[uint]bool{}
	for _, x := range a.rows {
		g := groupAt(r.Groups, x.Item.Since, now)
		if g < 0 || seen[x.Item.MediaID] {
			continue
		}
		seen[x.Item.MediaID] = true
		n := plays[x.Item.SongID]
		out.Groups[g].Tracks++
		out.Groups[g].Played += float64(n)
		out.Tracks = append(out.Tracks, AgingTrack{x.Item.MediaID, x.Item.Title, x.Item.Artist, g, x.Item.Since.AddDate(0, 0, 7*weeks(r.Groups[:g+1])), n, slices.Contains(moved, x.Item.MediaID)})
	}
	for i := range out.Groups {
		if out.Groups[i].Tracks > 0 {
			out.Groups[i].Played /= float64(out.Groups[i].Tracks)
		}
	}
	slices.SortStableFunc(out.Tracks, func(x, y AgingTrack) int { return cmp.Or(cmp.Compare(x.Group, y.Group), y.Until.Compare(x.Until)) })
	out.Tracks = out.Tracks[:min(len(out.Tracks), 300)]
	e.app.DB.Raw(`SELECT count(DISTINCT c.media_id) FROM (`+choosable+`) c`, e.id).Scan(&out.Total)
	out.Classics = max(0, out.Total-int64(len(seen)))
	out.Measured = e.Measured()
	return out
}

// Move puts some tracks in a group: they count as if they had just got there, and from then on they go on by themselves. Past the
// last group they are classics; before the first, each goes back to the day it arrived.
func (e *Engine) Move(db *gorm.DB, media []uint, group int) error {
	groups := e.st.Load().Rotation.Groups
	if len(groups) == 0 {
		return i18n.Err("first_turn_the_rotation_on")
	}
	var ids []uint
	if err := db.Model(&model.Media{}).Where("storage_id = ? AND id IN ?", e.st.Load().MediaStorageID, media).Pluck("id", &ids).Error; err != nil {
		return err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("station_id = ? AND media_id IN ?", e.id, append(ids, 0)).Delete(&model.RotationDate{}).Error; err != nil || group < 0 {
			return err
		}
		since := time.Unix(0, 0)
		if group < len(groups) {
			since = time.Now().AddDate(0, 0, -7*weeks(groups[:group]))
		}
		for _, id := range ids {
			if err := tx.Create(&model.RotationDate{StationID: e.id, MediaID: id, Since: since}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	e.MarkDirty()
	return err
}
