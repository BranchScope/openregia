package api

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// archiveRoutes: what everybody can hear of the past of a station. See core/openarchive.go.
func (s *Server) archiveRoutes() {
	const base, one = station + "/archive", station + "/archive/{id}"
	s.handle("GET", base, "station:podcasts", "the_open_archive_of_the_station", showArchive)
	s.handle("PUT", base, "station:podcasts", "open_the_archive_or_close_it", func(c *Ctx) error {
		in := c.Station.Archive
		if err := c.Bind(&in); err != nil {
			return err
		}
		in.Intro = clipLines(in.Intro, 2000)
		st := *c.Station
		st.Archive = in
		if err := c.DB.Model(&st).Select("Archive").Updates(&st).Error; err != nil {
			return err
		}
		c.App.Engine(st.ID).Reload()
		c.Audit("update", "open_archive", st.ID, st.Name, map[string]any{"on": in.On})
		return c.OK()
	})
	s.handle("POST", base, "station:podcasts", "choose_a_piece_for_the_archive", func(c *Ctx) error {
		var in struct{ Entry uint }
		if err := c.Bind(&in); err != nil {
			return err
		}
		var m model.MemoryEntry
		if err := c.DB.Where("station_id = ? AND NOT hidden", c.Station.ID).First(&m, in.Entry).Error; err != nil {
			return err
		}
		if m.SessionID != 0 && !core.CanStation(c.User, c.Station.ID, "streamers") { // who cannot listen to the recordings cannot publish one
			return errDenied
		}
		x, err := c.App.OpenPiece(c.DB, &m)
		if err != nil {
			return err
		}
		c.Audit("create", "archive_item", x.ID, x.Title, nil)
		return c.archiveItem(x)
	})
	s.handle("GET", one, "station:podcasts", "a_piece_of_the_archive", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		return c.archiveItem(x)
	})
	s.handle("PUT", one, "station:podcasts", "say_what_everybody_sees_of_a_piece", saveArchive)
	s.handle("POST", one+"/again", "station:podcasts", "look_for_the_music_again", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		if err := c.App.AgainArchive(c.DB, x); err != nil {
			return err
		}
		c.Audit("update", "archive_item", x.ID, x.Title, nil)
		return c.archiveItem(x)
	})
	s.handle("DELETE", one, "station:podcasts", "take_a_piece_out_of_the_archive", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		if err := c.App.DropArchive(c.DB, x); err != nil {
			return err
		}
		c.Audit("delete", "archive_item", x.ID, x.Title, nil)
		return c.OK()
	})
	s.handle("GET", one+"/audio", "station:podcasts", "listen_to_a_piece_of_the_archive", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		return archiveSound(c, x)
	})
	s.handle("POST", one+"/pictures", "station:podcasts", "add_a_picture_to_a_piece_of_the_archive", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		if len(x.Pictures) >= 30 {
			return bad("too_many_items")
		}
		id := core.Token(8)
		if err := c.App.SaveImage(c.R.Body, c.App.ArchiveArt(x.ID, id), 1600); err != nil {
			return err
		}
		x.Pictures = append(x.Pictures, model.ArchivePicture{ID: id})
		if err := c.DB.Model(x).Select("Pictures").Updates(x).Error; err != nil {
			return err
		}
		c.Audit("update", "archive_item", x.ID, x.Title, nil)
		return c.archiveItem(x)
	})
	s.handle("GET", one+"/pictures/{picture}", "station:podcasts", "a_picture_of_the_archive", func(c *Ctx) error {
		x, err := own[model.ArchiveItem](c)
		if err != nil {
			return err
		}
		return archivePicture(c, x)
	})
	s.handle("PUT", station+"/archive-asks/{id}", "station:podcasts", "answer_who_wants_out_of_the_archive", answerArchiveAsk)
}

func showArchive(c *Ctx) error {
	l, asks := []model.ArchiveItem{}, []model.ArchiveAsk{}
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("day DESC, id DESC").Limit(5000).Find(&l).Error; err != nil {
		return err
	}
	c.DB.Where("station_id = ?", c.Station.ID).Order("done_at IS NULL DESC, created_at DESC").Limit(200).Find(&asks)
	rows := make([]archiveRow, len(l))
	for i := range l {
		rows[i] = c.archiveRow(&l[i])
	}
	return c.JSON(map[string]any{"on": c.Station.Archive.On, "intro": c.Station.Archive.Intro, "page": c.Station.EnablePublicPage, "address": c.App.URL("/" + c.Station.ShortName + "/archive"), "rows": rows, "asks": asks})
}

