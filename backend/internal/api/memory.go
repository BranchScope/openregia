package api

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// memoryRoutes: who was on the station, what was talked about and what was played, show by show. See core/memory.go.
func (s *Server) memoryRoutes() {
	const base, one = station + "/memory", station + "/memory/people/{id}"
	s.handle("GET", base, "station:podcasts", "the_memory_of_the_station", showMemory)
	s.handle("PUT", base+"/{id}", "station:podcasts", "correct_what_the_station_remembers", correctMemory)
	s.handle("DELETE", base+"/{id}", "station:podcasts", "take_a_show_out_of_the_memory", func(c *Ctx) error {
		m, err := own[model.MemoryEntry](c)
		if err != nil {
			return err
		}
		if err := c.App.DropArchiveOf(c.DB, c.Station.ID, m.ID); err != nil { // what the station forgets is not for everybody either
			return err
		}
		if err := c.DB.Model(m).Update("hidden", true).Error; err != nil {
			return err
		}
		c.Audit("delete", "memory", m.ID, m.At.In(c.Loc()).Format(time.DateOnly), nil)
		return c.OK()
	})
	s.handle("GET", base+"/people", "station:podcasts", "who_came_to_the_microphone", func(c *Ctx) error {
		return c.JSON(c.App.MemoryPeople(c.Station.ID, clip(c.Q("q"), 100), 0))
	})
	s.handle("GET", one, "station:podcasts", "somebody_who_came_to_the_microphone", func(c *Ctx) error {
		p, err := own[model.MemoryPerson](c)
		if err != nil {
			return err
		}
		return c.person(p)
	})
	s.handle("PUT", one, "station:podcasts", "correct_who_somebody_is", savePerson)
	s.handle("DELETE", one, "station:podcasts", "forget_somebody", func(c *Ctx) error {
		p, err := own[model.MemoryPerson](c)
		if err != nil {
			return err
		}
		if err := c.App.DropPerson(c.DB, p); err != nil {
			return err
		}
		c.Audit("delete", "memory_person", p.ID, p.Name, nil)
		return c.OK()
	})
	s.handle("POST", one+"/join", "station:podcasts", "two_names_are_the_same_person", func(c *Ctx) error {
		var in struct{ With uint }
		if err := c.Bind(&in); err != nil {
			return err
		}
		p, err := own[model.MemoryPerson](c)
		if err != nil {
			return err
		}
		var o model.MemoryPerson
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&o, in.With).Error; err != nil {
			return err
		}
		if err := c.App.JoinPeople(c.DB, p, &o); err != nil {
			return err
		}
		c.Audit("update", "memory_person", p.ID, p.Name, map[string]any{"with": o.Name})
		return c.person(p)
	})
	s.handle("GET", one+"/photo", "station:podcasts", "the_photo_of_a_person", func(c *Ctx) error {
		p, err := own[model.MemoryPerson](c)
		if err != nil || p.ArtAt == 0 || !serveImage(c, c.App.PersonArt(p.ID)) {
			return errNotFound
		}
		return nil
	})
	s.handle("POST", one+"/photo", "station:podcasts", "a_photo_for_a_person", personPhoto)
	s.handle("DELETE", one+"/photo", "station:podcasts", "take_away_the_photo_of_a_person", personPhoto)
	s.handle("POST", one+"/ask", "station:podcasts", "a_private_address_to_ask_a_person", func(c *Ctx) error {
		p, err := own[model.MemoryPerson](c)
		if err != nil {
			return err
		}
		link, err := c.App.AskPerson(p)
		if err != nil {
			return err
		}
		c.Audit("update", "memory_person", p.ID, p.Name, map[string]any{"public": true})
		return c.JSON(map[string]any{"url": link})
	})
	s.handle("DELETE", one+"/ask", "station:podcasts", "take_the_page_of_a_person_off_the_site", func(c *Ctx) error {
		p, err := own[model.MemoryPerson](c)
		if err != nil {
			return err
		}
		if err := c.DB.Model(p).Updates(map[string]any{"public": false, "person_yes": nil, "person_no": nil, "code": ""}).Error; err != nil {
			return err
		}
		c.Audit("update", "memory_person", p.ID, p.Name, map[string]any{"public": false})
		return c.person(p)
	})

	// The page that everybody sees, when the station and the person both want it, and the private one where they say so.
	const pub = "/api/public/{station}"
	shown := func(c *Ctx) (*model.MemoryPerson, error) {
		p, err := own[model.MemoryPerson](c)
		if err == nil && !core.Shown(p) {
			err = errNotFound
		}
		return p, err
	}
	s.handle("GET", pub+"/people/{id}", "public", "the_page_of_a_person", func(c *Ctx) error {
		p, err := shown(c)
		if err != nil {
			return err
		}
		return c.JSON(c.App.PublicPerson(p))
	})
	s.handle("GET", pub+"/people/{id}/photo", "public", "the_photo_of_a_person", func(c *Ctx) error {
		p, err := shown(c)
		if err != nil || p.ArtAt == 0 || !serveImage(c, c.App.PersonArt(p.ID)) {
			return errNotFound
		}
		return nil
	})
	s.handle("POST", pub+"/my-page", "public", "what_the_page_of_a_person_would_say", func(c *Ctx) error {
		p, _, err := s.myPage(c)
		if err != nil {
			return err
		}
		return c.myPage(p)
	})
	s.handle("POST", pub+"/my-page/answer", "public", "a_person_says_yes_or_no_to_their_page", func(c *Ctx) error {
		p, yes, err := s.myPage(c)
		if err != nil {
			return err
		}
		if !p.Public { // the station changed its mind meanwhile
			return bad("this_page_is_no_longer_valid")
		}
		if err := c.App.PersonAnswers(p, yes); err != nil {
			return err
		}
		return c.myPage(p)
	})
}

