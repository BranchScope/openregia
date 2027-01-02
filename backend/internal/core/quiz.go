package core

import (
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Quizzes: a question on air, answers from the page and from the comments of the lives, and a winner. One at a time.

const (
	quizResult = 45 * time.Second    // how long the video shows who won
	quizKept   = 30 * 24 * time.Hour // then who answered, and how to reach them, is forgotten
)

type quiz struct {
	mu   sync.Mutex
	open *model.Quiz // or the last one closed, while its result is shown
	read bool
}

// Quiz is the one that is open, or that has just closed. nil: none.
func (e *Engine) Quiz() *model.Quiz {
	z := &e.quiz
	z.mu.Lock()
	defer z.mu.Unlock()
	if !z.read { // after a restart it goes on
		var q model.Quiz
		if r := e.app.DB.Where("station_id = ? AND status = 'open'", e.id).Order("id DESC").Limit(1).Find(&q); r.Error == nil {
			if z.read = true; r.RowsAffected > 0 {
				z.open = &q
			}
		}
	}
	if q := z.open; q != nil && (q.Status == "open" || time.Since(*q.ClosedAt) < quizResult) {
		c := *q
		return &c
	}
	return nil
}

func (e *Engine) setQuiz(q *model.Quiz) {
	e.quiz.mu.Lock()
	e.quiz.open, e.quiz.read = q, true
	e.quiz.mu.Unlock()
	e.app.Bus.Publish(e.id, "quiz", QuizView(e.Quiz()), true)
	e.RefreshVideo()
}

// PublicQuiz is what the listeners know about it: never the answer before the end, and never how to reach somebody.
type PublicQuiz struct {
	ID       uint       `json:"id"`
	Question string     `json:"question"`
	Choices  []string   `json:"choices"`
	Prize    string     `json:"prize"`
	Mode     string     `json:"mode"`
	Contact  bool       `json:"contact"`
	Open     bool       `json:"open"`
	ClosesAt *time.Time `json:"closes_at"`
	Answer   string     `json:"answer"`
	Winner   string     `json:"winner"`
	Asked    int64      `json:"asked"` // when, in seconds: asked again it starts over, and who had answered can do it once more
}

func QuizView(q *model.Quiz) *PublicQuiz {
	if q == nil {
		return nil
	}
	v := &PublicQuiz{ID: q.ID, Question: q.Question, Choices: q.Choices, Prize: q.Prize, Mode: q.Mode, Contact: q.Contact, Open: q.Status == "open", ClosesAt: q.ClosesAt}
	if v.Choices == nil {
		v.Choices = []string{}
	}
	if q.OpenedAt != nil {
		v.Asked = q.OpenedAt.Unix()
	}
	if !v.Open {
		if len(q.Answers) > 0 {
			v.Answer = q.Answers[0]
		}
		if q.Winner != nil {
			v.Winner = q.Winner.Name
		}
	}
	return v
}

// CheckQuiz puts a quiz in order before it is saved.
func CheckQuiz(q *model.Quiz) error {
	list := func(l []string, most int) []string {
		out := []string{}
		for _, s := range l {
			if s = short(OneLine(strings.TrimSpace(s)), 120); s != "" && len(out) < most {
				out = append(out, s)
			}
		}
		return out
	}
	q.Question, q.Prize = short(strings.TrimSpace(q.Question), 300), short(strings.TrimSpace(q.Prize), 200)
	q.Choices, q.Answers = list(q.Choices, 4), list(q.Answers, 20)
	q.Minutes = max(0, min(q.Minutes, 7*24*60))
	if q.Mode != "first" {
		q.Mode = "draw"
	}
	switch {
	case q.Question == "":
		return i18n.Err("write_the_question")
	case len(q.Choices) == 1:
		return i18n.Err("a_choice_needs_at_least_two")
	case q.Mode == "first" && len(q.Answers) == 0:
		return i18n.Err("without_an_answer_only_a_draw")
	}
	if len(q.Choices) > 0 {
		for _, a := range q.Answers {
			if !Guessed(q.Choices, a) {
				return i18n.Err("the_answer_is_not_among_the_choices")
			}
		}
	}
	return nil
}

// OpenQuiz asks the question.
func (e *Engine) OpenQuiz(q *model.Quiz) error {
	if x := e.Quiz(); x != nil && x.Status == "open" {
		return i18n.Err("another_quiz_is_open")
	}
	now := time.Now()
	q.Status, q.OpenedAt, q.ClosesAt, q.ClosedAt, q.WinnerID, q.Winner, q.Passed = "open", &now, nil, nil, nil, nil, nil
	if q.Minutes > 0 {
		q.ClosesAt = Ptr(now.Add(time.Duration(q.Minutes) * time.Minute))
	}
	err := e.app.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("quiz_id = ?", q.ID).Delete(&model.QuizAnswer{}).Error; err != nil { // asked again: it starts over
			return err
		}
		return tx.Save(q).Error
	})
	if err != nil {
		return err
	}
	c := *q
	e.setQuiz(&c)
	return nil
}

