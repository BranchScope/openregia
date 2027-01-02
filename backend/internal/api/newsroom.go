package api

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// castView is a newscast with what it would read the next time.
type castView struct {
	*model.Newscast
	Next    *time.Time       `json:"next"`
	News    []model.NewsItem `json:"news"` // those of the next time
	Opening string           `json:"opening_now"`
	Closing string           `json:"closing_now"`
	Taken   string           `json:"taken"`   // what a person recorded for the next time: ok, changed or nothing
	Missing int              `json:"missing"` // news that arrived after they recorded it
}

func viewCast(c *Ctx, x *model.Newscast) castView {
	v := castView{Newscast: x, News: []model.NewsItem{}}
	at := c.App.NextCast(x)
	if at.IsZero() {
		v.Opening, v.Closing = c.App.Engine(x.StationID).CastWords(c.R.Context(), x, time.Now())
		return v
	}
	v.Next, v.News = &at, c.App.CastNews(x, at)
	v.Opening, v.Closing = c.App.Engine(x.StationID).CastWords(c.R.Context(), x, at)
	if x.Take != nil && !at.After(x.Take.For) {
		if v.Taken = "changed"; c.App.TakeHolds(x, at) {
			v.Taken = "ok"
			for _, n := range v.News {
				if !slices.ContainsFunc(x.Take.News, func(r model.NewsRead) bool { return r.ID == n.ID }) {
					v.Missing++
				}
			}
		}
	}
	return v
}

var newscasts = resource[model.Newscast]{
	path: "newscasts", perm: "playlists", class: "newscast", name: func(x *model.Newscast) string { return x.Name },
	defaults: func(c *Ctx, x *model.Newscast) {
		x.IsEnabled, x.Speed, x.Most, x.Times, x.Days = true, 1, 5, []int{}, []int{}
	},
	check: func(c *Ctx, old, x *model.Newscast) error {
		if x.Name = clip(x.Name, 80); x.Name == "" {
			return bad("give_the_newscast_a_name")
		}
		slices.Sort(x.Times)
		if x.Times = slices.Compact(x.Times); len(x.Times) == 0 {
			return bad("choose_when_the_news_are_read")
		}
		if len(x.Times) > 24 {
			return bad("this_time_is_not_valid")
		}
		for _, t := range x.Times {
			if err := checkHours(x.Days, t, t); err != nil {
				return err
			}
		}
		x.Opening, x.Closing = clip(x.Opening, 300), clip(x.Closing, 300)
		for _, code := range spokenCode.FindAllString(x.Opening+" "+x.Closing, -1) {
			if !slices.Contains([]string{"{station}", "{time}", "{day}"}, code) {
				return bad("the_voice_does_not_know_code", "code", code)
			}
		}
		if _, ok := core.FindVoice(x.Voice); !ok {
			return bad("choose_a_voice")
		}
		for _, id := range []**uint{&x.IntroID, &x.BedID} {
			if *id != nil && c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&model.Media{}, **id).Error != nil {
				*id = nil
			}
		}
		x.Most, x.Speed = max(1, min(x.Most, core.MaxCast)), max(0.5, min(x.Speed, 2))
		if old == nil || !slices.Equal(old.Times, x.Times) || !slices.Equal(old.Days, x.Days) || !old.IsEnabled { // what is already over is not for today
			now := time.Now()
			x.LastAt, x.LastNote = &now, ""
		} else {
			x.LastAt, x.LastNote = old.LastAt, old.LastNote
		}
		if x.Take = nil; old != nil {
			x.Take = old.Take
		}
		return nil
	},
	after: func(c *Ctx, old, x *model.Newscast) {
		if x == nil {
			c.App.DropCast(old.ID)
			return
		}
		if !x.OnlyPeople { // ready before the first time it is needed
			go func() { _ = c.App.PrepareVoice(context.WithoutCancel(c.R.Context()), x.Voice) }()
		}
	},
}

