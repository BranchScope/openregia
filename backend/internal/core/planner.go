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
}

// who plays the track, one by one.
func (it *plItem) who() []string {
	if len(it.Artists) > 0 {
		return it.Artists
	}
	return []string{it.Artist}
}

type itemSource interface {
	// Pending returns the tracks still to be played in this round, already sorted.
	Pending(pl *model.Playlist, limit int) []plItem
	// Reset starts the round of the playlist again.
	Reset(pl *model.Playlist, at time.Time)
	// Pass leaves a track out of this round.
	Pass(pl *model.Playlist, it plItem)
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
}

// lineup gives the playlists that play on behalf of this one: itself, or those of a lineup. The history only knows them.
func lineup(pl *model.Playlist) []uint {
	ids := []uint{pl.ID}
	if pl.Source == model.SourceGroup {
		for _, m := range pl.Members {
			ids = append(ids, m.PlaylistID)
		}
	}
	return ids
}

func (p *planner) lastPlayed(pl *model.Playlist) (time.Time, int, bool) {
	songs, ids := 0, lineup(pl)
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
		target := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), pl.PerHourMinute, 0, 0, p.loc)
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
	for _, tier := range [][]cand{specialSched, special, sched, general, blocks} {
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
			if out := p.fromPlaylist(c.pl, at, 0); len(out) > 0 {
				for j := range out {
					out[j].Log = append([]string{i18n.Note("playlist_name_why", "name", c.pl.Name, "why", c.why)}, out[j].Log...)
				}
				return out
			}
			tier = append(tier[:i:i], tier[i+1:]...)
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
		byID := map[uint]*model.Playlist{}
		for _, x := range p.pls {
			byID[x.ID] = x
		}
		var out []pick
		for _, m := range pl.Members {
			sub := byID[m.PlaylistID]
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
	p.recent = append([]played{{PlaylistID: pl.ID, SongID: it.SongID, Artists: it.who(), At: at, Jingle: pl.IsJingle, BPM: it.BPM, Key: it.Key}}, p.recent...)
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
	list := p.items.Pending(pl, 200)
	if len(list) == 0 && !once {
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
		list = p.items.Pending(pl, 200)
	}
	if len(list) == 0 {
		if p.starved == nil {
			p.starved = map[uint]bool{}
		}
		p.starved[pl.ID] = true
		return nil
	}
	if len(list) == 1 && p.weight > 0 && p.heard(list[0].SongID, at) { // a favorite, left alone at the end of the round
		p.items.Pass(pl, list[0])
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
		if again := p.items.Pending(pl, 200); len(again) > 0 {
			list = again
		}
	}
	list = p.byTaste(pl, list)
	if room := p.room(at); room > 0 && pl.Order != model.OrderSequential && !pl.IsJingle {
		list = fits(list, room)
	}
	for {
		it, why := p.choose(pl, list, at)
		k := pick{Playlist: pl, Item: it, Log: []string{why}}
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

// choose avoids repeating track and artist within the configured window. When that is not
// possible it loosens the rules, rather than running out of music.
func (p *planner) choose(pl *model.Playlist, list []plItem, at time.Time) (plItem, string) {
	if pl.Order == model.OrderSequential {
		return list[0], i18n.Note("sequential_order")
	}
	if pl.IsJingle || len(list) == 1 {
		return list[0], i18n.Note("first_available")
	}
	songAt, artistAt := map[string]time.Time{}, map[string]time.Time{}
	var lastSong string
	for i, h := range p.recent {
		if i == 0 {
			lastSong = h.SongID
		}
		if _, ok := songAt[h.SongID]; !ok && h.SongID != "" {
			songAt[h.SongID] = h.At
		}
		for _, a := range h.Artists {
			a = artistKey(a)
			if _, ok := artistAt[a]; !ok && a != "" {
				artistAt[a] = h.At
			}
		}
	}
	mixed := func(may ...func(plItem) bool) (plItem, bool) {
		for _, f := range may {
			if it, ok := p.goesWith(list, f); ok && pl.Mix {
				return it, true
			}
		}
		return plItem{}, false
	}
	if !pl.AvoidDuplicates || p.dup <= 0 {
		if it, ok := mixed(func(it plItem) bool { return it.SongID != lastSong }); ok {
			return it, mixNote(it)
		}
		for _, it := range list {
			if it.SongID != lastSong {
				return it, i18n.Note("repeat_check_is_off")
			}
		}
		return list[0], i18n.Note("only_track_left")
	}
	fresh := func(m map[string]time.Time, k string) bool {
		t, ok := m[k]
		return k == "" || !ok || at.Sub(t) >= p.dup
	}
	good := func(it plItem) bool {
		return fresh(songAt, it.SongID) && !slices.ContainsFunc(it.who(), func(a string) bool { return !fresh(artistAt, artistKey(a)) })
	}
	if it, ok := mixed(good, func(it plItem) bool { return fresh(songAt, it.SongID) }); ok {
		return it, mixNote(it)
	}
	for _, it := range list {
		if good(it) {
			return it, i18n.Note("track_and_artist_not_heard_recently")
		}
	}
	for _, it := range list {
		if fresh(songAt, it.SongID) {
			return it, i18n.Note("artist_heard_recently_new_track")
		}
	}
	best := append([]plItem(nil), list...)
	sort.SliceStable(best, func(i, j int) bool { return songAt[best[i].SongID].Before(songAt[best[j].SongID]) })
	return best[0], i18n.Note("every_track_is_recent_chose")
}

func artistKey(a string) string { return strings.ToLower(strings.TrimSpace(a)) }
