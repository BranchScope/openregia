package core

import (
	"math/rand"
	"slices"
	"sort"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// plItem is a candidate track of a playlist.
type plItem struct {
	RowID   uint
	MediaID uint
	SongID  string
	Title   string
	Artist  string
	Artists []string `gorm:"serializer:json"`
	BPM     float64  `gorm:"column:bpm"`
	Key     string   `gorm:"column:music_key"`
	Length  float64
	Since   time.Time // the day it counts from, and how charged it is: only where the station looks at them, see tuned
	Energy  float64
}

// who plays the track, one by one.
func (it *plItem) who() []string {
	if len(it.Artists) > 0 {
		return it.Artists
	}
	return []string{it.Artist}
}

type itemSource interface {
	// Pending returns the tracks still to be played in this round, among those that are wanted, already sorted.
	Pending(pl *model.Playlist, limit int, w want) []plItem
	// Reset starts the round of the playlist again.
	Reset(pl *model.Playlist, at time.Time)
	// Pass leaves a track out of this round.
	Pass(pl *model.Playlist, it plItem)
	// Return starts the round again only for the tracks with a wanted energy. False: there are none that had already played.
	Return(pl *model.Playlist, w want) bool
}

// played is a play that already happened or is already queued, most recent first.
type played struct {
	PlaylistID uint
	SongID     string
	Artists    []string
	At         time.Time
	Jingle     bool
	Campaign   uint
	Announce   uint
	Host       bool
	BPM        float64
	Key        string
	Title      string
	Energy     float64
}

type pick struct {
	Playlist *model.Playlist
	Item     plItem
	Log      []string
	Again    bool // people like it: it stays in this round
	Campaign *model.Campaign
	Announce *model.Announcement
	Host     bool
	Slot     *model.ClockSlot // the moment of the clock that asked for it
}

// planner chooses what to put on air at a given instant. It does not touch the database:
// the "last played" state is always worked out from history plus queue, so deleting the
// queue leaves no wrong counters behind.
type planner struct {
	pls     []*model.Playlist
	all     []*model.Playlist // with both those of an experiment: see turn
	swap    *model.Swap
	items   itemSource
	recent  []played
	before  map[uint]int // tracks played before those, since a playlist that is not among them
	dup     time.Duration
	rnd     *rand.Rand
	loc     *time.Location
	starved map[uint]bool // playlists with no tracks available in this round

	votes    map[string]float64 // from -1, everybody dislikes it, to 1
	weight   float64            // how much they count, 0 to 1
	ads      []*campaign
	adsGap   time.Duration // between two of the same sector
	announce []*model.Announcement
	host     *model.HostConfig // nil when it cannot talk
	clocks   []*model.Clock
	covers   []cover // who stands in for somebody: see breaks.go
	heard    *lately

	aging  *aging // nil: every track plays as often as the others
	mood   *mood  // nil: every hour is the same
	strict bool   // rather nothing than the same artist again: another playlist may have somebody else
	looked bool   // none of the new tracks has its turn now
	tuned  *tuned // what the two above need to know about each track
}

// turn leaves only the playlists of that day, when there is an experiment.
func (p *planner) turn(at time.Time) { p.pls = todays(p.all, p.swap, at.In(p.loc)) }

// lineup gives the playlists that play on behalf of this one: itself, or those of a lineup. The history only knows them.
func (p *planner) lineup(pl *model.Playlist) []uint {
	ids := []uint{pl.ID}
	if pl.Source == model.SourceGroup {
		for _, m := range pl.Members {
			ids = append(ids, p.both(m.PlaylistID)...)
		}
	}
	return ids
}

func (p *planner) lastPlayed(pl *model.Playlist) (time.Time, int, bool) {
	songs, ids := 0, p.lineup(pl)
	for _, h := range p.recent {
		if h.PlaylistID != 0 && slices.Contains(ids, h.PlaylistID) {
			return h.At, songs, true
		}
		if !h.Jingle {
			songs++
		}
	}
	return time.Time{}, songs + p.before[pl.ID], false
}

// scheduled tells whether the playlist has a time slot and whether now is its moment.
func (p *planner) scheduled(pl *model.Playlist, at time.Time) (has, active bool, occ schedule.Occurrence, item model.ScheduleItem) {
	if len(pl.Schedule) == 0 {
		return false, true, schedule.Occurrence{}, model.ScheduleItem{}
	}
	it, o, ok := schedule.Current(pl.Schedule, at.In(p.loc))
	if !ok { // a "single time" start already in progress goes on until its tracks run out
		local := at.In(p.loc)
		for _, s := range schedule.Between(pl.Schedule, local.Add(-12*time.Hour), local) {
			if s.Point && !pl.QueueResetAt.Before(s.Start) && !local.Before(s.Start) {
				return true, true, s.Occurrence, s.Item
			}
		}
	}
	return true, ok, o, it
}

func (p *planner) due(pl *model.Playlist, at time.Time) (bool, string) {
	last, songs, ever := p.lastPlayed(pl)
	switch pl.Type {
	case model.PlaylistPerSongs:
		n := max(pl.PerSongs, 1)
		return songs >= n, i18n.Note("n_tracks_have_played_out", "n", songs, "total", n)
	case model.PlaylistPerMinutes:
		m := time.Duration(max(pl.PerMinutes, 1)) * time.Minute
		return !ever || at.Sub(last) >= m, i18n.Note("every_n_minutes", "n", pl.PerMinutes)
	case model.PlaylistPerHour:
		l := at.In(p.loc)
		target := hourOf(l).Add(time.Duration(pl.PerHourMinute) * time.Minute)
		if target.After(l) {
			target = target.Add(-time.Hour)
		}
		return l.Sub(target) < schedule.PointWindow && (!ever || last.Before(target)), i18n.Note("at_minute_minute_of_every_hour", "minute", pl.PerHourMinute)
	}
	return false, ""
}

// next returns the next track, or the whole block when it is a lineup's turn.
func (p *planner) next(at time.Time) []pick {
	if p.starved == nil {
		p.starved = map[uint]bool{}
	}
	now, on, _ := p.clockSlots(at)
	if now != nil {
		if out := p.fromSlot(now, at); len(out) > 0 {
			return out
		}
	}
	if k := p.special(at); k != nil {
		return []pick{*k}
	}
	if out := p.covered(at); len(out) > 0 {
		return out
	}
	if on != nil {
		if out := p.fromSlot(on, at); len(out) > 0 {
			return out
		}
	}
	inGroup := map[uint]bool{}
	for _, pl := range p.pls {
		if pl.IsEnabled && pl.Source == model.SourceGroup {
			for _, m := range pl.Members {
				inGroup[m.PlaylistID] = true
			}
		}
	}
	type cand struct {
		pl  *model.Playlist
		why string
	}
	var special, specialSched, sched, general, blocks []cand
	for _, pl := range p.pls {
		if !pl.IsEnabled || pl.Type == model.PlaylistAdvanced || (pl.Source == model.SourceRemote && pl.RemoteType != "playlist") {
			continue
		}
		has, active, _, _ := p.scheduled(pl, at)
		if !active {
			continue
		}
		if pl.Type != model.PlaylistDefault {
			if ok, why := p.due(pl, at); ok {
				if has {
					specialSched = append(specialSched, cand{pl, i18n.Note("scheduled_why", "why", why)})
				} else {
					special = append(special, cand{pl, why})
				}
			}
			continue
		}
		if has {
			sched = append(sched, cand{pl, i18n.Note("scheduled_at_this_time")})
		} else if c := (cand{pl, i18n.Note("in_rotation_lowercase")}); inGroup[pl.ID] { // from the lineup only, unless there is nothing else
			blocks = append(blocks, c)
		} else {
			general = append(general, c)
		}
	}
	draw := func(tier []cand) []pick {
		tier = slices.Clone(tier)
		defer func() { p.looked = false }()
		for len(tier) > 0 {
			total := 0
			for _, c := range tier {
				total += max(c.pl.Weight, 1)
			}
			r, i := p.rnd.Intn(total), 0
			for ; i < len(tier)-1; i++ {
				if r -= max(tier[i].pl.Weight, 1); r < 0 {
					break
				}
			}
			c := tier[i]
			p.looked = c.pl.Type == model.PlaylistDefault && c.pl.Source != model.SourceGroup
			if out := p.fromPlaylist(c.pl, at, 0); len(out) > 0 {
				for j := range out {
					out[j].Log = append([]string{i18n.Note("playlist_name_why", "name", c.pl.Name, "why", c.why)}, out[j].Log...)
				}
				return out
			}
			tier = append(tier[:i:i], tier[i+1:]...)
		}
		return nil
	}
	for _, tier := range [][]cand{specialSched, special, sched, general, blocks} {
		if p.aging == nil {
			if out := draw(tier); out != nil {
				return out
			}
			continue
		}
		var pls []*model.Playlist
		for _, c := range tier {
			if c.pl.Type == model.PlaylistDefault {
				pls = append(pls, c.pl)
			}
		}
		if out := p.newer(pls, at, false); out != nil {
			return out
		}
		p.strict = true
		out := draw(tier)
		if p.strict = false; out == nil {
			out = draw(tier)
		}
		if out == nil {
			out = p.newer(pls, at, true)
		}
		if out != nil {
			return out
		}
	}
	return nil
}

func (p *planner) fromPlaylist(pl *model.Playlist, at time.Time, depth int) []pick {
	if pl.Source == model.SourceGroup {
		if depth > 0 {
			return nil // no lineups inside lineups
		}
		if has, active, occ, item := p.scheduled(pl, at); has && active && (item.LoopOnce || occ.Point) {
			if last, _, ever := p.lastPlayed(pl); ever && last.After(occ.Start.Add(-time.Minute)) { // it may start a few seconds early
				return nil
			}
		}
		var out []pick
		for _, m := range pl.Members {
			sub := p.playlist(m.PlaylistID)
			if sub == nil || !sub.IsEnabled {
				continue
			}
			for range max(m.Count, 1) {
				got := p.fromPlaylist(sub, at, depth+1)
				if len(got) == 0 {
					break
				}
				got[0].Log = append(got[0].Log, i18n.Note("block_of_the_lineup_name", "name", pl.Name))
				out = append(out, got...)
				p.remember(sub, got[0].Item, at)
			}
		}
		return out
	}
	if pl.Source == model.SourceRemote {
		return []pick{{Playlist: pl, Log: []string{i18n.Note("remote_list")}}}
	}
	return p.pickSong(pl, at)
}

func (p *planner) remember(pl *model.Playlist, it plItem, at time.Time) {
	p.recent = append([]played{{PlaylistID: pl.ID, SongID: it.SongID, Artists: it.who(), At: at, Jingle: pl.IsJingle, BPM: it.BPM, Key: it.Key, Title: it.Title, Energy: it.Energy}}, p.recent...)
	if p.heard != nil {
		p.heard.add(p.recent[0])
	}
	if p.aging != nil && p.aging.played != nil {
		p.aging.played[it.SongID] = at
	}
}

func (p *planner) pickSong(pl *model.Playlist, at time.Time) []pick {
	if p.starved[pl.ID] {
		return nil
	}
	has, active, occ, item := p.scheduled(pl, at)
	once := has && active && (item.LoopOnce || occ.Point)
	if once && pl.QueueResetAt.Before(occ.Start) { // new time slot: start from the beginning
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
	}
	aged := p.aging != nil && p.takesAge(pl, at)
	if aged && !p.looked {
		if out := p.newer([]*model.Playlist{pl}, at, false); out != nil {
			return out
		}
	}
	var list []plItem
	if !aged || p.aging.hasClassics(pl.ID, at) {
		list = p.songs(pl, at, once)
	}
	if len(list) == 0 {
		if aged && !p.looked {
			if out := p.newer([]*model.Playlist{pl}, at, true); out != nil {
				return out
			}
		}
		if p.starved == nil {
			p.starved = map[uint]bool{}
		}
		p.starved[pl.ID] = true
		return nil
	}
	if len(list) == 1 && p.weight > 0 && p.mood == nil && p.heardJustNow(list[0].SongID, at) { // a favorite, left alone at the end of the round
		p.items.Pass(pl, list[0])
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
		if again := p.songs(pl, at, once); len(again) > 0 {
			list = again
		}
	}
	if !once && p.roundEnds(pl, list, at) {
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
		if again := p.songs(pl, at, once); len(again) > 0 {
			list = again
		}
	}
	if aged {
		if list = p.spaced(pl, list, at); len(list) == 0 {
			return nil
		}
	}
	list = p.byTaste(pl, list)
	if room := p.room(at); room > 0 && pl.Order != model.OrderSequential && !pl.IsJingle {
		list = fits(list, room)
	}
	for {
		it, why := p.choose(pl, list, at)
		k := pick{Playlist: pl, Item: it, Log: []string{why}}
		if aged {
			k.Log = append(k.Log, i18n.Note("a_classic_plays_in_the_time_left"))
		}
		if p.mood != nil && !pl.IsJingle && pl.Order != model.OrderSequential {
			k.Log = append(k.Log, p.mood.note(it, at))
		}
		if o := p.opinion(pl, it); pl.Order == model.OrderShuffle && len(list) > 1 {
			switch luck := p.rnd.Float64(); {
			case luck < o*mostAgain:
				k.Again, k.Log = true, append(k.Log, i18n.Note("people_like_it_it_comes_back_sooner"))
			case luck < -o*mostLeft: // it skips this round
				p.items.Pass(pl, it)
				list = slices.DeleteFunc(slices.Clone(list), func(x plItem) bool { return x.RowID == it.RowID && x.MediaID == it.MediaID })
				continue
			}
		}
		return []pick{k}
	}
}

// roundEnds tells that the round may as well start again: the few tracks left are all of the artist who has just played, and
// somebody else in the playlist has waited enough.
func (p *planner) roundEnds(pl *model.Playlist, list []plItem, at time.Time) bool {
	if pl.Order != model.OrderShuffle || pl.IsJingle || !pl.AvoidDuplicates || p.dup <= 0 || slices.ContainsFunc(list, func(it plItem) bool { return !p.sameArtist(it) }) {
		return false
	}
	var round []plItem
	for _, x := range p.recent {
		if x.PlaylistID == pl.ID && !x.At.Before(pl.QueueResetAt) {
			round = append(round, plItem{SongID: x.SongID, Artists: x.Artists})
		}
	}
	if len(list) > max(3, len(round)/10) {
		return false
	}
	_, ok := p.somebodyElse(round, at)
	return ok || pl.QueueResetAt.Before(p.recent[len(p.recent)-1].At) // or the others played so long ago that nobody remembers
}

// somebodyElse is the track heard the longest ago, among those of other artists than the one who has just played. It has waited at
// least half of the time it should, or half of the time the others did where the playlist is too short for that.
func (p *planner) somebodyElse(list []plItem, at time.Time) (best plItem, ok bool) {
	h, most, longest := p.lately(), time.Duration(-1), time.Duration(0)
	for _, it := range list {
		waited := p.dup
		if t, ok := h.song[it.SongID]; ok {
			waited = min(at.Sub(t), p.dup)
		}
		if longest = max(longest, waited); waited > most && !p.sameArtist(it) {
			best, most = it, waited
		}
	}
	return best, most >= 0 && most >= longest/2
}

// choose avoids repeating track and artist within the configured window. When that is not
// possible it loosens the rules, rather than running out of music.
func (p *planner) choose(pl *model.Playlist, list []plItem, at time.Time) (plItem, string) {
	if pl.Order == model.OrderSequential {
		return list[0], i18n.Note("sequential_order")
	}
	if pl.IsJingle || len(list) == 1 {
		return list[0], i18n.Note("first_available")
	}
	h := p.lately()
	mixed := func(may ...func(plItem) bool) (plItem, bool) {
		for _, f := range may {
			if it, ok := p.goesWith(list, f); ok && pl.Mix {
				return it, true
			}
		}
		return plItem{}, false
	}
	if !pl.AvoidDuplicates || p.dup <= 0 {
		if it, ok := mixed(func(it plItem) bool { return it.SongID != h.last }); ok {
			return it, mixNote(it)
		}
		for _, it := range list {
			if it.SongID != h.last {
				return it, i18n.Note("repeat_check_is_off")
			}
		}
		return list[0], i18n.Note("only_track_left")
	}
	good := func(it plItem) bool { return p.may(pl, h, it, at) }
	rested := func(it plItem) bool { return p.rested(h.song, it.SongID, at) }
	if it, ok := mixed(good, func(it plItem) bool { return rested(it) && !p.sameArtist(it) }, rested); ok {
		return it, mixNote(it)
	}
	for _, it := range list {
		if good(it) {
			return it, i18n.Note("track_and_artist_not_heard_recently")
		}
	}
	// Few artists in the playlist: the time between two tracks of the same one gets shorter, and only at the end it is none.
	for part := time.Duration(2); part <= 8; part *= 2 {
		for _, it := range list {
			if rested(it) && !slices.ContainsFunc(it.who(), func(a string) bool {
				t, ok := h.artist[artistKey(a)]
				return ok && at.Sub(t) < p.dup/part
			}) {
				return it, i18n.Note("artist_heard_recently_new_track")
			}
		}
	}
	for _, it := range list {
		if rested(it) && !p.sameArtist(it) {
			return it, i18n.Note("artist_heard_recently_new_track")
		}
	}
	if it, ok := p.somebodyElse(list, at); ok {
		return it, i18n.Note("every_track_is_recent_chose")
	}
	for _, it := range list {
		if rested(it) {
			return it, i18n.Note("artist_heard_recently_new_track")
		}
	}
	best := append([]plItem(nil), list...)
	sort.SliceStable(best, func(i, j int) bool { return h.song[best[i].SongID].Before(h.song[best[j].SongID]) })
	return best[0], i18n.Note("every_track_is_recent_chose")
}

func artistKey(a string) string { return strings.ToLower(strings.TrimSpace(a)) }