var errAnswered = i18n.Err("you_have_already_answered")

// Answer takes the answer of somebody. right is known only when the first right one wins: otherwise they wait for the end.
func (e *Engine) Answer(id uint, a model.QuizAnswer) (won bool, err error) {
	q := e.Quiz()
	if q == nil || q.Status != "open" || id > 0 && q.ID != id || q.ClosesAt != nil && time.Now().After(*q.ClosesAt) {
		return false, i18n.Err("the_quiz_is_closed")
	}
	a.QuizID, a.CreatedAt = q.ID, time.Now()
	a.Text, a.Name, a.Contact = short(OneLine(strings.TrimSpace(a.Text)), 200), short(OneLine(strings.TrimSpace(a.Name)), 60), short(OneLine(strings.TrimSpace(a.Contact)), 120)
	if a.Text == "" {
		return false, i18n.Err("write_your_answer")
	}
	a.Right = len(q.Answers) == 0 || Guessed(q.Answers, a.Text)
	r := e.app.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&a)
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected == 0 {
		return false, errAnswered
	}
	if a.Right && q.Mode == "first" {
		w, err := e.CloseQuiz(q.ID)
		return err == nil && w.Winner != nil && w.Winner.ID == a.ID, nil
	}
	e.app.Bus.Publish(e.id, "quiz-answers", nil, false)
	return false, nil
}

// CloseQuiz ends it and finds the winner.
func (e *Engine) CloseQuiz(id uint) (*model.Quiz, error) {
	var q model.Quiz
	now := time.Now()
	r := e.app.DB.Model(&model.Quiz{}).Where("id = ? AND station_id = ? AND status = 'open'", id, e.id).Updates(map[string]any{"status": "closed", "closed_at": now}) // of two that arrive together, only one goes on
	if r.Error != nil {
		return nil, r.Error
	}
	if err := e.app.DB.First(&q, id).Error; err != nil {
		return nil, err
	}
	if r.RowsAffected == 0 {
		e.app.QuizWinner(&q)
		return &q, nil
	}
	err := e.drawWinner(&q)
	c := q
	e.setQuiz(&c) // it is over even if the winner could not be found: for that there is "draw another one"
	if err != nil {
		return nil, err
	}
	time.AfterFunc(quizResult+time.Second, func() {
		if e.Quiz() == nil {
			e.app.Bus.Publish(e.id, "quiz", nil, true)
			e.RefreshVideo()
		}
	})
	return &q, nil
}

// DrawAgain picks another winner, when the first one does not answer.
func (e *Engine) DrawAgain(q *model.Quiz) error {
	if q.Status != "closed" {
		return i18n.Err("the_quiz_is_still_open")
	}
	return e.drawWinner(q)
}

// drawWinner gives the prize to the first who guessed, or to one of them by lot. Whoever already won and did not answer is out.
func (e *Engine) drawWinner(q *model.Quiz) error {
	var ids []uint
	if err := e.app.DB.Model(&model.QuizAnswer{}).Where(`quiz_id = ? AND "right"`, q.ID).Order("id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	if q.WinnerID != nil {
		q.Passed = append(q.Passed, *q.WinnerID)
	}
	ids = slices.DeleteFunc(ids, func(id uint) bool { return slices.Contains(q.Passed, id) })
	if len(ids) == 0 {
		if len(q.Passed) > 0 {
			return i18n.Err("nobody_else_answered_right")
		}
		return nil
	}
	n := 0
	if q.Mode == "draw" { // nobody must be able to foresee a prize
		x, err := rand.Int(rand.Reader, big.NewInt(int64(len(ids))))
		if err != nil {
			return err
		}
		n = int(x.Int64())
	}
	q.WinnerID = &ids[n]
	e.app.QuizWinner(q)
	return e.app.DB.Model(q).Select("WinnerID", "Passed").Updates(q).Error
}

// QuizWinner fills in who won.
func (a *App) QuizWinner(q *model.Quiz) {
	if q.WinnerID == nil {
		return
	}
	var w model.QuizAnswer
	if r := a.DB.Limit(1).Find(&w, *q.WinnerID); r.Error == nil && r.RowsAffected > 0 {
		q.Winner = &w
	}
}

