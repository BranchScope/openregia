package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The audience in the room: who is at the venue takes part from the phone, and a screen there shows everything at once. The
// evening lives in memory, and in a file of the station so that an update in the middle of it changes nothing. When it ends the
// file goes away. What people wrote and who voted for what are never in the database: only the answers to a quiz are, and they lose
// their names with the evening. The totals stay.

const (
	venueFile    = "venue.json"
	venueTurn    = 30 * time.Second        // how long a code stays on the screen
	venueOld     = 2                       // the codes before it that still open the door: there is a line in front of the screen
	venueClap    = 3 * time.Second         // a phone is clapping for so long after a tap
	venueFew     = 4                       // with fewer people than this, one who claps is not a full room
	VenueMost    = 3000                    // phones in an evening
	venueLasts   = 12 * time.Hour          // an evening nobody closed
	venuePages   = 8                       // the same phone with the page open more than once
	venueText    = 200                     // letters in a message
	venueShown   = 30                      // messages on the screen
	venueWaiting = 3                       // messages of the same phone that wait for a yes
	venueQueue   = 300                     // and of all of them
	venuePause   = 5 * time.Second         // between two messages of the same phone
	venueAsked   = 60                      // questions whose result is kept
	venueSigns   = "23456789CFGHJKMPQRVWX" // none that look alike, and no vowels: they make no words
)

var (
	// ErrVenueEnter: this phone has to come in again, with the code that is on the screen now.
	ErrVenueEnter = errors.New("this phone is not in the room")
	// ErrNoEvening: nobody has begun one, or it is over.
	ErrNoEvening = i18n.Err("there_is_no_evening_now")
)

// VenueQuestion is asked to who is there, and everybody sees the answers as they come.
type VenueQuestion struct {
	ID      uint     `json:"id"`
	Text    string   `json:"text"`
	Choices []string `json:"choices"`
	Votes   []int    `json:"votes"`
	Total   int      `json:"total"`
	Open    bool     `json:"open"`
}

