package core

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// dbItems connects the planner to the database.
type dbItems struct {
	db *gorm.DB
	t  *tuned // nil: the age and the energy of the tracks do not matter
}

func (d dbItems) Pending(pl *model.Playlist, limit int, w want) []plItem {
	order := "pm.shuffle_pos, pm.id"
	where := "pm.playlist_id = ? AND pm.pending"
	switch pl.Order {
	case model.OrderSequential:
		order = "pm.position, pm.id"
	case model.OrderRandom:
		order, where = "random()", "pm.playlist_id = ?"
	}
	var out []plItem
	cols, joins, args := "", "", []any{pl.ID}
	if d.t != nil {
		more, with := d.t.where(w)
		if cols, joins, where, args = d.t.cols(), d.t.joins(), where+more, slices.Concat([]any{d.t.from, d.t.station, pl.ID}, with); w.high > 0 {
			order = "coalesce(me.energy, -1) < 0, " + order // those that were not measured yet come after the ones that fit
		} else if w.near > 0 {
			order, args = "CASE WHEN me.energy >= 0 THEN abs(me.energy - ?) ELSE 15 END, "+order, append(args, w.near)
		}
	}
	d.db.Raw(`SELECT pm.id AS row_id, m.id AS media_id, m.song_id, m.title, m.artist, m.artists, m.bpm, m.music_key, m.length`+cols+` FROM playlist_media pm JOIN media m ON m.id = pm.media_id`+joins+`
		WHERE `+where+` AND m.length > 0 ORDER BY `+order+` LIMIT ?`, append(args, limit)...).Scan(&out)
	return out
}

func (d dbItems) Return(pl *model.Playlist, w want) bool {
	if d.t == nil || pl.Order == model.OrderRandom {
		return false
	}
	more, with := d.t.where(w)
	return d.db.Exec(`UPDATE playlist_media pm SET pending = true, shuffle_pos = floor(random()*2000000000)::int FROM media m`+d.t.joins()+`
		WHERE pm.media_id = m.id AND pm.playlist_id = ? AND NOT pm.pending AND m.length > 0 AND me.energy >= 0`+more, slices.Concat([]any{d.t.station, pl.ID}, with)...).RowsAffected > 0
}

func (d dbItems) Reset(pl *model.Playlist, at time.Time) {
	if d.db.Exec(`UPDATE playlist_media SET pending = true, shuffle_pos = floor(random()*2000000000)::int WHERE playlist_id = ?`, pl.ID).RowsAffected == 0 {
		return // no music in there: a station that has nothing to play asks again every moment
	}
	d.db.Model(&model.Playlist{}).Where("id = ?", pl.ID).Update("queue_reset_at", at)
}

func (d dbItems) Pass(_ *model.Playlist, it plItem) {
	d.db.Model(&model.PlaylistMedia{}).Where("id = ?", it.RowID).Update("pending", false)
}

// playlists reads those that can play. The planner writes in them, so everybody gets their own.
func (e *Engine) playlists() []*model.Playlist {
	pls, _ := e.readPlaylists()
	return todays(pls, e.swap(), time.Now().In(e.Loc()))
}

// readPlaylists gives both those of an experiment, and those that a special period turns on: todays chooses.
func (e *Engine) readPlaylists() (pls []*model.Playlist, err error) {
	return e.playlistsIn(e.Seasons())
}

func (e *Engine) playlistsIn(l []model.Season) (pls []*model.Playlist, err error) {
	x, also := e.swap(), []uint(nil)
	if len(l) > 0 {
		if also, _ = waking(l, time.Now()); len(also) > 1 {
			spent := e.spent()
			also = slices.DeleteFunc(also, func(id uint) bool { return slices.Contains(spent, id) })
		}
	}
	if x != nil && x.Kind == model.SwapPlaylist {
		also = append(also, x.B)
	}
	q := e.app.DB.Preload("Schedule").Where("station_id = ? AND is_enabled", e.id)
	if also != nil {
		q = e.app.DB.Preload("Schedule").Where("station_id = ? AND (is_enabled OR id IN ?)", e.id, also)
	}
	err = q.Order("id").Find(&pls).Error
	for _, p := range pls {
		wearPlaylist(p, l)
	}
	if x != nil && x.Kind == model.SwapPlaylist {
		pls = standIn(pls, x)
	}
	return pls, err
}

