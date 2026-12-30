package core

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// dbItems connects the planner to the database.
type dbItems struct{ db *gorm.DB }

func (d dbItems) Pending(pl *model.Playlist, limit int) []plItem {
	order := "pm.shuffle_pos, pm.id"
	where := "pm.playlist_id = ? AND pm.pending"
	switch pl.Order {
	case model.OrderSequential:
		order = "pm.position, pm.id"
	case model.OrderRandom:
		order, where = "random()", "pm.playlist_id = ?"
	}
	var out []plItem
	d.db.Raw(`SELECT pm.id AS row_id, m.id AS media_id, m.song_id, m.title, m.artist, m.artists, m.bpm, m.music_key FROM playlist_media pm JOIN media m ON m.id = pm.media_id
		WHERE `+where+` AND m.length > 0 ORDER BY `+order+` LIMIT ?`, pl.ID, limit).Scan(&out)
	return out
}

func (d dbItems) Reset(pl *model.Playlist, at time.Time) {
	d.db.Exec(`UPDATE playlist_media SET pending = true, shuffle_pos = floor(random()*2000000000)::int WHERE playlist_id = ?`, pl.ID)
	d.db.Model(&model.Playlist{}).Where("id = ?", pl.ID).Update("queue_reset_at", at)
}

func (d dbItems) Pass(_ *model.Playlist, it plItem) {
	d.db.Model(&model.PlaylistMedia{}).Where("id = ?", it.RowID).Update("pending", false)
}

func (e *Engine) playlists() []*model.Playlist {
	var pls []*model.Playlist
	e.app.DB.Preload("Schedule").Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&pls)
	return pls
}

func (e *Engine) rows() []model.QueueItem {
	var q []model.QueueItem
	e.app.DB.Preload("Playlist").Where("station_id = ?", e.id).Order("sent DESC, position, id").Find(&q)
	return q
}

func (e *Engine) recent(queue []model.QueueItem) []played {
	var hist []model.SongHistory
	e.app.DB.Where("station_id = ? AND started_at > ?", e.id, time.Now().Add(-26*time.Hour)).Order("started_at DESC").Limit(600).Find(&hist)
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
		if end := c.StartedAt.Add(time.Duration(c.Duration * float64(time.Second))); end.After(now) {
			return end
		}
	}
	return now
}

func (e *Engine) overlap(jingle bool) time.Duration {
	b := e.st.Load().Broadcast
	if b.CrossfadeType == "none" {
		return 0
	}
	return time.Duration(b.CrossfadeSeconds * float64(time.Second))
}