type VenueLine struct {
	ID   uint      `json:"id"`
	Name string    `json:"name"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// VenueView is what the screen and the phones show.
type VenueView struct {
	Since    time.Time      `json:"since"`
	People   int            `json:"people"`
	Write    bool           `json:"write"`
	Question *VenueQuestion `json:"question"`
	Lines    []VenueLine    `json:"lines"` // oldest first
}

// Applause grows with how many clap, and not with how fast one of them does.
type Applause struct {
	People int     `json:"people"`
	Level  float64 `json:"level"` // 1: everybody
}

// VenueDesk is what the staff sees.
type VenueDesk struct {
	VenueView
	Key      string      `json:"key"` // opens the screen
	Home     bool        `json:"home"`
	Applause Applause    `json:"applause"`
	Waiting  []VenueLine `json:"waiting"`
}

type phoneLine struct {
	VenueLine
	Phone string `json:"phone"`
}

// evening is what the file keeps until the end.
type evening struct {
	Key      string            `json:"key"`
	Secret   string            `json:"secret"`
	Home     bool              `json:"home"`  // also without the code
	Write    bool              `json:"write"` // messages are accepted
	Question *VenueQuestion    `json:"question"`
	Voters   map[string]int    `json:"voters"` // of this question
	Next     map[string]string `json:"next"`   // the last vote for the next track each one took part in
	Waiting  []phoneLine       `json:"waiting"`
	Lines    []phoneLine       `json:"lines"`
	Quiet    map[string]bool   `json:"quiet"` // who cannot write any more
	LastID   uint              `json:"last_id"`
	Night    model.VenueNight  `json:"night"`
}

type venue struct {
	mu    sync.Mutex
	read  bool
	on    *evening
	here  map[string]int       // the phones that have the page open
	claps map[string]time.Time // when each one clapped
	wrote map[string]time.Time
	stale bool // somebody has to be told
	dirty bool // the file is behind
}

// evening is the one in progress. To be called with mu held.
func (e *Engine) evening() *evening {
	v := &e.venue
	if v.read {
		return v.on
	}
	b, err := os.ReadFile(e.dir(venueFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	v.read = true
	var x evening
	if err != nil || json.Unmarshal(b, &x) != nil || x.Secret == "" {
		return nil
	}
	e.opened(&x)
	return v.on
}

func (e *Engine) opened(x *evening) {
	if x.Voters == nil {
		x.Voters = map[string]int{}
	}
	if x.Next == nil {
		x.Next = map[string]string{}
	}
	if x.Quiet == nil {
		x.Quiet = map[string]bool{}
	}
	v := &e.venue
	v.on, v.stale, v.here, v.claps, v.wrote = x, true, map[string]int{}, map[string]time.Time{}, map[string]time.Time{}
	go e.safely(func() { e.watchVenue(x) })
}

// inVenue does something to the evening, and says so to everybody a moment later.
func (e *Engine) inVenue(do func(v *venue, x *evening) error) error {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	if x == nil {
		return ErrNoEvening
	}
	if err := do(v, x); err != nil {
		return err
	}
	v.stale, v.dirty = true, true
	return nil
}

// byPhone is the same, for who has come in.
func (e *Engine) byPhone(token string, do func(v *venue, x *evening, phone string) error) error {
	return e.inVenue(func(v *venue, x *evening) error {
		p := x.phone(token)
		if p == "" {
			return ErrVenueEnter
		}
		return do(v, x, p)
	})
}

func (x *evening) sign(what string) []byte {
	m := hmac.New(sha256.New, []byte(x.Secret))
	m.Write([]byte(what))
	return m.Sum(nil)
}

func (x *evening) code(at time.Time) string {
	b := x.sign(fmt.Sprint("code ", at.Unix()/int64(venueTurn/time.Second)))[:6]
	for i := range b {
		b[i] = venueSigns[int(b[i])%len(venueSigns)]
	}
	return string(b)
}

func (x *evening) opensWith(code string, now time.Time) bool {
	code = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, strings.ToUpper(code))
	for i := range venueOld + 1 {
		if hmac.Equal([]byte(code), []byte(x.code(now.Add(-time.Duration(i)*venueTurn)))) {
			return true
		}
	}
	return false
}

// A phone is a number drawn by lot, with a signature: after a restart it is still good, and nobody makes one at home.
func (x *evening) token(phone string) string {
	return phone + "." + base64.RawURLEncoding.EncodeToString(x.sign("phone " + phone)[:12])
}

func (x *evening) phone(token string) string {
	p, _, ok := strings.Cut(token, ".")
	if !ok || p == "" || !hmac.Equal([]byte(token), []byte(x.token(p))) {
		return ""
	}
	return p
}

// ---------------------------------------------------------------- the evening

// OpenVenue begins an evening.
func (e *Engine) OpenVenue(home, write bool) error {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	if e.evening() != nil {
		return i18n.Err("there_is_already_an_evening")
	}
	if !v.read { // the file is there and cannot be read: a new one would throw away what it holds
		return errors.New("the file of the evening cannot be read")
	}
	x := &evening{Key: Token(18), Secret: Token(32), Home: home, Write: write, Night: model.VenueNight{StationID: e.id, StartedAt: time.Now(), Asked: []model.VenueAsked{}}}
	if err := e.keepVenue(x); err != nil {
		return err
	}
	e.opened(x)
	return nil
}

func (e *Engine) SetVenue(home, write *bool) error {
	return e.inVenue(func(_ *venue, x *evening) error {
		if home != nil {
			x.Home = *home
		}
		if write != nil {
			x.Write = *write
		}
		return nil
	})
}

// CloseVenue ends it: the totals go to the database, all the rest goes away. by: somebody did, and can close the quiz first.
func (e *Engine) CloseVenue(by bool) (*model.VenueNight, error) {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	if x == nil {
		return nil, ErrNoEvening
	}
	if q := e.Quiz(); by && q != nil && q.Status == "open" { // its winner would have no name
		return nil, i18n.Err("close_the_quiz_first")
	}
	x.retire()
	n := x.Night
	n.EndedAt = time.Now()
	err := e.app.DB.Transaction(func(tx *gorm.DB) error {
		// Who answered a quiz from the room is forgotten now, and not after a month: how many they were stays.
		if err := tx.Exec("UPDATE quiz_answers t SET who = "+nobodyIs+", name = '', contact = '', text = '' WHERE t.place = 'room' AND t.quiz_id IN (SELECT id FROM quizzes WHERE station_id = ?)", e.id).Error; err != nil {
			return err
		}
		if n.People == 0 { // it was only a try
			return nil
		}
		return tx.Create(&n).Error
	})
	if err != nil {
		return nil, err
	}
	if err := os.Remove(e.dir(venueFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("the file of an evening is still there", "station", e.id, "err", err)
	}
	v.on, v.here, v.claps, v.wrote, v.stale, v.dirty = nil, nil, nil, nil, false, false
	e.app.Bus.Publish(e.id, "venue", nil, false)
	return &n, nil
}

func (e *Engine) keepVenue(x *evening) error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	to := e.dir(venueFile)
	return errors.Join(os.MkdirAll(e.dir(), 0o755), os.WriteFile(to+".new", b, 0o600), os.Rename(to+".new", to))
}

// watchVenue tells everybody what changed, twice a second at most however many they are, and keeps the file up to date.
func (e *Engine) watchVenue(x *evening) {
	v := &e.venue
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var told Applause
	for over := false; !over; {
		select {
		case <-tick.C:
		case <-e.app.ctx.Done():
			over = true
		}
		v.mu.Lock()
		if v.on != x {
			v.mu.Unlock()
			return
		}
		view, loud := (*VenueView)(nil), v.applause(time.Now())
		if loud.People > x.Night.Clapping {
			x.Night.Clapping, v.dirty = loud.People, true
		}
		if v.stale {
			v.stale, view = false, x.view(len(v.here))
		}
		if v.dirty {
			if err := e.keepVenue(x); err != nil {
				slog.Warn("the evening was not written down", "station", e.id, "err", err)
			}
			v.dirty = false
		}
		old := time.Since(x.Night.StartedAt) > venueLasts
		v.mu.Unlock()
		if view != nil {
			e.app.Bus.Publish(e.id, "venue", view, false)
		}
		if loud != told {
			told = loud
			e.app.Bus.Publish(e.id, "venue-claps", loud, false)
		}
		if old && !over {
			if _, err := e.CloseVenue(false); err != nil {
				time.Sleep(10 * time.Second)
			}
		}
	}
}

func (v *venue) applause(now time.Time) Applause {
	maps.DeleteFunc(v.claps, func(_ string, at time.Time) bool { return now.Sub(at) > venueClap })
	n := len(v.claps)
	return Applause{People: n, Level: min(1, float64(n)/float64(max(len(v.here), venueFew)))}
}

func (x *evening) view(people int) *VenueView {
	w := &VenueView{Since: x.Night.StartedAt, People: people, Write: x.Write, Lines: plainLines(x.Lines)}
	if x.Question != nil {
		q := *x.Question
		q.Votes = slices.Clone(q.Votes)
		w.Question = &q
	}
	return w
}

func plainLines(l []phoneLine) []VenueLine {
	out := make([]VenueLine, len(l))
	for i, m := range l {
		out[i] = m.VenueLine
	}
	return out
}

// Venue is what everybody sees, nil without an evening.
func (e *Engine) Venue() *VenueView {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	if x := e.evening(); x != nil {
		return x.view(len(v.here))
	}
	return nil
}

func (e *Engine) VenueDesk() *VenueDesk {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	if x == nil {
		return nil
	}
	return &VenueDesk{VenueView: *x.view(len(v.here)), Key: x.Key, Home: x.Home, Applause: v.applause(time.Now()), Waiting: plainLines(x.Waiting)}
}

// VenueFromHome tells whether the public page can invite people who are not there.
func (e *Engine) VenueFromHome() bool {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	return x != nil && x.Home
}

// VenueCode is what the screen shows, and for how long it is the last one.
func (e *Engine) VenueCode(key string) (code string, left time.Duration, ok bool) {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	if x == nil || !hmac.Equal([]byte(key), []byte(x.Key)) {
		return "", 0, false
	}
	now := time.Now()
	return x.code(now), now.Truncate(venueTurn).Add(venueTurn).Sub(now), true
}

// ---------------------------------------------------------------- the phones

// EnterVenue lets a phone in with the code of the screen. One that was already in stays the same phone.
func (e *Engine) EnterVenue(code, was string) (token string, err error) {
	err = e.inVenue(func(_ *venue, x *evening) error {
		if x.phone(was) != "" {
			token = was
			return nil
		}
		if !x.Home && !x.opensWith(code, time.Now()) {
			return i18n.Err("this_code_is_no_longer_good")
		}
		if x.Night.People >= VenueMost {
			return i18n.Err("the_room_is_full")
		}
		x.Night.People++
		token = x.token(Token(9))
		return nil
	})
	return token, err
}

// PhoneInVenue tells whether this phone has come in.
func (e *Engine) PhoneInVenue(token string) error {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	if x := e.evening(); x == nil {
		return ErrNoEvening
	} else if x.phone(token) == "" {
		return ErrVenueEnter
	}
	return nil
}

// HereInVenue counts a phone among those who are there until it leaves.
func (e *Engine) HereInVenue(token string) (leave func(), err error) {
	err = e.byPhone(token, func(v *venue, x *evening, p string) error {
		if v.here[p] >= venuePages {
			return i18n.Err("too_many_attempts_try_again")
		}
		v.here[p]++
		x.Night.Peak = max(x.Night.Peak, len(v.here))
		leave = func() {
			_ = e.inVenue(func(v *venue, now *evening) error {
				if now != x {
					return nil
				}
				if v.here[p]--; v.here[p] <= 0 {
					delete(v.here, p)
				}
				return nil
			})
		}
		return nil
	})
	return leave, err
}

// VoteInVenue takes the answer to the question. Another one replaces it.
func (e *Engine) VoteInVenue(token string, question uint, choice int) error {
	return e.byPhone(token, func(_ *venue, x *evening, p string) error {
		q := x.Question
		if q == nil || !q.Open || q.ID != question {
			return i18n.Err("this_vote_is_over")
		}
		if choice < 0 || choice >= len(q.Votes) {
			return i18n.Err("choose_one_of_the_answers")
		}
		if old, ok := x.Voters[p]; ok {
			q.Votes[old]--
		} else {
			q.Total++
			x.Night.Votes++
		}
		q.Votes[choice]++
		x.Voters[p] = choice
		return nil
	})
}

// NextFromVenue is a vote for the next track, the same everybody votes for: here each phone counts for one, and not each address.
func (e *Engine) NextFromVenue(token, ballot string, choice int) (b *Ballot, err error) {
	err = e.byPhone(token, func(_ *venue, x *evening, p string) (err error) {
		if b, err = e.Vote(ballot, "room "+p, choice); err == nil && x.Next[p] != ballot {
			x.Next[p] = ballot
			x.Night.Votes++
		}
		return err
	})
	return b, err
}

// AnswerFromVenue is an answer to the quiz that is open.
func (e *Engine) AnswerFromVenue(token string, id uint, name, text string) (won bool, err error) {
	phone := ""
	if err := e.byPhone(token, func(_ *venue, _ *evening, p string) error { phone = p; return nil }); err != nil {
		return false, err
	}
	if won, err = e.Answer(id, model.QuizAnswer{Who: "room " + phone, Name: name, Text: text, Place: "room"}); err == nil { // it can close the quiz and draw: not with mu held
		_ = e.inVenue(func(_ *venue, x *evening) error { x.Night.Votes++; return nil })
	}
	return won, err
}

func (e *Engine) ClapInVenue(token string) error {
	v := &e.venue
	v.mu.Lock()
	defer v.mu.Unlock()
	x := e.evening()
	if x == nil {
		return ErrNoEvening
	}
	p := x.phone(token)
	if p == "" {
		return ErrVenueEnter
	}
	v.claps[p] = time.Now() // without telling everybody, and without writing the file
	return nil
}

// WriteInVenue leaves a message: nobody sees it before the station says yes.
func (e *Engine) WriteInVenue(token, name, text string) error {
	name, text = short(OneLine(name), 30), OneLine(text)
	return e.byPhone(token, func(v *venue, x *evening, p string) error {
		mine := 0
		for _, m := range x.Waiting {
			if m.Phone == p {
				mine++
			}
		}
		switch {
		case !x.Write:
			return i18n.Err("messages_are_off")
		case text == "":
			return i18n.Err("write_a_message")
		case len([]rune(text)) > venueText:
			return i18n.Err("the_text_is_too_long")
		case x.Quiet[p]:
			return i18n.Err("you_cannot_write_this_evening")
		case mine >= venueWaiting || len(x.Waiting) >= venueQueue || time.Since(v.wrote[p]) < venuePause:
			return i18n.Err("wait_until_they_read_the_others")
		}
		x.LastID++
		v.wrote[p] = time.Now()
		x.Waiting = append(x.Waiting, phoneLine{VenueLine{ID: x.LastID, Name: name, Text: text, At: time.Now()}, p})
		x.Night.Messages++
		e.app.Bus.Publish(e.id, "venue-desk", nil, false)
		return nil
	})
}

// ---------------------------------------------------------------- the staff

// AskVenue puts a question on the screen, in the place of the one before.
func (e *Engine) AskVenue(text string, choices []string) error {
	text = short(OneLine(text), 160)
	out := []string{}
	for _, c := range choices {
		if c = short(OneLine(c), 60); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if text == "" {
		return i18n.Err("write_the_question")
	}
	if len(out) < 2 || len(out) > 6 {
		return i18n.Err("write_from_two_to_six_answers")
	}
	return e.inVenue(func(_ *venue, x *evening) error {
		x.retire()
		x.LastID++
		x.Question = &VenueQuestion{ID: x.LastID, Text: text, Choices: out, Votes: make([]int, len(out)), Open: true}
		return nil
	})
}

// StopVenueQuestion closes the vote and leaves the result on the screen, or takes it away.
func (e *Engine) StopVenueQuestion(away bool) error {
	return e.inVenue(func(_ *venue, x *evening) error {
		if away {
			x.retire()
		} else if x.Question != nil {
			x.Question.Open = false
		}
		return nil
	})
}

// retire puts the result of the question among the totals, and forgets who chose what.
func (x *evening) retire() {
	if q := x.Question; q != nil && q.Total > 0 && len(x.Night.Asked) < venueAsked {
		x.Night.Asked = append(x.Night.Asked, model.VenueAsked{Question: q.Text, Choices: q.Choices, Votes: q.Votes})
	}
	x.Question, x.Voters = nil, map[string]int{}
}

// PassVenue shows the messages, or throws them away: also those that are on the screen. quiet: that phone does not write any more.
func (e *Engine) PassVenue(ids []uint, yes, quiet bool) error {
	return e.inVenue(func(_ *venue, x *evening) error {
		chosen := func(m phoneLine) bool { return slices.Contains(ids, m.ID) }
		for _, m := range slices.Concat(x.Waiting, x.Lines) {
			if quiet && chosen(m) {
				x.Quiet[m.Phone] = true
			}
		}
		if yes {
			for _, m := range x.Waiting {
				if chosen(m) {
					m.At = time.Now()
					x.Lines = append(x.Lines, m)
					x.Night.Shown++
				}
			}
			x.Lines = x.Lines[max(0, len(x.Lines)-venueShown):]
		} else {
			x.Lines = slices.DeleteFunc(x.Lines, chosen)
		}
		out := chosen
		if quiet {
			out = func(m phoneLine) bool { return chosen(m) || x.Quiet[m.Phone] }
		}
		x.Waiting = slices.DeleteFunc(x.Waiting, out)
		e.app.Bus.Publish(e.id, "venue-desk", nil, false)
		return nil
	})
}

// venues wakes up the evenings that were open before a restart, even if nobody asks for them: after a while they have to end.
func (a *App) venues() {
	for _, e := range a.Engines() {
		e.venue.mu.Lock()
		e.evening()
		e.venue.mu.Unlock()
	}
}
