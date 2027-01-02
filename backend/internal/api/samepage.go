package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Two on the same page: who else has the same thing open, what they have just changed, and how two changes of the same thing both stay.
// Who is where is only in memory, and only while the page is open: whoever is alone costs one request for each page they open.

func (s *Server) samePageRoutes() {
	s.handle("POST", station+"/here", "station:view", "say_which_page_is_open", s.sayHere)
}

// hereKinds are the things two people can have open together, with the permission it takes to see them and where they are kept.
var hereKinds = map[string]struct{ perm, table string }{
	"playlists": {"view", "playlists"}, "rundowns": {"view", "rundowns"}, "shows": {"view", "shows"}, "clocks": {"view", "clocks"}, "prepared": {"studio", "prepared_shows"},
}

// tab is a page open in a browser, for as long as its channel is.
type tab struct {
	station, user uint
	name, at, on  string
	open          int
}

type hub struct {
	mu   sync.Mutex
	tabs map[string]*tab
}

type companion struct {
	Name string `json:"name"`
	Me   bool   `json:"me"` // the same account, in another window
	On   string `json:"on"` // the item they are writing in
}

var tabName = regexp.MustCompile(`^[A-Za-z0-9]{8,40}$`)

// tabKey names a page of this person: nobody can speak for the page of another.
func (c *Ctx) tabKey(name string) string {
	if c.User == nil || !tabName.MatchString(name) {
		return ""
	}
	return strconv.FormatUint(uint64(c.User.ID), 10) + "-" + name
}

// enter remembers a page as long as its channel is open.
func (s *Server) enter(c *Ctx, key string) func() {
	h := &s.here
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tabs == nil {
		h.tabs = map[string]*tab{}
	}
	x := h.tabs[key]
	if x == nil {
		x = &tab{}
		h.tabs[key] = x
	}
	if x.station != c.Station.ID {
		x.station, x.at, x.on = c.Station.ID, "", ""
	}
	x.user, x.name = c.User.ID, cmp.Or(c.User.Name, "?")
	x.open++
	return func() {
		h.mu.Lock()
		at := ""
		if x.open--; x.open == 0 {
			at = x.at
			delete(h.tabs, key)
		}
		h.mu.Unlock()
		s.sayWho(at, "")
	}
}

// on is everybody who has a thing open.
func (h *hub) on(at string) map[string]tab {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]tab{}
	for k, x := range h.tabs {
		if at != "" && x.at == at {
			out[k] = *x
		}
	}
	return out
}

// around is who else is there, for one of them: a person once, also with more than one window.
func around(all map[string]tab, key string) []companion {
	out := []companion{}
	seen := map[uint]int{}
	for _, k := range slices.Sorted(maps.Keys(all)) {
		x := all[k]
		if k == key {
			continue
		}
		i, ok := seen[x.user]
		if !ok {
			i = len(out)
			seen[x.user], out = i, append(out, companion{Name: x.name, Me: x.user == all[key].user})
		}
		out[i].On = cmp.Or(out[i].On, x.on)
	}
	return out
}

// sayWho tells those who have a thing open who is there now.
func (s *Server) sayWho(at, but string) {
	all := s.here.on(at)
	for k, x := range all {
		if k != but {
			s.app.Bus.Tell(x.station, "here", map[string]any{"at": at, "people": around(all, k)}, k)
		}
	}
}

