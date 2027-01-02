package core

import (
	"cmp"
	"context"
	"math/rand"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The dress rehearsal: what would go on air, worked out by the same planner that does it for real, on a copy of its notes.

const (
	RehearsalFar  = 14 * 24 * time.Hour // how far ahead it can look
	RehearsalLong = 24 * time.Hour      // how much it tells at a time
	rehearsalLead = 30 * time.Minute    // of a day far away: what plays just before
	lateIs        = 3 * time.Minute     // a moment of the clock later than this is worth a word
)

// Rehearsed is something that would go on air.
type Rehearsed struct {
	At       time.Time `json:"at"`
	Seconds  float64   `json:"seconds"`
	Kind     string    `json:"kind"` // track, jingle, announcement, sponsor, host, relay, live, shared, silence
	Title    string    `json:"title"`
	Artist   string    `json:"artist"`
	Playlist string    `json:"playlist"`
	MediaID  uint      `json:"media_id"`
	Cut      bool      `json:"cut"` // something on the dot stops it before its end
	Log      []string  `json:"log"`

	slot   *model.ClockSlot
	list   *model.Playlist
	queued bool
}

// Remark is something to look at before it happens.
type Remark struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`  // silence, repeat, artist, overlap, late, lost, empty, sponsor
	Count int       `json:"count"` // the same one, more than once
	Text  string    `json:"text"`
}

type Rehearsal struct {
	From    time.Time   `json:"from"`
	To      time.Time   `json:"to"`
	Items   []Rehearsed `json:"items"`
	Remarks []Remark    `json:"remarks"`
}

// drafted are the playlists copied in memory: the rehearsal takes tracks from here, and the real ones stay where they are.
type drafted struct {
	rows map[uint][]*draftRow // of each playlist
	byID map[uint]*draftRow
	rnd  *rand.Rand
}

type draftRow struct {
	Item       plItem `gorm:"embedded"`
	PlaylistID uint
	Position   int
	ShufflePos int
	Pending    bool
}

func (e *Engine) draft(pls []*model.Playlist, rnd *rand.Rand, t *tuned) *drafted {
	ids := []uint{0}
	for _, p := range pls {
		ids = append(ids, p.ID)
	}
	var rows []*draftRow
	cols, joins, args := "", "", []any{ids}
	if t != nil {
		cols, joins, args = t.cols(), t.joins(), []any{t.from, t.station, ids}
	}
	e.app.DB.Raw(`SELECT pm.id AS row_id, pm.playlist_id, pm.position, pm.shuffle_pos, pm.pending, m.id AS media_id, m.song_id, m.title, m.artist, m.artists, m.bpm, m.music_key, m.length`+cols+`
		FROM playlist_media pm JOIN media m ON m.id = pm.media_id`+joins+` WHERE pm.playlist_id IN ? AND m.length > 0`, args...).Scan(&rows)
	d := &drafted{rows: map[uint][]*draftRow{}, byID: make(map[uint]*draftRow, len(rows)), rnd: rnd}
	for _, r := range rows {
		d.rows[r.PlaylistID], d.byID[r.Item.RowID] = append(d.rows[r.PlaylistID], r), r
	}
	for _, p := range pls {
		d.sort(p)
	}
	return d
}

func (d *drafted) sort(pl *model.Playlist) {
	slices.SortFunc(d.rows[pl.ID], func(a, b *draftRow) int {
		if pl.Order == model.OrderSequential {
			return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Item.RowID, b.Item.RowID))
		}
		return cmp.Or(cmp.Compare(a.ShufflePos, b.ShufflePos), cmp.Compare(a.Item.RowID, b.Item.RowID))
	})
}

func (d *drafted) Pending(pl *model.Playlist, limit int, w want) []plItem {
	rows := d.rows[pl.ID]
	// With a big library only the first ones are looked at, unless the energy decides the order: then they go in a drawer each
	// by how good they are, and the best drawers are opened first.
	var drawers [102][]*draftRow
	plain, n := w.high == 0 && w.near == 0, 0
	look := func(r *draftRow) (more bool) {
		if !w.fits(r.Item) {
			return true
		}
		k := 0
		switch {
		case w.high > 0:
			if r.Item.Energy < 0 { // not measured: after all the others
				k = 1
			}
		case w.near > 0:
			k = min(int(w.distance(r.Item)), len(drawers)-1)
		}
		drawers[k], n = append(drawers[k], r), n+1
		return !plain || n < limit
	}
	if pl.Order == model.OrderRandom {
		for _, i := range d.rnd.Perm(len(rows)) {
			if !look(rows[i]) {
				break
			}
		}
	} else {
		for _, r := range rows {
			if r.Pending && !look(r) {
				break
			}
		}
	}
	out := make([]plItem, 0, min(limit, n))
	for _, l := range drawers {
		if len(out) == cap(out) {
			break
		}
		if w.high == 0 && w.near > 0 {
			slices.SortStableFunc(l, func(a, b *draftRow) int { return cmp.Compare(w.distance(a.Item), w.distance(b.Item)) })
		}
		for _, r := range l[:min(len(l), cap(out)-len(out))] {
			out = append(out, r.Item)
		}
	}
	return out
}

func (d *drafted) Return(pl *model.Playlist, w want) (any bool) {
	for _, r := range d.rows[pl.ID] {
		if !r.Pending && r.Item.Energy >= 0 && w.fits(r.Item) {
			r.Pending, r.ShufflePos, any = true, d.rnd.Int(), true
		}
	}
	d.sort(pl)
	return any && pl.Order != model.OrderRandom
}

func (d *drafted) Reset(pl *model.Playlist, at time.Time) {
	for _, r := range d.rows[pl.ID] {
		r.Pending, r.ShufflePos = true, d.rnd.Int()
	}
	pl.QueueResetAt = at
	d.sort(pl)
}

func (d *drafted) Pass(pl *model.Playlist, it plItem) { d.take(pl, it.RowID) }

func (d *drafted) take(pl *model.Playlist, row uint) {
	if r := d.byID[row]; r != nil && r.PlaylistID == pl.ID {
		r.Pending = false
	}
}

// block is a time that belongs to somebody else: a DJ, or the show of another radio.
type block struct {
	from, to   time.Time
	kind, name string
}

func (e *Engine) blocks(seasons []model.Season, from, to time.Time) (out []block) {
	for _, t := range e.app.turnsIn(seasons, e.id, 0, from, to) {
		out = append(out, block{t.Start, t.End, "live", t.Name})
	}
	var l []model.TakenShow
	e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&l)
	for _, t := range l {
		for _, x := range t.Times {
			if x.End.After(from) && x.Start.Before(to) {
				out = append(out, block{x.Start, x.End, "shared", t.Name})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b block) int { return a.from.Compare(b.from) })
	return out
}

// Rehearse works out what would go on air between two instants. It starts from what is on air now, so that what has been
// heard until then counts too.
func (e *Engine) Rehearse(ctx context.Context, from, to time.Time) (*Rehearsal, error) {
	return e.RehearseSeason(ctx, from, to, nil)
}

// RehearseSeason tries a special period too, even if it is not ready, and as far away as it is: then it starts a little before, and
// nobody can know what was heard until then.
func (e *Engine) RehearseSeason(ctx context.Context, from, to time.Time, draft *model.Season) (*Rehearsal, error) {
	return e.rehearse(ctx, from, to, draft, nil)
}

func (e *Engine) rehearse(ctx context.Context, from, to time.Time, draft *model.Season, try *weekTry) (*Rehearsal, error) {
	loc := e.Loc()
	now := time.Now().In(loc)
	from, to = from.In(loc), to.In(loc)
	far := from.After(now.Add(RehearsalFar))
	if to.Sub(from) > RehearsalLong || !to.After(from) || to.Before(now) || far && (draft == nil || from.After(draft.To)) {
		return nil, i18n.Err("choose_a_time_in_the_next_two_weeks")
	}
	seasons, begin := e.Seasons(), now
	if draft != nil {
		seasons = append(slices.DeleteFunc(slices.Clone(seasons), func(s model.Season) bool { return s.ID == draft.ID }), *draft)
		sortSeasons(seasons)
	}
	pls, _ := e.playlistsIn(seasons)
	rows := e.rows()
	if far || try != nil {
		begin, rows = from.Add(-rehearsalLead), nil
	}
	if try != nil { // see week.go
		if begin.Before(now) {
			begin = now
		}
		pls = append(slices.DeleteFunc(pls, func(p *model.Playlist) bool { return slices.Contains(try.off, p.ID) }), try.pls...)
	}
	p := e.planner(pls, rows)
	p.clocks, _ = e.clocksIn(seasons)
	if try != nil {
		e.tuneTrial(p, try, now)
	}
	p.rnd = rand.New(rand.NewSource(now.Truncate(time.Hour).Unix())) // asked twice, it gives the same answer
	d := e.draft(p.withCovers(), p.rnd, p.tuned)
	if try != nil {
		d.add(try)
	}
	p.items = d
	blocks := e.blocks(seasons, begin, to)
	if try != nil {
		blocks = append(blocks, try.turns...)
	}
	r := &rehearsal{e: e, p: p, d: d, pls: pls, blocks: blocks, out: &Rehearsal{From: from, To: to, Items: []Rehearsed{}, Remarks: []Remark{}}}
	at, keep := begin, e.memory()
	if !far && try == nil {
		e.locked(func() { at = e.currentEnd() })
	}
	for _, q := range rows { // already in the queue: these are certain
		at = r.add(Rehearsed{At: at, Seconds: q.Duration, Kind: kindOf(q), Title: q.Title, Artist: q.Artist, Playlist: playlistName(q.Playlist), MediaID: deref(q.MediaID), Log: q.Log, list: q.Playlist, queued: true})
	}
	for at.Before(to) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		at = r.step(at)
		for n := len(p.recent); n > 0 && at.Sub(p.recent[n-1].At) > keep; n-- { // as much as the AutoDJ remembers: more would only slow it down
			p.recent = p.recent[:n-1]
		}
	}
	r.lookAtTheTimes()
	r.lookAtTheTracks()
	r.lookAtTheClock()
	r.lookAtTheSponsors()
	slices.SortStableFunc(r.out.Remarks, func(a, b Remark) int { return a.At.Compare(b.At) })
	return r.out, nil
}

func playlistName(p *model.Playlist) string {
	if p == nil {
		return ""
	}
	return p.Name
}

func kindOf(q model.QueueItem) string {
	switch {
	case q.AnnounceID != nil:
		return "announcement"
	case q.CampaignID != nil:
		return "sponsor"
	case q.Host || q.Says != nil:
		return "host"
	case q.IsJingle:
		return "jingle"
	}
	return "track"
}

type rehearsal struct {
	e      *Engine
	p      *planner
	d      *drafted
	pls    []*model.Playlist
	blocks []block
	out    *Rehearsal
}

// add writes down something on air, and returns when the next thing starts.
func (r *rehearsal) add(x Rehearsed) time.Time {
	end := x.At.Add(time.Duration(x.Seconds * float64(time.Second)))
	if x.Kind == "track" && !x.Cut {
		if o := r.e.overlap(); time.Duration(x.Seconds*float64(time.Second)) > 2*o {
			end = end.Add(-o)
		}
	}
	if end.After(r.out.From) && x.At.Before(r.out.To) {
		if n := len(r.out.Items); x.Kind == "silence" && n > 0 && r.out.Items[n-1].Kind == "silence" {
			r.out.Items[n-1].Seconds += x.Seconds
		} else {
			r.out.Items = append(r.out.Items, x)
		}
	}
	return end
}

func (r *rehearsal) warn(kind string, at time.Time, text string) {
	for i, w := range r.out.Remarks {
		if w.Text == text {
			r.out.Remarks[i].Count++
			return
		}
	}
	r.out.Remarks = append(r.out.Remarks, Remark{at, kind, 1, text})
}

// step puts on air what comes next.
func (r *rehearsal) step(at time.Time) time.Time {
	r.p.turn(at)
	r.pls = r.p.pls
	for _, b := range r.blocks {
		if !at.Before(b.from) && at.Before(b.to) {
			return r.add(Rehearsed{At: at, Seconds: b.to.Sub(at).Seconds(), Kind: b.kind, Title: b.name})
		}
	}
	if pl, until := r.relay(at); pl != nil {
		return r.add(Rehearsed{At: at, Seconds: until.Sub(at).Seconds(), Kind: "relay", Title: pl.Name, Playlist: pl.Name})
	}
	cut, what := r.nextCut(at)
	var picks []pick
	r.p.starved = nil
	if !cut.IsZero() && cut.Equal(at) {
		if picks = what(); len(picks) == 0 {
			picks = r.p.next(at)
		}
		cut, _ = r.nextCut(at.Add(time.Second))
	} else {
		picks = r.p.next(at)
	}
	if len(picks) == 0 {
		return r.add(Rehearsed{At: at, Seconds: 60, Kind: "silence"})
	}
	for _, k := range picks {
		x := r.describe(k, at)
		if r.d.rows[k.Playlist.ID] != nil && k.Campaign == nil && !k.Again && k.Playlist.Order != model.OrderRandom {
			r.d.take(k.Playlist, k.Item.RowID)
		}
		r.p.remember(k.Playlist, k.Item, at)
		if k.Campaign != nil {
			r.p.recent[0].Campaign = k.Campaign.ID
		}
		if k.Announce != nil {
			r.p.recent[0].Announce = k.Announce.ID
		}
		r.p.recent[0].Host = k.Host
		end := at.Add(time.Duration(x.Seconds * float64(time.Second)))
		if !cut.IsZero() && cut.Before(end) {
			x.Seconds, x.Cut = cut.Sub(at).Seconds(), true
			r.add(x)
			return cut
		}
		at = r.add(x)
	}
	return at
}

func (r *rehearsal) describe(k pick, at time.Time) Rehearsed {
	x := Rehearsed{At: at, Kind: "track", Title: k.Item.Title, Artist: k.Item.Artist, Playlist: k.Playlist.Name, MediaID: k.Item.MediaID, Seconds: k.Item.Length, Log: k.Log, slot: k.Slot, list: k.Playlist}
	switch {
	case k.Announce != nil:
		x.Kind, x.Title, x.Seconds = "announcement", k.Announce.Name, 8
	case k.Host:
		x.Kind, x.Title, x.Seconds = "host", r.e.app.T("automatic_host"), 7
	case k.Campaign != nil:
		x.Kind, x.Playlist = "sponsor", k.Campaign.Name
	case k.Playlist.Source == model.SourceRemote:
		x.Title, x.Seconds = k.Playlist.Name, 210 // a list from outside: nobody knows what is in there
	case k.Playlist.IsJingle:
		x.Kind = "jingle"
		if other := r.p.swap.Turn(model.SwapJingle, x.MediaID, at.In(r.p.loc)); other != x.MediaID {
			var m model.Media
			if r.e.app.DB.First(&m, other).Error == nil {
				x.MediaID, x.Title, x.Artist, x.Seconds = m.ID, m.Title, m.Artist, m.Length
			}
		}
	}
	if x.Seconds <= 0 {
		x.Seconds = 20
	}
	return x
}

// relay tells whether a stream from outside takes the place of the music, and until when.
func (r *rehearsal) relay(at time.Time) (*model.Playlist, time.Time) {
	local := at.In(r.p.loc)
	for _, pl := range r.pls {
		if pl.Source != model.SourceRemote || pl.RemoteType == "playlist" {
			continue
		}
		if len(pl.Schedule) == 0 {
			return pl, r.out.To
		}
		if _, o, ok := schedule.Current(pl.Schedule, local); ok && !o.Point {
			return pl, o.End
		}
	}
	return nil, time.Time{}
}

// nextCut finds the first thing after an instant that does not wait: a DJ, a relay, a playlist that interrupts, the clock.
func (r *rehearsal) nextCut(at time.Time) (first time.Time, what func() []pick) {
	local := at.In(r.p.loc)
	limit := local.Add(3 * time.Hour)
	take := func(t time.Time, f func() []pick) {
		if !t.Before(local) && t.Before(limit) && (first.IsZero() || t.Before(first)) {
			first, what = t, f
		}
	}
	none := func() []pick { return nil }
	for _, b := range r.blocks {
		take(b.from.In(r.p.loc), none)
	}
	for _, pl := range r.pls {
		out := func() []pick { return r.p.fromPlaylist(pl, first, 0) }
		if pl.Source == model.SourceRemote && pl.RemoteType != "playlist" {
			out = none
		} else if !pl.Interrupt {
			continue
		}
		if pl.Type == model.PlaylistPerHour && pl.Interrupt {
			for h := range 4 {
				t := hourOf(local).Add(time.Duration(h)*time.Hour + time.Duration(pl.PerHourMinute)*time.Minute)
				if on, times := lookOf(pl, t); on && (len(times) == 0 || schedule.Active(times, t)) {
					take(t, out)
				}
			}
			continue
		}
		for _, s := range onlyOn(PlaylistSlots(pl, local, limit)) {
			take(s.Start, out)
		}
	}
	for h := range 4 {
		c, ok := clockAt(r.p.clocks, r.p.swap, hourOf(local).Add(time.Duration(h)*time.Hour))
		if !ok {
			continue
		}
		for i := range c.Slots {
			if s := &c.Slots[i]; s.Sharp {
				take(c.due(*s), func() []pick { return r.p.fromSlot(s, first) })
			}
		}
	}
	return first, what
}

// ---------------------------------------------------------------- what to look at

func (r *rehearsal) in(t time.Time) bool { return !t.Before(r.out.From) && t.Before(r.out.To) }

func (r *rehearsal) lookAtTheTimes() {
	for i, a := range r.blocks {
		for _, b := range r.blocks[i+1:] {
			if b.from.Before(a.to) && a.from.Before(b.to) && b.to.After(r.out.From) && b.from.Before(r.out.To) {
				r.warn("overlap", b.from, i18n.Note("a_and_b_at_the_same_time", "a", a.name, "b", b.name))
			}
		}
	}
	for i, a := range r.pls {
		slots := onlyOn(PlaylistSlots(a, r.out.From, r.out.To))
		if len(slots) > 0 && a.Source == model.SourceSongs && len(r.d.rows[a.ID]) == 0 {
			r.warn("empty", slots[0].Start, i18n.Note("the_playlist_name_has_no_tracks", "name", a.Name))
		}
		if a.Type != model.PlaylistDefault || a.IsJingle {
			continue
		}
		for _, b := range r.pls[i+1:] {
			if b.Type != model.PlaylistDefault || b.IsJingle {
				continue
			}
			for _, x := range slots {
				for _, y := range onlyOn(PlaylistSlots(b, r.out.From, r.out.To)) {
					if !x.Point && !y.Point && x.Start.Before(y.End) && y.Start.Before(x.End) {
						at := x.Start
						if y.Start.After(at) {
							at = y.Start
						}
						r.warn("overlap", at, i18n.Note("a_and_b_take_turns_at_the_same_time", "a", a.Name, "b", b.Name))
					}
				}
			}
		}
	}
}

func (r *rehearsal) lookAtTheTracks() {
	near := max(r.p.dup, time.Hour)
	song, artist := map[string]time.Time{}, map[string]time.Time{}
	for _, h := range slices.Backward(r.p.recent) { // what was on air before the part we are telling
		if !h.Jingle && h.At.Before(r.out.From) {
			song[h.SongID] = h.At
			for _, a := range h.Artists {
				artist[artistKey(a)] = h.At
			}
		}
	}
	for _, x := range r.out.Items {
		switch x.Kind {
		case "silence":
			r.warn("silence", x.At, i18n.Note("nothing_to_play_for_n_minutes", "n", max(int(x.Seconds/60), 1)))
		case "track":
			if x.MediaID == 0 {
				continue
			}
			id := SongID(x.Artist, x.Title)
			if t, ok := song[id]; ok && x.At.Sub(t) < near {
				r.warn("repeat", x.At, i18n.Note("name_comes_back_too_soon", "name", x.Title))
			}
			song[id] = x.At
			for a := range strings.SplitSeq(x.Artist, ", ") {
				k := artistKey(a)
				if t, ok := artist[k]; ok && k != "" && x.At.Sub(t) < min(near, time.Hour) {
					r.warn("artist", x.At, i18n.Note("name_twice_within_an_hour", "name", a))
				}
				artist[k] = x.At
			}
		}
	}
}

// lookAtTheClock compares when each moment of the clock should come with when it does.
func (r *rehearsal) lookAtTheClock() {
	for h := hourOf(r.out.From); h.Before(r.out.To); h = h.Add(time.Hour) {
		c, ok := clockAt(r.p.clocks, r.p.swap, h)
		if !ok {
			continue
		}
		used := map[int]bool{}
		for i := range c.Slots {
			s := &c.Slots[i]
			due := c.due(*s)
			if s.Count == 0 || !r.in(due) || !r.in(due.Add(clockLate)) || r.busy(due) {
				continue
			}
			name := playlistName(r.p.playlist(s.PlaylistID))
			for _, a := range r.p.announce {
				if s.Do == model.ClockAnnounce && a.ID == s.AnnounceID {
					name = a.Name
				}
			}
			at := -1
			for j, x := range r.out.Items {
				if !used[j] && !x.At.Before(due) && x.At.Sub(due) <= clockLate && (x.slot == s || x.queued && slices.Contains([]string{x.Title, x.Playlist}, name)) {
					at = j
					break
				}
			}
			switch {
			case at < 0:
				r.warn("lost", due, i18n.Note("name_at_minute_never_plays", "name", name, "minute", s.At))
			case r.out.Items[at].At.Sub(due) > lateIs:
				used[at] = true
				r.warn("late", r.out.Items[at].At, i18n.Note("name_plays_n_minutes_late", "name", name, "n", int(r.out.Items[at].At.Sub(due).Minutes()), "minute", s.At))
			default:
				used[at] = true
			}
		}
	}
}

// busy tells whether an instant belongs to somebody else.
func (r *rehearsal) busy(t time.Time) bool {
	pl, _ := r.relay(t)
	return pl != nil || slices.ContainsFunc(r.blocks, func(b block) bool { return !t.Before(b.from) && t.Before(b.to) })
}

func (r *rehearsal) lookAtTheSponsors() {
	for _, c := range r.p.ads {
		if !c.IsEnabled {
			continue
		}
		o, ok := hoursAt(c.StartTime, c.EndTime, c.Days, c.StartDate, c.EndDate, r.out.From.Add(r.out.To.Sub(r.out.From)/2))
		if !ok || o.Start.Before(r.out.From) || o.End.After(r.out.To) {
			continue // only a whole day tells how many times it plays
		}
		n := 0
		for _, x := range r.out.Items {
			if x.Kind == "sponsor" && x.Playlist == c.Name {
				n++
			}
		}
		if want := max(c.PerDay, 1); n < want {
			r.warn("sponsor", o.Start, i18n.Note("sponsor_name_n_plays_of_total", "name", c.Name, "n", n, "total", want))
		}
	}
}
