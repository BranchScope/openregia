package api

import (
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
)

// tapeRoutes: old recordings. See core/tapes.go.
func (s *Server) tapeRoutes() {
	const base, one, piece = station + "/tapes", station + "/tapes/{id}", station + "/tape-pieces/{id}"
	s.handle("GET", base, "station:podcasts", "the_old_recordings_of_the_station", listTapes)
	s.handle("POST", base, "station:podcasts", "bring_an_old_recording", uploadTape)
	s.handle("GET", one, "station:podcasts", "an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		return c.tape(t)
	})
	s.handle("PUT", one, "station:podcasts", "correct_an_old_recording", saveTape)
	s.handle("DELETE", one, "station:podcasts", "delete_an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		if err := c.App.DropTape(t); err != nil {
			return err
		}
		c.Audit("delete", "tape", t.ID, t.Title, nil)
		return c.OK()
	})
	s.handle("POST", one+"/again", "station:podcasts", "mend_an_old_recording_again", againTape)
	s.handle("DELETE", one+"/original", "station:podcasts", "delete_the_original_of_an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		if err := c.App.DropOriginal(t); err != nil {
			return err
		}
		c.Audit("delete", "tape", t.ID, t.Title, map[string]any{"original": t.Name})
		return c.OK()
	})
	s.handle("GET", one+"/audio", "station:podcasts", "listen_to_an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		file := t.CleanPath
		if c.Q("original") == "1" || file == "" {
			file = t.Path
		}
		if file == "" {
			return errNotFound
		}
		d, err := c.App.Driver(c.Station.RecordingsStorageID)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", audio.Mime(file))
		return serveFile(c, d, file, path.Base(file), c.Q("download") == "1")
	})
	s.handle("GET", one+"/words", "station:podcasts", "what_is_said_in_an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		return c.JSON(c.App.TapeWords(t.ID))
	})
	s.handle("PUT", piece, "station:podcasts", "a_piece_of_an_old_recording", savePiece)
	s.handle("DELETE", piece, "station:podcasts", "take_away_a_piece_of_an_old_recording", func(c *Ctx) error {
		p, err := own[model.ArchivePiece](c)
		if err != nil {
			return err
		}
		if err := c.App.DropPiece(c.DB, p); err != nil {
			return err
		}
		c.Audit("delete", "tape_piece", p.ID, p.Title, nil)
		return c.OK()
	})
	s.handle("POST", one+"/pieces", "station:podcasts", "a_new_piece_of_an_old_recording", func(c *Ctx) error {
		t, err := own[model.Tape](c)
		if err != nil {
			return err
		}
		var n int64
		if c.DB.Model(&model.ArchivePiece{}).Where("tape_id = ?", t.ID).Count(&n); n >= 500 {
			return bad("too_many_items")
		}
		p := &model.ArchivePiece{StationID: c.Station.ID, TapeID: t.ID, ByHand: true, CreatedAt: time.Now()}
		return c.keepPiece(t, p, "create")
	})
	s.handle("POST", piece+"/split", "station:podcasts", "divide_a_piece_of_an_old_recording", splitPiece)
}

// tapeRow is a tape in the list.
type tapeRow struct {
	model.Tape
	Original bool           `json:"original"`
	Ready    bool           `json:"mended"`
	Pieces   int            `json:"pieces"`
	Done     int            `json:"confirmed"`
	Work     *core.TapeWork `json:"work"`
}

func tapeRows(c *Ctx, l []model.Tape) []tapeRow {
	ids := make([]uint, len(l))
	for i := range l {
		ids[i] = l[i].ID
	}
	var n []struct {
		TapeID       uint
		Pieces, Done int
	}
	c.DB.Raw(`SELECT tape_id, count(*) pieces, count(*) FILTER (WHERE confirmed) done FROM archive_pieces WHERE tape_id IN ? GROUP BY tape_id`, ids).Scan(&n)
	works := c.App.TapeWorks(l)
	out := make([]tapeRow, len(l))
	for i := range l {
		out[i] = tapeRow{Tape: l[i], Original: l[i].Path != "", Ready: l[i].CleanPath != ""}
		for _, x := range n {
			if x.TapeID == l[i].ID {
				out[i].Pieces, out[i].Done = x.Pieces, x.Done
			}
		}
		if w, ok := works[l[i].ID]; ok {
			out[i].Work = &w
		}
	}
	return out
}