func (e *Engine) rows() []model.QueueItem {
	var q []model.QueueItem
	e.app.DB.Preload("Playlist").Where("station_id = ?", e.id).Order("sent DESC, position, id").Find(&q)
	return q
}

// memory is how far back the AutoDJ looks: a day and a bit, for what plays a number of times in a day, or as long as the
// station does not want to hear the same track again.
func (e *Engine) memory() time.Duration {
	return max(26*time.Hour, min(time.Duration(e.st.Load().Broadcast.DuplicateWindow)*time.Minute, 14*24*time.Hour))
}

func (e *Engine) recent(queue []model.QueueItem) []played {
	var hist []model.SongHistory
	e.app.DB.Select("song_id", "media_id", "artist", "started_at", "visible", "playlist_id", "campaign_id", "announce_id", "host").
		Where("station_id = ? AND started_at > ?", e.id, time.Now().Add(-e.memory())).Order("started_at DESC").Find(&hist)
	ids := make([]uint, 0, len(hist)+len(queue))
	for _, h := range hist {
		if h.MediaID != nil {
			ids = append(ids, *h.MediaID)
		}
	}
	for _, q := range queue {
		if q.MediaID != nil {
			ids = append(ids, *q.MediaID)
		}
	}
	many := e.app.together(ids)
	who := func(id *uint, line string) []string {
		if id != nil && many[*id] != nil {
			return many[*id]
		}
		return []string{line}
	}
	var out []played
	for i := len(queue) - 1; i >= 0; i-- {
		q := queue[i]
		p := played{SongID: q.SongID, Artists: who(q.MediaID, q.Artist), At: q.PlayAt, Jingle: q.IsJingle, Campaign: deref(q.CampaignID), Announce: deref(q.AnnounceID), Host: q.Host}
		if q.PlaylistID != nil {
			p.PlaylistID = *q.PlaylistID
		}
		out = append(out, p)
	}
	for _, h := range hist {
		p := played{SongID: h.SongID, Artists: who(h.MediaID, h.Artist), At: h.StartedAt, Jingle: !h.Visible, Campaign: deref(h.CampaignID), Announce: deref(h.AnnounceID), Host: h.Host}
		if h.PlaylistID != nil {
			p.PlaylistID = *h.PlaylistID
		}
		out = append(out, p)
	}
	return out
}

// currentEnd estimates when the track on air will end.
func (e *Engine) currentEnd() time.Time {
	now := time.Now()
	if c := e.now; c != nil && c.Duration > 0 {
		if end := c.ends(); end.After(now) {
			return end
		}
	}
	return now
}

func (e *Engine) overlap() time.Duration {
	b := e.st.Load().Broadcast
	if b.CrossfadeType == "none" {
		return 0
	}
	return time.Duration(b.CrossfadeSeconds * float64(time.Second))
}

// crossing is how long something really plays together with what comes next: a jingle, or a very short track, is not eaten by
// the crossfade (see annotate).
func (e *Engine) crossing(jingle bool, seconds float64) time.Duration {
	if jingle || seconds < 15 {
		return min(e.overlap(), 600*time.Millisecond)
	}
	return e.overlap()
}

// fill brings the queue to the wanted length and recalculates the expected times. Call it with e.mu held.
func (e *Engine) fill() { e.fillPast(nil) }

