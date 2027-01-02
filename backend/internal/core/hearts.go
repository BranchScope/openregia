package core

import (
	"math"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// My tracks: the hearts listeners leave, in lists that only a key opens.

const (
	mostHearts = 2000
	heartsKept = 2 // years without anybody opening a list
)

func (a *App) heartList(station uint, key string) *model.HeartList {
	var l model.HeartList
	if key == "" || a.DB.Where("key_hash = ? AND station_id = ?", HashToken(key), station).Limit(1).Find(&l).RowsAffected == 0 {
		return nil
	}
	if time.Since(l.OpenedAt) > 24*time.Hour {
		a.DB.Model(&l).Update("opened_at", time.Now())
	}
	return &l
}

// HasHearts tells whether a key opens a list.
func (a *App) HasHearts(station uint, key string) bool { return a.heartList(station, key) != nil }

// Heart keeps a track in a list or takes it out, and gives back the key of the list: a new one for whoever had none, nothing
// when the last track is gone, because then the list goes too.
func (a *App) Heart(station uint, key, song string, on bool) (string, error) {
	l := a.heartList(station, key)
	if !on {
		if l == nil {
			return "", nil
		}
		a.DB.Where("list_id = ? AND song_id = ?", l.ID, song).Delete(&model.Heart{})
		if a.DB.Where("id = ? AND NOT EXISTS (SELECT 1 FROM hearts h WHERE h.list_id = heart_lists.id)", l.ID).Delete(&model.HeartList{}).RowsAffected > 0 {
			return "", nil
		}
		return key, nil
	}
	var h model.SongHistory
	if song == "" || a.DB.Where("station_id = ? AND song_id = ? AND visible", station, song).Order("started_at DESC").Limit(1).Find(&h).RowsAffected == 0 {
		return "", i18n.Err("this_track_was_not_on_air_here")
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if l == nil {
			key = Token(24)
			l = &model.HeartList{StationID: station, KeyHash: HashToken(key), CreatedAt: now, OpenedAt: now}
			if err := tx.Create(l).Error; err != nil {
				return err
			}
		}
		var n int64
		if tx.Model(&model.Heart{}).Where("list_id = ?", l.ID).Count(&n); n >= mostHearts {
			return i18n.Err("your_list_is_full", "n", mostHearts)
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Heart{ListID: l.ID, SongID: song, StationID: station, Title: h.Title, Artist: h.Artist, CreatedAt: now}).Error
	})
	return key, err
}

// KeptTrack is a track of a list, as its owner sees it.
type KeptTrack struct {
	SongID string    `json:"song_id"`
	Title  string    `json:"title"`
	Artist string    `json:"artist"`
	Art    string    `json:"art"`
	Play   string    `json:"play,omitempty"` // for the play button, where the station allows it
	At     time.Time `json:"at"`
}

// Hearts reads a list, the last track first. nil: nobody knows that key.
func (a *App) Hearts(st *model.Station, key string) ([]KeptTrack, error) {
	l := a.heartList(st.ID, key)
	if l == nil {
		return nil, nil
	}
	var hs []model.Heart
	if err := a.DB.Where("list_id = ?", l.ID).Order("created_at DESC").Find(&hs).Error; err != nil {
		return nil, err
	}
	songs := make([]string, len(hs))
	for i := range hs {
		songs[i] = hs[i].SongID
	}
	media := a.mediaOfSongs(st.MediaStorageID, songs)
	past := make([]model.SongHistory, 0, len(media))
	for _, m := range media {
		past = append(past, model.SongHistory{MediaID: &m.ID})
	}
	play, out := a.replayable(st, past), make([]KeptTrack, 0, len(hs))
	for _, h := range hs {
		t := KeptTrack{SongID: h.SongID, Title: h.Title, Artist: h.Artist, At: h.CreatedAt}
		m := media[h.SongID]
		if t.Art = a.artURL(st, m); m != nil {
			t.Play = play[m.ID]
		}
		out = append(out, t)
	}
	return out, nil
}

// mediaOfSongs finds the files of some tracks in a library, one for each.
func (a *App) mediaOfSongs(storage uint, songs []string) map[string]*model.Media {
	var ms []model.Media
	a.DB.Select("DISTINCT ON (song_id) id, song_id, unique_id, art_at").Where("storage_id = ? AND song_id IN ?", storage, append(songs, "-")).Order("song_id, id").Find(&ms)
	out := make(map[string]*model.Media, len(ms))
	for i := range ms {
		out[ms[i].SongID] = &ms[i]
	}
	return out
}

