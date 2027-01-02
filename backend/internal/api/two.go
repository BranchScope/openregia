package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// twoRoutes: the things that take the yes of a second person. What needs it stops in the middle of its own address (see two):
// so there is no other way in, and it holds for the API too.
func (s *Server) twoRoutes() {
	s.handle("GET", "/api/two-yeses", "user", "what_waits_for_a_second_yes", listTwo)
	s.handle("POST", "/api/two-yeses/{id}", "user", "say_yes_or_no_to_what_somebody_asked", s.answerTwo)
	s.handle("PUT", "/api/two-yeses", "super", "choose_what_takes_two_yeses", saveTwo)
	s.handle("GET", station+"/two-yeses", "station:view", "what_takes_two_yeses_in_a_station", listTwo)
	s.handle("PUT", station+"/two-yeses", "station:profile", "choose_what_takes_two_yeses_in_a_station", saveTwo)
}

type twoKey struct{}

// again is the request that somebody said yes to, while it is being done.
func (c *Ctx) again() *model.TwoAsk {
	x, _ := c.R.Context().Value(twoKey{}).(*model.TwoAsk)
	return x
}

// two lets something dangerous go on only when a second person has said yes, where the server or the station wants so. What
// tells them exactly what it is, and has to be the same when it is done.
func (c *Ctx) two(kind string, station uint, what string) error {
	if x := c.again(); x != nil {
		if x.Kind == kind && x.StationID == station && x.What == what {
			return nil
		}
		return bad("it_has_changed_since_it_was_asked")
	}
	if need, _ := c.App.NeedsTwo(kind, station); !need {
		return nil
	}
	x := c.asking(kind, station, what, c.access)
	if len(c.App.Seconds(x, false)) == 0 {
		if alone, err := c.App.MadeAlone(x); err != nil {
			return err
		} else if alone {
			return bad("you_took_it_from_who_could_say_yes")
		}
		return c.oneYes(x)
	}
	return c.askTwo(x)
}

func (c *Ctx) asking(kind string, station uint, what, access string) *model.TwoAsk {
	return &model.TwoAsk{StationID: station, Kind: kind, What: what, Access: access, Method: c.R.Method, Path: c.R.URL.RequestURI(), Body: string(c.sent), UserID: c.User.ID, UserName: cmp.Or(c.User.Name, c.User.Email)}
}

// oneYes goes on alone, because there is nobody else.
func (c *Ctx) oneYes(x *model.TwoAsk) error {
	c.App.Audit(c.User, "action", "two_yeses", "", i18n.Note("one_yes_was_enough_for", "what", x.What), x.StationID, nil)
	return nil
}

func (c *Ctx) askTwo(x *model.TwoAsk) error {
	if len(c.sent) > 1<<20 {
		return bad("invalid_data")
	}
	if err := c.App.AskTwo(x); err != nil {
		return err
	}
	c.App.Audit(c.User, "ask", "two_yeses", itoa(x.ID), x.What, x.StationID, nil)
	return &Error{http.StatusAccepted, i18n.Err("a_second_person_has_to_say_yes"), "two"}
}

// twoLess is two for asking for two yeses less often. The second yes is of somebody who could say it to everything that is turned
// off: otherwise who wants to do one of those things alone would turn it off first.
func (c *Ctx) twoLess(station uint, off []string) error {
	what, all := i18n.Note("ask_for_two_yeses_less_often"), []string{}
	for _, k := range off {
		ways := []string{twoAccess[k]}
		if k == "tracks" && station == 0 { // who can for every station, or else for some
			ways = append(ways, "somewhere:media")
		}
		i := slices.IndexFunc(ways, func(w string) bool { return len(c.App.Seconds(c.asking("rules", station, what, w), false)) > 0 })
		if i >= 0 {
			if !slices.Contains(all, ways[i]) {
				all = append(all, ways[i])
			}
		} else if alone, err := c.App.MadeAlone(c.asking("rules", station, what, ways[len(ways)-1])); err != nil {
			return err
		} else if alone {
			return bad("you_took_it_from_who_could_say_yes")
		}
	}
	x := c.asking("rules", station, what, strings.Join(all, "+"))
	if y := c.again(); y != nil {
		if y.Kind == x.Kind && y.StationID == x.StationID && y.Access == x.Access {
			return nil
		}
		return bad("it_has_changed_since_it_was_asked")
	}
	if len(all) == 0 {
		return c.oneYes(x)
	}
	if len(c.App.Seconds(x, false)) == 0 {
		return bad("nobody_can_say_yes_to_all_of_these")
	}
	return c.askTwo(x)
}

