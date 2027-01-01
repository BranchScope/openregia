package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/find"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Music from outside: the sources that the administrator chooses, and the songs that a station takes from them.
func (s *Server) findRoutes() {
	s.handle("GET", "/api/music-sources", "global:settings", "sources_of_music", listSources)
	s.handle("POST", "/api/music-sources", "global:settings", "add_a_source_of_music", createSource)
	s.handle("PUT", "/api/music-sources/{id}", "global:settings", "edit_a_source_of_music", editSource)
	s.handle("DELETE", "/api/music-sources/{id}", "global:settings", "delete_a_source_of_music", deleteSource)
	s.handle("POST", "/api/music-sources/{id}/try", "global:settings", "try_a_source_of_music", trySource)

	const base = station + "/find"
	s.handle("GET", base, "station:media", "songs_being_taken_from_outside", listFetches)
	s.handle("GET", base+"/songs", "station:media", "look_for_music_outside", findSongs)
	s.handle("GET", base+"/link", "station:media", "songs_behind_a_link", songsOfLink)
	s.handle("POST", base+"/match", "station:media", "find_these_songs_in_a_source", matchSongs)
	s.handle("POST", base, "station:media", "take_songs_from_outside", takeSongs)
	s.handle("POST", base+"/again", "station:media", "try_again_with_the_songs_that_failed", takeAgain)
	s.handle("DELETE", base, "station:media", "clear_the_list_of_the_songs_taken", clearFetches)
	s.handle("DELETE", base+"/{id}", "station:media", "do_not_take_a_song", dropFetch)

	s.handle("GET", "/api/find/work", "public", "for_a_computer_that_takes_the_songs", nextWork)
	s.handle("POST", "/api/find/work/{id}", "public", "for_a_computer_that_takes_the_songs", workDone)
}

// ---------------------------------------------------------------- sources

func listSources(c *Ctx) error {
	out := []model.MusicSource{}
	c.DB.Order("id").Find(&out)
	for i := range out {
		showSource(c, &out[i])
	}
	return c.JSON(out)
}

func showSource(c *Ctx, m *model.MusicSource) {
	if m.Kind != core.SourceYouTube { // that one is a code of ours, to be copied on the other computer
		m.Password = ""
	}
	m.Seen = c.App.LastHelp(m.ID)
}

func saveSource(c *Ctx, m *model.MusicSource) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	old := *m
	if err := patch(m, b); err != nil {
		return err
	}
	if m.ID != 0 {
		m.Kind = old.Kind
	}
	m.Name, m.Address, m.User = core.Clip(core.OneLine(m.Name), 80), strings.TrimRight(strings.TrimSpace(m.Address), "/"), strings.TrimSpace(m.User)
	if m.Password = strings.TrimSpace(m.Password); m.Password == "" {
		m.Password = old.Password
	}
	switch m.Kind {
	case core.SourceYouTube:
		m.Name, m.Address, m.User = "YouTube Music", "", ""
		var n int64
		if c.DB.Model(&model.MusicSource{}).Where("kind = ? AND id <> ?", m.Kind, m.ID).Count(&n); n > 0 {
			return bad("this_source_is_already_there")
		}
		if m.Password = old.Password; m.Password == "" {
			m.Password = core.Token(24)
		}
	case core.SourceJamendo:
		m.Name, m.Address, m.User, m.Away = "Jamendo", "", "", false
		if m.Password == "" {
			return bad("the_key_is_missing")
		}
	case core.SourceSubsonic, core.SourceHelping:
		m.Away = false
		if err := validURL(m.Address); err != nil {
			return err
		}
		if err := c.App.CheckAddress(m.Address); err != nil {
			return err
		}
		if old.Address != "" && !strings.EqualFold(m.Address, old.Address) && m.Password == old.Password { // it would go to whoever is at the new address
			return bad("type_the_secret_again")
		}
		if m.Name == "" {
			m.Name = hostOf(m.Address)
		}
	default:
		return bad("invalid_data")
	}
	if m.Away {
		m.Seen = nil
	}
	if err := c.DB.Save(m).Error; err != nil {
		return err
	}
	c.App.SourcesChanged()
	return nil
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Hostname()
}