// quizFromChat tells whether a comment was an answer. What does not look like one stays a comment.
func (e *Engine) quizFromChat(m *ChatMessage) {
	q := e.Quiz()
	if q == nil || !q.Chat || q.Status != "open" {
		return
	}
	text := m.Text
	if len(q.Choices) > 0 {
		if s := chatVote.FindStringSubmatch(strings.TrimSpace(text)); s != nil {
			if n := int(s[1][0] - '1'); n < len(q.Choices) {
				text = q.Choices[n]
			}
		}
		if !Guessed(q.Choices, text) {
			return
		}
	} else if len(q.Answers) > 0 && !Guessed(q.Answers, text) {
		return // they can try again: in a chat people talk about it
	}
	if _, err := e.Answer(q.ID, model.QuizAnswer{Who: m.Platform + " " + m.Author, Name: m.Author, Text: text, Place: m.Platform}); err != nil && !errors.Is(err, errAnswered) {
		return
	}
}

// quizzes closes those whose time is over. It runs every few seconds.
func (a *App) quizzes() {
	for _, e := range a.Engines() {
		e.quiz.mu.Lock()
		q := e.quiz.open
		over := q != nil && q.Status == "open" && q.ClosesAt != nil && time.Now().After(*q.ClosesAt)
		e.quiz.mu.Unlock()
		if over {
			_, _ = e.CloseQuiz(q.ID)
		}
	}
}

// cleanQuizzes forgets who answered, a month after.
func (a *App) cleanQuizzes() {
	a.DB.Exec("DELETE FROM quiz_answers WHERE quiz_id IN (SELECT id FROM quizzes WHERE status = 'closed' AND closed_at < ?)", time.Now().Add(-quizKept))
}

// quizCard is how the video shows it. The question stays for a while, then comes back every minute: it covers a part of the picture.
func (e *Engine) quizCard(now time.Time) *video.Comment {
	q := e.Quiz()
	if q == nil || !q.Video {
		return nil
	}
	if q.Status == "open" {
		if since := now.Sub(*q.OpenedAt); since > 40*time.Second && since%time.Minute > 20*time.Second {
			return nil
		}
		label := i18n.Key("quiz_answer_on_the_page")
		if q.Chat {
			label = i18n.Key("quiz_answer_in_the_comments")
		}
		text := q.Question
		for i, c := range q.Choices {
			text += "  " + utoa(uint(i+1)) + ". " + c
		}
		return &video.Comment{Author: e.app.T(i18n.Key(label)), Text: text}
	}
	text := e.app.T("nobody_guessed_it")
	if q.Winner != nil {
		text = e.app.T("name_wins", "name", q.Winner.Name)
	}
	if len(q.Answers) > 0 {
		text = q.Answers[0] + ". " + text
	}
	return &video.Comment{Author: q.Question, Text: text}
}

// Guessed tells whether a text contains one of the answers, forgiving accents, capital letters and a slip of the finger.
func Guessed(answers []string, text string) bool {
	said := plain(text)
	if len(said) == 0 || len(said) > 40 {
		return false
	}
	for _, a := range answers {
		want := plain(a)
		n := len(want)
		for i := 0; n > 0 && i+n <= len(said); i++ {
			if alike(strings.Join(said[i:i+n], " "), strings.Join(want, " ")) {
				return true
			}
		}
		if n > 0 && alike(strings.Join(said, ""), strings.Join(want, "")) { // "wonder wall"
			return true
		}
	}
	return false
}

// plain are the words of a text, without anything that changes from one keyboard to another.
func plain(s string) []string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	if out, _, err := transform.String(t, s); err == nil {
		s = out
	}
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// alike forgives one wrong letter in a word of five, two in one of ten. Two letters swapped are one mistake. Numbers must be right.
func alike(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	most := min(len(y)/5, 2)
	if most == 0 || max(len(x)-len(y), len(y)-len(x)) > most || strings.ContainsAny(b, "0123456789") {
		return false
	}
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range y {
		d[0][j+1] = j + 1
	}
	for i := range x {
		for j := range y {
			cost := 1
			if x[i] == y[j] {
				cost = 0
			}
			d[i+1][j+1] = min(d[i][j+1]+1, d[i+1][j]+1, d[i][j]+cost)
			if i > 0 && j > 0 && x[i] == y[j-1] && x[i-1] == y[j] {
				d[i+1][j+1] = min(d[i+1][j+1], d[i-1][j-1]+1)
			}
		}
	}
	return d[len(x)][len(y)] <= most
}