// fillPast is fill for when some of the tracks waiting cannot play now: they stay, but they do not count.
func (e *Engine) fillPast(stuck []uint) {
	defer e.songs.forget()
	if e.app.behind() { // the queue is not what it was: see spares.go
		return
	}
	rows := e.rows()
	at := e.currentEnd()
	if e.now != nil {
		at = at.Add(-e.crossing(e.now.Jingle, e.now.Duration))
	}
	if now := time.Now(); at.Before(now) {
		at = now
	}
	unsent := 0
	for i := range rows {
		if rows[i].PlayAt.Sub(at).Abs() > time.Second { // people read it to the second
			rows[i].PlayAt = at
			e.app.DB.Model(&model.QueueItem{}).Where("id = ?", rows[i].ID).UpdateColumn("play_at", at)
		}
		at = at.Add(time.Duration(rows[i].Duration*float64(time.Second)) - e.crossing(rows[i].IsJingle, rows[i].Duration))
		if !rows[i].Sent && !slices.Contains(stuck, rows[i].ID) {
			unsent++
		}
	}
	if unsent > 0 {
		e.dry.Store(0) // somebody put a track in: it plays at once
	}
	want := max(e.st.Load().Broadcast.QueueLength, 1)
	if len(e.fixed()) > 0 { // the end of a track depends on the one that follows
		want = max(want, 2)
	}
	if unsent >= want {
		return
	}
	pls, _ := e.readPlaylists()
	pl := e.planner(pls, rows)
	pos := 0
	if len(rows) > 0 {
		pos = rows[len(rows)-1].Position
	}
	add := func(q *model.QueueItem) {
		pos++
		q.StationID, q.Position, q.PlayAt = e.id, pos, at
		if q.PlayAt.Before(time.Now()) {
			q.PlayAt = time.Now()
		}
		e.app.DB.Create(q)
		at = at.Add(time.Duration(q.Duration*float64(time.Second)) - e.crossing(q.IsJingle, q.Duration))
		unsent++
	}
	for guard := 0; unsent < want && guard < 40; guard++ {
		pl.turn(at)
		r := e.nextRequest(at)
		var picks []pick
		if r == nil || pl.clockFirst(r.Media.Length, at) {
			pl.starved = nil
			picks = pl.next(at)
		}
		if len(picks) == 0 && r != nil {
			q := e.itemFor(r.Media, nil)
			q.RequestID = &r.ID
			q.Manual = true
			q.Log = []string{i18n.Note("a_listeners_request")}
			add(q)
			pl.remember(&model.Playlist{}, plItem{SongID: r.Media.SongID, Artist: r.Media.Artist, Artists: r.Media.Artists}, q.PlayAt)
			continue
		}
		if len(picks) == 0 {
			return
		}
		block := ""
		if len(picks) > 1 {
			block = Token(6)
		}
		for _, k := range picks {
			var q *model.QueueItem
			if k.Announce != nil {
				q = announceItem(k.Announce)
			} else if k.Host {
				q = &model.QueueItem{Host: true, Title: e.app.T("automatic_host"), Duration: 7, IsJingle: true}
			} else if k.Playlist.Source == model.SourceRemote {
				u, err := e.app.pickRemote(k.Playlist)
				if err != nil {
					slog.Warn("remote list can't be read", "playlist", k.Playlist.Name, "err", err)
					pl.all = without(pl.all, k.Playlist.ID)
					continue
				}
				q = &model.QueueItem{PlaylistID: &k.Playlist.ID, URI: u, Title: k.Playlist.Name, Duration: 0}
			} else {
				var m model.Media
				if e.turnMedia(k.Item.MediaID, at, &m) != nil {
					continue
				}
				q = e.picked(&m, k)
				if k.Again {
					e.app.DB.Exec(`UPDATE playlist_media SET shuffle_pos = floor(random()*2000000000)::int WHERE id = ?`, k.Item.RowID)
				} else if k.Campaign == nil && k.Playlist.Order != model.OrderRandom {
					e.app.DB.Model(&model.PlaylistMedia{}).Where("id = ?", k.Item.RowID).Update("pending", false)
				}
			}
			q.Log, q.Block = k.Log, block
			add(q)
			pl.remember(k.Playlist, k.Item, q.PlayAt)
			pl.recent[0].Campaign, pl.recent[0].Announce, pl.recent[0].Host = deref(q.CampaignID), deref(q.AnnounceID), q.Host
		}
	}
}

