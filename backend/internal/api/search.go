package api

import (
	"cmp"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/model"
)

func (s *Server) searchRoutes() {
	s.handle("GET", station+"/search", "station:view", "find_tracks_people_and_playlists", searchStation)
}

type foundTrack struct {
	ID     uint   `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

type foundThing struct {
	Kind  string  `json:"kind"` // playlist, dj, show, podcast, rundown, user
	ID    uint    `json:"id"`
	Name  string  `json:"name"`
	More  string  `json:"more"`
	score float64
}

// searchStation looks in the names of what this person can already open, each thing with the permission of its page.
// What listeners write is not here: it has its own pages, with their own rules.
func searchStation(c *Ctx) error {
	text := []rune(strings.TrimSpace(c.Q("q")))
	text = text[:min(len(text), 100)]
	words := core.Words(string(text))
	words = words[:min(len(words), 8)]
	out := struct {
		Tracks []foundTrack `json:"tracks"`
		Things []foundThing `json:"things"`
	}{[]foundTrack{}, []foundThing{}}
	if len(words) == 0 || len(string(text)) < 2 {
		return c.JSON(out)
	}
	var err error
	if out.Tracks, err = findTracks(c.DB, c.Station.MediaStorageID, string(text), words); err != nil {
		return err
	}
	if out.Things, err = c.findThings(words); err != nil {
		return err
	}
	return c.JSON(out)
}

const foundTracks, foundThings = 6, 10

func findTracks(db *gorm.DB, storage uint, text string, words []string) ([]foundTrack, error) {
	of := func() *gorm.DB { return db.Model(&model.Media{}).Select("id", "title", "artist").Where("storage_id = ?", storage) }
	l := []foundTrack{}
	first := core.Like(text) + "%"
	err := searchMedia(of(), text).Clauses(clause.OrderBy{Expression: clause.Expr{SQL: "CASE WHEN title ILIKE ? THEN 0 WHEN artist ILIKE ? THEN 1 ELSE 2 END, lower(title), id", Vars: []any{first, first}}}).Limit(foundTracks).Find(&l).Error
	if err != nil || len(l) > 0 {
		return l, err
	}
	// Nothing is written like that: a letter may be wrong, or an accent missing. The database gives what has a piece of each word, and here one looks better.
	q := of()
	for _, w := range words {
		one := db.Session(&gorm.Session{NewDB: true})
		for _, p := range core.Pieces(w) {
			one = one.Or("(title || ' ' || artist) ILIKE ?", "%"+core.Like(p)+"%")
		}
		q = q.Where(one)
	}
	var near []foundTrack
	if err := q.Order("id DESC").Limit(5000).Find(&near).Error; err != nil {
		return l, err
	}
	score := map[uint]float64{}
	for _, x := range near {
		if n := core.Found(words, x.Title+" "+x.Artist); n > 0 {
			score[x.ID], l = n, append(l, x)
		}
	}
	slices.SortStableFunc(l, func(a, b foundTrack) int { return cmp.Compare(score[b.ID], score[a.ID]) })
	return l[:min(len(l), foundTracks)], nil
}

func (c *Ctx) findThings(words []string) ([]foundThing, error) {
	l := []foundThing{}
	var err error
	add := func(kind string, rows []foundThing) {
		for _, x := range rows {
			if x.score = max(core.Found(words, x.Name), 0.8*core.Found(words, x.Name+" "+x.More)); x.score > 0 {
				x.Kind = kind
				l = append(l, x)
			}
		}
	}
	read := func(kind string, q *gorm.DB, columns string) {
		if err != nil {
			return
		}
		var rows []foundThing
		err = q.Select(columns).Order("id").Limit(5000).Scan(&rows).Error
		add(kind, rows)
	}
	here := func(m any) *gorm.DB { return c.DB.Model(m).Where("station_id = ?", c.Station.ID) }
	read("playlist", here(&model.Playlist{}), "id, name")
	read("dj", here(&model.Streamer{}), "id, coalesce(nullif(display_name, ''), username) AS name, username AS more")
	read("podcast", here(&model.Podcast{}), "id, title AS name")
	if core.CanStation(c.User, c.Station.ID, "studio") {
		read("rundown", here(&model.Rundown{}), "id, name")
	}
	if core.CanGlobal(c.User, "users") {
		read("user", c.DB.Model(&model.User{}), "id, coalesce(nullif(name, ''), email) AS name, email AS more")
	}
	if err != nil {
		return l, err
	}
	var shows []model.Show
	if err = here(&model.Show{}).Select("id", "name", "hosts").Order("id").Find(&shows).Error; err != nil {
		return l, err
	}
	rows := make([]foundThing, len(shows))
	for i, x := range shows {
		rows[i] = foundThing{ID: x.ID, Name: x.Name, More: strings.Join(x.Hosts, ", ")}
	}
	add("show", rows)
	slices.SortStableFunc(l, func(a, b foundThing) int { return cmp.Compare(b.score, a.score) })
	return l[:min(len(l), foundThings)], nil
}
