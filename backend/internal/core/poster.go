package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"log/slog"
	"mime/multipart"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/video"
)

// Before each show OpenRegia draws a poster and hands it to the integrations that want to know.

// ShowSoon is the show that is about to start.
type ShowSoon struct {
	ID     uint      `json:"id"`
	Name   string    `json:"name"`
	Hosts  []string  `json:"hosts"`
	Starts time.Time `json:"starts"`
	When   string    `json:"-"` // as people read it
	URL    string    `json:"url"`
	Poster string    `json:"poster"` // where the picture is

	picture []byte
}

// Text is what gets written under the poster.
func (s *ShowSoon) Text() string {
	out := []string{s.Name, s.When}
	if len(s.Hosts) > 0 {
		out = append(out, strings.Join(s.Hosts, ", "))
	}
	return strings.Join(append(out, s.URL), "\n")
}

// posters keeps the pictures already drawn: the page of a show asks for them again and again.
type posters struct {
	sync.Mutex
	done map[string][]byte
}

const usualNotice = 30 // minutes before the start

// Notice is how long before the start a show is announced. Zero means never.
func Notice(sh *model.Show) time.Duration {
	switch {
	case sh.Announce < 0:
		return 0
	case sh.Announce == 0:
		return usualNotice * time.Minute
	}
	return time.Duration(sh.Announce) * time.Minute
}

// nextStart is the first start of a show after a moment, within a week.
func (a *App) nextStart(sh *model.Show, now time.Time) (time.Time, bool) {
	for _, s := range schedule.Between(a.ShowTimes(sh), now, now.AddDate(0, 0, 7)) {
		if !s.Point && s.Start.After(now) {
			return s.Start, true
		}
	}
	return time.Time{}, false
}

// WhenItIs writes a moment of the coming days as people say it: "Today, 9:00 PM", "Friday, 9:00 PM".
func WhenItIs(lang string, t, now time.Time) string {
	day := func(x time.Time) int {
		return int(time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	word := i18n.Note(weekdays[t.Weekday()])
	switch day(t) - day(now) {
	case 0:
		word = i18n.Note("today")
	case 1:
		word = i18n.Note("tomorrow")
	}
	w := []rune(i18n.Show(lang, word))
	return strings.ToUpper(string(w[:1])) + string(w[1:]) + ", " + i18n.Show(lang, i18n.Clock(t))
}

// ShowPoster draws the poster of a show, for its next start.
func (a *App) ShowPoster(sh *model.Show, shape, lang string) ([]byte, error) {
	size, ok := video.PosterSizes[shape]
	if !ok {
		size = video.PosterSizes["square"]
	}
	e := a.Engine(sh.StationID)
	st := e.Station()
	now := time.Now().In(e.loc())
	when := st.Name
	if t, ok := a.nextStart(sh, now); ok {
		when = WhenItIs(lang, t, now)
	}
	key := fmt.Sprint(sh.ID, size, when, sh.Name, sh.Hosts, sh.ArtAt, st.Name, st.Branding.Accent, a.address(&st))
	a.posters.Lock()
	defer a.posters.Unlock()
	if b, ok := a.posters.done[key]; ok {
		return b, nil
	}
	p := video.Poster{Name: sh.Name, Hosts: strings.Join(sh.Hosts, ", "), Station: st.Name, Address: a.address(&st), Accent: hexToColor(st.Branding.Accent), Picture: openImage(a.ShowArt(sh.ID)), When: when}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, p.Draw(size), &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	if a.posters.done == nil || len(a.posters.done) > 60 {
		a.posters.done = map[string][]byte{}
	}
	a.posters.done[key] = b.Bytes()
	return b.Bytes(), nil
}

func (a *App) showSoon(sh *model.Show, starts time.Time) (*ShowSoon, error) {
	e := a.Engine(sh.StationID)
	st := e.Station()
	lang := a.Settings().Locale
	pic, err := a.ShowPoster(sh, "square", lang)
	if err != nil {
		return nil, err
	}
	s := &ShowSoon{ID: sh.ID, Name: sh.Name, Hosts: sh.Hosts, Starts: starts, When: WhenItIs(lang, starts, time.Now().In(e.loc())), URL: a.URL("/" + st.ShortName), picture: pic,
		Poster: a.URL("/api/public/" + st.ShortName + "/shows/" + utoa(sh.ID) + "/poster.jpg")}
	if sh.IsEnabled && st.EnablePublicPage {
		s.URL = a.URL("/" + st.ShortName + "/show/" + utoa(sh.ID))
	}
	return s, nil
}

// announceShows runs every minute. Every start is announced once.
func (a *App) announceShows() {
	for _, id := range a.stationIDs() {
		e := a.Engine(id)
		var hooks int64
		if a.DB.Model(&model.Webhook{}).Where("station_id = ? AND is_enabled AND triggers @> ?", id, `["show_soon"]`).Count(&hooks); hooks == 0 || !e.Running() {
			continue
		}
		now := time.Now().In(e.loc())
		var list []model.Show
		a.DB.Where("station_id = ? AND is_enabled AND announce >= 0", id).Find(&list)
		for _, sh := range list {
			t, ok := a.nextStart(&sh, now)
			if !ok || t.Sub(now) > Notice(&sh) || sh.AnnouncedFor != nil && t.Sub(*sh.AnnouncedFor).Abs() < 30*time.Minute {
				continue
			}
			if r := a.DB.Model(&model.Show{}).Where("id = ? AND announced_for IS NOT DISTINCT FROM ?", sh.ID, sh.AnnouncedFor).Update("announced_for", t); r.Error != nil || r.RowsAffected == 0 {
				continue
			}
			s, err := a.showSoon(&sh, t)
			if err != nil {
				slog.Error("poster not drawn", "show", sh.ID, "err", err)
				continue
			}
			np := *e.NowPlaying()
			np.Show = s
			a.Fire(id, "show_soon", &np)
		}
	}
}

// form packs a picture with some fields, the way Telegram, Discord and Mastodon take it.
func form(name string, picture []byte, fields map[string]string) (*bytes.Buffer, string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, "", err
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="`+name+`"; filename="poster.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	p, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := p.Write(picture); err != nil {
		return nil, "", err
	}
	return &b, w.FormDataContentType(), w.Close()
}

func (np *NowPlaying) picture() []byte {
	if np.Show == nil {
		return nil
	}
	return np.Show.picture
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