func without(pls []*model.Playlist, id uint) []*model.Playlist {
	var out []*model.Playlist
	for _, p := range pls {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return out
}

func (e *Engine) itemFor(m *model.Media, pl *model.Playlist) *model.QueueItem {
	in, out := cues(m, e.st.Load().Broadcast)
	q := &model.QueueItem{MediaID: &m.ID, SongID: m.SongID, Title: m.Title, Artist: m.Artist, Album: m.Album, Duration: out - in, Prepared: strings.HasPrefix(m.Path, PreparedDir+"/")}
	if pl != nil {
		q.PlaylistID, q.IsJingle = &pl.ID, pl.IsJingle || IsVoice(m.Path) && out-in < 120 // a few words are not a track, a long talk is
	}
	return q
}

// picked makes the item for a track that the planner has picked.
func (e *Engine) picked(m *model.Media, k pick) *model.QueueItem {
	q := e.itemFor(m, k.Playlist)
	if k.Campaign != nil {
		q.PlaylistID, q.CampaignID, q.Artist = nil, &k.Campaign.ID, cmp.Or(q.Artist, k.Campaign.Name)
	}
	return q
}

// cues returns the actual start and end: the user's choices first, then the automatic cue points.
func cues(m *model.Media, b model.BroadcastConfig) (in, out float64) {
	out = m.Length
	if b.AutoCue && m.AutoCueIn != nil && m.AutoCueOut != nil && *m.AutoCueOut > *m.AutoCueIn {
		in, out = *m.AutoCueIn, *m.AutoCueOut
	}
	if m.CueIn != nil && *m.CueIn >= 0 && *m.CueIn < m.Length {
		in = *m.CueIn
	}
	if m.CueOut != nil && *m.CueOut > in && *m.CueOut <= m.Length {
		out = *m.CueOut
	}
	if out <= in {
		in, out = 0, m.Length
	}
	return
}

func (e *Engine) nextRequest(at time.Time) *model.SongRequest {
	if !e.st.Load().EnableRequests {
		return nil
	}
	var r model.SongRequest
	err := e.app.DB.Preload("Media").Where("station_id = ? AND accepted AND played_at IS NULL AND created_at <= ? AND NOT EXISTS (SELECT 1 FROM queue_items q WHERE q.request_id = song_requests.id)",
		e.id, at.Add(-time.Duration(e.st.Load().RequestDelay)*time.Minute)).Order("id").First(&r).Error
	if err != nil || r.Media == nil {
		return nil
	}
	return &r
}

// restore puts a track taken out of the queue back among those still to be played.
func (e *Engine) restore(q model.QueueItem) {
	if q.PlaylistID != nil && q.MediaID != nil {
		e.app.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND media_id = ?", *q.PlaylistID, *q.MediaID).Update("pending", true)
	}
	e.app.DB.Delete(&model.QueueItem{}, q.ID)
}

// clearAuto takes the automatic choices out of the queue. Manual choices and lineup
// blocks already started stay.
func (e *Engine) clearAuto(includeSent bool) (recalled bool) {
	for _, q := range e.rows() {
		keep := q.Manual || (q.Block != "" && q.Block == e.block)
		switch {
		case q.Sent && !includeSent:
		case q.Sent && keep:
			e.app.DB.Model(&q).UpdateColumn("sent", false)
			recalled = true
		case keep:
		default:
			recalled = recalled || q.Sent
			e.restore(q)
		}
	}
	return
}