// myPage is the page of who has the code. It comes in the body: addresses end up in the logs.
func (s *Server) myPage(c *Ctx) (*model.MemoryPerson, bool, error) {
	if !s.limit.Allow("my-page:"+c.Net(), 30, 10*time.Minute) {
		return nil, false, errSlow
	}
	var in struct {
		Code string
		Yes  bool
	}
	if err := c.Bind(&in); err != nil {
		return nil, false, err
	}
	p, err := c.App.PersonByCode(c.Station.ID, in.Code)
	return p, in.Yes, err
}

func (c *Ctx) myPage(p *model.MemoryPerson) error {
	photo := ""
	if p.ArtAt > 0 {
		if b, err := os.ReadFile(c.App.PersonArt(p.ID)); err == nil {
			photo = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
		}
	}
	return c.JSON(map[string]any{"station": c.Station.Name, "page": c.App.PublicPerson(p), "photo": photo, "yes": p.PersonYes, "no": p.PersonNo})
}

func showMemory(c *Ctx) error {
	id := c.Station.ID
	offset := c.QInt("offset", 0, 1<<30)
	if offset == 0 && c.Q("q") == "" { // who opens the page finds it up to date
		if err := c.App.OpenMemory(id); err != nil {
			return err
		}
	}
	l, total, err := c.App.MemoryOf(c.R.Context(), id, clip(c.Q("q"), 100), uint(c.QInt("person", 0, 1<<31)), offset, c.QInt("limit", 20, 100))
	if err != nil {
		return err
	}
	hears, _, _ := c.App.Hears()
	return c.JSON(map[string]any{"rows": l, "total": total, "hears": hears})
}

