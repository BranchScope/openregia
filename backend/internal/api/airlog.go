package api

import (
	"cmp"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The record of everything that goes on air. It is never for the public: only who has the permission can hear it.
func (s *Server) airRoutes() {
	base := station + "/air"
	s.handle("GET", base, "station:record", "what_was_recorded_on_air_in_a_day", airDay)
	s.handle("PUT", base, "station:record", "choose_how_to_record_what_goes_on_air", setAir)
	s.handle("GET", base+"/moment", "station:record", "where_a_moment_is_in_the_recordings", airMoment)
	s.handle("GET", base+"/piece", "station:record", "take_away_a_piece_of_what_went_on_air", airPiece)
	s.handle("GET", base+"/{id}/sound", "station:record", "listen_to_an_hour_of_what_went_on_air", airSound)
}

var airKbps = []int{32, 48, 64, 96, 128}

func airDay(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	now := time.Now().In(e.Loc())
	from, err := e.AirClock(cmp.Or(c.Q("day"), now.Format(time.DateOnly)), "00:00")
	if err != nil {
		return err
	}
	to := time.Date(from.Year(), from.Month(), from.Day()+1, 0, 0, 0, 0, from.Location())
	st := e.AirState()
	parts := e.AirBetween(from, to)
	holes := []model.AirHole{}
	if since := st.First; since != nil {
		a, b := from, to
		if since.After(a) {
			a = *since
		}
		if b.After(now) {
			if b = now; len(parts) > 0 && parts[len(parts)-1].Open { // it is written a little at a time
				b = parts[len(parts)-1].Ends
			}
		}
		holes = core.AirHoles(parts, a, b)
	}
	type store struct {
		ID   uint    `json:"id"`
		Name string  `json:"name"`
		Free *uint64 `json:"free"` // nil: it is not on this server
	}
	stores := []store{}
	for _, l := range airStores(c) {
		s := store{ID: l.ID, Name: l.Name}
		if free, here := c.App.AirFree(l.ID); here && free < math.MaxUint64 {
			s.Free = &free
		}
		stores = append(stores, s)
	}
	set := airOf(c.Station)
	return c.JSON(map[string]any{"settings": set, "changes": core.CanStation(c.User, c.Station.ID, "profile"), "now": st, "from": from, "to": to, "parts": parts, "holes": holes, "stores": stores, "kbps": airKbps})
}

// airOf are the choices of a station, or the ones it begins with.
func airOf(st *model.Station) model.AirLog {
	s := st.AirLog
	if s.Format == "" {
		s.Format, s.Kbps, s.Days = "opus", 48, 30
	}
	s.StorageID = cmp.Or(s.StorageID, st.RecordingsStorageID)
	return s
}

// airStores are the places where the files can go. Who manages one station does not see those of the others.
func airStores(c *Ctx) (out []model.StorageLocation) {
	q := c.DB.Where("type = ? AND NOT EXISTS (SELECT 1 FROM storage_locations o WHERE o.mirror_id = storage_locations.id OR o.move_to = storage_locations.id)", model.StoreRecordings)
	if !core.CanGlobal(c.User, "stations") {
		q = q.Where("id IN ?", []uint{c.Station.RecordingsStorageID, c.Station.AirLog.StorageID})
	}
	q.Order("id").Find(&out)
	return
}

func setAir(c *Ctx) error {
	if !core.CanStation(c.User, c.Station.ID, "profile") {
		return errDenied
	}
	in := airOf(c.Station)
	if err := c.Bind(&in); err != nil {
		return err
	}
	switch {
	case in.Format != "opus" && in.Format != "mp3" || !slices.Contains(airKbps, in.Kbps):
		return bad("choose_a_format_and_a_quality")
	case in.Days < 1 || in.Days > 3660:
		return bad("keep_it_for_a_day_to_ten_years")
	case !slices.ContainsFunc(airStores(c), func(l model.StorageLocation) bool { return l.ID == in.StorageID }):
		return bad("choose_one_of_the_storages_for_recordings")
	}
	was := c.Station.AirLog
	if err := c.DB.Model(c.Station).Select("AirLog").Updates(&model.Station{AirLog: in}).Error; err != nil {
		return err
	}
	c.Audit("update", "station", c.Station.ID, c.Station.Name, diff(toMap(was), toMap(in)))
	c.App.Engine(c.Station.ID).Reload()
	return c.OK()
}

func airPart(c *Ctx, id uint) (*model.AirPart, error) {
	var p model.AirPart
	if c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&p, id).RowsAffected == 0 {
		return nil, errNotFound
	}
	return &p, nil
}

// airMoment finds the file where a moment is, and how many seconds after its beginning. In a hole, it is the first sound after it.
func airMoment(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	at, err := e.AirClock(c.Q("day"), c.Q("at"))
	if err != nil {
		return err
	}
	l := e.AirBetween(at, at.AddDate(0, 0, 1))
	if len(l) == 0 {
		return bad("nothing_was_recorded_then")
	}
	return c.JSON(map[string]any{"id": l[0].ID, "begins": l[0].Begins, "offset": max(at.Sub(l[0].Begins).Seconds(), 0)})
}

func airSound(c *Ctx) error {
	p, err := airPart(c, c.ID("id"))
	if err != nil {
		return err
	}
	c.W.Header().Set("Cache-Control", "private, no-store")
	if p.Path == "" {
		if strings.HasSuffix(p.File, ".ogg") {
			c.W.Header().Set("Content-Type", "audio/ogg")
		}
		http.ServeFile(c.W, c.R, p.File)
		return nil
	}
	d, err := c.App.Driver(p.StorageID)
	if err != nil {
		return err
	}
	return serveFile(c, d, p.Path, p.Path, false)
}

var airCutting = make(chan struct{}, 2) // pieces being prepared at the same time

func airPiece(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	from, err := e.AirClock(c.Q("day"), c.Q("from"))
	if err != nil {
		return err
	}
	to, err := e.AirClock(c.Q("day"), c.Q("to"))
	if err != nil {
		return err
	}
	if !to.After(from) { // after midnight
		to = to.AddDate(0, 0, 1)
	}
	if now := time.Now(); to.After(now) {
		to = now
	}
	if to.Sub(from) > core.AirPiece {
		return bad("a_piece_is_three_hours_long_at_most")
	}
	if !to.After(from) || len(e.AirBetween(from, to)) == 0 {
		return bad("nothing_was_recorded_then")
	}
	select {
	case airCutting <- struct{}{}:
		defer func() { <-airCutting }()
	default:
		return bad("other_pieces_are_being_prepared")
	}
	h := c.W.Header()
	h.Set("Content-Type", "audio/mpeg")
	h.Set("Cache-Control", "private, no-store")
	if c.Q("listen") == "" {
		h.Set("Content-Disposition", contentDisposition(c.Station.Name+" "+from.Format("2006-01-02 15.04.05")+" - "+to.In(e.Loc()).Format("15.04.05")+".mp3"))
		c.Audit("action", "station", c.Station.ID, c.Station.Name, map[string]any{"from": from, "to": to})
	}
	if c.R.Method == http.MethodHead {
		return nil
	}
	w := &begun{w: c.W}
	if err := e.AirCut(c.R.Context(), from, to, w); err != nil && !w.some {
		h.Del("Content-Disposition")
		return err
	}
	return nil
}

// begun knows whether an answer has begun: from then on an error cannot be told any more.
type begun struct {
	w    io.Writer
	some bool
}

func (x *begun) Write(b []byte) (int, error) { x.some = true; return x.w.Write(b) }
