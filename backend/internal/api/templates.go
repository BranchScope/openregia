package api

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/onpaper"
)

// Templates: what works in a station goes to another one, or is kept ready for the next. Each is a piece of the station in a file,
// with what it is made of: see stationfile.go. Where it arrives nothing that was there changes.

func (s *Server) templateRoutes() {
	s.handle("GET", "/api/templates", "user", "what_is_kept_ready", listTemplates)
	s.handle("PUT", "/api/templates/{id}", "user", "rename_what_is_kept_ready", renameTemplate)
	s.handle("DELETE", "/api/templates/{id}", "user", "delete_what_is_kept_ready", deleteTemplate)
	s.handle("POST", station+"/templates", "station:view", "keep_something_ready_for_another_station", keepTemplate)
	s.handle("POST", station+"/templates/use", "station:view", "bring_here_something_from_another_station", s.useTemplate)
}

// templates are the things that can go, with who may take them and bring them.
var templates = map[string]struct{ part, perm, class string }{
	"playlist": {"playlists", playlists.perm, playlists.class},
	"clock":    {"clocks", clocks.perm, clocks.class},
	"show":     {"shows", shows.perm, shows.class},
	"period":   {"special_periods", seasons.perm, seasons.class},
	"theme":    {"themes", "profile", "theme"},
}

const (
	templatesMost = 500
	templateArt   = "art.jpg"
)

// taken is something on its way from a station, with its pictures.
type taken struct {
	model.Template
	files map[string]string // the name it has here: where it is
}

// takeOut reads something of a station with everything it is made of.
func takeOut(c *Ctx, kind, id string) (*taken, error) {
	k, ok := templates[kind]
	if !ok {
		return nil, errNotFound
	}
	if !core.CanStation(c.User, c.Station.ID, k.perm) {
		return nil, errDenied
	}
	t := &taken{model.Template{UserID: c.User.ID, Origin: c.Station.ID, From: c.Station.Name, Kind: kind, With: []model.TemplatePart{}, Tracks: map[string][]uint{}, CreatedAt: time.Now()}, map[string]string{}}
	if kind == "theme" {
		i := slices.IndexFunc(c.Station.Branding.Themes, func(x model.Theme) bool { return x.ID == id })
		if i < 0 {
			return nil, errNotFound
		}
		x := c.Station.Branding.Themes[i]
		for _, b := range x.Blocks {
			if b.Image != "" {
				t.files[b.Image+".webp"] = c.App.PicturePath(c.Station.ID, b.Image)
			}
		}
		b, err := json.Marshal(x)
		t.Name, t.Data = x.Name, string(b)
		return t, err
	}
	b, err := openBook(c, false)
	if err != nil {
		return nil, err
	}
	n, _ := strconv.ParseUint(id, 10, 32)
	type piece struct {
		p  part
		id uint
	}
	queue := []piece{{partOf(k.part), uint(n)}}
	b.met = func(kind string, id uint) { // who is named comes along: the music, not the people
		for _, p := range fileParts {
			if p.kind == kind && id > 0 && oneOf(kind, "playlist", "announcement", "clock") && !slices.ContainsFunc(queue, func(x piece) bool { return x.p.name == p.name && x.id == id }) {
				queue = append(queue, piece{p, id})
			}
		}
	}
	lists := map[string][]any{}
	for i := 0; i < len(queue); i++ {
		x := queue[i]
		at := slices.IndexFunc(b.rows[x.p.name], func(v any) bool { return getID(v) == x.id })
		if at < 0 {
			if i == 0 {
				return nil, errNotFound
			}
			continue
		}
		v, name := b.rows[x.p.name][at], b.label[x.p.name][x.id]
		if i == 0 {
			t.Name = name
		} else {
			t.With = append(t.With, model.TemplatePart{Part: x.p.name, Name: name})
		}
		lists[x.p.name] = append(lists[x.p.name], b.entry(x.p, v))
		switch v := v.(type) {
		case *model.Playlist:
			if v.Source == model.SourceSongs && !v.Smart.Enabled {
				var ids []uint
				if err := c.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND NOT from_folder AND NOT from_rules", v.ID).Order("position, id").Pluck("media_id", &ids).Error; err != nil {
					return nil, err
				}
				t.Tracks[name] = ids
			}
		case *model.Show:
			if v.ArtAt > 0 {
				t.files[templateArt] = c.App.ShowArt(v.ID)
			}
		}
	}
	root := onpaper.Tree{{Key: "openregia", Value: fileVersion}}
	for _, p := range fileParts {
		if l := lists[p.name]; l != nil {
			root = append(root, onpaper.Pair{Key: p.name, Value: l})
		}
	}
	text, err := root.Text("", "")
	t.Data = string(text)
	return t, err
}