func (s *Server) sayHere(c *Ctx) error {
	var in struct {
		At string `json:"at"` // playlists/12, or nothing for whoever has closed it
		On string `json:"on"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.At != "" {
		kind, id, _ := strings.Cut(in.At, "/")
		k, ok := hereKinds[kind]
		n, err := strconv.ParseUint(id, 10, 32)
		if !ok || err != nil || in.At != kind+"/"+strconv.FormatUint(n, 10) || len(in.On) > 60 {
			return bad("invalid_data")
		}
		if !core.CanStation(c.User, c.Station.ID, k.perm) {
			return errDenied
		}
		var have int64
		if err := c.DB.Table(k.table).Where("id = ? AND station_id = ?", n, c.Station.ID).Count(&have).Error; err != nil {
			return err
		}
		if have == 0 {
			return errNotFound
		}
	}
	key, h := c.tabKey(c.R.Header.Get("X-Tab")), &s.here
	h.mu.Lock()
	x := h.tabs[key]
	if x == nil || x.station != c.Station.ID { // its channel is not open yet: the page says it again when it is
		h.mu.Unlock()
		return c.JSON(map[string]any{"people": []companion{}})
	}
	was := x.at
	x.at, x.on = in.At, in.On
	h.mu.Unlock()
	if was != in.At {
		s.sayWho(was, "")
	}
	s.sayWho(in.At, key)
	return c.JSON(map[string]any{"people": around(h.on(in.At), key)})
}

// tellChange tells whoever has a thing open that somebody has changed it. What changed is read from what is kept to put it back.
func (s *Server) tellChange(c *Ctx, change *core.Change) {
	if c.quiet || !change.Wrote() {
		return
	}
	key, others := c.tabKey(c.R.Header.Get("X-Tab")), false
	s.here.mu.Lock()
	for k, x := range s.here.tabs {
		others = others || k != key && x.at != ""
	}
	s.here.mu.Unlock()
	if !others {
		return
	}
	var l []struct {
		Tbl, Row string
		Gone     bool
	}
	s.app.DB.Raw(`SELECT DISTINCT tbl, coalesce(coalesce(new, old)->>(CASE WHEN tbl IN ('playlist_media', 'playlist_folders', 'schedule_items') THEN 'playlist_id' ELSE 'id' END), '') AS row, new IS NULL AS gone
		FROM openregia_undo WHERE change = ? AND tbl IN ('playlists', 'playlist_media', 'playlist_folders', 'schedule_items', 'rundowns', 'shows', 'clocks', 'prepared_shows')`, change.ID).Scan(&l)
	gone := map[string]bool{}
	for _, x := range l {
		kind, whole := "playlists", false
		for name, k := range hereKinds {
			if k.table == x.Tbl {
				kind, whole = name, true
			}
		}
		at := kind + "/" + x.Row
		gone[at] = gone[at] || whole && x.Gone
	}
	for at, g := range gone {
		for k, x := range s.here.on(at) {
			if k != key {
				s.app.Bus.Tell(x.station, "changed", map[string]any{"at": at, "by": c.User.Name, "me": x.user == c.User.ID, "gone": g}, k)
			}
		}
	}
}

var rowLocks [64]sync.Mutex

// lockRow keeps two changes of the same thing one after the other, from when it is read to when it is saved. Never take two together.
func lockRow(table string, id uint) func() {
	m := &rowLocks[(uint(len(table))*7+id)%uint(len(rowLocks))]
	m.Lock()
	return m.Unlock
}

// onlyMine leaves in what somebody sends only what they have changed since they read it, which comes back in "_base", and tells whether
// one of those things was changed by somebody else too. Without "_base" nothing is touched.
func onlyMine(body []byte, row any) (mine []byte, both bool) {
	var in struct {
		Base map[string]json.RawMessage `json:"_base"`
	}
	sent := map[string]json.RawMessage{}
	if json.Unmarshal(body, &in) != nil || in.Base == nil || json.Unmarshal(body, &sent) != nil {
		return body, false
	}
	delete(sent, "_base")
	now, skip := toMap(row), derived(reflect.Indirect(reflect.ValueOf(row)).Type())
	for k, raw := range sent {
		if protected[k] || slices.Contains(skip, k) {
			continue
		}
		was, mine := sense(in.Base[k]), sense(raw)
		if reflect.DeepEqual(was, mine) {
			delete(sent, k)
			continue
		}
		if x := alike(now[k]); !reflect.DeepEqual(x, was) && !reflect.DeepEqual(x, mine) {
			both = true
		}
	}
	mine, _ = json.Marshal(sent)
	return mine, both
}

func sense(raw json.RawMessage) (v any) {
	_ = json.Unmarshal(raw, &v)
	return alike(v)
}

// alike takes away what makes two equal things look different: nothing and an empty list, the same moment written in two ways, and
// the numbers of the rows that are written again at every change.
func alike(v any) any {
	switch x := v.(type) {
	case []any:
		if len(x) == 0 {
			return nil
		}
		for i := range x {
			x[i] = alike(x[i])
		}
	case map[string]any:
		for k, y := range x {
			if y = alike(y); y == nil || k == "id" {
				delete(x, k)
			} else {
				x[k] = y
			}
		}
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return t.UTC().Truncate(time.Microsecond).String()
		}
	}
	return v
}

// clash gives back how the thing is now: the page puts the two changes together and sends them again.
func (c *Ctx) clash(now any) error {
	c.code = http.StatusConflict
	return c.JSON(map[string]any{"error": i18n.Error(c.Lang(), i18n.Err("somebody_else_has_just_changed_it")), "code": "both", "now": now})
}

// mineOnly does the same for what is not a resource: the rest of the body stays to be read.
func (c *Ctx) mineOnly(row any) (both bool, err error) {
	b, err := readBody(c)
	if err != nil {
		return false, err
	}
	b, both = onlyMine(b, row)
	c.R.Body = io.NopCloser(bytes.NewReader(b))
	return both, nil
}

// nameItems gives a name to the items of a rundown that have none: the one it had before, when it can be recognized.
func nameItems(old, items []model.RundownItem) {
	used := map[string]bool{}
	for i := range items {
		if x := &items[i]; len(x.ID) > 40 || used[x.ID] {
			x.ID = ""
		} else {
			used[x.ID] = true
		}
	}
	for i := range items {
		x := &items[i]
		if x.ID != "" {
			continue
		}
		for _, y := range old {
			if !used[y.ID] && y.Kind == x.Kind && y.Title == x.Title {
				x.ID = y.ID
				break
			}
		}
		x.ID = cmp.Or(x.ID, core.Token(6))
		used[x.ID] = true
	}
}

// moved puts one track after another. When that one was taken away in the meantime, it goes before the one that followed.
func moved(ids []uint, id, after, before uint) []uint {
	at := slices.Index(ids, id)
	if at < 0 {
		return ids
	}
	rest := slices.Delete(slices.Clone(ids), at, at+1)
	to := slices.Index(rest, after) + 1
	if to == 0 && after != 0 {
		if to = slices.Index(rest, before); to < 0 {
			return ids
		}
	}
	return slices.Insert(rest, to, id)
}
