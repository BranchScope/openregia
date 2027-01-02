package core

import (
	"cmp"
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"path"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/twin"
)

// Keeping one copy of a recording: it takes the places that the others had, everywhere, and only then their files go away.

var errListChanged = i18n.Err("these_tracks_changed_reload")

var merging sync.Mutex

// KeepCopy keeps a track instead of some others that are the same recording. What could not be deleted is in failed: it is still in
// the library, without a place in the playlists.
func (a *App) KeepCopy(storage, keep uint, drop []uint) (kept *model.Media, failed []string, err error) {
	merging.Lock()
	defer merging.Unlock()
	drop = slices.Compact(slices.Sorted(slices.Values(drop)))
	if len(drop) == 0 || slices.Contains(drop, keep) {
		return nil, nil, errListChanged
	}
	var ps []model.MediaPair
	a.DB.Raw("SELECT p.* FROM media_pairs p JOIN media m ON m.id = p.a_id WHERE m.storage_id = ?", storage).Scan(&ps)
	same, apart := []model.MediaPair{}, []model.MediaPair{}
	for _, p := range ps {
		if p.Apart {
			apart = append(apart, p)
		} else if p.Same {
			same = append(same, p)
		}
	}
	if !slices.ContainsFunc(connected(same, apart), func(g []uint) bool {
		return !slices.ContainsFunc(append([]uint{keep}, drop...), func(id uint) bool { return !slices.Contains(g, id) })
	}) { // somebody else was here, or a file is no longer the one they listened to
		return nil, nil, errListChanged
	}
	var ms []Copy
	a.DB.Table("media AS m").Select("m.*, s.codec, s.kbps, s.rate, s.channels, s.bits, s.lossless, s.top").Joins("LEFT JOIN media_sounds s ON s.media_id = m.id").Where("m.storage_id = ? AND m.id IN ?", storage, append([]uint{keep}, drop...)).Scan(&ms)
	if len(ms) != len(drop)+1 {
		return nil, nil, errListChanged
	}
	judge(ms) // the best one is the first to give what is missing
	i := slices.IndexFunc(ms, func(c Copy) bool { return c.ID == keep })
	m, others := ms[i].Media, []model.Media{}
	for j := range ms {
		if j != i {
			others = append(others, ms[j].Media)
		}
	}
	failed, err = a.inPlaceOf(storage, &m, others)
	return &m, failed, err
}