func partOf(name string) part {
	return fileParts[slices.IndexFunc(fileParts, func(p part) bool { return p.name == name })]
}

// mayUse tells whether somebody can see what is kept: who kept it, and who works on those things where it comes from.
func mayUse(c *Ctx, m *model.Template) bool {
	return m.UserID == c.User.ID || core.CanStation(c.User, m.Origin, templates[m.Kind].perm)
}

func mayDrop(c *Ctx, m *model.Template) bool {
	return m.UserID == c.User.ID || core.CanGlobal(c.User, "stations")
}

func listTemplates(c *Ctx) error {
	var l []*model.Template
	if err := c.DB.Omit("data", "tracks").Order("lower(name), id").Find(&l).Error; err != nil {
		return err
	}
	l = slices.DeleteFunc(l, func(m *model.Template) bool { return !mayUse(c, m) })
	var who []model.User
	c.DB.Select("id", "name", "email").Find(&who)
	for _, m := range l {
		m.Mine = mayDrop(c, m)
		if i := slices.IndexFunc(who, func(u model.User) bool { return u.ID == m.UserID }); i >= 0 {
			m.By = cmp.Or(who[i].Name, who[i].Email)
		}
	}
	return c.JSON(l)
}

func oneTemplate(c *Ctx) (*model.Template, error) {
	var m model.Template
	if err := c.DB.First(&m, c.ID("id")).Error; err != nil {
		return nil, err
	}
	if !mayUse(c, &m) {
		return nil, errNotFound
	}
	if !mayDrop(c, &m) {
		return nil, errDenied
	}
	return &m, nil
}

func templateName(s string) (string, error) {
	if s = core.OneLine(strings.TrimSpace(s)); s == "" || len([]rune(s)) > 120 {
		return "", bad("give_it_a_name_of_120_characters")
	}
	return s, nil
}

