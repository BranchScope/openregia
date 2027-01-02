package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/onpaper"
)

// The station in a file: every setting in a text that people can read, compare and bring to another station. How each thing is
// written is in the tags of the models: see the package onpaper.

const fileVersion = 1

func (s *Server) stationFileRoutes() {
	s.handle("GET", station+"/file", "station:profile", "the_settings_of_the_station_in_a_file", downloadStation)
	s.handle("POST", station+"/file", "station:profile", "compare_or_take_the_settings_from_a_file", s.takeStation)
}

// shelf is one kind of thing that a station has more of: resource is one.
type shelf interface {
	permission() string
	every(c *Ctx) ([]any, error)
	put(c, tx *Ctx, v any, b []byte, same func(old, now any) bool) (old, now any, after func(), err error)
	take(c, tx *Ctx, v any) (after func(), err error)
}

type part struct {
	name  string // in the file
	kind  string // how the others call it
	field string // that has its name
	of    shelf
	stays bool // it has a history that goes away with it: a file does not do that
}

var fileParts = []part{
	{name: "streams", field: "Name", of: mounts},
	{name: "automatic_qualities", field: "Name", of: hlsQualities},
	{name: "relays", field: "DisplayName", of: relays},
	{name: "playlists", kind: "playlist", field: "Name", of: playlists},
	{name: "djs", kind: "dj", field: "Username", of: streamers},
	{name: "announcements", kind: "announcement", field: "Name", of: announcements},
	{name: "places", kind: "place", field: "Name", of: shopPlaces},
	{name: "announcements_of_the_places", field: "Name", of: shopSays},
	{name: "clocks", kind: "clock", field: "Name", of: clocks},
	{name: "special_periods", field: "Name", of: seasons},
	{name: "podcasts", kind: "podcast", field: "Title", of: podcasts, stays: true},
	{name: "shows", field: "Name", of: shows},
	{name: "sponsors", field: "Name", of: campaigns, stays: true},
	{name: "goals", field: "Title", of: goals, stays: true},
	{name: "studio_buttons", field: "MediaID", of: pads},
	{name: "music_beds", field: "MediaID", of: beds},
	{name: "integrations", kind: "integration", field: "Name", of: webhooks},
	{name: "live_videos", kind: "live", field: "Name", of: liveVideos},
	{name: "automations", field: "Name", of: automations},
}

func (r resource[T]) permission() string { return r.perm }

func (r resource[T]) every(c *Ctx) ([]any, error) {
	var l []*T
	err := r.rows(c).Order("id").Find(&l).Error
	out := make([]any, len(l))
	for i := range l {
		out[i] = l[i]
	}
	return out, err
}

// put creates or changes one, inside the transaction of tx. What has to follow is for when everything is saved.
func (r resource[T]) put(c, tx *Ctx, x any, b []byte, same func(old, now any) bool) (any, any, func(), error) {
	var old *T
	v, _ := x.(*T)
	if v != nil {
		was := *v
		old = &was
	} else if v = new(T); r.defaults != nil {
		r.defaults(tx, v)
	}
	if err := patch(v, b); err != nil {
		return nil, nil, nil, err
	}
	setUint(v, "StationID", c.Station.ID)
	if old != nil && same(old, v) {
		return old, old, nil, nil
	}
	if err := r.save(tx, old, v); err != nil {
		return nil, nil, nil, err
	}
	return old, v, func() {
		if r.after != nil {
			r.after(c, old, v)
		}
	}, nil
}

func (r resource[T]) take(c, tx *Ctx, x any) (func(), error) {
	v := x.(*T)
	if r.parting != nil {
		if err := r.parting(tx, v); err != nil {
			return nil, err
		}
	}
	then := func() {}
	if r.leaving != nil {
		then = r.leaving(tx, v)
	}
	if err := tx.DB.Delete(v).Error; err != nil {
		return nil, err
	}
	then()
	return func() {
		if r.after != nil {
			r.after(c, v, nil)
		}
	}, nil
}

// book is who is who in a station, by name.
type book struct {
	c     *Ctx
	same  bool
	rows  map[string][]any // by part
	label map[string]map[uint]string
	met   func(kind string, id uint) // when somebody wants to know who is named
}

