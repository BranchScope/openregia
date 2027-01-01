package api

import (
	"path"
	"slices"
	"strings"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/storage"
)

type dirView struct {
	Path      string              `json:"path"`
	Name      string              `json:"name"`
	Songs     int64               `json:"songs"`
	Length    float64             `json:"length"`
	Playlists []model.PlaylistRef `json:"playlists"` // playlists linked to this folder
}

func cleanDir(p string) string {
	var out []string
	for _, s := range strings.Split(storage.Clean(p), "/") {
		if strings.TrimSpace(s) != "" {
			out = append(out, core.SafeName(s))
		}
	}
	return strings.Join(out, "/")
}

func (c *Ctx) linkedFolders() map[string][]model.PlaylistRef {
	var rows []struct {
		Path, Name string
		ID         uint
	}
	c.DB.Raw(`SELECT f.path, p.id, p.name FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id WHERE p.station_id = ?`, c.Station.ID).Scan(&rows)
	out := map[string][]model.PlaylistRef{}
	for _, r := range rows {
		out[r.Path] = append(out[r.Path], model.PlaylistRef{ID: r.ID, Name: r.Name})
	}
	return out
}

func (c *Ctx) dirs(dir string) []dirView {
	type row struct {
		Name   string
		Songs  int64
		Length float64
	}
	var rows []row
	from := 1
	q := c.DB.Model(&model.Media{}).Where("storage_id = ?", c.Station.MediaStorageID)
	if dir != "" {
		q, from = q.Where("starts_with(path, ?)", dir+"/"), len([]rune(dir))+2
	}
	q.Where("position('/' in substr(path, ?)) > 0", from).
		Select("split_part(substr(path, ?), '/', 1) AS name, count(*) AS songs, sum(length) AS length", from).Group("name").Scan(&rows)
	seen := map[string]row{}
	for _, r := range rows {
		seen[r.Name] = r
	}
	if d, err := c.store(); err == nil { // empty folders too
		if l, err := d.List(dir); err == nil {
			for _, i := range l {
				if n := path.Base(i.Path); i.Dir {
					if _, ok := seen[n]; !ok {
						seen[n] = row{Name: n}
					}
				}
			}
		}
	}
	linked := c.linkedFolders()
	out := []dirView{}
	for n, r := range seen {
		p := strings.TrimPrefix(dir+"/"+n, "/")
		v := dirView{p, n, r.Songs, r.Length, linked[p]}
		if v.Playlists == nil {
			v.Playlists = []model.PlaylistRef{}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b dirView) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

func (c *Ctx) allDirs() []string {
	seen := map[string]bool{}
	var ps []string
	c.DB.Model(&model.Media{}).Where("storage_id = ? AND position('/' in path) > 0", c.Station.MediaStorageID).Distinct("regexp_replace(path, '/[^/]*$', '')").Pluck("regexp_replace(path, '/[^/]*$', '')", &ps)
	for _, p := range ps {
		for ; p != "" && p != "."; p = path.Dir(p) {
			seen[p] = true
		}
	}
	if d, err := c.store(); err == nil && d.IsLocal() {
		_ = d.Walk(c.R.Context(), func(i storage.Info) error {
			if i.Dir {
				seen[i.Path] = true
			}
			return nil
		})
	} else if err == nil {
		if l, err := d.List(""); err == nil {
			for _, i := range l {
				if i.Dir {
					seen[i.Path] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func listFolders(c *Ctx) error {
	return c.JSON(c.allDirs())
}

func createFolder(c *Ctx) error {
	var in struct{ Path string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	p := cleanDir(in.Path)
	if p == "" {
		return bad("write_the_folder_name")
	}
	d, err := c.store()
	if err != nil {
		return err
	}
	if there, err := storage.Exists(d, p); err != nil {
		return bad("the_storage_cant_be_reached_error", "error", core.Explain(err))
	} else if there {
		return bad("a_folder_with_this_name_already")
	}
	if err := d.Mkdir(p); err != nil {
		return err
	}
	return c.JSON(map[string]string{"path": p})
}