func correctMemory(c *Ctx) error {
	m, err := own[model.MemoryEntry](c)
	if err != nil {
		return err
	}
	var in struct {
		Title    string             `json:"title"`
		Subjects []string           `json:"subjects"`
		Summary  string             `json:"summary"`
		People   []core.MemoryGuest `json:"people"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.People) > 60 || len(in.Subjects) > 60 {
		return bad("invalid_data")
	}
	subjects := []string{}
	for _, x := range in.Subjects {
		if x = clip(x, 200); x != "" && !slices.Contains(subjects, x) {
			subjects = append(subjects, x)
		}
	}
	title, summary := clip(in.Title, 200), clip(in.Summary, 3000)
	// From now on the words of the recording do not change what a person wrote.
	if !slices.Equal(subjects, m.Subjects) || summary != m.Summary {
		m.ByHand = true
	}
	m.Title, m.Subjects, m.Summary = title, subjects, summary
	for i := range in.People {
		in.People[i].Name = clip(in.People[i].Name, 80)
	}
	in.People = slices.DeleteFunc(in.People, func(g core.MemoryGuest) bool { return g.ID == 0 && g.Name == "" })
	if err := c.DB.Model(m).Select("Title", "Subjects", "Summary", "ByHand").Updates(m).Error; err != nil {
		return err
	}
	if err := c.App.SetMemoryPeople(c.DB, m, in.People); err != nil {
		return err
	}
	if m.PieceID != 0 { // the same words are in the page of the old recordings
		if err := c.DB.Model(&model.ArchivePiece{}).Where("id = ? AND station_id = ?", m.PieceID, c.Station.ID).Updates(map[string]any{"title": title, "story": summary}).Error; err != nil {
			return err
		}
	}
	c.Audit("update", "memory", m.ID, m.At.In(c.Loc()).Format(time.DateOnly), nil)
	return c.OK()
}

// person answers with somebody as the list shows them.
func (c *Ctx) person(p *model.MemoryPerson) error {
	l := c.App.MemoryPeople(c.Station.ID, "", p.ID)
	if len(l) == 0 {
		return errNotFound
	}
	return c.JSON(l[0])
}

func savePerson(c *Ctx) error {
	p, err := own[model.MemoryPerson](c)
	if err != nil {
		return err
	}
	was := *p
	var in struct {
		Name   string   `json:"name"`
		Others []string `json:"others"`
		Notes  string   `json:"notes"`
		Bio    string   `json:"bio"`
		Link   string   `json:"link"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if p.Name = clip(in.Name, 80); p.Name == "" {
		return bad("write_a_name")
	}
	p.Others = []string{}
	for _, o := range in.Others {
		if o = clip(o, 80); o != "" && o != p.Name && !slices.Contains(p.Others, o) && len(p.Others) < 20 {
			p.Others = append(p.Others, o)
		}
	}
	p.Notes, p.Bio, p.Link = clip(in.Notes, 4000), clip(in.Bio, 1500), strings.TrimSpace(in.Link)
	if p.Link != "" {
		if u, err := url.Parse(p.Link); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(p.Link) > 500 {
			return bad("write_an_address_that_begins_with_https")
		}
	}
	if p.Name != was.Name || p.Bio != was.Bio || p.Link != was.Link {
		p.PersonYes = nil // they said yes to another page
	}
	if err := c.DB.Model(p).Select("Name", "Others", "Notes", "Bio", "Link", "PersonYes").Updates(p).Error; err != nil {
		return err
	}
	c.Audit("update", "memory_person", p.ID, p.Name, nil)
	return c.person(p)
}

func personPhoto(c *Ctx) error {
	p, err := own[model.MemoryPerson](c)
	if err != nil {
		return err
	}
	there := c.R.Method == http.MethodPost
	if there {
		if err := c.App.SaveImage(c.R.Body, c.App.PersonArt(p.ID), 800); err != nil {
			return err
		}
		p.ArtAt = max(time.Now().Unix(), p.ArtAt+1)
	} else {
		c.App.DiscardLocal(c.App.PersonArt(p.ID))
		p.ArtAt = 0
	}
	p.PersonYes = nil
	if err := c.DB.Model(p).Select("ArtAt", "PersonYes").Updates(p).Error; err != nil {
		return err
	}
	c.newPicture("memory_person", p.ID, p.Name, there)
	return c.person(p)
}
