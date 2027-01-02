package api

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/video"
)

// The posters of what the station announces: see core.Placard.

func (s *Server) posterRoutes() {
	const base = station + "/posters"
	s.handle("GET", base, "station:view", "the_posters", listPosters)
	s.handle("PUT", base, "station:podcasts", "the_look_of_all_the_posters", usualPoster)
	s.handle("POST", base, "station:podcasts", "add_a_poster_for_a_guest", addGuestPoster)
	s.handle("GET", base+"/{key}", "station:view", "what_a_poster_says", func(c *Ctx) error {
		p, err := c.placard()
		if err != nil {
			return err
		}
		return c.JSON(p)
	})
	s.handle("GET", base+"/{key}/{file}", "station:view", "a_poster_in_one_of_its_sizes", drawPoster)
	s.handle("PUT", base+"/{key}", "station:podcasts", "correct_a_poster", correctPoster)
	s.handle("DELETE", base+"/{key}", "station:podcasts", "back_to_what_the_poster_says_by_itself", dropPoster)
	s.handle("POST", base+"/{key}/photo", "station:podcasts", "a_photo_for_a_poster", posterPhoto)
	s.handle("DELETE", base+"/{key}/photo", "station:podcasts", "take_away_the_photo_of_a_poster", posterPhoto)
}

func (c *Ctx) placard() (*core.Placard, error) {
	return c.App.Placard(c.Station.ID, c.R.PathValue("key"), c.Lang())
}

func listPosters(c *Ctx) error {
	l, err := c.App.Placards(c.Station.ID, c.Lang())
	if err != nil {
		return err
	}
	var usual model.Poster
	c.DB.Where("station_id = ? AND kind = 'usual'", c.Station.ID).Limit(1).Find(&usual)
	return c.JSON(map[string]any{"posters": l, "style": cmp.Or(usual.Style, video.PosterStyles[0]), "logo": usual.Logo, "has_logo": c.Station.Branding.Logo != "",
		"styles": video.PosterStyles, "shapes": video.PosterSizes})
}

// posterRow is where the corrections of a poster are kept, or a new row for them.
func posterRow(c *Ctx, db *gorm.DB) (*model.Poster, *core.Placard, error) {
	p, err := c.placard()
	if err != nil {
		return nil, nil, err
	}
	kind, id, _ := core.PosterKey(p.Key)
	r := &model.Poster{}
	q := db.Where("station_id = ? AND kind = ? AND ref_id = ?", c.Station.ID, kind, id)
	if kind == "guest" {
		q = db.Where("station_id = ? AND kind = 'guest' AND id = ?", c.Station.ID, id)
	}
	if q.Limit(1).Find(r).RowsAffected == 0 {
		*r = model.Poster{StationID: c.Station.ID, Kind: kind, RefID: id}
	}
	return r, p, nil
}

// showOf refuses the show of another station.
func showOf(c *Ctx, r *model.Poster) error {
	if r.ShowID == nil {
		return nil
	}
	return c.DB.Select("id").Where("station_id = ?", c.Station.ID).First(&model.Show{}, *r.ShowID).Error
}

type posterIn struct {
	Title, Line, When, Style string
	Logo                     *bool
	ShowID                   *uint `json:"show_id"`
}

func usualPoster(c *Ctx) error {
	var in posterIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	r := model.Poster{}
	if c.DB.Where("station_id = ? AND kind = 'usual'", c.Station.ID).Limit(1).Find(&r).RowsAffected == 0 {
		r = model.Poster{StationID: c.Station.ID, Kind: "usual"}
	}
	r.Style, r.Logo = in.Style, in.Logo
	if r.Style == video.PosterStyles[0] {
		r.Style = ""
	}
	if err := c.App.SavePoster(&r); err != nil {
		return err
	}
	c.Audit("update", "poster", r.ID, "", nil)
	return c.OK()
}

func addGuestPoster(c *Ctx) error {
	var in posterIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	var n int64
	if c.DB.Model(&model.Poster{}).Where("station_id = ? AND kind = 'guest'", c.Station.ID).Count(&n); n >= 500 {
		return bad("too_many_guests_delete_some")
	}
	r := &model.Poster{StationID: c.Station.ID, Kind: "guest", Title: in.Title, Line: in.Line, When: in.When, ShowID: in.ShowID}
	if err := showOf(c, r); err != nil {
		return err
	}
	if err := c.App.SavePoster(r); err != nil {
		return err
	}
	c.Audit("create", "poster", r.ID, r.Title, nil)
	p, err := c.App.Placard(c.Station.ID, "guest-"+itoa(r.ID), c.Lang())
	if err != nil {
		return err
	}
	return c.JSON(p)
}

