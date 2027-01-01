package api

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// consentRoutes: what the guests are asked before they come in, and what they answered.
func (s *Server) consentRoutes() {
	const pub = "/api/public/{station}/guest"
	s.handle("GET", pub+"/terms", "public", "what_the_guests_are_asked", s.guestTerms)
	s.handle("POST", pub+"/answer", "public", "the_answer_of_a_guest", s.guestAnswer)
	s.handle("POST", pub+"/withdraw", "public", "a_guest_changes_their_mind", s.guestWithdraws)
	s.handle("GET", station+"/consent", "station:streamers", "what_the_guests_are_asked", showConsent)
	s.handle("PUT", station+"/consent", "station:streamers", "change_what_the_guests_are_asked", saveConsent)
	s.handle("GET", station+"/consents", "station:streamers", "answers_of_the_guests", listConsents)
	s.handle("GET", station+"/consents/said", "station:view", "answers_of_the_guests_of_some_live_shows", saidIn)
	s.handle("POST", station+"/consents", "station:streamers", "write_down_an_answer_given_by_voice", addConsent)
	s.handle("PUT", station+"/consents/{id}", "station:streamers", "write_down_an_answer_given_by_voice", s.writeConsent)
	s.handle("POST", station+"/consents/{id}/withdraw", "station:streamers", "a_guest_changes_their_mind", s.withdrawConsent)
	s.handle("DELETE", station+"/consents/{id}", "station:streamers", "delete_the_answer_of_a_guest", deleteConsent)
}

func (s *Server) guestTerms(c *Ctx) error {
	if !s.limit.Allow("guest-terms:"+c.Net(), 120, 10*time.Minute) {
		return errSlow
	}
	if !c.Station.Consent.On {
		return c.JSON(map[string]any{"on": false})
	}
	return c.JSON(map[string]any{"on": true, "terms": core.ConsentTerms(c.Station, c.Lang())})
}

// theirs is the answer of who opens their own page. The code comes in the body: addresses end up in the logs.
func (s *Server) theirs(c *Ctx) (*model.GuestConsent, string, error) {
	if !s.limit.Allow("guest-answer:"+c.Net(), 30, 10*time.Minute) {
		return nil, "", errSlow
	}
	var in struct{ Code, Use string }
	if err := c.Bind(&in); err != nil {
		return nil, "", err
	}
	g, err := c.App.ConsentByCode(c.Station.ID, in.Code)
	return g, in.Use, err
}

func (c *Ctx) answerPage(g *model.GuestConsent) error {
	return c.JSON(map[string]any{"station": c.Station.Name, "name": g.Name, "at": g.AnsweredAt, "text": g.Text, "asked": g.Asked, "agreed": g.Agreed, "withdrawn": g.Withdrawn})
}

func (s *Server) guestAnswer(c *Ctx) error {
	g, _, err := s.theirs(c)
	if err != nil {
		return err
	}
	return c.answerPage(g)
}

func (s *Server) guestWithdraws(c *Ctx) error {
	g, use, err := s.theirs(c)
	if err != nil {
		return err
	}
	gone, err := c.App.Withdraw(g, use)
	if err != nil {
		return err
	}
	s.rooms.answered(core.SaidBy(g))
	c.App.Tell(c.Station.ID, "streamers", func(lang string) string {
		return "✋ " + i18n.T(lang, "name_no_longer_agrees", "name", g.Name, "uses", usesIn(lang, gone))
	})
	return c.answerPage(g)
}

var useNames = map[string]string{"replay": i18n.Key("replay_short"), "podcast": i18n.Key("podcast_short"), "clips": i18n.Key("clips_short")}

var ways = map[string]string{"page": i18n.Key("on_the_page"), "phone": i18n.Key("on_the_phone"), "voice": i18n.Key("by_voice")}

func usesIn(lang string, uses []string) string {
	out := make([]string, len(uses))
	for i, u := range uses {
		out[i] = i18n.T(lang, useNames[u])
	}
	return strings.Join(out, ", ")
}

