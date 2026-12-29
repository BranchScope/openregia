package api

import (
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (c *Ctx) podcast() (*model.Podcast, error) {
	var p model.Podcast
	return &p, c.DB.Where("station_id = ?", c.Station.ID).First(&p, c.ID("id")).Error
}

func episodeArt(c *Ctx, e *model.Episode) string {
	return c.App.Path("art", "episode", itoa(e.ID)+".jpg")
}
func podcastArt(c *Ctx, p *model.Podcast) string {
	return c.App.Path("art", "podcast", itoa(p.ID)+".jpg")
}

func (c *Ctx) dropEpisode(p *model.Podcast, e *model.Episode) {
	if e.MediaPath != "" { // the file in the music library stays where it is
		if d, err := c.App.Driver(p.StorageID); err == nil {
			_ = d.Delete(e.MediaPath)
		}
	}
	os.Remove(episodeArt(c, e))
	c.DB.Delete(e)
}

func (s *Server) podcastRoutes() {
	register(s, resource[model.Podcast]{path: "podcasts", perm: "podcasts", class: "Podcast", name: func(p *model.Podcast) string { return p.Title },
		defaults: func(c *Ctx, p *model.Podcast) {
			p.IsEnabled, p.Source, p.Language, p.GUID, p.CreatedAt, p.StorageID = true, "manual", c.Lang(), newUUID(), time.Now(), c.Station.PodcastsStorageID
			p.Author = c.Station.Name
		},
		check: func(c *Ctx, _, p *model.Podcast) error {
			if strings.TrimSpace(p.Title) == "" {
				return bad("Give the podcast a title")
			}
			if p.Email != "" && !strings.Contains(p.Email, "@") {
				return bad("Invalid email address")
			}
			if p.Link != "" {
				if err := validURL(p.Link); err != nil {
					return err
				}
			}
			if !oneOf(p.Source, "manual", "playlist") {
				return bad("Invalid source for the episodes")
			}
			if p.Source == "playlist" {
				if p.PlaylistID == nil {
					return bad("Choose the playlist the episodes come from")
				}
				if _, err := c.playlist(*p.PlaylistID); err != nil {
					return bad("Choose the playlist the episodes come from")
				}
			} else {
				p.PlaylistID = nil
			}
			return nil
		},
		after: func(c *Ctx, old, p *model.Podcast) {
			if p == nil {
				os.Remove(podcastArt(c, old))
				if d, err := c.App.Driver(old.StorageID); err == nil {
					_ = d.Delete("podcast-" + itoa(old.ID))
				}
			} else if p.Source == "playlist" {
				c.App.SyncPodcast(p)
			}
		},
		show: func(c *Ctx, l []*model.Podcast) {
			for _, p := range l {
				c.DB.Model(&model.Episode{}).Where("podcast_id = ?", p.ID).Count(&p.Episodes)
			}
		}})

	const base = "/api/stations/{station}/podcasts/{id}"
	on := func(method, sub, summary string, fn func(*Ctx, *model.Podcast) error) {
		perm := "podcasts"
		if method == "GET" {
			perm = "view"
		}
		s.handle(method, base+sub, "station:"+perm, summary, func(c *Ctx) error {
			p, err := c.podcast()
			if err != nil {
				return err
			}
			return fn(c, p)
		})
	}
	ep := func(c *Ctx, p *model.Podcast) (*model.Episode, error) {
		var e model.Episode
		return &e, c.DB.Where("podcast_id = ?", p.ID).First(&e, c.ID("episode")).Error
	}
	on("POST", "/art", "Upload the cover", func(c *Ctx, p *model.Podcast) error {
		if err := c.App.SaveImage(c.R.Body, podcastArt(c, p), 3000, false); err != nil {
			return err
		}
		c.DB.Model(p).Update("art_at", time.Now().Unix())
		return c.OK()
	})
	on("GET", "/episodes", "Episodes", func(c *Ctx, p *model.Podcast) error {
		out := []model.Episode{}
		c.DB.Where("podcast_id = ?", p.ID).Order("coalesce(publish_at, created_at) DESC, id DESC").Find(&out)
		for i := range out {
			out[i].IsPublished = core.Published(&out[i])
		}
		return c.JSON(out)
	})
	save := func(c *Ctx, e *model.Episode) error {
		b, err := readBody(c)
		if err != nil {
			return err
		}
		old := *e
		if err := patch(e, b); err != nil {
			return err
		}
		e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID, e.PodcastID, e.ArtAt = old.MediaPath, old.MediaName, old.Mime, old.Size, old.Length, old.MediaID, old.PodcastID, old.ArtAt
		if strings.TrimSpace(e.Title) == "" {
			return bad("Give the episode a title")
		}
		if err := c.DB.Save(e).Error; err != nil {
			return err
		}
		e.IsPublished = core.Published(e)
		return c.JSON(e)
	}
	on("POST", "/episodes", "Create an episode", func(c *Ctx, p *model.Podcast) error {
		return save(c, &model.Episode{PodcastID: p.ID, GUID: newUUID(), CreatedAt: time.Now()})
	})
	on("POST", "/episodes/from-media", "Create episodes from tracks in the library", func(c *Ctx, p *model.Podcast) error {
		var in struct{ IDs []uint }
		if err := c.Bind(&in); err != nil {
			return err
		}
		var ms []model.Media
		c.DB.Where("storage_id = ? AND id IN ?", c.Station.MediaStorageID, in.IDs).Find(&ms)
		for i := range ms {
			c.DB.Create(c.App.EpisodeFromMedia(p, &ms[i]))
		}
		return c.JSON(map[string]int{"added": len(ms)})
	})
	on("PUT", "/episodes/{episode}", "Edit an episode", func(c *Ctx, p *model.Podcast) error {
		e, err := ep(c, p)
		if err != nil {
			return err
		}
		return save(c, e)
	})
	on("DELETE", "/episodes/{episode}", "Delete an episode", func(c *Ctx, p *model.Podcast) error {
		e, err := ep(c, p)
		if err != nil {
			return err
		}
		c.dropEpisode(p, e)
		return c.OK()
	})
	on("POST", "/episodes/{episode}/art", "Episode cover", func(c *Ctx, p *model.Podcast) error {
		e, err := ep(c, p)
		if err != nil {
			return err
		}
		if err := c.App.SaveImage(c.R.Body, episodeArt(c, e), 3000, false); err != nil {
			return err
		}
		c.DB.Model(e).Update("art_at", time.Now().Unix())
		return c.OK()
	})
	on("POST", "/episodes/{episode}/audio", "Upload the audio in parts", func(c *Ctx, p *model.Podcast) error {
		e, err := ep(c, p)
		if err != nil {
			return err
		}
		name := core.SafeName(path.Base(strings.ReplaceAll(c.Q("name"), "\\", "/")))
		if !audio.IsAudio(name) {
			return bad("“{name}” isn't a supported audio file", name)
		}
		tmp, err := receiveChunk(c)
		if err != nil {
			return err
		}
		if tmp == "" {
			return c.JSON(map[string]any{"done": false})
		}
		defer os.Remove(tmp)
		info, err := audio.Probe(tmp)
		if err != nil {
			return bad("The file isn't valid audio")
		}
		var l model.StorageLocation
		fi, err := os.Stat(tmp)
		if err != nil {
			return err
		}
		if c.DB.First(&l, p.StorageID).Error == nil && l.QuotaBytes > 0 && l.UsedBytes+fi.Size() > l.QuotaBytes {
			return bad("No space left: the podcast storage has reached its limit")
		}
		d, err := c.App.Driver(p.StorageID)
		if err != nil {
			return err
		}
		dst := storage.Clean("podcast-" + itoa(p.ID) + "/" + itoa(e.ID) + "-" + strconv.FormatInt(time.Now().Unix(), 36) + strings.ToLower(path.Ext(name)))
		if err := d.Put(dst, tmp); err != nil {
			return err
		}
		if e.MediaPath != "" {
			_ = d.Delete(e.MediaPath)
		}
		if info.HasArt && e.ArtAt == 0 && audio.ExtractArt(tmp, episodeArt(c, e)) == nil {
			e.ArtAt = time.Now().Unix()
		}
		e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID = dst, name, audio.Mime(name), fi.Size(), info.Duration, nil
		if err := c.DB.Save(e).Error; err != nil {
			return err
		}
		c.DB.Exec("UPDATE storage_locations SET used_bytes = used_bytes + ? WHERE id = ?", fi.Size(), p.StorageID)
		return c.JSON(map[string]any{"done": true, "episode": e})
	})
}

// feed serves the RSS at /{station}/podcast/{id}/feed.
func (s *Server) feed(w http.ResponseWriter, r *http.Request, station, id string) {
	st := s.app.StationByName(station)
	n, _ := strconv.ParseUint(id, 10, 32)
	var p model.Podcast
	if st == nil || s.app.DB.Where("station_id = ? AND is_enabled", st.ID).First(&p, n).Error != nil {
		http.NotFound(w, r)
		return
	}
	base := s.app.Settings().BaseURL
	if base == "" {
		base = origin(r)
	}
	b, err := s.app.PodcastFeed(st, &p, strings.TrimRight(base, "/"))
	if err != nil {
		http.Error(w, "feed not available", 500)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(b)
}
