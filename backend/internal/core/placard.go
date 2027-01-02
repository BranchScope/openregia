package core

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/jpeg"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// A poster for everything the station has to announce. Nobody has to make them: what they say comes from the show, the episode or the
// event, and what they look like from the page of the station. What is corrected by hand is kept apart, and only that.

// PosterKinds are what a poster can be about. In an address it is "episode-12".
var PosterKinds = []string{"show", "episode", "event", "guest"}

// PosterSays is everything about a poster that can be corrected.
type PosterSays struct {
	Title string `json:"title"`
	Line  string `json:"line"`
	When  string `json:"when"`
	Style string `json:"style"`
	Logo  bool   `json:"logo"`
}

// Placard is a poster before it is drawn.
type Placard struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
	PosterSays
	Usual    PosterSays    `json:"usual"` // what it says by itself
	Own      *model.Poster `json:"own"`   // what was corrected
	Starts   *time.Time    `json:"starts"`
	URL      string        `json:"url"` // where it takes who sees it
	Caption  string        `json:"caption"`
	Photo    bool          `json:"photo"` // without one it is drawn
	Version  string        `json:"version"`
	Canceled bool          `json:"canceled"`

	station model.Station
	picture string // the file
	address string
	about   string // the text that goes with it: of the show, of the episode
	when    string // like When, with the date: see Subject
	episode *model.Episode
}

func (a *App) PosterArt(id uint) string { return a.Path("art", "poster", utoa(id)+".jpg") }

// PosterKey splits "episode-12".
func PosterKey(key string) (kind string, id uint, ok bool) {
	kind, n, _ := strings.Cut(key, "-")
	x, err := strconv.ParseUint(n, 10, 32)
	return kind, uint(x), err == nil && x > 0 && slices.Contains(PosterKinds, kind)
}

// theDay writes a day with its date: a poster is seen days after it was made, and "tomorrow" would be wrong by then.
func theDay(lang string, t time.Time) string {
	w := []rune(i18n.T(lang, "weekday_and_day", "weekday", i18n.Note(weekdays[t.Weekday()]), "day", i18n.T(lang, dayNames[t.Month()-1], "day", t.Day())))
	return i18n.T(lang, "day_at_time", "day", strings.ToUpper(string(w[:1]))+string(w[1:]), "time", i18n.Clock(t))
}

// posterRows are what was corrected, by key, and the usual look.
func (a *App) posterRows(station uint, kind string, ref uint) map[string]*model.Poster {
	q := a.DB.Where("station_id = ?", station)
	switch {
	case kind == "guest":
		q = q.Where("kind = 'usual' OR kind = 'guest' AND id = ?", ref)
	case kind != "":
		q = q.Where("kind = 'usual' OR kind = ? AND ref_id = ?", kind, ref)
	}
	var rows []model.Poster
	q.Order("id").Find(&rows)
	m := map[string]*model.Poster{}
	for i, r := range rows {
		id := r.RefID
		if r.Kind == "guest" {
			id = r.ID
		}
		m[r.Kind+"-"+utoa(id)] = &rows[i]
	}
	return m
}

// finish puts together what a poster says by itself and what was corrected.
func (a *App) finish(p *Placard, st *model.Station, rows map[string]*model.Poster, lang string) *Placard {
	p.station, p.address, p.Own = *st, a.address(st), rows[p.Key]
	p.Usual.Style, p.Usual.Logo = video.PosterStyles[0], p.Kind != "show" && st.Branding.Logo != ""
	if u := rows["usual-0"]; u != nil {
		p.Usual.Style = cmp.Or(u.Style, p.Usual.Style)
		if u.Logo != nil {
			p.Usual.Logo = *u.Logo
		}
	}
	p.PosterSays = p.Usual
	if o := p.Own; o != nil {
		p.Title, p.Line, p.When, p.Style = cmp.Or(o.Title, p.Title), cmp.Or(o.Line, p.Line), cmp.Or(o.When, p.When), cmp.Or(o.Style, p.Style)
		if o.Logo != nil {
			p.Logo = *o.Logo
		}
		if o.ArtAt > 0 {
			p.picture, p.Version = a.PosterArt(o.ID), strconv.FormatInt(o.ArtAt, 10)
		}
	}
	p.Photo = p.picture != ""
	p.Logo = p.Logo && st.Branding.Logo != ""
	if p.URL == "" && st.EnablePublicPage {
		p.URL = a.URL("/" + st.ShortName)
	}
	p.Version = HashToken(fmt.Sprint(p.PosterSays, p.Version, lang, st.Name, st.Branding.Accent, st.Branding.Logo, p.address))[:12]
	lines := []string{}
	for _, l := range []string{p.Title, p.When, p.Line, p.URL} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	p.Caption = strings.Join(lines, "\n")
	return p
}

