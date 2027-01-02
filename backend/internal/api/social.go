package api

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Publishing on YouTube, Telegram and Mastodon together. Who manages the integrations connects the accounts; who takes care of shows and
// podcasts writes the posts and says yes to them.

func (s *Server) socialRoutes() {
	const accounts, posts = station + "/social", station + "/posts"
	s.handle("GET", accounts, "station:podcasts", "where_the_station_publishes", listSocial)
	s.handle("POST", accounts, "station:webhooks", "connect_telegram_or_mastodon", addSocial)
	s.handle("PUT", accounts+"/{id}", "station:webhooks", "change_an_account_where_the_station_publishes", changeSocial)
	s.handle("POST", accounts+"/{id}/check", "station:webhooks", "ask_an_account_whether_it_works", checkSocial)
	s.handle("DELETE", accounts+"/{id}", "station:webhooks", "forget_an_account_where_the_station_publishes", dropSocial)
	s.handle("POST", station+"/social-google", "station:webhooks", "a_code_to_connect_a_channel_of_youtube", s.linkGoogle)
	s.handle("POST", station+"/social-google/{key}", "station:webhooks", "has_the_code_been_written", googleLinked)

	s.handle("GET", posts, "station:podcasts", "the_posts", listPosts)
	s.handle("POST", posts, "station:podcasts", "prepare_a_post", draftPost)
	one := func(method, sub, summary string, fn func(*Ctx, *model.Post) error) {
		s.handle(method, posts+"/{id}"+sub, "station:podcasts", summary, func(c *Ctx) error {
			var p model.Post
			if err := c.DB.Preload("Parts").Where("station_id = ?", c.Station.ID).First(&p, c.ID("id")).Error; err != nil {
				return err
			}
			slices.SortFunc(p.Parts, func(x, y model.PostPart) int { return cmp.Compare(x.ID, y.ID) })
			return fn(c, &p)
		})
	}
	one("GET", "", i18n.Note("a_post"), showPost)
	one("PUT", "", i18n.Note("change_a_post_that_has_not_left"), changePost)
	one("DELETE", "", i18n.Note("delete_a_post_from_the_list"), deletePost)
	one("POST", "/yes", i18n.Note("say_yes_to_a_post"), approvePost)
	one("POST", "/stop", i18n.Note("stop_what_has_not_left_yet"), stopPost)
	one("POST", "/words", i18n.Note("write_the_words_of_a_post_again"), againWords)
	one("POST", "/parts/{part}/again", i18n.Note("try_to_send_a_part_again"), againPart)
}

// ---------------------------------------------------------------- accounts

func listSocial(c *Ctx) error {
	l, err := c.App.SocialAccounts(c.Station.ID)
	if err != nil {
		return err
	}
	if l == nil {
		l = []model.SocialAccount{}
	}
	return c.JSON(l)
}

type accountIn struct{ Kind, Place, Token, Visibility string }