func createSource(c *Ctx) error {
	m := &model.MusicSource{IsEnabled: true}
	if err := saveSource(c, m); err != nil {
		return err
	}
	c.Audit("create", "music_source", m.ID, m.Name, nil)
	c.mark()
	c.W.WriteHeader(http.StatusCreated)
	showSource(c, m)
	return c.JSON(m)
}

func editSource(c *Ctx) error {
	var m model.MusicSource
	if err := c.DB.First(&m, c.ID("id")).Error; err != nil {
		return err
	}
	if err := saveSource(c, &m); err != nil {
		return err
	}
	c.Audit("update", "music_source", m.ID, m.Name, nil)
	showSource(c, &m)
	return c.JSON(m)
}

func deleteSource(c *Ctx) error {
	var m model.MusicSource
	if err := c.DB.First(&m, c.ID("id")).Error; err != nil {
		return err
	}
	c.DB.Where("source_id = ? AND status <> 'ready'", m.ID).Delete(&model.Fetch{})
	if err := c.DB.Delete(&m).Error; err != nil {
		return err
	}
	c.Audit("delete", "music_source", m.ID, m.Name, nil)
	return c.OK()
}

func trySource(c *Ctx) error {
	var m model.MusicSource
	if err := c.DB.First(&m, c.ID("id")).Error; err != nil {
		return err
	}
	if err := c.App.TrySource(c.R.Context(), &m); err != nil {
		return err
	}
	return c.OK()
}

// ---------------------------------------------------------------- songs

type offered struct { // a source, for whoever looks for music: without its address and its keys
	ID   uint   `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func listFetches(c *Ctx) error {
	list := []model.Fetch{}
	c.DB.Where("station_id = ?", c.Station.ID).Order("CASE status WHEN 'taking' THEN 0 WHEN 'waiting' THEN 1 ELSE 2 END, CASE WHEN status = 'waiting' THEN id ELSE -id END").Limit(300).Find(&list)
	var left int64
	c.DB.Model(&model.Fetch{}).Where("station_id = ? AND status IN ('waiting', 'taking')", c.Station.ID).Count(&left)
	sources := []offered{}
	for _, m := range c.App.Sources() {
		sources = append(sources, offered{m.ID, m.Kind, m.Name})
	}
	return c.JSON(map[string]any{"sources": sources, "songs": list, "left": left})
}

type hit struct {
	find.Song
	MediaID uint `json:"media_id"` // it is in the library already
}

func (c *Ctx) hits(songs []find.Song) []hit {
	own := c.App.Owned(c.Station.MediaStorageID, songs)
	out := make([]hit, len(songs))
	for i := range songs {
		out[i] = hit{songs[i], own[i]}
	}
	return out
}

func findSongs(c *Ctx) error {
	q := strings.TrimSpace(c.Q("q"))
	if q == "" {
		return c.JSON(map[string]any{"songs": []hit{}, "next": ""})
	}
	m, err := c.App.FindSource(uint(c.QInt("source", 0, 1<<30)))
	if err != nil {
		return err
	}
	l, next, err := c.App.SearchMusic(c.R.Context(), m, core.Clip(q, 200), c.Q("page"))
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"songs": c.hits(l), "next": next})
}

func songsOfLink(c *Ctx) error {
	if _, _, ok := find.Link(c.Q("url")); !ok {
		return bad("this_is_not_a_link_to_songs")
	}
	l, err := c.App.SongsOf(c.R.Context(), c.Q("url"))
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"kind": l.Kind, "name": l.Name, "cover": l.Cover, "cut": l.Cut, "songs": c.hits(l.Songs)})
}

const matchMost = 10 // songs in a question: the page asks for a few at a time, and shows how it goes

func matchSongs(c *Ctx) error {
	var in struct {
		Source uint        `json:"source"`
		Songs  []find.Song `json:"songs"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	m, err := c.App.FindSource(in.Source)
	if err != nil {
		return err
	}
	out := make([]core.Match, min(len(in.Songs), matchMost))
	var wg sync.WaitGroup
	turn := make(chan struct{}, 3)
	for i := range out {
		wg.Go(func() {
			turn <- struct{}{}
			defer func() { <-turn }()
			out[i] = c.App.MatchMusic(c.R.Context(), m, in.Songs[i])
		})
	}
	wg.Wait()
	for i := range out {
		out[i].Error = i18n.Show(c.Lang(), out[i].Error)
	}
	return c.JSON(out)
}