// withArt is the picture of a thing, when it has one.
func (p *Placard) withArt(at int64, file string) bool {
	if at > 0 {
		p.picture, p.Version = file, fmt.Sprint(p.Kind, at)
	}
	return at > 0
}

func (a *App) showPlacard(st *model.Station, sh *model.Show, lang string, now time.Time) *Placard {
	p := &Placard{Key: "show-" + utoa(sh.ID), Kind: "show", Usual: PosterSays{Title: sh.Name, Line: strings.Join(sh.Hosts, ", "), When: st.Name}, about: sh.Text}
	if t, ok := a.nextStart(sh, now); ok {
		p.Starts, p.Usual.When = &t, WhenItIs(lang, t, now)
	}
	if st.EnablePublicPage && sh.IsEnabled {
		p.URL = a.URL("/" + st.ShortName + "/show/" + utoa(sh.ID))
	}
	p.withArt(sh.ArtAt, a.ShowArt(sh.ID))
	return p
}

func (a *App) episodePlacard(st *model.Station, e *model.Episode, lang string, now time.Time) *Placard {
	p := &Placard{Key: "episode-" + utoa(e.ID), Kind: "episode", Usual: PosterSays{Title: e.Title, Line: e.Podcast.Title, When: i18n.T(lang, "new_episode")}, about: e.Description, episode: e}
	if e.PublishAt != nil && e.PublishAt.After(now) {
		p.Starts, p.Usual.When = e.PublishAt, theDay(lang, e.PublishAt.In(now.Location()))
	}
	if st.EnablePublicPage && e.Podcast.IsEnabled {
		p.URL = a.URL("/" + st.ShortName + "/podcast/" + utoa(e.PodcastID))
	}
	_ = p.withArt(e.ArtAt, a.Path("art", "episode", utoa(e.ID)+".jpg")) || p.withArt(e.Podcast.ArtAt, a.Path("art", "podcast", utoa(e.PodcastID)+".jpg"))
	return p
}

func (a *App) eventPlacard(st *model.Station, v *model.Event, lang string, now time.Time) *Placard {
	p := &Placard{Key: "event-" + utoa(v.ID), Kind: "event", Starts: &v.StartsAt, Canceled: v.Canceled, about: v.Text,
		Usual: PosterSays{Title: v.Title, Line: v.Place, When: theDay(lang, v.StartsAt.In(now.Location()))}}
	if v.Canceled {
		p.Usual.When = i18n.T(lang, "canceled_when", "when", p.Usual.When)
	}
	if st.EnablePublicPage && v.IsEnabled {
		p.URL = a.URL("/" + st.ShortName + "/event/" + utoa(v.ID))
	}
	p.withArt(v.ArtAt, a.EventArt(v.ID))
	return p
}

// guestPlacard is about somebody who will be in a show: the day is that of its next start.
func (a *App) guestPlacard(st *model.Station, g *model.Poster, sh *model.Show, lang string, now time.Time) *Placard {
	p := &Placard{Kind: "guest"}
	p.Usual.When = st.Name
	if sh != nil {
		p = a.showPlacard(st, sh, lang, now)
		p.Kind, p.Usual.Line, p.about = "guest", i18n.T(lang, "guest_on_show", "show", sh.Name), ""
		p.picture = "" // the face of who hosts is not that of the guest
	}
	p.Key, p.Usual.Title = "guest-"+utoa(g.ID), g.Title
	return p
}