// fill brings the queue to the wanted length and recalculates the expected times. Call it with e.mu held.
func (e *Engine) fill() {
	rows := e.rows()
	at := e.currentEnd()
	unsent := 0
	for i := range rows {
		if !rows[i].PlayAt.Equal(at) {
			rows[i].PlayAt = at
			e.app.DB.Model(&rows[i]).UpdateColumn("play_at", at)
		}
		at = at.Add(time.Duration(rows[i].Duration*float64(time.Second)) - e.overlap(rows[i].IsJingle))
		if !rows[i].Sent {
			unsent++
		}
	}
	want := max(e.st.Load().Broadcast.QueueLength, 1)
	if unsent >= want {
		return
	}
	pl := e.planner(e.playlists(), rows)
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
		at = at.Add(time.Duration(q.Duration*float64(time.Second)) - e.overlap(q.IsJingle))
		unsent++
	}
	for guard := 0; unsent < want && guard < 40; guard++ {
		if r := e.nextRequest(at); r != nil {
			q := e.itemFor(r.Media, nil)
			q.RequestID = &r.ID
			q.Manual = true
			q.Log = []string{i18n.Note("a_listeners_request")}
			add(q)
			pl.remember(&model.Playlist{}, plItem{SongID: r.Media.SongID, Artist: r.Media.Artist, Artists: r.Media.Artists}, q.PlayAt)
			continue
		}
		pl.starved = nil
		picks := pl.next(at)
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
				q = &model.QueueItem{AnnounceID: &k.Announce.ID, Title: k.Announce.Name, Duration: 8, IsJingle: true}
			} else if k.Host {
				q = &model.QueueItem{Host: true, Title: e.app.T("automatic_host"), Duration: 7, IsJingle: true}
			} else if k.Playlist.Source == model.SourceRemote {
				u, err := e.app.pickRemote(k.Playlist)
				if err != nil {
					slog.Warn("remote list can't be read", "playlist", k.Playlist.Name, "err", err)
					pl.pls = without(pl.pls, k.Playlist.ID)
					continue
				}
				q = &model.QueueItem{PlaylistID: &k.Playlist.ID, URI: u, Title: k.Playlist.Name, Duration: 0}
			} else {
				var m model.Media
				if e.app.DB.First(&m, k.Item.MediaID).Error != nil {
					continue
				}
				q = e.itemFor(&m, k.Playlist)
				if k.Campaign != nil {
					q.PlaylistID, q.CampaignID, q.Artist = nil, &k.Campaign.ID, first(q.Artist, k.Campaign.Name)
				} else if k.Again {
					e.app.DB.Exec(`UPDATE playlist_media SET shuffle_pos = floor(random()*2000000000)::int WHERE id = ?`, k.Item.RowID)
				} else if k.Playlist.Order != model.OrderRandom {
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
	q := &model.QueueItem{MediaID: &m.ID, SongID: m.SongID, Title: m.Title, Artist: m.Artist, Album: m.Album, Duration: out - in}
	if pl != nil {
		q.PlaylistID, q.IsJingle = &pl.ID, pl.IsJingle || IsVoice(m.Path) && out-in < 120 // a few words are not a track, a long talk is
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
	err := e.app.DB.Preload("Media").Where("station_id = ? AND played_at IS NULL AND created_at <= ? AND id NOT IN (SELECT request_id FROM queue_items WHERE request_id IS NOT NULL)",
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

// next hands Liquidsoap the address of the next track. Files on a remote storage are
// downloaded without keeping the station locked, and with a time limit.
func (e *Engine) next() string {
	skip := []uint{0}
	warned := false
	for limit := time.Now().Add(35 * time.Second); len(skip) <= 10 && time.Now().Before(limit); {
		var q model.QueueItem
		var m *model.Media
		var d storage.Driver
		var err error
		found := false
		e.locked(func() {
			e.fill()
			if found = e.app.DB.Where("station_id = ? AND NOT sent AND id NOT IN ?", e.id, skip).Order("position, id").First(&q).Error == nil; found {
				m, d, err = e.source(&q)
			}
		})
		if !found {
			break
		}
		var file string
		if err == nil && spoken(&q) {
			if m, file, err = e.said(&q); err == nil {
				q.Duration = m.Length
			}
		}
		if err == nil && d != nil {
			if file, err = fetch(d, m.Path, min(25*time.Second, time.Until(limit))); errors.Is(err, errSlowFetch) {
				skip = append(skip, q.ID) // it will arrive: meanwhile the next one plays
				continue
			}
		}
		if err != nil && !warned {
			slog.Warn("track skipped", "station", e.id, "title", q.Title, "err", err)
			warned = true
		}
		var uri string
		e.locked(func() {
			if e.app.DB.Where("NOT sent").First(&model.QueueItem{}, q.ID).Error != nil {
				return // the queue changed in the meantime
			}
			if err != nil {
				e.logf("Track skipped: %s – %s (%v)", q.Artist, q.Title, err)
				e.app.DB.Delete(&q)
				if q.RequestID != nil {
					e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
				}
				skip = append(skip, q.ID)
				return
			}
			uri = e.annotate(&q, m, file)
			e.app.DB.Model(&q).Updates(map[string]any{"sent": true, "sent_at": time.Now(), "duration": q.Duration})
			q.Sent = true
			e.sent[q.ID] = q
			for id := range e.sent { // remembering the latest ones is enough
				if id+40 < q.ID {
					delete(e.sent, id)
				}
			}
		})
		if uri != "" {
			go e.safely(e.warm)
			return uri
		}
	}
	if warned {
		time.Sleep(4 * time.Second) // nothing to play: Liquidsoap asks again right away, better not to insist
	}
	return ""
}

var errSlowFetch = errors.New("slow download")

// fetch waits for the local copy for at most t; the download goes on anyway.
func fetch(d storage.Driver, p string, t time.Duration) (string, error) {
	if d.IsLocal() {
		return d.Local(p)
	}
	type res struct {
		p   string
		err error
	}
	c := make(chan res, 1)
	go func() { p, err := d.Local(p); c <- res{p, err} }()
	select {
	case r := <-c:
		return r.p, r.err
	case <-time.After(t):
		return "", errSlowFetch
	}
}

// warm downloads in advance the next tracks that live on remote storage.
func (e *Engine) warm() {
	if !e.warming.TryLock() {
		return
	}
	defer e.warming.Unlock()
	var ms []model.Media
	e.app.DB.Raw("SELECT m.* FROM queue_items q JOIN media m ON m.id = q.media_id WHERE q.station_id = ? AND NOT q.sent ORDER BY q.position, q.id LIMIT 10", e.id).Scan(&ms)
	for _, m := range ms {
		if d, err := e.app.Driver(m.StorageID); err == nil && !d.IsLocal() {
			_, _ = d.Local(m.Path)
		}
	}
}

// source finds the track and the storage of a queue item (neither, for external addresses).
func (e *Engine) source(q *model.QueueItem) (*model.Media, storage.Driver, error) {
	if q.MediaID == nil {
		if spoken(q) {
			return nil, nil, nil
		}
		if q.URI == "" {
			return nil, nil, errors.New("item without audio")
		}
		return nil, nil, nil
	}
	var m model.Media
	if err := e.app.DB.First(&m, *q.MediaID).Error; err != nil {
		return nil, nil, err
	}
	d, err := e.app.Driver(m.StorageID)
	return &m, d, err
}

// annotate prepares the address for Liquidsoap with title, cue points, fades and volume.
func (e *Engine) annotate(q *model.QueueItem, m *model.Media, file string) string {
	meta := [][2]string{{"openregia_qid", strconv.FormatUint(uint64(q.ID), 10)}, {"title", q.Title}, {"artist", q.Artist}, {"album", q.Album}}
	if q.IsJingle {
		meta = append(meta, [2]string{"openregia_jingle", "1"})
	}
	if m == nil {
		return liq.Annotate(meta, q.URI)
	}
	b := e.st.Load().Broadcast
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	in, out := cues(m, b)
	mixed := 0.0
	if start, end, long, after := e.mixFor(q, m, in, out); long > 0 || after > 0 {
		in, out, mixed = start, end, long
		meta = append(meta, [2]string{"openregia_mix", f(long)}, [2]string{"openregia_mix_after", f(after)})
		q.Duration = out - in
	}
	if in > 0 {
		meta = append(meta, [2]string{"liq_cue_in", f(in)})
	}
	if out < m.Length {
		meta = append(meta, [2]string{"liq_cue_out", f(out)})
	}
	if m.FadeIn != nil {
		meta = append(meta, [2]string{"liq_fade_in", f(*m.FadeIn)})
	}
	if m.FadeOut != nil {
		meta = append(meta, [2]string{"liq_fade_out", f(*m.FadeOut)})
	}
	if mixed > 0 {
		meta = append(meta, [2]string{"liq_cross_duration", f(mixed)})
	} else if m.StartNext != nil && *m.StartNext > in && *m.StartNext < out {
		meta = append(meta, [2]string{"liq_cross_duration", f(min(out-*m.StartNext, 30))})
		if q.IsJingle && IsVoice(m.Path) {
			meta = append(meta, [2]string{"openregia_talk", f(min(out-*m.StartNext, 30))})
		}
	} else if q.IsJingle || q.Duration < 15 { // a jingle must not be eaten by the crossfade
		meta = append(meta, [2]string{"liq_cross_duration", f(min(0.6, b.CrossfadeSeconds))})
	}
	if g, ok := gain(m, b); ok {
		meta = append(meta, [2]string{"liq_amplify", strconv.FormatFloat(g, 'f', 2, 64) + " dB"})
	}
	return liq.Annotate(meta, file)
}

// gain works out the volume correction toward the target, without exceeding the maximum peak.
func gain(m *model.Media, b model.BroadcastConfig) (float64, bool) {
	if m.Amplify != nil {
		return *m.Amplify, true
	}
	if !b.LoudnessEnabled || m.Loudness == nil {
		return 0, false
	}
	g := b.LoudnessTarget - *m.Loudness
	if m.TruePeak != nil && g > 0 {
		g = min(g, max(0, -1-*m.TruePeak))
	}
	return max(-20, min(g, 12)), true
}

func parseRemoteList(body string) []string {
	var out []string
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if k, v, ok := strings.Cut(l, "="); ok && strings.HasPrefix(strings.ToLower(k), "file") {
			l = strings.TrimSpace(v)
		}
		if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
			out = append(out, l)
		}
	}
	return out
}
