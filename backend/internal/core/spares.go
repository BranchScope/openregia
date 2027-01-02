package core

import (
	"slices"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
	"openregia/internal/storage"
)

// What plays while the database is away. Every ten minutes, and when the schedule changes, a station works out what comes after the
// track on air with the same planner that fills the queue, and keeps an hour of it in memory: nothing has to be asked to anybody.

const (
	sparesLong = time.Hour
	sparesMost = 200
	spareLate  = 5 * time.Minute // a jingle of half an hour ago is worth nothing
	spareIDs   = 1 << 40         // what is not in the queue has numbers of its own, well above those of what is
)

type spare struct {
	q    model.QueueItem
	m    *model.Media // nil: an address from outside
	d    storage.Driver
	used bool
}

// peek reads the playlists and leaves them as they are: it remembers by itself what it has taken.
type peek struct {
	dbItems
	lists map[peeked][]plItem
	used  map[uint]map[uint]bool // of each playlist
	again map[uint]bool          // those that have started their round again
}

type peeked struct {
	list  uint
	again bool
	want  want
}

func (g *peek) Pending(pl *model.Playlist, limit int, w want) []plItem {
	k := peeked{pl.ID, g.again[pl.ID], w}
	l, ok := g.lists[k]
	if !ok {
		from := *pl
		if k.again { // all of its tracks, in an order that nobody knows yet
			from.Order = model.OrderRandom
		}
		l = g.dbItems.Pending(&from, limit+sparesMost, w)
		g.lists[k] = l
	}
	l = slices.DeleteFunc(slices.Clone(l), func(it plItem) bool { return g.used[pl.ID][it.RowID] })
	return l[:min(len(l), limit)]
}

func (g *peek) Return(*model.Playlist, want) bool { return false }

func (g *peek) Reset(pl *model.Playlist, _ time.Time) { g.again[pl.ID], g.used[pl.ID] = true, nil }

func (g *peek) Pass(pl *model.Playlist, it plItem) {
	if g.used[pl.ID] == nil {
		g.used[pl.ID] = map[uint]bool{}
	}
	g.used[pl.ID][it.RowID] = true
}

// lookAhead prepares the spare tracks.
func (e *Engine) lookAhead() {
	if e.app.behind() || !e.looking.TryLock() {
		return
	}
	defer e.looking.Unlock()
	e.djs.get(0, e.readDJs)
	rows := e.rows()
	p := e.planner(e.playlists(), rows)
	items, _ := p.items.(dbItems)
	g := &peek{items, map[peeked][]plItem{}, map[uint]map[uint]bool{}, map[uint]bool{}}
	p.items = g
	var at time.Time
	e.locked(func() { at = e.currentEnd() })
	type choice struct {
		at time.Time
		q  *model.QueueItem
		k  pick
	}
	var out []choice
	end := at.Add(sparesLong)
	goOn := func(jingle bool, seconds float64) {
		at = at.Add(max(time.Duration(seconds*float64(time.Second))-e.crossing(jingle, seconds), 5*time.Second))
	}
	for i := range rows {
		if q := &rows[i]; at.Before(end) {
			if !q.Sent && (q.MediaID != nil || q.URI != "") {
				out = append(out, choice{at: at, q: q})
			}
			goOn(q.IsJingle, q.Duration)
		}
	}
	for n := 0; n < sparesMost && at.Before(end); n++ {
		p.starved = nil
		picks := p.next(at)
		if len(picks) == 0 {
			at = at.Add(time.Minute)
		}
		for _, k := range picks {
			if k.Item.MediaID != 0 { // not a voice, which would have to be made, nor a list from outside
				g.Pass(k.Playlist, k.Item)
				out = append(out, choice{at: at, k: k})
			}
			p.remember(k.Playlist, k.Item, at)
			p.recent[0].Host = k.Host
			if k.Campaign != nil {
				p.recent[0].Campaign = k.Campaign.ID
			}
			if k.Announce != nil {
				p.recent[0].Announce = k.Announce.ID
			}
			goOn(k.Playlist.IsJingle, k.Item.Length)
		}
	}
	var ids []uint
	for _, c := range out {
		if c.q == nil {
			ids = append(ids, c.k.Item.MediaID)
		} else if c.q.MediaID != nil {
			ids = append(ids, *c.q.MediaID)
		}
	}
	var ms []model.Media
	if len(ids) == 0 || e.app.DB.Omit("lyrics").Where("id IN ?", ids).Find(&ms).Error != nil {
		return
	}
	media, drivers := map[uint]*model.Media{}, map[uint]storage.Driver{}
	for i, m := range ms {
		media[m.ID] = &ms[i]
		if _, ok := drivers[m.StorageID]; !ok {
			drivers[m.StorageID], _ = e.app.Driver(m.StorageID)
		}
	}
	spares := make([]spare, 0, len(out))
	for _, c := range out {
		var s spare
		if c.q != nil {
			s.q = *c.q
		}
		if id := deref(s.q.MediaID) + c.k.Item.MediaID; id != 0 {
			if s.m = media[id]; s.m == nil || drivers[s.m.StorageID] == nil {
				continue
			}
			s.d = drivers[s.m.StorageID]
		}
		if c.q == nil {
			s.q = *e.picked(s.m, c.k)
			s.q.StationID, s.q.Log = e.id, c.k.Log
		}
		s.q.PlayAt = c.at
		spares = append(spares, s)
	}
	e.locked(func() { e.spares = spares })
}