// Placard works out one poster. Who asks has already been let into the station.
func (a *App) Placard(station uint, key, lang string) (*Placard, error) {
	kind, id, ok := PosterKey(key)
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	e := a.Engine(station)
	st, now, rows := e.Station(), time.Now().In(e.Loc()), a.posterRows(station, kind, id)
	var p *Placard
	switch kind {
	case "show":
		var sh model.Show
		if err := a.DB.Where("station_id = ?", station).First(&sh, id).Error; err != nil {
			return nil, err
		}
		p = a.showPlacard(&st, &sh, lang, now)
	case "episode":
		var v model.Episode
		if err := a.DB.Preload("Podcast").Where("podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", station).First(&v, id).Error; err != nil {
			return nil, err
		}
		p = a.episodePlacard(&st, &v, lang, now)
	case "event":
		var v model.Event
		if err := a.DB.Where("station_id = ?", station).First(&v, id).Error; err != nil {
			return nil, err
		}
		p = a.eventPlacard(&st, &v, lang, now)
	case "guest":
		g := rows[key]
		if g == nil {
			return nil, gorm.ErrRecordNotFound
		}
		var sh *model.Show
		if g.ShowID != nil {
			sh = new(model.Show)
			if a.DB.Where("station_id = ?", station).Limit(1).Find(sh, *g.ShowID).RowsAffected == 0 {
				sh = nil
			}
		}
		p = a.guestPlacard(&st, g, sh, lang, now)
	}
	return a.finish(p, &st, rows, lang), nil
}

// Placards are the posters worth showing today: what has yet to come, and the last episodes.
func (a *App) Placards(station uint, lang string) ([]*Placard, error) {
	e := a.Engine(station)
	st, now, rows := e.Station(), time.Now().In(e.Loc()), a.posterRows(station, "", 0)
	var shows []model.Show
	var events []model.Event
	var eps []model.Episode
	if err := a.DB.Where("station_id = ? AND is_enabled", station).Order("name, id").Limit(200).Find(&shows).Error; err != nil {
		return nil, err
	}
	a.DB.Where("station_id = ? AND is_enabled AND ends_at > ?", station, now).Order("starts_at, id").Limit(50).Find(&events)
	a.DB.Preload("Podcast").Where("podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", station).Order("coalesce(publish_at, created_at) DESC, id DESC").Limit(24).Find(&eps)
	out := []*Placard{}
	add := func(p *Placard) { out = append(out, a.finish(p, &st, rows, lang)) }
	byID := map[uint]*model.Show{}
	for i := range shows {
		byID[shows[i].ID] = &shows[i]
	}
	guests := []*model.Poster{}
	for _, r := range rows {
		if r.Kind == "guest" {
			guests = append(guests, r)
		}
	}
	slices.SortFunc(guests, func(x, y *model.Poster) int { return cmp.Compare(y.ID, x.ID) })
	for _, g := range guests[:min(len(guests), 60)] {
		var sh *model.Show
		if g.ShowID != nil {
			sh = byID[*g.ShowID]
		}
		add(a.guestPlacard(&st, g, sh, lang, now))
	}
	for i := range events {
		add(a.eventPlacard(&st, &events[i], lang, now))
	}
	for i := range eps {
		add(a.episodePlacard(&st, &eps[i], lang, now))
	}
	for i := range shows {
		add(a.showPlacard(&st, &shows[i], lang, now))
	}
	return out, nil
}