// tally counts how many tracks each person took away in the last hour: one at a time, a thousand times, is a thousand too.
type tally struct {
	mu sync.Mutex
	l  map[string][]removal
}

type removal struct {
	at time.Time
	n  int
}

// take counts n more, unless with those of the last hour they are as many as take a second person. It looks and counts in one go:
// two requests that arrive together would both find room.
func (t *tally) take(key string, n, many int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	l, sum := slices.DeleteFunc(t.l[key], func(x removal) bool { return time.Since(x.at) > time.Hour }), n
	for _, x := range l {
		sum += x.n
	}
	if sum < many {
		l = append(l, removal{time.Now(), n})
	}
	if t.l == nil {
		t.l = map[string][]removal{}
	}
	if t.l[key] = l; len(l) == 0 {
		delete(t.l, key)
	}
	return sum < many
}

// twoTracks is two for taking n tracks away from a station, or from a storage with 0.
func (c *Ctx) twoTracks(station uint, n int, what string) error {
	need, many := c.App.NeedsTwo("tracks", station)
	if !need || n == 0 {
		return nil
	}
	key := fmt.Sprint(c.User.ID, "-", station)
	if c.again() != nil || !c.S.removed.take(key, n, many) {
		return c.two("tracks", station, what)
	}
	return nil
}

// together makes one note of several.
func together(l []string) string {
	if len(l) == 1 {
		return l[0]
	}
	return i18n.Note("one_then_other", "one", l[0], "other", together(l[1:]))
}

// someOf writes the first names of a list.
func someOf(l []string) string {
	if len(l) > 3 {
		return strings.Join(l[:3], ", ") + "…"
	}
	return strings.Join(l, ", ")
}

func listTwo(c *Ctx) error {
	c.App.LateTwo()
	st := uint(0)
	q := c.DB.Omit("Body").Where("result = '' OR done_at > ?", time.Now().AddDate(0, 0, -30))
	if c.Station != nil {
		st = c.Station.ID
		q = q.Where("station_id = ?", st)
	}
	var l []model.TwoAsk
	q.Order("(result <> ''), id DESC").Limit(200).Find(&l)
	type row struct {
		model.TwoAsk
		Mine bool   `json:"mine"`
		Can  bool   `json:"can"`
		Why  string `json:"why"`
	}
	out := []row{}
	for _, x := range l {
		r := row{TwoAsk: x, Mine: x.UserID == c.User.ID}
		err := c.App.MaySecond(c.User, &x)
		r.Can = err == nil && x.Result == ""
		if !r.Mine && !r.Can && x.SecondID != c.User.ID && !core.IsSuper(c.User) && !core.Allowed(c.User, x.Access, x.StationID) {
			continue
		}
		if !r.Mine && err != nil && x.Result == "" {
			r.Why = i18n.Pack(err)
		}
		out = append(out, r)
	}
	kinds := core.TwoKinds
	if st > 0 {
		kinds = core.TwoStationKinds
	}
	can := map[string]bool{} // for what there is somebody who could say the second yes
	for _, k := range kinds {
		can[k] = len(c.App.Seconds(&model.TwoAsk{Kind: k, StationID: st, Access: twoAccess[k], UserID: c.User.ID}, true)) > 0
	}
	return c.JSON(map[string]any{"rule": c.App.TwoRule(st), "server": c.App.TwoRule(0).Kinds, "kinds": kinds, "can": can, "rows": out})
}

// twoAccess is the permission that each thing takes.
var twoAccess = map[string]string{"station": "global:stations", "tracks": "station:media", "backup": "global:backups", "restore": "super", "admins": "super"}