// nextSpare picks the next one in the order of the AutoDJ or, when they are over, the track heard the longest ago. With e.mu held.
func (e *Engine) nextSpare() *spare {
	heard := map[uint]time.Time{}
	for _, q := range e.sent {
		if q.MediaID != nil && q.SentAt != nil && q.SentAt.After(heard[*q.MediaID]) {
			heard[*q.MediaID] = *q.SentAt
		}
	}
	late := e.currentEnd().Add(-spareLate)
	var oldest *spare
	for i := range e.spares {
		s := &e.spares[i]
		song := s.m != nil && !s.q.IsJingle && s.q.CampaignID == nil
		_, sent := e.sent[s.q.ID]
		known := sent
		if song {
			_, played := heard[s.m.ID]
			known = known || played && !s.q.Manual
		}
		if !s.used && !known && (s.q.Manual || s.q.PlayAt.After(late)) {
			s.used = true
			c := *s
			return &c
		}
		if song && (oldest == nil || heard[s.m.ID].Before(heard[oldest.m.ID])) {
			oldest = s
		}
	}
	if oldest == nil {
		return nil
	}
	heardNow := *oldest // once more, and on nobody's request
	heardNow.q.ID, heardNow.q.RequestID, heardNow.q.Manual = 0, nil, false
	return &heardNow
}

// spareTrack hands over a track without the database.
func (e *Engine) spareTrack() (uri string) {
	for range 10 {
		var s *spare
		e.locked(func() { s = e.nextSpare() })
		if s == nil {
			return ""
		}
		q, file, now := s.q, "", time.Now()
		q.SentAt = &now
		if q.ID == 0 {
			e.locked(func() {
				if e.spareID++; e.spareID < spareIDs { // the first since the program started: higher than any before
					e.spareID = uint(now.UnixMilli())
				}
				q.ID = e.spareID
			})
		}
		if s.m != nil {
			var err error
			if file, err = fetch(s.d, s.m.Path, 10*time.Second); err != nil {
				e.locked(func() { e.handed(q) }) // not this one again
				continue
			}
		}
		e.locked(func() {
			uri = e.annotate(&q, s.m, file)
			e.handed(q)
		})
		_ = e.app.write(func(db *gorm.DB) error {
			if q.ID < spareIDs {
				return db.Model(&model.QueueItem{}).Where("id = ?", q.ID).Updates(map[string]any{"sent": true, "sent_at": now}).Error
			}
			if q.PlaylistID == nil || q.MediaID == nil {
				return nil
			}
			// The same choice may be waiting in the queue: it is the one that plays now.
			if err := db.Where("station_id = ? AND playlist_id = ? AND media_id = ? AND NOT manual", e.id, *q.PlaylistID, *q.MediaID).Delete(&model.QueueItem{}).Error; err != nil {
				return err
			}
			return db.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND media_id = ?", *q.PlaylistID, *q.MediaID).Update("pending", false).Error
		})
		go readAhead(file)
		return uri
	}
	return ""
}
