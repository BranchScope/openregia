package api

import (
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// What the listeners take part in: the weekly chart, the quizzes, the dedications. And the page with what went on air day by day.

var quizzes = resource[model.Quiz]{
	path: "quizzes", perm: "studio", class: "quiz", name: func(q *model.Quiz) string { return q.Question },
	defaults: func(_ *Ctx, q *model.Quiz) {
		q.Mode, q.Minutes, q.Chat, q.Video, q.Contact = "draw", 10, true, true, true
	},
	check: func(_ *Ctx, old, q *model.Quiz) error {
		q.Status = "draft"
		if old != nil {
			if old.Status == "open" {
				return bad("close_the_quiz_before_changing_it")
			}
			q.Status = old.Status
			q.OpenedAt, q.ClosesAt, q.ClosedAt, q.WinnerID, q.Passed = old.OpenedAt, old.ClosesAt, old.ClosedAt, old.WinnerID, old.Passed
		} else {
			q.OpenedAt, q.ClosesAt, q.ClosedAt, q.WinnerID, q.Passed = nil, nil, nil, nil, nil
		}
		return core.CheckQuiz(q)
	},
	leaving: func(c *Ctx, q *model.Quiz) func() {
		if q.Status == "open" {
			_, _ = c.App.Engine(c.Station.ID).CloseQuiz(q.ID)
		}
		return func() {}
	},
	show: func(c *Ctx, list []*model.Quiz) {
		type count struct {
			QuizID       uint
			Total, Right int64
		}
		ids := []uint{0}
		for _, q := range list {
			ids = append(ids, q.ID)
		}
		var ns []count
		c.DB.Raw(`SELECT quiz_id, count(*) AS total, count(*) FILTER (WHERE "right") AS "right" FROM quiz_answers WHERE quiz_id IN ? GROUP BY 1`, ids).Scan(&ns)
		by := map[uint]count{}
		for _, n := range ns {
			by[n.QuizID] = n
		}
		for _, q := range list {
			q.Total, q.Right = by[q.ID].Total, by[q.ID].Right
			c.App.QuizWinner(q)
		}
	},
	hide: func(q *model.Quiz) {
		if q.Answers = []string{}; q.Winner != nil {
			q.Winner.Contact = ""
		}
	},
}

func (s *Server) gameRoutes() {
	register(s, quizzes)
	s.handle("POST", station+"/quizzes/{id}/open", "station:studio", "ask_the_question_of_a_quiz", quizDo(func(e *core.Engine, q *model.Quiz) error { return e.OpenQuiz(q) }))
	s.handle("POST", station+"/quizzes/{id}/close", "station:studio", "close_a_quiz_and_find_the_winner", quizDo(func(e *core.Engine, q *model.Quiz) error {
		x, err := e.CloseQuiz(q.ID)
		if err == nil {
			*q = *x
		}
		return err
	}))
	s.handle("POST", station+"/quizzes/{id}/again", "station:studio", "draw_another_winner", quizDo(func(e *core.Engine, q *model.Quiz) error { return e.DrawAgain(q) }))
	s.handle("GET", station+"/quizzes/{id}/answers", "station:studio", "answers_to_a_quiz", quizAnswers)

	s.handle("PUT", station+"/reports/requests/{id}", "station:broadcast", "let_everybody_read_a_dedication", approveDedication)

	s.handle("GET", station+"/chart", "station:view", "the_weekly_chart", chart)
	s.handle("POST", station+"/chart/air", "station:broadcast", "broadcast_the_chart_now", airChart)
}

func quizDo(do func(*core.Engine, *model.Quiz) error) Handler {
	return func(c *Ctx) error {
		q, err := quizzes.find(c)
		if err != nil {
			return err
		}
		if err := do(c.App.Engine(c.Station.ID), q); err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("update", "quiz", q.ID, q.Question, nil)
		return quizzes.answer(c, q)
	}
}

func quizAnswers(c *Ctx) error {
	q, err := quizzes.find(c)
	if err != nil {
		return err
	}
	out := []model.QuizAnswer{}
	if err := c.DB.Where("quiz_id = ?", q.ID).Order("id").Limit(1000).Find(&out).Error; err != nil {
		return err
	}
	return c.JSON(out)
}

func approveDedication(c *Ctx) error {
	var in struct{ Approved bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).ApproveDedication(c.ID("id"), in.Approved); err != nil {
		return &Error{400, err, ""}
	}
	return c.OK()
}

func chart(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	now, err := e.ChartNow()
	if err != nil {
		return err
	}
	weeks := []model.ChartWeek{}
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("made_at DESC").Limit(12).Find(&weeks).Error; err != nil {
		return err
	}
	e.ChartArt(now)
	for i := range weeks {
		e.ChartArt(weeks[i].Rows)
	}
	if now == nil {
		now = []model.ChartRow{}
	}
	return c.JSON(map[string]any{"now": now, "weeks": weeks, "next": e.NextChart(), "voices": c.App.BotsOn()})
}

// airChart broadcasts it now: the last one that was closed or, without, the one of these days.
func airChart(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	w := e.LastChart()
	if w == nil {
		var err error
		if w, err = e.CloseChart(); err != nil {
			return err
		}
		if w == nil {
			return bad("nobody_has_voted_this_week")
		}
	}
	if !e.Running() {
		return bad("the_station_isnt_on_air")
	}
	if c.Station.Chart.Voice == "" || !c.App.BotsOn() {
		if err := e.AirChart(w); err != nil {
			return &Error{400, err, ""}
		}
	} else {
		go e.AirChartLater(w) // the voice needs some time
	}
	c.Audit("update", "station", c.Station.ID, i18n.Note("the_weekly_chart_goes_on_air"), nil)
	return c.OK()
}

// ------------------------------------------------ for everybody

func publicChart(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	if !c.Station.Chart.Enabled {
		return c.JSON(nil)
	}
	w := e.LastChart()
	if w == nil {
		return c.JSON(map[string]any{"rows": []int{}, "next": e.NextChart()})
	}
	e.ChartArt(w.Rows)
	type row struct {
		Place  int    `json:"place"`
		Was    int    `json:"was"`
		Weeks  int    `json:"weeks"`
		Title  string `json:"title"`
		Artist string `json:"artist"`
		Art    string `json:"art"`
	}
	rows := make([]row, 0, len(w.Rows))
	for _, r := range w.Rows { // how many votes it takes is not everybody's business
		rows = append(rows, row{r.Place, r.Was, r.Weeks, r.Title, r.Artist, r.Art})
	}
	return c.JSON(map[string]any{"rows": rows, "made_at": w.MadeAt, "next": e.NextChart()})
}

func publicQuiz(c *Ctx) error {
	return c.JSON(core.QuizView(c.App.Engine(c.Station.ID).Quiz()))
}

func (s *Server) answerQuiz(c *Ctx) error {
	var in struct{ Name, Contact, Text string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return bad("write_your_name")
	}
	if !s.limit.Allow("quiz:"+c.Net(), 20, 10*time.Minute) {
		return errSlow
	}
	won, err := c.App.Engine(c.Station.ID).Answer(c.ID("id"), model.QuizAnswer{Who: "page " + c.IPHash(), Name: in.Name, Contact: in.Contact, Text: in.Text, Place: "page"})
	if err != nil {
		return &Error{400, err, ""}
	}
	return c.JSON(map[string]bool{"won": won})
}

const daysBack = 92

// publicDay is what went on air in a day, or where a title was in the last three months.
func (s *Server) publicDay(c *Ctx) error {
	st, e := c.Station, c.App.Engine(c.Station.ID)
	if st.HideDays || st.HistoryItems == 0 {
		return errNotFound
	}
	now := time.Now().In(c.Loc())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.Loc())
	first := today.AddDate(0, 0, -daysBack)
	if text := clip(c.Q("find"), 80); text != "" {
		if !s.limit.Allow("find:"+c.Net(), 60, 10*time.Minute) {
			return errSlow
		}
		rows, err := e.Aired(first, now, text)
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"rows": rows})
	}
	day := today
	if d, err := time.ParseInLocation("2006-01-02", c.Q("date"), c.Loc()); err == nil && !d.Before(first) && !d.After(today) {
		day = d
	}
	rows, err := e.Aired(day, day.AddDate(0, 0, 1), "")
	if err != nil {
		return err
	}
	oldest := e.FirstAired(first)
	return c.JSON(map[string]any{"date": day.Format("2006-01-02"), "today": today.Format("2006-01-02"), "first": oldest.In(c.Loc()).Format("2006-01-02"), "rows": rows})
}