// newsroomRoutes: who uses the Studio writes the news and reads them aloud; who looks after the schedule chooses when they are read.
func (s *Server) newsroomRoutes() {
	const base = station + "/newsroom"
	register(s, newscasts)
	s.handle("GET", base, "station:studio", "the_newsroom", func(c *Ctx) error {
		news, casts, desk := []model.NewsItem{}, []*model.Newscast{}, model.NewsDesk{}
		if err := c.DB.Where("station_id = ?", c.Station.ID).Order("position, id").Find(&news).Error; err != nil {
			return err
		}
		if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id").Find(&casts).Error; err != nil {
			return err
		}
		c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&desk)
		views := make([]castView, len(casts))
		for i, x := range casts {
			views[i] = viewCast(c, x)
		}
		return c.JSON(map[string]any{"news": news, "casts": views, "feeds": append([]string{}, desk.Feeds...)})
	})
	s.handle("POST", base+"/news", "station:studio", "write_a_news", func(c *Ctx) error {
		x := model.NewsItem{StationID: c.Station.ID, ByName: core.Called(c.User), CreatedAt: time.Now()}
		var n int64
		if c.DB.Model(&x).Where("station_id = ? AND (expires_at IS NULL OR expires_at > ?)", c.Station.ID, time.Now()).Count(&n); n >= core.MaxNews {
			return bad("the_newsroom_is_full")
		}
		if err := readNews(c, &x); err != nil {
			return err
		}
		c.DB.Model(&x).Where("station_id = ?", c.Station.ID).Select("coalesce(min(position), 0) - 1").Scan(&x.Position) // the newest is read first
		if err := c.DB.Create(&x).Error; err != nil {
			return err
		}
		c.Audit("create", "news_item", x.ID, clip(x.Text, 60), nil)
		return s.newsroomChanged(c, x)
	})
	s.handle("PUT", base+"/news/{id}", "station:studio", "edit_a_news", func(c *Ctx) error {
		x, err := own[model.NewsItem](c)
		if err != nil {
			return err
		}
		if err := readNews(c, x); err != nil {
			return err
		}
		if err := c.DB.Save(x).Error; err != nil {
			return err
		}
		c.Audit("update", "news_item", x.ID, clip(x.Text, 60), nil)
		return s.newsroomChanged(c, *x)
	})
	s.handle("DELETE", base+"/news/{id}", "station:studio", "delete_a_news", func(c *Ctx) error {
		x, err := own[model.NewsItem](c)
		if err != nil {
			return err
		}
		if err := c.DB.Delete(x).Error; err != nil {
			return err
		}
		c.Audit("delete", "news_item", x.ID, clip(x.Text, 60), nil)
		return s.newsroomChanged(c, nil)
	})
	s.handle("PUT", base+"/order", "station:studio", "put_the_news_in_order", func(c *Ctx) error {
		var in struct {
			IDs []uint `json:"ids"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		for i, id := range in.IDs[:min(len(in.IDs), core.MaxNews*2)] {
			if err := c.DB.Model(&model.NewsItem{}).Where("station_id = ? AND id = ?", c.Station.ID, id).UpdateColumn("position", i).Error; err != nil {
				return err
			}
		}
		return s.newsroomChanged(c, nil)
	})
	s.handle("GET", base+"/outside", "station:studio", "headlines_of_other_sites", func(c *Ctx) error {
		if !s.limit.Allow("outside:"+c.Net(), 30, time.Minute) {
			return errSlow
		}
		ctx, cancel := context.WithTimeout(c.R.Context(), 12*time.Second)
		defer cancel()
		return c.JSON(c.App.NewsOutside(ctx, c.Station.ID))
	})
	s.handle("POST", base+"/outside/{key}/refuse", "station:studio", "a_headline_nobody_wants", func(c *Ctx) error {
		return s.changeDesk(c, func(d *model.NewsDesk) error {
			if d.Refused = append(d.Refused, clip(c.R.PathValue("key"), 20)); len(d.Refused) > 1000 {
				d.Refused = d.Refused[len(d.Refused)-1000:]
			}
			return nil
		})
	})
	s.handle("PUT", base+"/feeds", "station:playlists", "choose_the_sites_of_the_newsroom", func(c *Ctx) error {
		var in struct {
			Feeds []string `json:"feeds"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		feeds := []string{}
		for _, f := range in.Feeds {
			if f = strings.TrimSpace(f); f == "" || slices.Contains(feeds, f) {
				continue
			}
			if !webAddress.MatchString(f) {
				return bad("invalid_address")
			}
			feeds = append(feeds, clip(f, 500))
		}
		return s.changeDesk(c, func(d *model.NewsDesk) error { d.Feeds = feeds[:min(len(feeds), core.MaxFeeds)]; return nil })
	})

	cast := func(method, path, perm, title string, f func(*Ctx, *model.Newscast) error) {
		s.handle(method, station+"/newscasts/{id}"+path, "station:"+perm, title, func(c *Ctx) error {
			x, err := own[model.Newscast](c)
			if err != nil {
				return err
			}
			return f(c, x)
		})
	}
	cast("POST", "/play", "broadcast", i18n.Note("read_the_news_on_air_now"), func(c *Ctx, x *model.Newscast) error {
		ctx, cancel := context.WithTimeout(c.R.Context(), 4*time.Minute) // the first time the voice has to be downloaded
		defer cancel()
		if err := c.App.Engine(c.Station.ID).PlayCast(ctx, x, c.Q("when") != "next"); err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("action", "newscast", x.ID, x.Name, nil)
		return c.OK()
	})
	cast("GET", "/listen", "studio", i18n.Note("hear_the_next_newscast"), func(c *Ctx, x *model.Newscast) error {
		ctx, cancel := context.WithTimeout(c.R.Context(), 4*time.Minute)
		defer cancel()
		at := c.App.NextCast(x)
		if at.IsZero() {
			at = time.Now()
		}
		file, n, err := c.App.Engine(c.Station.ID).CastSound(ctx, x, at)
		if err != nil {
			return &Error{400, err, ""}
		}
		if n == 0 {
			return bad("there_is_no_news_to_read")
		}
		c.W.Header().Set("Content-Type", "audio/wav")
		c.W.Header().Set("Cache-Control", "no-store")
		http.ServeFile(c.W, c.R, file)
		return nil
	})
	cast("POST", "/take", "studio", i18n.Note("read_the_news_with_your_voice"), func(c *Ctx, x *model.Newscast) error {
		at, err := time.Parse(time.RFC3339, c.Q("for"))
		next := c.App.NextCast(x)
		if err != nil || next.IsZero() || !at.Equal(next) {
			return bad("this_newscast_is_already_over")
		}
		t := &model.NewsTake{For: at, By: core.Called(c.User), At: time.Now(), News: []model.NewsRead{}}
		for what := range strings.SplitSeq(c.Q("news"), ",") { // those that were on the screen: 12@2027-01-02T10:00:00Z
			id, seen, _ := strings.Cut(what, "@")
			n, _ := strconv.ParseUint(id, 10, 32)
			was, _ := time.Parse(time.RFC3339, seen)
			var now model.NewsItem
			if len(t.News) == core.MaxCast || c.DB.Where("station_id = ? AND id = ?", c.Station.ID, n).Limit(1).Find(&now).RowsAffected == 0 || !now.UpdatedAt.Equal(was) {
				return bad("the_news_changed_while_you_were_reading")
			}
			t.News = append(t.News, model.NewsRead{ID: now.ID, Text: now.Text})
		}
		tmp, err := saveTemp(c, 200<<20)
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		if err := c.App.KeepTake(x, t, tmp); err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("create", "newscast", x.ID, x.Name, nil)
		s.app.Bus.Publish(c.Station.ID, "newsroom", nil, false)
		return c.JSON(viewCast(c, x))
	})
	cast("GET", "/take", "studio", i18n.Note("hear_who_read_the_news"), func(c *Ctx, x *model.Newscast) error {
		if x.Take == nil {
			return errNotFound
		}
		c.W.Header().Set("Content-Type", "audio/flac")
		c.W.Header().Set("Cache-Control", "no-store")
		http.ServeFile(c.W, c.R, c.App.CastTake(x.ID))
		return nil
	})
	cast("DELETE", "/take", "studio", i18n.Note("forget_who_read_the_news"), func(c *Ctx, x *model.Newscast) error {
		if err := c.App.DropTake(x); err != nil {
			return err
		}
		return s.newsroomChanged(c, viewCast(c, x))
	})
}