// Replace puts another file in the place of a track, which keeps the details that were written for it.
func (a *App) Replace(storage, old, with uint) (kept *model.Media, failed []string, err error) {
	merging.Lock()
	defer merging.Unlock()
	var o, m model.Media
	if old == with {
		return nil, nil, i18n.Err("it_is_the_same_file")
	}
	if a.DB.Where("storage_id = ?", storage).Limit(1).Find(&o, old).RowsAffected == 0 || a.DB.Where("storage_id = ?", storage).Limit(1).Find(&m, with).RowsAffected == 0 {
		return nil, nil, errListChanged
	}
	if credited(&o) {
		m.Title, m.Artist, m.Artists = o.Title, o.Artist, o.Artists
	}
	for _, f := range [][2]*string{{&m.Album, &o.Album}, {&m.Genre, &o.Genre}, {&m.Year, &o.Year}, {&m.Label, &o.Label}, {&m.Composer, &o.Composer}, {&m.ISRC, &o.ISRC}, {&m.Lyrics, &o.Lyrics}} {
		*f[0] = cmp.Or(*f[1], *f[0])
	}
	if o.ArtAt > 0 {
		m.ArtAt = 0 // it takes that one
	}
	if o.CueIn != nil || o.CueOut != nil || o.StartNext != nil { // they move with the music: both have to be known
		for _, x := range []*model.Media{&o, &m} {
			if _, e := os.Stat(a.printPath(x)); e != nil {
				if err := a.Jobs.app.listenTo(x); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	failed, err = a.inPlaceOf(storage, &m, []model.Media{o})
	return &m, failed, err
}

// inPlaceOf gives a track the places and the missing details of some others, whose files then go away.
func (a *App) inPlaceOf(storage uint, m *model.Media, others []model.Media) (failed []string, err error) {
	a.inherit(m, others)
	stations := a.storageStations(storage)
	if err := a.DB.Transaction(func(tx *gorm.DB) error { return takePlaces(tx, stations, m, others) }); err != nil {
		return nil, err
	}
	for _, o := range others {
		if err := a.DeletePath(storage, o.Path); err != nil {
			slog.Warn("a double was not deleted", "file", o.Path, "err", err)
			failed = append(failed, i18n.Note("file_error", "file", path.Base(o.Path), "error", err))
		}
	}
	for _, s := range stations {
		a.Engine(s).SongsChanged()
	}
	return failed, nil
}

// inherit gives a track what the other copies know and it does not.
func (a *App) inherit(m *model.Media, others []model.Media) {
	for _, o := range others {
		if !credited(m) && credited(&o) {
			m.Title, m.Artist, m.Artists = o.Title, o.Artist, o.Artists
		}
		for _, f := range [][2]*string{{&m.Album, &o.Album}, {&m.Genre, &o.Genre}, {&m.Year, &o.Year}, {&m.Label, &o.Label}, {&m.Composer, &o.Composer}, {&m.ISRC, &o.ISRC}, {&m.Lyrics, &o.Lyrics}} {
			if *f[0] == "" {
				*f[0] = *f[1]
			}
		}
		for k, v := range o.Custom {
			if m.Custom[k] == "" && v != "" {
				if m.Custom == nil {
					m.Custom = map[string]string{}
				}
				m.Custom[k] = v
			}
		}
		if m.ArtAt == 0 && o.ArtAt > 0 {
			if b, err := os.ReadFile(a.MediaArt(&o)); err == nil && os.WriteFile(a.MediaArt(m), b, 0o644) == nil {
				m.ArtAt = time.Now().Unix()
			}
		}
		if o.UploadedAt.Before(m.UploadedAt) { // it is not new music
			m.UploadedAt = o.UploadedAt
		}
		if m.Amplify == nil && o.Amplify != nil && m.Loudness != nil && o.Loudness != nil {
			v := math.Round((*o.Amplify+*o.Loudness-*m.Loudness)*10) / 10 // as loud on air as the other one was
			m.Amplify = &v
		}
		if m.CueIn == nil && m.CueOut == nil && m.StartNext == nil && m.FadeIn == nil && m.FadeOut == nil && m.Vocals == nil {
			a.moveCues(m, &o)
		}
	}
	m.SongID = SongID(m.Artist, m.Title)
}

// moveCues puts the points that somebody chose on a copy at the same place of the music in another one.
func (a *App) moveCues(m, o *model.Media) {
	m.FadeIn, m.FadeOut = o.FadeIn, o.FadeOut
	if o.Vocals != nil && *o.Vocals < 0 { // nobody sings in the other copy either
		m.Vocals = o.Vocals
	}
	if o.CueIn == nil && o.CueOut == nil && o.StartNext == nil && (o.Vocals == nil || *o.Vocals < 0) {
		return
	}
	x, err := a.readSound(o)
	if err != nil {
		return
	}
	y, err := a.readSound(m)
	if err != nil {
		return
	}
	c := twin.Compare(x, y)
	if !c.Same && !c.Alike {
		return
	}
	for _, f := range [][2]**float64{{&m.CueIn, &o.CueIn}, {&m.CueOut, &o.CueOut}, {&m.StartNext, &o.StartNext}, {&m.Vocals, &o.Vocals}} {
		if *f[1] != nil && **f[1] >= 0 {
			if v := math.Round((**f[1]+c.Shift)*100) / 100; v > 0 && v < m.Length {
				*f[0] = &v
			}
		}
	}
}

// takePlaces writes the kept track where the others were.
func takePlaces(tx *gorm.DB, stations []uint, m *model.Media, others []model.Media) error {
	gone, songs := make([]uint, len(others)), []string{}
	var old model.Media
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, m.ID).Error; err != nil {
		return err
	}
	for i, o := range append([]model.Media{old}, others...) {
		if i > 0 {
			gone[i-1] = o.ID
		}
		if o.SongID != m.SongID && o.SongID != "" && !slices.Contains(songs, o.SongID) {
			songs = append(songs, o.SongID)
		}
	}
	if err := tx.Model(m).Select("SongID", "Title", "Artist", "Artists", "Album", "Genre", "Year", "Label", "Composer", "ISRC", "Lyrics", "Custom", "ArtAt", "UploadedAt", "Amplify", "CueIn", "CueOut", "StartNext", "Vocals", "FadeIn", "FadeOut").Updates(m).Error; err != nil {
		return err
	}
	of := map[string]any{"keep": m.ID, "gone": gone, "song": m.SongID, "songs": append(songs, "-"), "title": m.Title, "artist": m.Artist, "album": m.Album, "stations": append([]uint{0}, stations...), "length": m.Length,
		"size": old.Size, "mime": audio.Mime(m.Path), "name": path.Base(m.Path)}
	for _, q := range []string{
		// In a playlist it takes the first place that one of them had. If it was there already, it stays where it is.
		`UPDATE playlist_media SET media_id = @keep, from_folder = false WHERE id IN (SELECT DISTINCT ON (playlist_id) id FROM playlist_media x WHERE media_id IN @gone
			AND NOT EXISTS (SELECT 1 FROM playlist_media k WHERE k.playlist_id = x.playlist_id AND k.media_id = @keep) ORDER BY playlist_id, position, id)`,
		`DELETE FROM playlist_media WHERE media_id IN @gone`,
		// Twice in the queue, one after the other, it would sound like a mistake: only what a person put there is played again.
		`DELETE FROM queue_items q WHERE media_id IN @gone AND NOT sent AND NOT manual AND request_id IS NULL AND EXISTS (SELECT 1 FROM queue_items k WHERE k.station_id = q.station_id AND k.media_id = @keep)`,
		`UPDATE queue_items SET media_id = @keep, song_id = @song, title = @title, artist = @artist, album = @album WHERE media_id IN @gone`,
		`UPDATE song_requests SET media_id = @keep WHERE media_id IN @gone`,
		`UPDATE song_histories SET media_id = @keep, song_id = @song, title = @title, artist = @artist, album = @album WHERE media_id IN @gone OR media_id = @keep AND song_id IN @songs`,
		`UPDATE pads SET media_id = @keep WHERE media_id IN @gone`,
		`UPDATE beds SET media_id = @keep WHERE media_id IN @gone`,
		`UPDATE jingles SET bed_id = @keep WHERE bed_id IN @gone`,
		// The points of the one that stays count first. Two that go may have the same key.
		`UPDATE media_points SET media_id = @keep WHERE id IN (SELECT DISTINCT ON (n) id FROM media_points x WHERE media_id IN @gone AND NOT EXISTS (SELECT 1 FROM media_points k WHERE k.media_id = @keep AND k.n = x.n) ORDER BY n, media_id)`,
		`UPDATE auditions SET media_id = @keep WHERE media_id IN @gone`,
		`UPDATE fetches SET media_id = @keep WHERE media_id IN @gone`,
		`UPDATE episodes SET media_id = @keep, media_name = @name, mime = @mime, size = @size, length = @length WHERE media_id IN @gone`,
		`UPDATE track_lyrics SET media_id = @keep, song_id = @song WHERE media_id = (SELECT media_id FROM track_lyrics WHERE media_id IN @gone AND text <> '' ORDER BY media_id LIMIT 1)
			AND NOT EXISTS (SELECT 1 FROM track_lyrics WHERE media_id = @keep)`,
		`DELETE FROM track_lyrics WHERE media_id IN @gone`,
		// The votes go by title and artist: they follow, unless another track has the same name. Nobody votes twice.
		`UPDATE song_votes v SET song_id = @song, title = @title, artist = @artist WHERE station_id IN @stations AND song_id IN @songs AND NOT EXISTS (SELECT 1 FROM media o WHERE o.song_id = v.song_id AND o.id NOT IN @gone AND o.id <> @keep AND o.storage_id = (SELECT storage_id FROM media WHERE id = @keep))
			AND NOT EXISTS (SELECT 1 FROM song_votes k WHERE k.station_id = v.station_id AND k.song_id = @song AND k.ip_hash = v.ip_hash)
			AND v.id = (SELECT max(w.id) FROM song_votes w WHERE w.station_id = v.station_id AND w.ip_hash = v.ip_hash AND w.song_id IN @songs)`,
		`DELETE FROM song_votes v WHERE station_id IN @stations AND song_id IN @songs AND EXISTS (SELECT 1 FROM song_votes k WHERE k.station_id = v.station_id AND k.song_id = @song AND k.ip_hash = v.ip_hash)
			AND NOT EXISTS (SELECT 1 FROM media o WHERE o.song_id = v.song_id AND o.id NOT IN @gone AND o.id <> @keep AND o.storage_id = (SELECT storage_id FROM media WHERE id = @keep))`,
		// The hearts do the same: a track is in a list once.
		`UPDATE hearts v SET song_id = @song, title = @title, artist = @artist WHERE station_id IN @stations AND song_id IN @songs AND NOT EXISTS (SELECT 1 FROM media o WHERE o.song_id = v.song_id AND o.id NOT IN @gone AND o.id <> @keep AND o.storage_id = (SELECT storage_id FROM media WHERE id = @keep))
			AND NOT EXISTS (SELECT 1 FROM hearts k WHERE k.list_id = v.list_id AND k.song_id = @song) AND v.song_id = (SELECT max(w.song_id) FROM hearts w WHERE w.list_id = v.list_id AND w.song_id IN @songs)`,
		`DELETE FROM hearts v WHERE station_id IN @stations AND song_id IN @songs AND EXISTS (SELECT 1 FROM hearts k WHERE k.list_id = v.list_id AND k.song_id = @song)
			AND NOT EXISTS (SELECT 1 FROM media o WHERE o.song_id = v.song_id AND o.id NOT IN @gone AND o.id <> @keep AND o.storage_id = (SELECT storage_id FROM media WHERE id = @keep))`,
	} {
		if err := tx.Exec(q, of).Error; err != nil {
			return err
		}
	}
	is := func(id uint) bool { return slices.Contains(gone, id) }
	swap := func(l []uint) (changed bool) {
		for i, id := range l {
			if is(id) {
				l[i], changed = m.ID, true
			}
		}
		return
	}
	var ads []model.Campaign
	if err := tx.Where("station_id IN ?", stations).Find(&ads).Error; err != nil {
		return err
	}
	for i := range ads {
		c := &ads[i]
		changed := swap(c.Spots)
		for _, v := range c.Versions {
			changed = swap(v.Spots) || changed
		}
		if changed {
			if err := tx.Model(c).Select("Spots", "Versions").Updates(c).Error; err != nil {
				return err
			}
		}
	}
	has := func(field string, id any) string {
		b, _ := json.Marshal([]map[string]any{{field: id}})
		return string(b)
	}
	for _, id := range gone {
		var charts []model.ChartWeek
		tx.Where("station_id IN ? AND rows @> ?::jsonb", stations, has("media_id", id)).Find(&charts)
		for _, c := range charts {
			if slices.ContainsFunc(c.Rows, func(r model.ChartRow) bool { return !is(r.MediaID) && (r.MediaID == m.ID || r.SongID == m.SongID) }) {
				continue // two places of a chart that was aired stay two
			}
			for i, r := range c.Rows {
				if is(r.MediaID) {
					c.Rows[i].MediaID, c.Rows[i].SongID = m.ID, m.SongID
					break
				}
			}
			if err := tx.Model(&c).Select("Rows").Updates(&c).Error; err != nil {
				return err
			}
		}
		var shows []model.Rundown
		tx.Where("station_id IN ? AND items @> ?::jsonb", stations, has("media_id", id)).Find(&shows)
		for _, r := range shows {
			for i := range r.Items {
				if is(r.Items[i].MediaID) {
					r.Items[i].MediaID = m.ID
				}
			}
			if err := tx.Model(&r).Select("Items").Updates(&r).Error; err != nil {
				return err
			}
		}
		var autos []model.Automation
		tx.Where(`station_id IN ? AND "then" @> ?::jsonb`, stations, has("id", id)).Find(&autos)
		for _, x := range autos {
			for i := range x.Then {
				if x.Then[i].Do == "track" && is(x.Then[i].ID) {
					x.Then[i].ID = m.ID
				}
			}
			if err := tx.Model(&x).Select("Then").Updates(&x).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