func showConsent(c *Ctx) error {
	k := c.Station.Consent
	all := *c.Station
	all.Consent = model.Consent{Uses: []string{"replay", "podcast", "clips"}}
	usual := map[string]string{}
	for _, l := range i18n.Languages() {
		usual[l] = core.UsualTerms(l, c.Station.Name)
	}
	t := core.ConsentTerms(&all, c.Lang())
	if k.Since == nil { // never turned on: ready to be
		k.Uses = all.Consent.Uses
	}
	return c.JSON(map[string]any{"on": k.On, "uses": k.Uses, "texts": k.Texts, "since": k.Since, "usual": usual, "live": t.Live, "questions": t.Uses})
}

func saveConsent(c *Ctx) error {
	var in model.Consent
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.SaveConsent(c.Station, in); err != nil {
		return err
	}
	c.Audit("edit", "questions_for_the_guests", c.Station.ID, "", map[string]any{"on": in.On})
	return c.OK()
}

// consentRow is an answer with the live shows that person was in.
type consentRow struct {
	model.GuestConsent
	Shows []consentShow `json:"shows"`
}

type consentShow struct {
	ID        uint      `json:"id"`
	StartedAt time.Time `json:"started_at"`
	Kept      bool      `json:"kept"` // there is a recording
	EpisodeID *uint     `json:"episode_id"`
	PodcastID uint      `json:"podcast_id"`
	Episode   string    `json:"episode"`
	Clips     int       `json:"clips"`
}

// withShows adds to each answer the shows and what was made of them: whoever changes their mind has to be found everywhere.
func (c *Ctx) withShows(l []model.GuestConsent) []consentRow {
	out := make([]consentRow, len(l))
	ids := []uint{0}
	for i := range l {
		out[i] = consentRow{l[i], []consentShow{}}
		ids = append(ids, l[i].Sessions...)
	}
	var shows []consentShow
	c.DB.Raw(`SELECT l.id, l.started_at, l.recording_path <> '' AS kept, e.id AS episode_id, coalesce(e.podcast_id, 0) AS podcast_id, coalesce(e.title, '') AS episode,
		(SELECT count(*) FROM clips k WHERE k.session_id = l.id) AS clips
		FROM live_sessions l LEFT JOIN episodes e ON e.id = l.episode_id WHERE l.station_id = ? AND l.id IN ? ORDER BY l.started_at`, c.Station.ID, ids).Scan(&shows)
	for i := range out {
		for _, x := range shows {
			if slices.Contains(out[i].Sessions, x.ID) {
				out[i].Shows = append(out[i].Shows, x)
			}
		}
	}
	return out
}

func listConsents(c *Ctx) error {
	q := c.DB.Model(&model.GuestConsent{}).Where("station_id = ?", c.Station.ID)
	if s := strings.TrimSpace(c.Q("q")); s != "" {
		q = q.Where("name ILIKE ?", "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)+"%")
	}
	var l []model.GuestConsent
	if c.Q("format") == "csv" {
		if err := q.Order("id").Find(&l).Error; err != nil {
			return err
		}
		return c.consentCSV(c.withShows(l))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return err
	}
	if err := q.Order("id DESC").Limit(c.QInt("limit", 30, 200)).Offset(c.QInt("offset", 0, 1<<30)).Find(&l).Error; err != nil {
		return err
	}
	return c.JSON(map[string]any{"total": total, "rows": c.withShows(l)})
}

func (c *Ctx) consentCSV(l []consentRow) error {
	when := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.In(c.Loc()).Format("2006-01-02 15:04:05")
	}
	lang := c.Lang()
	return c.CSV("guests-"+c.Station.ShortName+".csv", i18n.Keys("name", "answered_at", "how_they_answered", "language", "replay_short", "podcast_short", "clips_short", "live_shows_they_were_in", "what_they_read"), func(add func(...any)) {
		for _, x := range l {
			row := []any{x.Name, when(x.AnsweredAt), i18n.T(lang, ways[x.Way]), x.Lang}
			for _, u := range []string{"replay", "podcast", "clips"} {
				at, gone := x.Withdrawn[u]
				s := i18n.T(lang, "no")
				switch {
				case !slices.Contains(x.Asked, u) || x.AnsweredAt == nil:
					s = i18n.T(lang, "not_asked")
				case gone:
					s = i18n.T(lang, "withdrawn_on", "date", when(&at))
				case slices.Contains(x.Agreed, u):
					s = i18n.T(lang, "yes")
				}
				row = append(row, s)
			}
			var shows []string
			for _, y := range x.Shows {
				shows = append(shows, when(&y.StartedAt))
			}
			add(append(row, strings.Join(shows, "; "), x.Text)...)
		}
	})
}