func openBook(c *Ctx, same bool) (*book, error) {
	b := &book{c: c, same: same, rows: map[string][]any{}, label: map[string]map[uint]string{}}
	for _, p := range fileParts {
		if err := b.fill(p); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// fill gives each one its name in the file. When two have the same one, the second is "Rock (2)".
func (b *book) fill(p part) error {
	l, err := p.of.every(b.c)
	if err != nil {
		return err
	}
	names, taken := map[uint]string{}, map[string]bool{}
	for _, v := range l {
		f := reflect.ValueOf(v).Elem().FieldByName(p.field)
		name := ""
		if f.Kind() == reflect.Uint {
			name = b.Name("track", uint(f.Uint()))
		} else {
			name = f.String()
		}
		name = cmp.Or(strings.TrimSpace(name), "-")
		free := name
		for i := 2; taken[free]; i++ {
			free = name + " (" + strconv.Itoa(i) + ")"
		}
		taken[free], names[getID(v)] = true, free
	}
	slices.SortStableFunc(l, func(x, y any) int {
		a, b := names[getID(x)], names[getID(y)]
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	})
	b.rows[p.name], b.label[p.name] = l, names
	return nil
}

func (b *book) of(kind string) map[uint]string {
	for _, p := range fileParts {
		if p.kind == kind {
			return b.label[p.name]
		}
	}
	return nil
}

func (b *book) Same() bool { return b.same }

func (b *book) Name(kind string, id uint) (name string) {
	if b.met != nil {
		b.met(kind, id)
	}
	switch {
	case id == 0:
	case kind == "track":
		b.c.DB.Model(&model.Media{}).Where("id = ? AND storage_id = ?", id, b.c.Station.MediaStorageID).Limit(1).Pluck("path", &name)
	case kind == "station":
		b.c.DB.Model(&model.Station{}).Where("id = ?", id).Limit(1).Pluck("short_name", &name)
	default:
		name = b.of(kind)[id]
	}
	return name
}

func (b *book) ID(kind, name string) (id uint) {
	switch kind {
	case "track":
		b.c.DB.Model(&model.Media{}).Where("path = ? AND storage_id = ?", name, b.c.Station.MediaStorageID).Limit(1).Pluck("id", &id)
	case "station":
		b.c.DB.Model(&model.Station{}).Where("short_name = ?", name).Limit(1).Pluck("id", &id)
	default:
		for i, n := range b.of(kind) {
			if n == name {
				return i
			}
		}
	}
	return id
}

// find is the row with a name in a part.
func (b *book) find(p part, name string) any {
	for _, v := range b.rows[p.name] {
		if b.label[p.name][getID(v)] == name {
			return v
		}
	}
	return nil
}

// page is the whole station.
func (b *book) page() onpaper.Tree {
	st := b.c.Station
	general := onpaper.Tree{}
	out := onpaper.Tree{{Key: "openregia", Value: fileVersion}, {Key: "station", Value: onpaper.Tree{{Key: "name", Value: st.Name}, {Key: "address", Value: st.ShortName}}}, {Key: "general", Value: nil}}
	for _, x := range onpaper.Of(st, b) {
		switch x.Value.(type) {
		case onpaper.Tree, []any:
			out = append(out, x)
		default:
			general = append(general, x)
		}
	}
	out[2].Value = general
	for _, p := range fileParts {
		l := []any{}
		for _, v := range b.rows[p.name] {
			l = append(l, b.entry(p, v))
		}
		out = append(out, onpaper.Pair{Key: p.name, Value: l})
	}
	return out
}

// entry is one thing of a part, with its name first.
func (b *book) entry(p part, v any) onpaper.Tree {
	key := p.key()
	t := onpaper.Tree{{Key: key, Value: b.label[p.name][getID(v)]}}
	for _, x := range onpaper.Of(v, b) {
		if x.Key != key {
			t = append(t, x)
		}
	}
	return t
}

func (p part) key() string {
	return map[string]string{"Name": "name", "DisplayName": "display_name", "Username": "username", "Title": "title", "MediaID": "media"}[p.field]
}

func downloadStation(c *Ctx) error {
	b, err := openBook(c, true)
	if err != nil {
		return err
	}
	t := b.page()
	secrets := secretsOf(c)
	t.Map(func(s string) any { // somebody may have written a password in a description
		if slices.ContainsFunc(secrets, func(x string) bool { return strings.Contains(s, x) }) {
			return onpaper.Left{}
		}
		return s
	})
	out, err := t.Text(c.App.T("the_settings_of_name_in_a_file", "name", core.OneLine(c.Station.Name)), c.App.T("not_written_here"))
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+c.Station.ShortName+`.yaml"`)
	c.W.Header().Set("Cache-Control", "no-store")
	_, err = c.W.Write(out)
	return err
}

// secretsOf is everything that opens something of a station, whatever table it is in.
func secretsOf(c *Ctx) []string {
	out := []string{c.Station.ApiSecret, c.Station.HarborPass, c.Station.Broadcast.StereoToolKey}
	for _, m := range model.All() {
		t := reflect.TypeOf(m).Elem()
		if _, ok := t.FieldByName("StationID"); !ok {
			continue
		}
		var secret []int
		for i := range t.NumField() {
			if f := t.Field(i); f.Type.Kind() == reflect.String && strings.Contains(f.Tag.Get("gorm"), "serializer:secret") {
				secret = append(secret, i)
			}
		}
		if secret == nil {
			continue
		}
		l := reflect.New(reflect.SliceOf(t))
		c.DB.Where("station_id = ?", c.Station.ID).Find(l.Interface())
		for i := range l.Elem().Len() {
			for _, k := range secret {
				out = append(out, l.Elem().Index(i).Field(k).String())
			}
		}
	}
	var hooks []model.Webhook
	c.DB.Where("station_id = ?", c.Station.ID).Find(&hooks)
	for _, w := range hooks {
		for _, t := range core.WebhookTypes {
			for _, f := range t.Fields {
				if v := w.Config[f.Key]; t.Type == w.Type && (f.Type == "password" || !onpaper.Open(v)) && v != "" {
					out = append(out, v)
				}
			}
		}
	}
	return slices.DeleteFunc(out, func(s string) bool { return len(s) < 6 })
}

// fileChange is what the file does to one thing of the station.
type fileChange struct {
	Part   string           `json:"part"`
	Name   string           `json:"name"`
	How    string           `json:"how"` // added, changed, removed
	Fields []onpaper.Change `json:"fields"`
}

type fileNote struct {
	Part string `json:"part"`
	Name string `json:"name"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

var errOnlyLooking = errors.New("only looking")

// taking is a file on its way into a station.
type taking struct {
	c, tx *Ctx
	b     *book
	notes []fileNote
	after []func()
}

func (t *taking) note(part, name string, n *yaml.Node, text string) {
	t.notes = append(t.notes, fileNote{part, name, n.Line, text})
}

// takeStation tells what a file would change, and with ?apply=1 changes it: all together, so it can be undone in one go. What the
// file does not say stays as it is, and with ?remove=1 what it does not have goes away.
func (s *Server) takeStation(c *Ctx) error {
	body, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 4<<20))
	if err != nil {
		return bad("this_file_is_too_large")
	}
	root, err := onpaper.Parse(body)
	if err != nil {
		return &Error{400, err, ""}
	}
	v, _ := strconv.Atoi(textOf(onpaper.Child(root, "openregia")))
	if v == 0 {
		return bad("this_is_not_a_settings_file")
	}
	if v > fileVersion {
		return bad("this_file_was_made_by_a_newer_version")
	}
	from := textOf(onpaper.Child(onpaper.Child(root, "station"), "address"))
	apply, remove := c.Q("apply") == "1", c.Q("remove") == "1"
	t := &taking{c: c, notes: []fileNote{}}
	var changes []fileChange
	err = c.DB.Transaction(func(db *gorm.DB) error {
		tx := *c
		tx.DB, tx.App, tx.Station = db, c.App.In(db), &model.Station{}
		if err := db.First(tx.Station, c.Station.ID).Error; err != nil {
			return err
		}
		t.tx = &tx
		was, err := openBook(&tx, from == c.Station.ShortName)
		if err != nil {
			return err
		}
		before := was.page()
		t.b = was
		period := func(p part) bool { return p.name == "special_periods" }
		if err := t.parts(root, remove, func(p part) bool { return !period(p) }); err != nil {
			return err
		}
		if err := t.station(root); err != nil {
			return err
		}
		if err := t.parts(root, remove, period); err != nil { // after the themes of the station: a period may wear one
			return err
		}
		now, err := openBook(&tx, t.b.same)
		if err != nil {
			return err
		}
		changes = t.compare(before, now)
		if !apply {
			return errOnlyLooking
		}
		return nil
	})
	if err != nil && !errors.Is(err, errOnlyLooking) {
		return err
	}
	if apply && len(changes) > 0 {
		say := map[string]any{}
		for _, x := range changes[:min(len(changes), 60)] {
			say[strings.TrimSuffix(x.Part+" · "+x.Name, " · ")] = "changed"
		}
		c.Audit("update", "station", c.Station.ID, i18n.Note("name_settings_from_a_file", "name", c.Station.Name), say)
		for _, f := range t.after {
			f()
		}
		e := c.App.Engine(c.Station.ID)
		e.Reload()
		e.MarkDirty()
		e.SyncVideo()
		go c.App.MeasureMissing()
	}
	slices.SortStableFunc(t.notes, func(a, b fileNote) int { return a.Line - b.Line })
	return c.JSON(map[string]any{"changes": changes, "notes": t.notes, "applied": apply, "from": textOf(onpaper.Child(onpaper.Child(root, "station"), "name")), "same": from == c.Station.ShortName})
}

func textOf(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// parts goes through what the station has more of. Lineups come after the playlists they are made of.
func (t *taking) parts(root *yaml.Node, remove bool, which func(part) bool) error {
	for _, p := range fileParts {
		n := onpaper.Child(root, p.name)
		if n == nil || n.Tag == "!!null" || !which(p) {
			continue
		}
		if n.Kind != yaml.SequenceNode {
			t.note(p.name, "", n, i18n.Note("this_line_is_not_understood"))
			continue
		}
		if !t.may(p.of.permission(), p.name, n) {
			continue
		}
		items := slices.Clone(n.Content)
		if p.kind == "playlist" {
			group := func(x *yaml.Node) int {
				if textOf(onpaper.Child(x, "source")) == model.SourceGroup {
					return 1
				}
				return 0
			}
			slices.SortStableFunc(items, func(a, b *yaml.Node) int { return group(a) - group(b) })
		}
		seen := map[string]bool{}
		for _, x := range items {
			name := textOf(onpaper.Child(x, p.key()))
			if name == "" || seen[name] {
				why := i18n.Note("this_line_has_no_name")
				if name != "" {
					why = i18n.Note("name_is_there_twice", "name", name)
				}
				t.note(p.name, name, x, why)
				continue
			}
			seen[name] = true
			if err := t.one(p, name, x); err != nil {
				return err
			}
		}
		if remove {
			if err := t.clear(p, seen, n); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *taking) may(perm, name string, n *yaml.Node) bool {
	if core.CanStation(t.c.User, t.c.Station.ID, perm) {
		return true
	}
	t.note(name, "", n, i18n.Note("you_dont_have_permission_to_do"))
	return false
}

// one puts a thing in the station. What is wrong with it is written down, and the others go on.
func (t *taking) one(p part, name string, n *yaml.Node) error {
	old := t.b.find(p, name)
	m, wrong := onpaper.Read(rowType(p), n, t.b)
	for _, x := range wrong {
		t.notes = append(t.notes, fileNote{p.name, name, x.Line, x.Text})
	}
	if old != nil {
		delete(m, p.key()) // it is how it was found
		delete(m, "media_id")
	}
	switch p.kind {
	case "dj":
		if old == nil {
			m["password"] = core.Token(24)
			t.note(p.name, name, n, i18n.Note("choose_a_password_for_this_dj_afterwards"))
		}
	case "announcement":
		if l, ok := m["cities"].([]any); ok && len(l) == 0 {
			m["city"] = ""
		}
	}
	if err := walkWords("", m); err != nil {
		t.note(p.name, name, n, said(err))
		return nil
	}
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var after func()
	err = t.tx.DB.Transaction(func(db *gorm.DB) error {
		in := *t.tx
		in.DB, in.App = db, t.tx.App.In(db)
		was, now, then, err := p.of.put(t.c, &in, old, body, func(a, b any) bool {
			return reflect.DeepEqual(onpaper.Of(a, t.b), onpaper.Of(b, t.b))
		})
		if err != nil {
			return err
		}
		after = then
		if l, ok := now.(*model.Playlist); ok && then != nil {
			w, _ := was.(*model.Playlist)
			t.folders(&in, w, l, n)
		}
		return nil
	})
	if err != nil {
		if e := (*Error)(nil); !errors.As(err, &e) && !refused(err) {
			if _, ok := err.(interface{ In(string) string }); !ok {
				return err
			}
		}
		t.note(p.name, name, n, said(err))
		return nil
	}
	if after == nil {
		return nil
	}
	t.after = append(t.after, after)
	return t.b.fill(p)
}

func rowType(p part) reflect.Type {
	f := reflect.ValueOf(p.of).FieldByName("check") // func(c, old, v *T) error
	return f.Type().In(1).Elem()
}

// said is an error kept for later, when the language of who reads it is known.
func said(err error) string {
	var e *Error
	if errors.As(err, &e) {
		err = e.Err
	}
	var m *i18n.Message
	if errors.As(err, &m) {
		return i18n.Note(m.ID, m.Args...)
	}
	return i18n.Note("invalid_data")
}

// folders links the folders of a playlist, and lets go those that are not in the file.
func (t *taking) folders(c *Ctx, old, p *model.Playlist, n *yaml.Node) {
	var had []model.PlaylistFolder
	if old != nil {
		had = old.Folders
	}
	is := func(path string) func(model.PlaylistFolder) bool {
		return func(f model.PlaylistFolder) bool { return f.Path == path }
	}
	for i := range had {
		if !slices.ContainsFunc(p.Folders, is(had[i].Path)) {
			was := *old
			was.Folders = slices.DeleteFunc(slices.Clone(had), is(had[i].Path))
			dropFolder(c, &was, &had[i])
		}
	}
	for i, f := range p.Folders {
		if p.Source == model.SourceSongs && !slices.ContainsFunc(had, is(f.Path)) && !slices.ContainsFunc(p.Folders[:i], is(f.Path)) {
			c.DB.Create(&model.PlaylistFolder{PlaylistID: p.ID, Path: f.Path})
			c.App.SyncFolder(c.Station.MediaStorageID, p.ID, f.Path)
		}
	}
	var songs int64
	if c.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Count(&songs); old == nil && songs == 0 && p.Source == model.SourceSongs && !p.Smart.Enabled {
		t.note("playlists", p.Name, n, i18n.Note("this_playlist_is_empty_add_its_tracks"))
	}
}

// clear takes away what the file does not have.
func (t *taking) clear(p part, seen map[string]bool, n *yaml.Node) error {
	gone := false
	for _, v := range slices.Clone(t.b.rows[p.name]) {
		name := t.b.label[p.name][getID(v)]
		if seen[name] {
			continue
		}
		if p.stays {
			t.note(p.name, name, n, i18n.Note("it_is_not_in_the_file_but_it_has_a_history"))
			continue
		}
		after, err := p.of.take(t.c, t.tx, v)
		if err != nil {
			return err
		}
		t.after, gone = append(t.after, after), true
	}
	if !gone {
		return nil
	}
	return t.b.fill(p)
}

// stationParts are those of the station itself, with who may change them.
var stationParts = map[string]string{"video": "webhooks", "rotation": "playlists", "energy": "playlists", "consent": "streamers", "forecast": "profile"}

// station puts in place the settings there is only one of.
func (t *taking) station(root *yaml.Node) error {
	st, c, old := t.tx.Station, t.tx, &model.Station{} // a plain copy would share its lists
	if err := c.DB.First(old, st.ID).Error; err != nil {
		return err
	}
	flat := &yaml.Node{Kind: yaml.MappingNode, Line: 1}
	known := []string{"openregia", "station", "general"}
	for _, p := range fileParts {
		known = append(known, p.name)
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Value == "general" && v.Kind == yaml.MappingNode {
			flat.Content = append(flat.Content, v.Content...)
		} else if !slices.Contains(known, k.Value) && t.may(cmp.Or(stationParts[k.Value], "profile"), k.Value, k) {
			flat.Content = append(flat.Content, k, v)
		}
	}
	m, wrong := onpaper.Read(reflect.TypeFor[model.Station](), flat, t.b)
	for _, x := range wrong {
		t.notes = append(t.notes, fileNote{"station", "", x.Line, x.Text})
	}
	if name := textOf(onpaper.Child(onpaper.Child(root, "station"), "name")); t.b.same && name != "" {
		m["name"] = name
	}
	if err := walkWords("", m); err != nil {
		t.note("station", "", root, said(err))
		return nil
	}
	set := func(part string, keys []string, check func() error) {
		some := map[string]any{}
		for _, k := range keys {
			if v, ok := m[k]; ok {
				some[k] = v
			}
		}
		if len(some) == 0 {
			return
		}
		was := *st
		err := func() error {
			for k, dst := range map[string]any{"rotation": &st.Rotation, "energy": &st.Energy, "consent": &st.Consent, "forecast": &st.Forecast} {
				if v, ok := some[k]; ok {
					b, _ := json.Marshal(v)
					return cmp.Or(patch(dst, b), check())
				}
			}
			b, _ := json.Marshal(some)
			if err := patch(st, b); err != nil {
				return err
			}
			if reflect.DeepEqual(onpaper.Of(&was, t.b), onpaper.Of(st, t.b)) { // the check could write what nobody asked for
				return nil
			}
			return check()
		}()
		if err != nil {
			*st = was
			t.note(part, "", cmp.Or(onpaper.Child(root, part), root), said(err))
		}
	}
	set("rotation", []string{"rotation"}, func() error { return core.CheckRotation(&st.Rotation) })
	set("energy", []string{"energy"}, func() error {
		if !st.Energy.Enabled && len(st.Energy.Days) == 0 { // nobody has drawn it yet
			return nil
		}
		return core.CheckEnergy(&st.Energy)
	})
	set("consent", []string{"consent"}, func() (err error) { st.Consent, err = core.CheckConsent(old, st.Consent); return err })
	set("forecast", []string{"forecast"}, func() error { return core.CheckForecast(&st.Forecast) })
	set("video", []string{"video"}, func() error { checkVideo(&st.Video); return nil })
	var rest []string
	for k := range m {
		if stationParts[k] == "" {
			rest = append(rest, k)
		}
	}
	set("general", rest, func() error { return checkProfile(c, old, st) })
	if reflect.DeepEqual(onpaper.Of(old, t.b), onpaper.Of(st, t.b)) && st.Name == old.Name {
		return nil
	}
	if err := c.DB.Save(st).Error; err != nil {
		return err
	}
	if t.c.Station.Host.Enabled != st.Host.Enabled || t.c.Station.Host.Voice != st.Host.Voice {
		t.after = append(t.after, func() { go t.c.App.Engine(st.ID).WakeHost() })
	}
	return nil
}

// compare tells what is different from before, one thing at a time.
func (t *taking) compare(before onpaper.Tree, now *book) []fileChange {
	out := []fileChange{}
	lists := map[string]part{}
	for _, p := range fileParts {
		lists[p.name] = p
	}
	for _, x := range now.page() {
		was := before.Get(x.Key)
		p, ok := lists[x.Key]
		if !ok {
			a, _ := was.(onpaper.Tree)
			b, tree := x.Value.(onpaper.Tree)
			if !tree {
				a, b = onpaper.Tree{{Key: x.Key, Value: was}}, onpaper.Tree{{Key: x.Key, Value: x.Value}}
			}
			if d := onpaper.Diff(a, b); d != nil {
				out = append(out, fileChange{x.Key, "", "changed", d})
			}
			continue
		}
		name := func(v any) string { s, _ := v.(onpaper.Tree).Get(p.key()).(string); return s }
		find := func(l []any, n string) onpaper.Tree {
			for _, v := range l {
				if name(v) == n {
					return v.(onpaper.Tree)
				}
			}
			return nil
		}
		a, b := was.([]any), x.Value.([]any)
		for _, v := range b {
			n := name(v)
			if old := find(a, n); old == nil {
				out = append(out, fileChange{p.name, n, "added", []onpaper.Change{}})
			} else if d := onpaper.Diff(old, v.(onpaper.Tree)); d != nil {
				out = append(out, fileChange{p.name, n, "changed", d})
			}
		}
		for _, v := range a {
			if find(b, name(v)) == nil {
				out = append(out, fileChange{p.name, name(v), "removed", []onpaper.Change{}})
			}
		}
	}
	return out
}