var webAddress = regexp.MustCompile(`^https?://[^\s/]+`)

// newsroomChanged tells the other open pages, and answers.
func (s *Server) newsroomChanged(c *Ctx, v any) error {
	s.app.Bus.Publish(c.Station.ID, "newsroom", nil, false)
	if v == nil {
		return c.OK()
	}
	return c.JSON(v)
}

func (s *Server) changeDesk(c *Ctx, f func(*model.NewsDesk) error) error {
	d := model.NewsDesk{StationID: c.Station.ID}
	c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&d)
	d.StationID = c.Station.ID
	if err := f(&d); err != nil {
		return err
	}
	if err := c.DB.Save(&d).Error; err != nil {
		return err
	}
	return s.newsroomChanged(c, nil)
}

// readNews reads what somebody wrote.
func readNews(c *Ctx, x *model.NewsItem) error {
	in := struct {
		Text      string     `json:"text"`
		ExpiresAt *time.Time `json:"expires_at"`
		Source    string     `json:"source"`
		Origin    string     `json:"origin"`
	}{x.Text, x.ExpiresAt, x.Source, x.Origin}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len([]rune(in.Text)) > core.NewsText {
		return bad("the_text_is_too_long")
	}
	if x.Text = clip(in.Text, core.NewsText); x.Text == "" {
		return bad("write_the_news")
	}
	if x.ExpiresAt = in.ExpiresAt; in.ExpiresAt != nil && in.ExpiresAt.Before(time.Now()) {
		return bad("choose_a_moment_that_is_still_to_come")
	}
	x.Source, x.Origin = clip(in.Source, 200), clip(in.Origin, 20)
	return nil
}