// archiveRow is a piece as the station sees it.
type archiveRow struct {
	model.ArchiveItem
	Showing bool    `json:"showing"` // everybody hears it, when the page is open
	Sound   bool    `json:"sound"`   // it has been made once
	Making  bool    `json:"making"`  // right now
	Done    float64 `json:"done"`
}

func (c *Ctx) archiveRow(x *model.ArchiveItem) archiveRow {
	r := archiveRow{ArchiveItem: *x, Showing: core.Showing(x), Sound: x.Path != ""}
	r.Done, r.Making = c.App.Making(x.ID)
	return r
}

func (c *Ctx) archiveItem(x *model.ArchiveItem) error {
	out := map[string]any{"item": c.archiveRow(x), "people": []core.ArchivePerson{}, "source": nil, "changed": false, "against": 0}
	var m model.MemoryEntry
	if c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&m, x.EntryID); m.ID != 0 {
		out["people"] = c.App.ArchivePeople(&m)
		if src, err := c.App.SourceOf(&m); err == nil && src.Here() {
			out["source"], out["changed"] = src, x.Of != "" && src.Sig != x.Of
		}
		if m.SessionID != 0 {
			out["against"] = c.App.Against(c.Station.ID, m.SessionID, "podcast")
		}
	}
	return c.JSON(out)
}

func saveArchive(c *Ctx) error {
	x, err := own[model.ArchiveItem](c)
	if err != nil {
		return err
	}
	var in struct {
		Title     string                 `json:"title"`
		Day       string                 `json:"day"`
		Story     string                 `json:"story"`
		People    []string               `json:"people"`
		Pictures  []model.ArchivePicture `json:"pictures"`
		Stretches []model.Stretch        `json:"stretches"`
		Public    bool                   `json:"public"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if x.Title = clip(in.Title, 200); x.Title == "" {
		return bad("write_a_title")
	}
	if x.Day, err = c.day(in.Day); err != nil {
		return err
	}
	if x.Day == "" {
		return bad("write_at_least_the_year")
	}
	if len(in.People) > 60 || len(in.Stretches) > 2000 {
		return bad("too_many_items")
	}
	x.Story, x.People = clipLines(in.Story, 10000), []string{}
	for _, n := range in.People {
		if n = clip(n, 80); n != "" && !slices.Contains(x.People, n) {
			x.People = append(x.People, n)
		}
	}
	was := x.Pictures
	x.Pictures = []model.ArchivePicture{}
	for _, p := range in.Pictures { // in the new order. Only those that are there
		if slices.ContainsFunc(was, func(o model.ArchivePicture) bool { return o.ID == p.ID }) && !slices.ContainsFunc(x.Pictures, func(o model.ArchivePicture) bool { return o.ID == p.ID }) {
			x.Pictures = append(x.Pictures, model.ArchivePicture{ID: p.ID, Caption: clip(p.Caption, 500)})
		}
	}
	if x.Of != "" { // what was found stays in the list, kept or not. What was added by hand can go
		found := slices.DeleteFunc(slices.Clone(x.Stretches), func(s model.Stretch) bool { return s.Kind == "hand" })
		for i := range found {
			j := slices.IndexFunc(in.Stretches, func(s model.Stretch) bool { return s.Kind != "hand" && s.From == found[i].From && s.To == found[i].To })
			if j < 0 {
				return bad("invalid_data")
			}
			found[i].Keep = in.Stretches[j].Keep
		}
		for _, s := range in.Stretches {
			if s.Kind != "hand" {
				continue
			}
			if !(s.From >= 0 && s.To-s.From >= 0.1 && s.To < 1e6) {
				return bad("the_end_has_to_be_after_the_beginning")
			}
			found = append(found, model.Stretch{From: s.From, To: s.To, Kind: "hand"})
		}
		slices.SortStableFunc(found, func(a, b model.Stretch) int { return int(1000 * (a.From - b.From)) })
		x.Stretches = found
	}
	before := x.Public
	x.Public = in.Public
	if err := c.App.SaveArchive(c.DB, x); err != nil {
		return err
	}
	for _, p := range was {
		if !slices.ContainsFunc(x.Pictures, func(o model.ArchivePicture) bool { return o.ID == p.ID }) {
			c.App.DiscardLocal(c.App.ArchiveArt(x.ID, p.ID))
		}
	}
	c.Audit("update", "archive_item", x.ID, x.Title, map[string]any{"public": []bool{before, x.Public}})
	return c.archiveItem(x)
}

func answerArchiveAsk(c *Ctx) error {
	q, err := own[model.ArchiveAsk](c)
	if err != nil {
		return err
	}
	var in struct {
		Take bool `json:"take"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Take {
		if err := c.DB.Model(&model.ArchiveItem{}).Where("station_id = ? AND id = ?", c.Station.ID, q.ItemID).Update("public", false).Error; err != nil {
			return err
		}
	}
	now := time.Now()
	q.DoneAt, q.DoneBy, q.Took = &now, c.User.Name, in.Take
	if err := c.DB.Model(q).Select("DoneAt", "DoneBy", "Took").Updates(q).Error; err != nil {
		return err
	}
	c.Audit("update", "archive_ask", q.ID, q.Title, map[string]any{"taken_away": in.Take})
	return c.OK()
}

func archiveSound(c *Ctx, x *model.ArchiveItem) error {
	if x.Path == "" {
		return errNotFound
	}
	d, err := c.App.Driver(c.Station.RecordingsStorageID)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "audio/mpeg")
	return serveFile(c, d, x.Path, "archive.mp3", false)
}