// JoinHearts moves the tracks of a list into another one, and deletes the first.
func (a *App) JoinHearts(station uint, from, into string) error {
	x, y := a.heartList(station, from), a.heartList(station, into)
	if x == nil || y == nil || x.ID == y.ID {
		return nil
	}
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO hearts (list_id, song_id, station_id, title, artist, created_at) SELECT ?, song_id, station_id, title, artist, created_at FROM hearts WHERE list_id = ? ON CONFLICT DO NOTHING`, y.ID, x.ID).Error; err != nil {
			return err
		}
		return tx.Delete(x).Error
	})
}

// DropHearts deletes a list with everything in it: the station does not count those hearts any more.
func (a *App) DropHearts(station uint, key string) error {
	return a.DB.Where("key_hash = ? AND station_id = ?", HashToken(key), station).Delete(&model.HeartList{}).Error
}

// LovedTrack is how a track does in people's hearts.
type LovedTrack struct {
	SongID   string  `json:"song_id"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Art      string  `gorm:"-" json:"art"`
	MediaID  uint    `gorm:"-" json:"media_id"`
	Hearts   int     `json:"hearts"` // in the lists now
	Fresh    int     `json:"fresh"`  // those left in the period
	Plays    int     `json:"plays"`
	Heard    float64 `json:"heard"`    // the listeners of each play, added up
	Expected float64 `json:"expected"` // the hearts it would have if it were like the others
}

// Loved lists the tracks by hearts: "now" those in the lists, "period" those left between two moments, "few" those that many
// heard and hardly anybody kept.
func (a *App) Loved(st *model.Station, by string, from, to time.Time) ([]LovedTrack, error) {
	where, order := "hearts > 0", "hearts DESC, fresh DESC"
	switch by {
	case "period":
		where, order = "fresh > 0", "fresh DESC, hearts DESC"
	case "few":
		where, order = "expected > 4", "expected - hearts DESC" // below, not even one without hearts says anything: see fewHearts
	}
	rows := []LovedTrack{}
	// Before the first heart nobody could leave one: what played then does not count.
	err := a.DB.Raw(`WITH since AS (SELECT greatest(@from, min(created_at)) AS at FROM hearts WHERE station_id = @id),
		p AS (SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) AS plays, sum(CASE WHEN ended_at IS NULL THEN listeners_start ELSE (listeners_start + listeners_end) / 2.0 END) AS heard
			FROM song_histories, since WHERE station_id = @id AND visible AND song_id <> '' AND started_at >= since.at AND started_at < @to GROUP BY song_id),
		h AS (SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) AS hearts, count(*) FILTER (WHERE created_at >= @from AND created_at < @to) AS fresh FROM hearts WHERE station_id = @id GROUP BY song_id),
		x AS (SELECT song_id, coalesce(h.title, p.title) AS title, coalesce(h.artist, p.artist) AS artist, coalesce(hearts, 0) AS hearts, coalesce(fresh, 0) AS fresh, coalesce(plays, 0) AS plays, coalesce(heard, 0) AS heard,
			coalesce(heard * (SELECT sum(fresh) FROM h) / nullif((SELECT sum(heard) FROM p), 0), 0) AS expected FROM p FULL JOIN h USING (song_id))
		SELECT * FROM x WHERE `+where+` ORDER BY `+order+`, title LIMIT 300`, map[string]any{"id": st.ID, "from": from, "to": to}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	songs := make([]string, len(rows))
	for i := range rows {
		songs[i] = rows[i].SongID
	}
	media, out := a.mediaOfSongs(st.MediaStorageID, songs), rows[:0]
	for _, r := range rows {
		m := media[r.SongID]
		if by == "few" && (m == nil || !fewHearts(r.Hearts, r.Expected)) {
			continue
		}
		if r.Art = a.artURL(st, m); m != nil {
			r.MediaID = m.ID
		}
		out = append(out, r)
	}
	return out, nil
}

// fewHearts tells whether a track has too few hearts for chance to explain it: among a hundred tracks that people like as much
// as the others, less than one would do so badly.
func fewHearts(got int, expected float64) bool {
	p := 0.0
	for i := 0; i <= got; i++ {
		ways, _ := math.Lgamma(float64(i) + 1)
		p += math.Exp(float64(i)*math.Log(expected) - expected - ways)
	}
	return expected > 0 && p < .01
}