func saveTwo(c *Ctx) error {
	var in struct {
		Kinds []string `json:"kinds"`
		Many  int      `json:"many"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	st, known := uint(0), core.TwoKinds
	if c.Station != nil {
		st, known = c.Station.ID, core.TwoStationKinds
	}
	old := c.App.TwoRule(st)
	now := model.TwoRule{StationID: st, Kinds: []string{}, Many: in.Many}
	if now.Many < 2 || now.Many > 100000 {
		return bad("choose_from_how_many_tracks")
	}
	for _, k := range known {
		if slices.Contains(in.Kinds, k) {
			now.Kinds = append(now.Kinds, k)
		}
	}
	if st == 0 && len(now.Kinds) > 0 && !slices.Contains(now.Kinds, "admins") {
		now.Kinds = append(now.Kinds, "admins")
	}
	off := slices.DeleteFunc(slices.Clone(old.Kinds), func(k string) bool {
		return slices.Contains(now.Kinds, k) && !(k == "tracks" && now.Many > old.Many)
	})
	for _, k := range now.Kinds {
		if !slices.Contains(old.Kinds, k) && len(c.App.Seconds(&model.TwoAsk{Kind: k, StationID: st, Access: twoAccess[k], UserID: c.User.ID}, true)) == 0 {
			return bad("there_is_no_second_person_for_this")
		}
	}
	if len(off) > 0 {
		if err := c.twoLess(st, off); err != nil {
			return err
		}
	}
	if err := c.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&now).Error; err != nil { // Save would take station 0 for a new row
		return err
	}
	c.Audit("update", "two_yeses", "", i18n.Note("what_takes_two_yeses"), map[string]any{"kinds": []any{old.Kinds, now.Kinds}, "many": []any{old.Many, now.Many}})
	return listTwo(c)
}

// answerTwo is the second yes, or the no. With a yes the thing is done now, by who asked it, if they still may.
func (s *Server) answerTwo(c *Ctx) error {
	var in struct{ Yes bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	c.App.LateTwo()
	var x model.TwoAsk
	if err := c.DB.First(&x, c.ID("id")).Error; err != nil {
		return err
	}
	mine := x.UserID == c.User.ID
	if err := c.App.MaySecond(c.User, &x); err != nil && (in.Yes || !mine) {
		if !mine && !core.Allowed(c.User, x.Access, x.StationID) {
			return errNotFound
		}
		return &Error{403, err, ""}
	}
	late := bad("somebody_answered_already_or_it_is_late")
	if x.Result != "" {
		return late
	}
	if !in.Yes {
		if !c.App.TakeTwo(&x, c.User, "no") {
			return late
		}
		c.App.Audit(c.User, "refuse", "two_yeses", itoa(x.ID), x.What, x.StationID, nil)
		c.App.ToldTwo(&x)
		return c.OK()
	}
	if err := signedIn(c); err != nil { // a program that holds the key of somebody is not a second person
		return err
	}
	asker, err := c.App.UserByID(x.UserID)
	if err != nil || c.App.Barred(asker) != nil {
		return bad("who_asked_cannot_come_in_any_more")
	}
	body := x.Body
	if !c.App.TakeTwo(&x, c.User, "yes") {
		return late
	}
	c.App.Audit(c.User, "confirm", "two_yeses", itoa(x.ID), x.What, x.StationID, nil)
	ctx := context.WithValue(context.WithValue(s.app.Context(), asUser{}, asker), twoKey{}, &x)
	r := httptest.NewRequestWithContext(ctx, x.Method, x.Path, strings.NewReader(body))
	r.Header.Set("X-Language", c.Lang())
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code >= 400 || w.Code == http.StatusAccepted {
		var said struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &said)
		x.Result, x.Error = "error", clip(said.Error, 500)
		c.App.DB.Model(&model.TwoAsk{}).Where("id = ?", x.ID).Updates(map[string]any{"result": x.Result, "error": x.Error})
		c.App.ToldTwo(&x)
		return &Error{409, i18n.Err("it_was_not_done_error", "error", x.Error), ""}
	}
	if n := w.Header().Get("X-Change"); n != "" { // two people did it: see core.MadeAlone
		c.App.DB.Exec(`UPDATE audit_logs SET changes = CASE WHEN jsonb_typeof(changes) = 'object' THEN changes ELSE '{}' END || jsonb_build_object('second', ?::text) WHERE change = ?::bigint`, x.SecondName, n)
	}
	c.App.ToldTwo(&x)
	return c.OK()
}