func listTapes(c *Ctx) error {
	q := c.DB.Model(&model.Tape{}).Where("station_id = ?", c.Station.ID)
	for _, w := range strings.Fields(clip(c.Q("q"), 100)) {
		like := "%" + core.Like(w) + "%"
		q = q.Where("(title ILIKE ? OR name ILIKE ? OR day ILIKE ?)", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return err
	}
	// What is waiting for a person comes first, then what is being worked on, then the rest.
	var l []model.Tape
	if err := q.Omit("parts").Order("CASE WHEN state IN ('ready', 'error') AND (state = 'error' OR EXISTS (SELECT 1 FROM archive_pieces p WHERE p.tape_id = tapes.id AND NOT p.confirmed)) THEN 0 WHEN state IN ('sound', 'words') THEN 1 ELSE 2 END, id").
		Offset(c.QInt("offset", 0, 1<<30)).Limit(c.QInt("limit", 50, 100)).Find(&l).Error; err != nil {
		return err
	}
	var all []model.Tape // what is left to do
	c.DB.Select("id", "state", "length", "clean_long", "no_words", "parts").Where("station_id = ? AND state IN ('sound', 'words')", c.Station.ID).Find(&all)
	left := 0.0
	for _, w := range c.App.TapeWorks(all) {
		left += w.Left
	}
	return c.JSON(map[string]any{"rows": tapeRows(c, l), "total": total, "room": c.App.TapeRoom(c.Station), "waiting": len(all), "left": left})
}

func uploadTape(c *Ctx) error {
	name := core.SafeName(path.Base(strings.ReplaceAll(c.Q("name"), "\\", "/")))
	if !audio.IsAudio(name) {
		return bad("name_isnt_a_supported_audio_file", "name", name)
	}
	tmp, err := receiveUpTo(c, itoa(c.User.ID), core.TapeMost)
	if err != nil {
		return err
	}
	if tmp == "" {
		return c.JSON(map[string]any{"done": false})
	}
	defer os.Remove(tmp)
	by := c.User.Name
	if by == "" {
		by = c.User.Email
	}
	t, err := c.App.AddTape(c.Station, name, tmp, by, c.Q("words") == "0")
	if err != nil {
		return err
	}
	c.Audit("create", "tape", t.ID, t.Title, nil)
	c.App.Bus.Publish(c.Station.ID, "tapes", nil, false)
	return c.JSON(map[string]any{"done": true, "tape": t.ID})
}

// pieceView is a piece with who was there.
type pieceView struct {
	model.ArchivePiece
	People   []core.MemoryGuest `json:"people"`
	Subjects []string           `json:"subjects"`
	Said     string             `json:"said"`  // how it begins
	Entry    uint               `json:"entry"` // what the memory says of it
	Open     uint               `json:"open"`  // and where it is in the open archive
}

// tape answers with all there is to know about one.
func (c *Ctx) tape(t *model.Tape) error {
	var l []model.ArchivePiece
	if err := c.DB.Where("tape_id = ?", t.ID).Order("start, id").Find(&l).Error; err != nil {
		return err
	}
	words := c.App.TapeWords(t.ID)
	out := make([]pieceView, len(l))
	for i := range l {
		out[i] = pieceView{ArchivePiece: l[i], People: []core.MemoryGuest{}, Subjects: []string{}, Said: words.Opening(l[i].Start, l[i].Until)}
		if l[i].Confirmed {
			if v := c.App.PieceMemory(&l[i]); v != nil {
				out[i].People, out[i].Subjects, out[i].Entry, out[i].Open = v.People, v.Subjects, v.ID, v.Open
			}
		}
	}
	return c.JSON(map[string]any{"tape": tapeRows(c, []model.Tape{*t})[0], "pieces": out, "words": words != nil, "room": c.App.TapeRoom(c.Station)})
}

func saveTape(c *Ctx) error {
	t, err := own[model.Tape](c)
	if err != nil {
		return err
	}
	var in struct{ Title, Day string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if t.Title = clip(in.Title, 200); t.Title == "" {
		return bad("write_a_title")
	}
	was := t.Day
	if t.Day, err = c.day(in.Day); err != nil {
		return err
	}
	if err := c.DB.Model(t).Select("Title", "Day").Updates(t).Error; err != nil {
		return err
	}
	// The pieces nobody has looked at yet follow it.
	if err := c.DB.Model(&model.ArchivePiece{}).Where("tape_id = ? AND NOT confirmed AND day = ?", t.ID, was).Update("day", t.Day).Error; err != nil {
		return err
	}
	c.Audit("update", "tape", t.ID, t.Title, nil)
	return c.tape(t)
}

// day checks a date that can be only a year.
func (c *Ctx) day(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", nil
	}
	if _, ok := core.DayTime(s, c.Loc()); !ok {
		return "", bad("write_a_date_of_the_past")
	}
	return s, nil
}

func againTape(c *Ctx) error {
	t, err := own[model.Tape](c)
	if err != nil {
		return err
	}
	var in struct {
		Leave   []string `json:"leave"`
		NoWords bool     `json:"no_words"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	leave := []string{}
	for _, x := range []string{"hum", "hiss", "clicks", "sides", "speed"} { // in this order, to compare them
		if slices.Contains(in.Leave, x) {
			leave = append(leave, x)
		}
	}
	if err := c.App.AgainTape(c.DB, t, leave, in.NoWords); err != nil {
		return err
	}
	c.Audit("update", "tape", t.ID, t.Title, map[string]any{"leave": leave})
	return c.OK()
}

func savePiece(c *Ctx) error {
	p, err := own[model.ArchivePiece](c)
	if err != nil {
		return err
	}
	var t model.Tape
	if err := c.DB.Where("station_id = ?", c.Station.ID).First(&t, p.TapeID).Error; err != nil {
		return err
	}
	return c.keepPiece(&t, p, "update")
}

func (c *Ctx) keepPiece(t *model.Tape, p *model.ArchivePiece, op string) error {
	var in struct {
		Start     float64            `json:"start"`
		Until     float64            `json:"until"`
		Title     string             `json:"title"`
		Day       string             `json:"day"`
		Story     string             `json:"story"`
		Confirmed bool               `json:"confirmed"`
		People    []core.MemoryGuest `json:"people"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if t.CleanPath == "" {
		return bad("wait_until_the_file_is_ready")
	}
	in.Until = min(in.Until, t.CleanLong)
	if !(in.Start >= 0 && in.Until-in.Start >= 1) {
		return bad("the_end_has_to_be_after_the_beginning")
	}
	var err error
	if p.Day, err = c.day(in.Day); err != nil {
		return err
	}
	if p.Title = clip(in.Title, 200); p.Title == "" {
		return bad("write_a_title")
	}
	if len(in.People) > 60 {
		return bad("invalid_data")
	}
	for i := range in.People {
		in.People[i].Name = clip(in.People[i].Name, 80)
	}
	in.People = slices.DeleteFunc(in.People, func(g core.MemoryGuest) bool { return g.ID == 0 && g.Name == "" })
	p.Start, p.Until, p.Story, p.Confirmed, p.ByHand = in.Start, in.Until, clipLines(in.Story, 3000), in.Confirmed, true
	if err := c.App.SavePiece(c.DB, p, in.People); err != nil {
		return err
	}
	c.Audit(op, "tape_piece", p.ID, p.Title, nil)
	c.App.Bus.Publish(c.Station.ID, "memory", nil, false)
	return c.tape(t)
}

func splitPiece(c *Ctx) error {
	p, err := own[model.ArchivePiece](c)
	if err != nil {
		return err
	}
	var in struct{ At float64 }
	if err := c.Bind(&in); err != nil {
		return err
	}
	var t model.Tape
	if err := c.DB.Where("station_id = ?", c.Station.ID).First(&t, p.TapeID).Error; err != nil {
		return err
	}
	if !(in.At > p.Start+1 && in.At < p.Until-1) {
		return bad("listen_to_the_piece_and_stop_where_to_divide_it")
	}
	if err := c.App.SplitPiece(c.DB, p, in.At); err != nil {
		return err
	}
	c.Audit("update", "tape_piece", p.ID, p.Title, nil)
	return c.tape(&t)
}

// clipLines is clip for a longer text, which keeps its paragraphs.
func clipLines(s string, n int) string {
	l := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := range l {
		l[i] = clip(l[i], n)
	}
	s = strings.TrimSpace(strings.Join(l, "\n"))
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
