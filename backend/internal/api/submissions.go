package api

import (
	"cmp"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The mail from the artists: a public page that takes files from people nobody knows, and the place where the station hears them. The
// page never gives back a sound, not even to who sent it: it would become a place to keep files for others.

func (s *Server) submissionRoutes() {
	const base = station + "/submissions"
	s.handle("GET", base, "station:media", "what_the_artists_sent", listSubmissions)
	s.handle("PUT", base+"/settings", "station:media", "choose_how_the_artists_send_tracks", saveSubmit)
	s.handle("GET", base+"/{id}/audio", "station:media", "hear_what_an_artist_sent", submissionAudio)
	s.handle("POST", base+"/{id}/answer", "station:media", "say_yes_or_no_to_an_artist", answerSubmission)
	s.handle("PUT", base+"/{id}", "station:media", "take_no_more_tracks_from_somebody", blockSubmission)
	s.handle("DELETE", base+"/{id}", "station:media", "delete_what_an_artist_sent", func(c *Ctx) error {
		x, err := c.submission()
		if err != nil {
			return err
		}
		if _, err := c.App.DropSubmissions("id = ?", x.ID); err != nil {
			return err
		}
		c.Audit("delete", "track_of_an_artist", x.ID, x.Artist+" - "+x.Title, nil)
		c.submissionsChanged()
		return c.OK()
	})

	open := func(method, sub, summary string, fn Handler) {
		s.handle(method, "/api/public/{station}/artists"+sub, "public", summary, func(c *Ctx) error {
			if !s.limit.Allow("artists|"+c.Net(), 120, time.Minute) {
				return errSlow
			}
			c.W.Header().Set("Cache-Control", "no-store")
			if !c.Station.EnablePublicPage {
				return errNotFound
			}
			return fn(c)
		})
	}
	open("GET", "", "what_the_artists_read_before_sending", artistsPage)
	open("POST", "/file", "an_artist_uploads_a_track_in_parts", s.takeTrack)
	open("POST", "/send", "an_artist_sends_a_track", s.sendTrack)
	open("POST", "/mine", "an_artist_reads_the_answers", func(c *Ctx) error {
		var in struct{ Codes []string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		out := []theirTrack{}
		l := c.App.SubmissionsOf(c.Station.ID, in.Codes)
		for i := range l {
			x := asTheirs(&l[i])
			x.Code = in.Codes[slices.IndexFunc(in.Codes, func(s string) bool { return core.HashToken(s) == l[i].Code })]
			out = append(out, x)
		}
		return c.JSON(out)
	})
	open("POST", "/take-back", "an_artist_takes_a_track_back", func(c *Ctx) error {
		x, err := c.theirTrack()
		if err != nil {
			return err
		}
		if x.State == "yes" { // it is among the music by now: they write to the station
			return bad("the_station_has_it_write_to_them")
		}
		if x.Blocked { // otherwise they would only have to take it back to begin again
			return errNotFound
		}
		if _, err := c.App.DropSubmissions("id = ?", x.ID); err != nil {
			return err
		}
		c.submissionsChanged()
		return c.OK()
	})
}

func (c *Ctx) submissionsChanged() {
	c.App.Bus.Publish(c.Station.ID, "submissions", map[string]bool{}, false)
}

// ---------------------------------------------------------------- the station

func (c *Ctx) submission() (*model.Submission, error) {
	var x model.Submission
	if c.DB.Where("station_id = ? AND state IN ('waiting', 'yes', 'no')", c.Station.ID).First(&x, c.ID("id")).Error != nil {
		return nil, errNotFound
	}
	return &x, nil
}

func listSubmissions(c *Ctx) error {
	show := func(order string, most int, where string, args ...any) ([]model.Submission, error) {
		l := []model.Submission{}
		err := c.DB.Where("station_id = ?", c.Station.ID).Where(where, args...).Order(order).Limit(most).Find(&l).Error
		for i := range l {
			l[i].There = c.App.SubmissionFile(&l[i], true) != ""
		}
		return l, err
	}
	waiting, err := show("sent_at, id", core.SubmitWaiting, "state = 'waiting'") // who sent first is heard first
	if err != nil {
		return err
	}
	answered, err := show("answered_at DESC, id DESC", 100, "state IN ('yes', 'no')")
	if err != nil {
		return err
	}
	usual := map[string]string{}
	for _, l := range i18n.Languages() {
		usual[l] = core.UsualSubmitTerms(l, c.Station.Name)
	}
	k := c.Station.Submit
	k.MostMB = cmp.Or(k.MostMB, core.SubmitMB)
	return c.JSON(map[string]any{"settings": k, "usual": usual, "url": c.App.URL("/" + c.Station.ShortName + "/send-music"), "page_on": c.Station.EnablePublicPage, "mail_ready": c.App.MailReady(), "waiting": waiting, "answered": answered,
		"heard_days": int(core.SubmitHeard.Hours() / 24), "kept_days": int(core.SubmitKept.Hours() / 24), "most_mb": core.SubmitMostMB})
}

func saveSubmit(c *Ctx) error {
	in := c.Station.Submit
	in.Terms = nil // a map would keep what is not sent any more
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Playlist > 0 {
		if p, err := c.playlist(in.Playlist); err != nil || p.Source != model.SourceSongs {
			if in.Playlist != c.Station.Submit.Playlist {
				return bad("choose_a_playlist_made_of_tracks")
			}
			in.Playlist = 0 // it was deleted meanwhile: the page can be closed all the same
		}
	}
	if err := c.App.SaveSubmit(c.Station, in); err != nil {
		return err
	}
	c.Audit("update", "page_of_the_artists", c.Station.ID, "", map[string]any{"on": in.On})
	return listSubmissions(c)
}

func submissionAudio(c *Ctx) error {
	x, err := c.submission()
	if err != nil {
		return err
	}
	p := c.App.SubmissionFile(x, c.Q("whole") != "1")
	if p == "" {
		return errNotFound
	}
	f, err := os.Open(p)
	if err != nil {
		return errNotFound
	}
	defer f.Close()
	c.W.Header().Set("Content-Type", audio.Mime(p))
	c.W.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(c.W, c.R, "", x.CreatedAt, f)
	return nil
}

// answerSubmission says yes or no. Only a yes puts the track in the music.
func answerSubmission(c *Ctx) error {
	x, err := c.submission()
	if err != nil {
		return err
	}
	var in struct {
		Yes    bool
		Answer string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	was, now := *x, time.Now()
	x.State, x.Answer, x.AnsweredAt, x.AnsweredBy, x.MailedAt, x.MediaID = "no", core.Clip(strings.TrimSpace(core.Clean(in.Answer)), 1000), &now, core.Called(c.User), nil, 0
	if in.Yes {
		x.State = "yes"
	}
	cols := []string{"State", "Answer", "AnsweredAt", "AnsweredBy", "MailedAt", "MediaID"}
	r := c.DB.Model(x).Where("state = 'waiting'").Select(cols).Updates(x) // two people may answer at the same time: the first one counts
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return bad("somebody_answered_already")
	}
	if in.Yes {
		m, err := c.keepTrack(x)
		if err != nil {
			c.DB.Model(x).Select(cols).Updates(&was)
			return err
		}
		c.DB.Model(x).Update("media_id", m.ID)
		c.Audit("create", "track", m.ID, m.Path, nil)
	} else {
		c.Audit("update", "track_of_an_artist", x.ID, x.Artist+" - "+x.Title, map[string]any{"answer": "no"})
	}
	c.App.AnsweredSubmission(c.Station, x)
	c.submissionsChanged()
	return c.JSON(x)
}

func (c *Ctx) keepTrack(x *model.Submission) (*model.Media, error) {
	store, err := c.store()
	if err != nil {
		return nil, err
	}
	m, err := c.App.KeepSubmission(x, c.Station, store, c.Lang())
	if err != nil {
		return nil, err
	}
	if id := c.Station.Submit.Playlist; id > 0 {
		if p, err := c.playlist(id); err == nil && p.Source == model.SourceSongs { // it may be gone since it was chosen
			c.App.AddToPlaylist(p.ID, []uint{m.ID}, false)
			c.App.Engine(c.Station.ID).MarkDirty()
		}
	}
	return m, nil
}

// blockSubmission takes nothing more from who sent a track, or takes it again.
func blockSubmission(c *Ctx) error {
	x, err := c.submission()
	if err != nil {
		return err
	}
	var in struct{ Blocked bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	q := c.DB.Model(&model.Submission{}).Where("station_id = ? AND state IN ('waiting', 'yes', 'no')", c.Station.ID)
	if in.Blocked {
		q = q.Where("id = ?", x.ID)
	} else { // every track that keeps them out
		q = q.Where("blocked AND (ip_hash = ? OR email = ?)", x.IPHash, x.Email)
	}
	if err := q.Update("blocked", in.Blocked).Error; err != nil {
		return err
	}
	c.Audit("update", "track_of_an_artist", x.ID, x.Artist+" - "+x.Title, map[string]any{"blocked": in.Blocked})
	c.submissionsChanged()
	return c.OK()
}

// ---------------------------------------------------------------- who makes music

func artistsPage(c *Ctx) error {
	out := map[string]any{"station": c.Station.Name, "branding": publicBranding(c.Station), "on": c.Station.Submit.On}
	if c.Station.Submit.On {
		out["words"], out["terms"] = c.Station.Submit.Words, core.TermsToSubmit(c.Station, c.Lang())
		out["most_bytes"], out["most_minutes"] = core.SubmitBytes(c.Station), int(core.SubmitLongest.Minutes())
		out["by_mail"] = !c.Station.Submit.Quiet && c.App.MailReady()
		out["kept_days"], out["heard_days"] = int(core.SubmitKept.Hours()/24), int(core.SubmitHeard.Hours()/24)
	}
	return c.JSON(out)
}

// theirTrack is what who sent a track sees of it: not who answered, nor what the file turned out to be.
type theirTrack struct {
	State   string     `json:"state"`
	Problem string     `json:"problem,omitempty"`
	Title   string     `json:"title"`
	Artist  string     `json:"artist"`
	Length  float64    `json:"length"`
	SentAt  *time.Time `json:"sent_at"`
	Answer  string     `json:"answer"`
	At      *time.Time `json:"answered_at"`
	Code    string     `json:"code,omitempty"` // the one of theirs that opened it
}

func asTheirs(x *model.Submission) theirTrack {
	return theirTrack{State: x.State, Problem: x.Problem, Title: x.Title, Artist: x.Artist, Length: x.Length, SentAt: x.SentAt, Answer: x.Answer, At: x.AnsweredAt}
}

func (c *Ctx) theirTrack() (*model.Submission, error) {
	var in struct{ Code string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	l := c.App.SubmissionsOf(c.Station.ID, []string{in.Code})
	if len(l) == 0 {
		return nil, errNotFound
	}
	return &l[0], nil
}

// takeTrack receives a file in pieces. What it is called only becomes a suggestion for the title.
func (s *Server) takeTrack(c *Ctx) error {
	st, who := c.Station, c.IPHash()
	if !st.Submit.On {
		return bad("the_station_takes_no_tracks_now")
	}
	total, _ := strconv.ParseInt(c.Q("total"), 10, 64)
	if most := core.SubmitBytes(st); total <= 0 || total > most { // at every piece: the first one may have said less
		return bad("a_track_can_be_n_mb_at_most", "n", most>>20)
	}
	if offset, _ := strconv.ParseInt(c.Q("offset"), 10, 64); offset == 0 { // a file begins here
		if c.App.Blocked(st.ID, who, "") {
			return bad("this_station_takes_no_more_tracks_from_you")
		}
		if !s.limit.Allow("track|"+c.Net(), 8, time.Hour) || !s.limit.Allow("tracks|"+itoa(st.ID), 60, time.Hour) {
			return errSlow
		}
		if err := c.App.MayReceive(st, who); err != nil {
			return &Error{400, err, ""}
		}
	}
	tmp, err := receivePart(c, core.SubmitPart(st.ID, who))
	if err != nil {
		return err
	}
	if tmp == "" {
		return c.JSON(map[string]any{"done": false})
	}
	defer os.Remove(tmp)
	_, code, err := c.App.TakeSubmission(st, who, c.Lang(), tmp)
	if err != nil {
		return err
	}
	name := path.Base(strings.ReplaceAll(core.Clean(c.Q("name")), "\\", "/"))
	return c.JSON(map[string]any{"done": true, "code": code, "title": clip(strings.TrimSuffix(name, path.Ext(name)), 150)})
}

func (s *Server) sendTrack(c *Ctx) error {
	var in struct {
		core.SubmitForm
		Code string `json:"code"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !c.Station.Submit.On {
		return bad("the_station_takes_no_tracks_now")
	}
	l := c.App.SubmissionsOf(c.Station.ID, []string{in.Code})
	if len(l) == 0 || l[0].State == "bad" {
		return bad("send_the_track_again")
	}
	var err error
	if in.Email, err = normEmail(in.Email); err != nil {
		return err
	}
	if err := c.App.SendSubmission(c.Station, &l[0], &in.SubmitForm, c.Lang()); err != nil {
		return &Error{400, err, ""}
	}
	return c.JSON(asTheirs(&l[0]))
}