const takeMost = 500 // songs in one go

func takeSongs(c *Ctx) error {
	var in struct {
		Source     uint        `json:"source"`
		Songs      []find.Song `json:"songs"`
		Folder     string      `json:"folder"`
		PlaylistID *uint       `json:"playlist_id"`
		MP3        bool        `json:"mp3"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	m, err := c.App.FindSource(in.Source)
	if err != nil {
		return err
	}
	if in.PlaylistID != nil {
		if p, err := c.playlist(*in.PlaylistID); err != nil {
			return err
		} else if p.Source != model.SourceSongs {
			return bad("this_playlist_does_not_hold_tracks")
		}
	}
	if len(in.Songs) == 0 || len(in.Songs) > takeMost {
		return bad("choose_from_one_to_n_songs", "n", takeMost)
	}
	l := make([]model.Fetch, 0, len(in.Songs))
	for _, s := range in.Songs {
		if s.ID == "" || s.Title == "" {
			return bad("invalid_data")
		}
		l = append(l, model.Fetch{StationID: c.Station.ID, SourceID: m.ID, Ref: core.Clip(s.ID, 200), Title: core.Clip(core.OneLine(s.Title), 300), Artists: slices.Clone(s.Artists), Album: core.Clip(core.OneLine(s.Album), 300),
			Cover: s.Cover, Seconds: s.Seconds, Folder: storage.Clean(in.Folder), PlaylistID: in.PlaylistID, MP3: in.MP3})
	}
	if err := c.App.Take(l); err != nil {
		return err
	}
	c.Audit("create", "music_from_outside", m.ID, m.Name, map[string]any{"songs": len(l)})
	return c.JSON(map[string]any{"added": len(l)})
}

func takeAgain(c *Ctx) error {
	c.App.TakeAgain(c.Station.ID)
	return c.OK()
}

func clearFetches(c *Ctx) error { // also what waits or is arriving, if asked
	if err := c.App.DropFetches(c.Station.ID, 0, c.Q("all") != "1"); err != nil {
		return err
	}
	return c.OK()
}

func dropFetch(c *Ctx) error {
	id := c.ID("id")
	if id == 0 { // to the function it means all of them
		return errNotFound
	}
	if err := c.App.DropFetches(c.Station.ID, id, false); err != nil {
		return err
	}
	return c.OK()
}

// ---------------------------------------------------------------- whoever helps

func (c *Ctx) helped() (*model.MusicSource, error) {
	if m := c.App.Helped(c.R.Header.Get("X-Code")); m != nil {
		return m, nil
	}
	return nil, &Error{http.StatusUnauthorized, i18n.Err("that_server_does_not_know_this_code"), ""}
}

func nextWork(c *Ctx) error {
	m, err := c.helped()
	if err != nil {
		return err
	}
	w := c.App.WorkFor(c.R.Context(), m, time.Duration(c.QInt("wait", 0, 50))*time.Second)
	if w == nil {
		c.W.WriteHeader(http.StatusNoContent)
		return nil
	}
	return c.JSON(w)
}

func workDone(c *Ctx) error {
	m, err := c.helped()
	if err != nil {
		return err
	}
	if err := c.App.WorkDone(m, c.ID("id"), c.Q("error"), c.Q("ext"), c.R.Body); err != nil {
		return err
	}
	return c.OK()
}