func renameTemplate(c *Ctx) error {
	m, err := oneTemplate(c)
	if err != nil {
		return err
	}
	var in struct{ Name string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	was := m.Name
	if m.Name, err = templateName(in.Name); err != nil {
		return err
	}
	if err := c.DB.Model(m).Update("name", m.Name).Error; err != nil {
		return err
	}
	c.Audit("update", "kept_ready", m.ID, m.Name, map[string]any{"name": []any{was, m.Name}})
	return c.OK()
}

func deleteTemplate(c *Ctx) error {
	m, err := oneTemplate(c)
	if err != nil {
		return err
	}
	if err := c.DB.Delete(m).Error; err != nil {
		return err
	}
	c.App.DropTemplate(m.ID)
	c.Audit("delete", "kept_ready", m.ID, m.Name, nil)
	return c.OK()
}

func keepTemplate(c *Ctx) error {
	var in struct{ Kind, ID, Name string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	t, err := takeOut(c, in.Kind, in.ID)
	if err != nil {
		return err
	}
	if t.Name, err = templateName(cmp.Or(strings.TrimSpace(in.Name), t.Name)); err != nil {
		return err
	}
	var n int64
	if c.DB.Model(&model.Template{}).Count(&n); n >= templatesMost {
		return bad("too_many_things_kept_ready")
	}
	if err := c.DB.Create(&t.Template).Error; err != nil {
		return err
	}
	for name, from := range t.files {
		c.App.CopyPicture(from, c.App.TemplatePath(t.ID, name))
	}
	c.Audit("create", "kept_ready", t.ID, t.Name, nil)
	t.Mine = true
	return c.JSON(t.Template)
}

// arrival is what happens in the station where something arrives.
type arrival struct {
	Name    string               `json:"name"`  // the one it has here
	Made    []model.TemplatePart `json:"made"`  // new
	There   []model.TemplatePart `json:"there"` // what it needs was here already, with the same name: it stays as it is
	Tracks  int                  `json:"tracks"`
	Found   int                  `json:"found"` // how many of them are in the library of this station
	Notes   []fileNote           `json:"notes"`
	Applied bool                 `json:"applied"`
	ID      string               `json:"id"`
}

// useTemplate tells what would come to this station, and with ?apply=1 brings it.
func (s *Server) useTemplate(c *Ctx) error {
	var in struct {
		Template uint // kept ready, or
		From     uint // the station that has it
		Kind, ID string
		On       bool // everything is on or off as it was there. Otherwise it arrives off
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var t *taken
	if in.Template > 0 {
		t = &taken{files: map[string]string{}}
		if err := c.DB.First(&t.Template, in.Template).Error; err != nil {
			return err
		}
		if !mayUse(c, &t.Template) {
			return errNotFound
		}
		files, _ := filepath.Glob(c.App.TemplatePath(t.ID, "*"))
		for _, f := range files {
			t.files[filepath.Base(f)] = f
		}
	} else {
		there := *c
		there.Station = &model.Station{}
		if err := c.DB.First(there.Station, in.From).Error; err != nil {
			return err
		}
		var err error
		if t, err = takeOut(&there, in.Kind, in.ID); err != nil {
			return err
		}
	}
	k := templates[t.Kind]
	if !core.CanStation(c.User, c.Station.ID, k.perm) {
		return errDenied
	}
	a := &arrival{Made: []model.TemplatePart{}, There: []model.TemplatePart{}, Notes: []fileNote{}, Applied: c.Q("apply") == "1"}
	bring := t.bring
	if t.Kind == "theme" {
		bring = t.bringTheme
	}
	then, err := bring(c, a, in.On)
	if err != nil {
		return err
	}
	if a.Applied {
		c.Audit("create", k.class, a.ID, a.Name, map[string]any{"from": t.From})
		then()
		e := c.App.Engine(c.Station.ID)
		e.Reload()
		e.MarkDirty()
	}
	return c.JSON(a)
}

// free is a name that nobody has yet: Rock, then Rock (2).
func free(name string, taken func(string) bool) string {
	out := name
	for i := 2; taken(out); i++ {
		out = name + " (" + strconv.Itoa(i) + ")"
	}
	return out
}

func (t *taken) bring(c *Ctx, a *arrival, on bool) (func(), error) {
	root, err := onpaper.Parse([]byte(t.Data))
	if err != nil {
		return nil, err
	}
	main := partOf(templates[t.Kind].part)
	w := &taking{c: c, notes: []fileNote{}}
	var art uint
	err = c.DB.Transaction(func(db *gorm.DB) error {
		tx := *c
		tx.DB, tx.App, tx.Station = db, c.App.In(db), &model.Station{}
		if err := db.First(tx.Station, c.Station.ID).Error; err != nil {
			return err
		}
		var err error
		w.tx = &tx
		if w.b, err = openBook(&tx, false); err != nil {
			return err
		}
		names := map[string]string{}
		a.There = fit(root, w.b, main, t.Name, on, names)
		a.Name = names[""]
		made := map[string][]string{}
		for _, p := range fileParts {
			if l := onpaper.Child(root, p.name); l != nil {
				for _, x := range l.Content {
					made[p.name] = append(made[p.name], textOf(onpaper.Child(x, p.key())))
				}
			}
		}
		if err := w.parts(root, false, func(part) bool { return true }); err != nil {
			return err
		}
		for _, p := range fileParts {
			for _, name := range made[p.name] {
				v := w.b.find(p, name)
				if v == nil {
					continue
				}
				if p.name == main.name && name == a.Name {
					a.ID = strconv.Itoa(int(getID(v)))
				}
				a.Made = append(a.Made, model.TemplatePart{Part: p.name, Name: name})
				switch v := v.(type) {
				case *model.Playlist:
					there := cmp.Or(names[name], name)
					ids, err := tx.App.SameTracks(db, t.Tracks[there], tx.Station.MediaStorageID)
					if err != nil {
						return err
					}
					a.Tracks, a.Found = a.Tracks+len(t.Tracks[there]), a.Found+len(ids)
					tx.App.AddToPlaylist(v.ID, ids, false)
					if len(ids) > 0 {
						w.notes = slices.DeleteFunc(w.notes, func(n fileNote) bool {
							return n.Part == p.name && n.Name == name && n.Text == i18n.Note("this_playlist_is_empty_add_its_tracks")
						})
					}
				case *model.Season:
					for _, x := range onpaper.Child(root, p.name).Content {
						if n := onpaper.Child(x, "theme"); textOf(onpaper.Child(x, p.key())) == name && textOf(n) != "" && v.Theme == "" {
							w.note(p.name, name, n, i18n.Note("its_theme_is_not_in_this_station"))
						}
					}
				case *model.Show:
					if from := t.files[templateArt]; from != "" {
						art = v.ID
						if err := db.Model(v).Update("art_at", time.Now().Unix()).Error; err != nil {
							return err
						}
					}
				}
			}
		}
		if a.ID == "" { // the thing itself was refused: the rest alone is of no use
			for _, n := range w.notes {
				if n.Part == main.name {
					return &Error{400, errors.New(i18n.Show(c.Lang(), n.Text)), ""}
				}
			}
			return bad("invalid_data")
		}
		if !a.Applied {
			return errOnlyLooking
		}
		return nil
	})
	a.Notes = w.notes
	if errors.Is(err, errOnlyLooking) {
		a.ID, err = "", nil
	}
	return func() {
		if art > 0 {
			c.App.CopyPicture(t.files[templateArt], c.App.ShowArt(art))
		}
		for _, f := range w.after {
			f()
		}
	}, err
}

// fit prepares a piece of a station for another one. The thing itself, which is the first of its part, gets a free name. What it
// needs is left out when here there is already something with that name, and tells which ones. names gets how the playlists were
// called, and under "" the name of the thing itself.
func fit(root *yaml.Node, b *book, main part, name string, on bool, names map[string]string) []model.TemplatePart {
	there := []model.TemplatePart{}
	for _, p := range fileParts {
		l := onpaper.Child(root, p.name)
		if l == nil || l.Kind != yaml.SequenceNode {
			continue
		}
		here := func(s string) bool { return b.find(p, s) != nil }
		keep := l.Content[:0]
		for i, x := range l.Content {
			n := onpaper.Child(x, p.key())
			if n == nil {
				continue
			}
			if p.name == main.name && i == 0 {
				was := n.Value
				n.SetString(free(name, func(s string) bool {
					return here(s) || slices.ContainsFunc(l.Content[1:], func(y *yaml.Node) bool { return textOf(onpaper.Child(y, p.key())) == s })
				}))
				names[""], names[n.Value] = n.Value, was
			} else if here(n.Value) {
				there = append(there, model.TemplatePart{Part: p.name, Name: n.Value})
				continue
			}
			if v := onpaper.Child(x, "is_enabled"); v != nil && !on {
				v.Value = "false"
			}
			keep = append(keep, x)
		}
		l.Content = keep
	}
	return there
}

func (t *taken) bringTheme(c *Ctx, a *arrival, _ bool) (func(), error) {
	var x model.Theme
	if err := json.Unmarshal([]byte(t.Data), &x); err != nil {
		return nil, bad("the_theme_isnt_valid")
	}
	pictures := map[string]string{}
	for i, b := range x.Blocks {
		if from := t.files[b.Image+".webp"]; b.Image != "" && from != "" {
			if pictures[from] == "" {
				pictures[from] = core.Token(12)
			}
			x.Blocks[i].Image = pictures[from]
		} else {
			x.Blocks[i].Image = ""
		}
	}
	err := c.DB.Transaction(func(db *gorm.DB) error {
		var st model.Station
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&st, c.Station.ID).Error; err != nil {
			return err
		}
		x.ID = strings.ToLower(rand.Text())[:10]
		x.Name = free(t.Name, func(s string) bool {
			return slices.ContainsFunc(st.Branding.Themes, func(y model.Theme) bool { return y.Name == s })
		})
		st.Branding.Themes = append(st.Branding.Themes, x)
		if err := checkThemes(&st.Branding); err != nil {
			return err
		}
		a.Name, a.Made = x.Name, append(a.Made, model.TemplatePart{Part: "themes", Name: x.Name})
		if !a.Applied {
			return nil
		}
		a.ID = x.ID
		return db.Model(&st).Select("Branding").Updates(&st).Error
	})
	return func() {
		for from, id := range pictures {
			c.App.CopyPicture(from, c.App.PicturePath(c.Station.ID, id))
		}
	}, err
}