func addSocial(c *Ctx) error {
	var in accountIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Kind != "telegram" && in.Kind != "mastodon" {
		return bad("invalid_data")
	}
	var n int64
	if c.DB.Model(&model.SocialAccount{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= 20 {
		return bad("too_many_accounts")
	}
	m := &model.SocialAccount{StationID: c.Station.ID, Kind: in.Kind, Place: in.Place, Token: in.Token, Visibility: in.Visibility, CreatedAt: time.Now()}
	return keepSocial(c, m, "create")
}

// keepSocial asks the place first: an account that does not work is not saved.
func keepSocial(c *Ctx, m *model.SocialAccount, op string) error {
	if err := c.App.CheckSocial(c.R.Context(), m); err != nil {
		return err
	}
	var n int64
	if c.DB.Model(&model.SocialAccount{}).Where("station_id = ? AND kind = ? AND place = ? AND name = ? AND id <> ?", c.Station.ID, m.Kind, m.Place, m.Name, m.ID).Count(&n); n > 0 {
		return bad("this_account_is_already_here")
	}
	if err := c.App.SaveSocial(m); err != nil {
		return err
	}
	c.Audit(op, "account", m.ID, core.PlatformNames[m.Kind]+", "+m.Name, nil)
	return c.JSON(m)
}

func changeSocial(c *Ctx) error {
	m, err := own[model.SocialAccount](c)
	if err != nil {
		return err
	}
	var in accountIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	m.Visibility = in.Visibility
	if m.Kind != "youtube" && strings.TrimSpace(in.Token) != "" {
		m.Token = in.Token
	}
	return keepSocial(c, m, "update")
}

func checkSocial(c *Ctx) error {
	m, err := own[model.SocialAccount](c)
	if err != nil {
		return err
	}
	return keepSocial(c, m, "update")
}

func dropSocial(c *Ctx) error {
	m, err := own[model.SocialAccount](c)
	if err != nil {
		return err
	}
	if err := c.App.DropSocial(m); err != nil {
		return err
	}
	c.Audit("delete", "account", m.ID, core.PlatformNames[m.Kind]+", "+m.Name, nil)
	return c.OK()
}

func (s *Server) linkGoogle(c *Ctx) error {
	var in struct {
		ID      string `json:"client_id"`
		Secret  string `json:"client_secret"`
		Account uint   `json:"account"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("google:"+itoa(c.Station.ID), 10, 10*time.Minute) {
		return errSlow
	}
	if in.Account > 0 && in.ID == "" { // again, with the same project
		m, err := c.App.SocialAccount(c.Station.ID, in.Account)
		if err != nil {
			return err
		}
		in.ID, in.Secret = m.ClientID, m.Secret
	}
	g, err := c.App.LinkGoogle(c.R.Context(), c.Station.ID, in.Account, in.ID, in.Secret)
	if err != nil {
		return err
	}
	return c.JSON(g)
}

func googleLinked(c *Ctx) error {
	m, err := c.App.GoogleLinked(c.R.Context(), c.Station.ID, c.R.PathValue("key"))
	if err != nil {
		return err
	}
	if m != nil {
		c.Audit("create", "account", m.ID, core.PlatformNames[m.Kind]+", "+m.Name, nil)
	}
	return c.JSON(map[string]any{"account": m})
}

// ---------------------------------------------------------------- posts

func listPosts(c *Ctx) error {
	out := []model.Post{}
	if err := c.DB.Preload("Parts").Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(c.QInt("limit", 60, 300)).Find(&out).Error; err != nil {
		return err
	}
	return c.JSON(out)
}

// postView is a post with what whoever writes it has to know.
type postView struct {
	*model.Post
	Subject *core.Subject       `json:"subject"`
	Doubts  []string            `json:"doubts"`
	Ways    map[uint][]string   `json:"ways"`   // of each account
	Limits  map[uint]placeLimit `json:"limits"` // the same
	Gone    string              `json:"gone"`   // why it cannot leave any more
}

type placeLimit struct {
	model.SocialLimits
	Error string `json:"error"`
}

func viewPost(c *Ctx, p *model.Post) error {
	v := postView{Post: p, Doubts: []string{}, Ways: map[uint][]string{}, Limits: map[uint]placeLimit{}}
	s, err := c.App.Subject(c.Station.ID, p.About, p.Lang)
	if err != nil {
		v.Gone = i18n.T(c.Lang(), "what_it_was_about_is_not_there_any_more")
		return c.JSON(v)
	}
	if err := c.App.FillPost(p, s); err != nil {
		return err
	}
	v.Subject, v.Doubts = s, s.Doubts(p)
	l, err := c.App.SocialAccounts(c.Station.ID)
	if err != nil {
		return err
	}
	for i := range l {
		v.Ways[l[i].ID], v.Limits[l[i].ID] = s.Ways(&l[i]), placeLimit{l[i].Limits, l[i].Error}
	}
	return c.JSON(v)
}

func showPost(c *Ctx, p *model.Post) error { return viewPost(c, p) }

func draftPost(c *Ctx) error {
	var in struct{ About string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	p, err := c.App.DraftPost(c.Station.ID, in.About, c.Lang(), c.User.Name)
	if err != nil {
		return err
	}
	return viewPost(c, p)
}

type postIn struct {
	At    *time.Time
	Shape string
	Parts []struct {
		ID                            uint
		On                            bool
		Title, Text, Visibility, With string
	}
}

// writePost takes what was written. Here a text may still be too long: it is the yes that looks at it.
func writePost(c *Ctx, p *model.Post, in *postIn) error {
	if p.State != model.PostDraft {
		return bad("first_stop_it")
	}
	if in.At != nil && in.At.After(time.Now().AddDate(1, 0, 0)) {
		return bad("choose_a_day_within_a_year")
	}
	if _, ok := video.PosterSizes[in.Shape]; !ok {
		in.Shape = p.Shape
	}
	p.At, p.Shape = in.At, in.Shape
	return c.DB.Transaction(func(tx *gorm.DB) error {
		q := tx.Model(p).Where("state = ?", model.PostDraft).Select("At", "Shape").Updates(p)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 { // somebody said yes a moment ago
			return bad("first_stop_it")
		}
		for _, w := range in.Parts {
			i := slices.IndexFunc(p.Parts, func(x model.PostPart) bool { return x.ID == w.ID })
			if i < 0 {
				continue
			}
			x := &p.Parts[i]
			x.On, x.Title, x.Text, x.Visibility, x.With = w.On, core.Clip(core.OneLine(w.Title), 1000), core.Clip(core.Clean(w.Text), 20000), core.Clip(w.Visibility, 20), core.Clip(w.With, 20)
			if err := tx.Model(x).Select("On", "Title", "Text", "Visibility", "With").Updates(x).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func changePost(c *Ctx, p *model.Post) error {
	var in postIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := writePost(c, p, &in); err != nil {
		return err
	}
	return viewPost(c, p)
}

func approvePost(c *Ctx, p *model.Post) error {
	var in struct {
		postIn
		Sure []string `json:"sure"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.Parts) > 0 { // the yes is to the words that were on the page
		if err := writePost(c, p, &in.postIn); err != nil {
			return err
		}
	}
	if err := c.App.ApprovePost(p, c.User.Name, in.Sure); err != nil {
		return err
	}
	where := []string{}
	for _, x := range p.Parts {
		if x.On {
			where = append(where, core.PlatformNames[x.Kind]+" "+x.Name)
		}
	}
	c.Audit("create", "post", p.ID, p.Title, map[string]any{"places": strings.Join(where, ", ")})
	return c.OK()
}

func stopPost(c *Ctx, p *model.Post) error {
	if p.State != model.PostReady {
		return bad("there_is_nothing_to_stop")
	}
	if err := c.App.StopPost(p); err != nil {
		return err
	}
	c.Audit("delete", "post", p.ID, p.Title, nil)
	return viewPost(c, p)
}

// againWords throws away what was written in a place, or in all of them, and proposes it again.
func againWords(c *Ctx, p *model.Post) error {
	if p.State != model.PostDraft {
		return bad("first_stop_it")
	}
	var in struct{ Part uint }
	if err := c.Bind(&in); err != nil {
		return err
	}
	s, err := c.App.Subject(c.Station.ID, p.About, p.Lang)
	if err != nil {
		return err
	}
	for i := range p.Parts {
		x := &p.Parts[i]
		if in.Part != 0 && in.Part != x.ID {
			continue
		}
		a, err := c.App.SocialAccount(c.Station.ID, x.AccountID)
		if err != nil {
			continue
		}
		x.Title, x.Text = s.Words(a, p.Lang)
		if err := c.DB.Model(x).Select("Title", "Text").Updates(x).Error; err != nil {
			return err
		}
	}
	return viewPost(c, p)
}

func againPart(c *Ctx, p *model.Post) error {
	id := c.ID("part")
	i := slices.IndexFunc(p.Parts, func(x model.PostPart) bool { return x.ID == id })
	if i < 0 {
		return errNotFound
	}
	if err := c.App.AgainPart(p, &p.Parts[i]); err != nil {
		return err
	}
	c.Audit("update", "post", p.ID, p.Title, map[string]any{"places": core.PlatformNames[p.Parts[i].Kind] + " " + p.Parts[i].Name})
	return c.OK()
}

func deletePost(c *Ctx, p *model.Post) error {
	if err := c.App.DeletePost(p); err != nil {
		return err
	}
	c.Audit("delete", "post", p.ID, p.Title, nil)
	return c.OK()
}