func correctPoster(c *Ctx) error {
	var in posterIn
	if err := c.Bind(&in); err != nil {
		return err
	}
	r, p, err := posterRow(c, c.DB)
	if err != nil {
		return err
	}
	// what is the same as the poster says by itself is not a correction: if the episode changes name, the poster follows it
	own := func(v, usual string) string {
		if v = strings.TrimSpace(v); v == usual && r.Kind != "guest" {
			return ""
		}
		return v
	}
	r.Title, r.Line, r.When, r.Style, r.Logo = own(in.Title, p.Usual.Title), own(in.Line, p.Usual.Line), own(in.When, p.Usual.When), own(in.Style, p.Usual.Style), in.Logo
	if r.Kind == "guest" {
		r.ShowID = in.ShowID
		if err := showOf(c, r); err != nil {
			return err
		}
		if r.When == p.Usual.When {
			r.When = ""
		}
		if r.Line == p.Usual.Line {
			r.Line = ""
		}
	}
	if err := c.App.SavePoster(r); err != nil {
		return err
	}
	c.Audit("update", "poster", p.Key, p.Title, nil)
	return answerPoster(c)
}

func answerPoster(c *Ctx) error {
	p, err := c.placard()
	if err != nil {
		return err
	}
	return c.JSON(p)
}

func dropPoster(c *Ctx) error {
	r, p, err := posterRow(c, c.DB)
	if err != nil {
		return err
	}
	if r.ID > 0 {
		if err := c.App.DropPoster(r); err != nil {
			return err
		}
		c.Audit("delete", "poster", p.Key, p.Title, nil)
	}
	return c.OK()
}

func posterPhoto(c *Ctx) error {
	r, p, err := posterRow(c, c.DB)
	if err != nil {
		return err
	}
	there := c.R.Method == http.MethodPost
	if there {
		if r.ID == 0 { // the file has the number of the row
			if err := c.DB.Create(r).Error; err != nil {
				return err
			}
		}
		if err := c.App.SaveImage(c.R.Body, c.App.PosterArt(r.ID), 2000); err != nil {
			if p.Own == nil {
				c.DB.Delete(r)
			}
			return err
		}
		r.ArtAt = max(time.Now().Unix(), r.ArtAt+1)
	} else if r.ID > 0 {
		c.App.DiscardLocal(c.App.PosterArt(r.ID))
		r.ArtAt = 0
	}
	if err := c.App.SavePoster(r); err != nil {
		return err
	}
	c.newPicture("poster", r.ID, p.Title, there)
	return answerPoster(c)
}

func drawPoster(c *Ctx) error {
	p, err := c.placard()
	if err != nil {
		return err
	}
	shape, ext, _ := strings.Cut(c.R.PathValue("file"), ".")
	h := c.W.Header()
	if shape == "all" && ext == "zip" {
		return allPosters(c, p)
	}
	if _, ok := video.PosterSizes[shape]; !ok || ext != "jpg" {
		return errNotFound
	}
	if as := c.Q("as"); as != "" {
		says := p.PosterSays
		if json.Unmarshal([]byte(as), &says) != nil {
			return bad("invalid_data")
		}
		p.Try(says)
	}
	b, err := c.App.DrawPlacard(p, shape, c.Q("small") != "")
	if err != nil {
		return err
	}
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "private, max-age=60")
	if c.Q("v") == p.Version {
		h.Set("Cache-Control", "private, max-age=86400")
	}
	if c.Q("download") != "" {
		h.Set("Content-Disposition", contentDisposition(p.File()+" "+shape+".jpg"))
	}
	_, err = c.W.Write(b)
	return err
}

// allPosters is every size in one file.
func allPosters(c *Ctx, p *core.Placard) error {
	f, err := os.CreateTemp(c.App.Path("tmp"), "posters-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z := zip.NewWriter(f)
	for _, shape := range slices.Sorted(maps.Keys(video.PosterSizes)) {
		b, err := c.App.DrawPlacard(p, shape, false)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: shape + ".jpg", Method: zip.Store, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(b)
		}
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "application/zip")
	c.W.Header().Set("Content-Disposition", contentDisposition(p.File()+".zip"))
	http.ServeContent(c.W, c.R, "", time.Time{}, f)
	return nil
}