var archivePictureID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,40}$`)

func archivePicture(c *Ctx, x *model.ArchiveItem) error {
	id := strings.TrimSuffix(c.R.PathValue("picture"), ".jpg")
	if !archivePictureID.MatchString(id) || !slices.ContainsFunc(x.Pictures, func(p model.ArchivePicture) bool { return p.ID == id }) || !serveImage(c, c.App.ArchiveArt(x.ID, id)) {
		return errNotFound
	}
	return nil
}

// ---------------------------------------------------------------- what everybody sees

func (s *Server) archivePages(pub func(method, sub, summary string, open bool, fn Handler)) {
	on := func(rule string, n int, fn Handler) Handler {
		return func(c *Ctx) error {
			if !c.Station.Archive.On {
				return errNotFound
			}
			if !s.limit.Allow(rule+":"+c.Net(), n, 10*time.Minute) {
				return errSlow
			}
			return fn(c)
		}
	}
	one := func(rule string, n int, fn func(*Ctx, *model.ArchiveItem) error) Handler {
		return on(rule, n, func(c *Ctx) error {
			x, err := c.App.OpenedOne(c.Station.ID, c.ID("id"))
			if err != nil {
				return errNotFound
			}
			return fn(c, x)
		})
	}
	pub("GET", "/archive", "the_past_of_the_station_for_everybody", false, on("archive", 300, openArchive))
	pub("GET", "/archive/search", "look_for_some_words_in_the_archive", false, on("archive-search", 60, searchArchive))
	pub("GET", "/archive/{id}", "a_piece_of_the_past", false, one("archive", 300, openPiece))
	pub("GET", "/archive/{id}/audio.mp3", "the_sound_of_a_piece_of_the_past", false, one("archive-sound", 1500, archiveSound)) // a player asks for it in bits
	pub("GET", "/archive/{id}/pictures/{picture}", "a_picture_of_the_past", false, one("archive-picture", 3000, archivePicture))
	pub("POST", "/archive/{id}/ask", "ask_to_be_taken_out_of_the_archive", false, one("archive-look", 60, s.askArchive))
}

// openedPiece is what everybody gets. Who decides what to add here has to think of who never said yes.
type openedPiece struct {
	ID      uint                   `json:"id"`
	Title   string                 `json:"title"`
	Day     string                 `json:"day"`
	Length  float64                `json:"length"`
	LeftOut float64                `json:"left_out"`
	People  []core.ArchivePerson   `json:"people"`
	Art     string                 `json:"art"`   // of the first picture
	Audio   string                 `json:"audio"` //
	Story   string                 `json:"story,omitempty"`
	Photos  []model.ArchivePicture `json:"pictures,omitempty"`
}

func pieceOf(c *Ctx, x *model.ArchiveItem) openedPiece {
	base := "/api/public/" + c.Station.ShortName + "/archive/" + itoa(x.ID)
	p := openedPiece{ID: x.ID, Title: x.Title, Day: x.Day, Length: x.Length, LeftOut: x.LeftOut, People: []core.ArchivePerson{}, Audio: base + "/audio.mp3?v=" + itoa(uint(x.MadeAt))}
	for _, n := range x.People {
		p.People = append(p.People, core.ArchivePerson{Name: n, Shown: true})
	}
	if len(x.Pictures) > 0 {
		p.Art = base + "/pictures/" + x.Pictures[0].ID + ".jpg?v=1"
	}
	return p
}

func openArchive(c *Ctx) error {
	l, err := c.App.Opened(c.Station.ID)
	if err != nil {
		return err
	}
	out, music := make([]openedPiece, len(l)), false
	for i := range l {
		out[i] = pieceOf(c, &l[i])
		music = music || l[i].LeftOut > 0
	}
	return c.JSON(map[string]any{"intro": c.Station.Archive.Intro, "rows": out, "music": music})
}

func openPiece(c *Ctx, x *model.ArchiveItem) error {
	p := pieceOf(c, x)
	p.Story, p.Photos = x.Story, x.Pictures
	var m model.MemoryEntry
	if c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&m, x.EntryID); m.ID != 0 { // who has a page of their own
		for _, y := range c.App.ArchivePeople(&m) {
			if i := slices.IndexFunc(p.People, func(o core.ArchivePerson) bool { return o.Name == y.Name }); i >= 0 {
				p.People[i].Page = y.Page
			}
		}
	}
	return c.JSON(p)
}

// searchArchive looks in the titles, in the stories and in what is said.
func searchArchive(c *Ctx) error {
	q := clip(c.Q("q"), 200)
	l, err := c.App.Opened(c.Station.ID)
	if err != nil {
		return err
	}
	words, pieces := strings.Fields(strings.ToLower(q)), []uint{}
	for _, x := range l {
		all := strings.ToLower(x.Title + "\n" + x.Story + "\n" + x.Day + "\n" + strings.Join(x.People, "\n"))
		for _, p := range x.Pictures {
			all += "\n" + strings.ToLower(p.Caption)
		}
		if len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) }) {
			pieces = append(pieces, x.ID)
		}
	}
	f, err := c.App.FindOpened(c.R.Context(), c.Station.ID, q, c.QInt("offset", 0, 1<<20), 20)
	if err != nil {
		return err
	}
	type hit struct {
		ID     uint     `json:"id"`
		From   float64  `json:"from"`
		Text   []string `json:"text"`
		Before []string `json:"before"`
		After  []string `json:"after"`
	}
	hits := []hit{}
	for _, h := range f.Hits {
		hits = append(hits, hit{h.ID, h.From, h.Text, h.Before, h.After})
	}
	return c.JSON(map[string]any{"pieces": pieces, "total": f.Total, "hits": hits, "left": f.Left})
}

func (s *Server) askArchive(c *Ctx, x *model.ArchiveItem) error {
	var in struct{ Name, Contact, Text string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Name, in.Contact, in.Text = clip(in.Name, 80), clip(in.Contact, 200), clipLines(in.Text, 2000)
	if in.Text == "" {
		return bad("write_what_you_want_to_say")
	}
	if !s.limit.Allow("archive-ask:"+c.Net(), 5, time.Hour) {
		return errSlow
	}
	if err := c.App.AskArchive(x, in.Name, in.Contact, in.Text); err != nil {
		return err
	}
	c.W.WriteHeader(http.StatusCreated)
	return c.JSON(map[string]bool{"ok": true})
}

// aboutPiece is the title, the words and the picture of a link to the archive.
func aboutPiece(a *core.App, st *model.Station, id uint) (name, desc, img string) {
	name = a.T("the_archive_of_station", "station", st.Name)
	desc = st.Archive.Intro
	if id == 0 {
		return name, desc, ""
	}
	x, err := a.OpenedOne(st.ID, id)
	if err != nil {
		return name, desc, ""
	}
	if len(x.Pictures) > 0 {
		img = a.URL("/api/public/" + st.ShortName + "/archive/" + itoa(id) + "/pictures/" + x.Pictures[0].ID + ".jpg?v=1")
	}
	return x.Title + ", " + st.Name, strings.Join(strings.Fields(x.Story), " "), img
}