// saidIn is for the pages that publish a recording.
func saidIn(c *Ctx) error {
	if !core.CanStation(c.User, c.Station.ID, "podcasts") && !core.CanStation(c.User, c.Station.ID, "streamers") {
		return errDenied
	}
	ids := []uint{}
	for _, s := range strings.Split(c.Q("shows"), ",") {
		if n, err := strconv.ParseUint(s, 10, 32); err == nil && len(ids) < 200 {
			ids = append(ids, uint(n))
		}
	}
	if c.Station.Consent.Since == nil || len(ids) == 0 {
		return c.JSON(map[uint][]core.Said{})
	}
	return c.JSON(c.App.GuestsIn(c.Station.ID, ids))
}

type aloud struct {
	Name    string          `json:"name"`
	Show    uint            `json:"show"`
	Answers map[string]bool `json:"answers"`
}

func (c *Ctx) aloud() (in aloud, err error) {
	if err := c.Bind(&in); err != nil {
		return in, err
	}
	if in.Name = clip(in.Name, 80); in.Name == "" {
		return in, bad("write_the_name_of_the_guest")
	}
	return in, nil
}

// addConsent is for who was in the studio in person, and never opened a page.
func addConsent(c *Ctx) error {
	if c.Station.Consent.Since == nil {
		return bad("first_turn_on_the_questions")
	}
	in, err := c.aloud()
	if err != nil {
		return err
	}
	g := model.GuestConsent{StationID: c.Station.ID, CreatedAt: time.Now(), Name: in.Name, Way: "voice", Withdrawn: map[string]time.Time{}, Sessions: []uint{}}
	if in.Show != 0 {
		if err := c.DB.Select("id").Where("station_id = ?", c.Station.ID).First(&model.LiveSession{}, in.Show).Error; err != nil {
			return err
		}
		g.Sessions = []uint{in.Show}
	}
	if err := core.SaidAloud(c.Station, &g, c.Lang(), in.Answers); err != nil {
		return err
	}
	if err := c.DB.Create(&g).Error; err != nil {
		return err
	}
	c.Audit("create", "answer_of_a_guest", g.ID, "#"+itoa(g.ID), nil) // no names here: who asks to be forgotten is
	return c.JSON(g)
}

func (s *Server) writeConsent(c *Ctx) error {
	g, err := own[model.GuestConsent](c)
	if err != nil {
		return err
	}
	in, err := c.aloud()
	if err != nil {
		return err
	}
	if g.Name = in.Name; in.Answers != nil {
		if err := core.SaidAloud(c.Station, g, c.Lang(), in.Answers); err != nil {
			return err
		}
	}
	if err := c.DB.Model(g).Select("Name", "AnsweredAt", "Lang", "Text", "Asked", "Agreed").Updates(g).Error; err != nil {
		return err
	}
	s.rooms.answered(core.SaidBy(g))
	c.Audit("edit", "answer_of_a_guest", g.ID, "#"+itoa(g.ID), nil)
	return c.JSON(g)
}

func (s *Server) withdrawConsent(c *Ctx) error {
	g, err := own[model.GuestConsent](c)
	if err != nil {
		return err
	}
	var in struct{ Use string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	gone, err := c.App.Withdraw(g, in.Use)
	if err != nil {
		return err
	}
	s.rooms.answered(core.SaidBy(g))
	c.Audit("edit", "answer_of_a_guest", g.ID, "#"+itoa(g.ID), map[string]any{"withdrawn": gone})
	return c.JSON(g)
}

func deleteConsent(c *Ctx) error {
	g, err := own[model.GuestConsent](c)
	if err != nil {
		return err
	}
	if err := c.DB.Delete(g).Error; err != nil {
		return err
	}
	c.Audit("delete", "answer_of_a_guest", g.ID, "#"+itoa(g.ID), nil)
	return c.OK()
}