// DrawPlacard draws a poster, or gives back the one it has just drawn. A small one is for a list.
func (a *App) DrawPlacard(p *Placard, shape string, small bool) ([]byte, error) {
	size, ok := video.PosterSizes[shape]
	if !ok {
		size = video.PosterSizes["square"]
	}
	if small {
		size.W, size.H = size.W/2, size.H/2
	}
	key := fmt.Sprint(p.Key, size, p.Version)
	a.posters.Lock()
	defer a.posters.Unlock()
	if b, ok := a.posters.done[key]; ok {
		return b, nil
	}
	b, err := jpegOf(a.placardSized(p, size.W, size.H), 90)
	if err != nil {
		return nil, err
	}
	if a.posters.done == nil || len(a.posters.done) > 60 {
		a.posters.done = map[string][]byte{}
	}
	a.posters.done[key] = b
	return b, nil
}

func (a *App) placardSized(p *Placard, w, h int) image.Image {
	v := video.Poster{Name: p.Title, Hosts: p.Line, When: p.When, Station: p.station.Name, Address: p.address, Accent: hexToColor(p.station.Branding.Accent), Style: p.Style}
	if p.picture != "" && p.Style != "words" {
		v.Picture = openImage(p.picture)
	}
	if p.Logo {
		v.Logo = openImage(a.BrandPath(&p.station, "logo"))
	}
	return v.Draw(video.Size{W: w, H: h})
}

func jpegOf(m image.Image, quality int) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, m, &jpeg.Options{Quality: quality})
	return b.Bytes(), err
}

// SavePoster keeps what was corrected. A row that says nothing goes away.
func (a *App) SavePoster(r *model.Poster) error {
	r.Title, r.Line, r.When = short(OneLine(r.Title), 200), short(OneLine(r.Line), 200), short(OneLine(r.When), 80)
	if r.Style != "" && !slices.Contains(video.PosterStyles, r.Style) {
		return i18n.Err("unknown_look")
	}
	if r.Kind == "guest" && r.Title == "" {
		return i18n.Err("write_the_name_of_the_guest")
	}
	if r.Kind != "guest" && r.Title+r.Line+r.When+r.Style == "" && r.Logo == nil && r.ArtAt == 0 {
		if r.ID == 0 {
			return nil
		}
		return a.DB.Delete(r).Error
	}
	return a.DB.Save(r).Error
}

// DropPoster forgets the corrections of a poster, or a guest.
func (a *App) DropPoster(r *model.Poster) error {
	a.discardLocal(filepath.Clean(a.PosterArt(r.ID)))
	return a.DB.Delete(r).Error
}

// tidyPosters forgets the corrections about what is not there any more. They stay for as long as it can be put back.
func (a *App) tidyPosters() {
	var rows []model.Poster
	a.DB.Where(`updated_at < ? AND (kind = 'show' AND ref_id NOT IN (SELECT id FROM shows) OR kind = 'episode' AND ref_id NOT IN (SELECT id FROM episodes) OR kind = 'event' AND ref_id NOT IN (SELECT id FROM events))`,
		time.Now().AddDate(0, 0, -changesDays)).Limit(500).Find(&rows)
	for i := range rows {
		_ = a.DropPoster(&rows[i])
	}
}

// posterLook copies how the posters look. The rest is about the shows and the guests of the other station.
func (c *copier) posterLook() {
	var r model.Poster
	if c.check(c.db.Where("station_id = ? AND kind = 'usual'", c.from).Limit(1).Find(&r)); r.ID > 0 {
		r.ID, r.StationID = 0, c.to
		c.check(c.db.Create(&r))
	}
}

// Try makes it say something else, to see how it would look before saving.
func (p *Placard) Try(v PosterSays) {
	v.Title, v.Line, v.When = short(OneLine(v.Title), 200), short(OneLine(v.Line), 200), short(OneLine(v.When), 80)
	v.Logo = v.Logo && p.station.Branding.Logo != ""
	p.PosterSays = v
	p.Version = HashToken(fmt.Sprint(p.Version, v))[:12]
}

// File is what the poster is called when it is downloaded.
func (p *Placard) File() string { return FileName(p.Title) }

// FileName makes the name of a file out of a title.
func FileName(title string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return ' '
		}
		return r
	}, short(title, 60)))
}
