package core

import (
	"cmp"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The listeners' room: a chat next to the player. What is on the page is kept in memory, so that a thousand people who come in
// together do not ask the database anything, and the news leave in groups: one for everybody, however many messages it holds.

const (
	roomShown   = 100                    // messages on the page
	roomEvery   = 700 * time.Millisecond // between a group of news and the next
	roomText    = 300                    // letters in a message
	roomWaiting = 5                      // messages of the same person that wait for a yes
	roomQueue   = 500                    // and of everybody
	roomSlowest = 10 * time.Minute
)

// ErrRoomEnter: the page comes in again, with the nickname it remembers.
var ErrRoomEnter = errors.New("nobody in the room has this key")

type room struct {
	mu    sync.Mutex
	read  bool
	lines []RoomLine // oldest first
	news  RoomNews
	last  map[uint]time.Time // when each person wrote, for those who have to wait
	timer *time.Timer
}

// RoomLine is a message as everybody sees it.
type RoomLine struct {
	ID    uint      `json:"id"`
	Nick  string    `json:"nick"`
	Text  string    `json:"text"`
	Staff bool      `json:"staff"`
	At    time.Time `json:"at"`
}

// RoomRules are what people need to know before they write.
type RoomRules struct {
	Free    bool   `json:"free"`
	Links   bool   `json:"links"`
	Paused  bool   `json:"paused"`
	Slow    int    `json:"slow"`
	Keep    int    `json:"keep"`
	Welcome string `json:"welcome"`
}

// RoomNews is what changed since the last time.
type RoomNews struct {
	Add   []RoomLine `json:"add,omitempty"`
	Gone  []uint     `json:"gone,omitempty"`
	Empty bool       `json:"empty,omitempty"` // before the ones added
	Rules *RoomRules `json:"rules,omitempty"`
	Off   bool       `json:"off,omitempty"`
}

func roomRules(c model.RoomConfig) *RoomRules {
	return &RoomRules{Free: c.Free, Links: c.Links, Paused: c.Paused, Slow: c.Slow, Keep: c.Keep, Welcome: c.Welcome}
}

// Room is what the page shows: nil when there is no room.
func (e *Engine) Room() (*RoomRules, []RoomLine) {
	c := e.Current().Room
	if !c.Enabled {
		return nil, nil
	}
	r := &e.room
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load(e)
	old := time.Now().Add(-time.Duration(c.Keep) * time.Hour)
	return roomRules(c), slices.DeleteFunc(slices.Clone(r.lines), func(l RoomLine) bool { return l.At.Before(old) })
}

func (r *room) load(e *Engine) {
	if r.read {
		return
	}
	var l []model.RoomMessage
	if e.app.DB.Where("station_id = ? AND shown_at IS NOT NULL", e.id).Order("shown_at DESC, id DESC").Limit(roomShown).Find(&l).Error != nil {
		return
	}
	r.read, r.lines = true, []RoomLine{}
	for _, m := range slices.Backward(l) {
		r.lines = append(r.lines, roomLine(&m))
	}
}

func roomLine(m *model.RoomMessage) RoomLine {
	return RoomLine{ID: m.ID, Nick: m.Nick, Text: m.Text, Staff: m.PersonID == nil, At: *m.ShownAt}
}

// tellRoom notes what changed and sends it a moment later, with what comes in the meantime.
func (e *Engine) tellRoom(change func(r *room)) {
	r := &e.room
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load(e)
	change(r)
	if r.timer == nil {
		r.timer = time.AfterFunc(roomEvery, func() {
			r.mu.Lock()
			n := r.news
			r.news, r.timer = RoomNews{}, nil
			maps.DeleteFunc(r.last, func(_ uint, at time.Time) bool { return time.Since(at) > roomSlowest })
			r.mu.Unlock()
			if len(n.Add) > 0 || len(n.Gone) > 0 || n.Empty || n.Rules != nil || n.Off {
				e.app.Bus.Publish(e.id, "room", n, true)
			}
			e.app.Bus.Publish(e.id, "room-desk", nil, false)
		})
	}
}

func (r *room) add(l ...RoomLine) {
	r.lines, r.news.Add = append(r.lines, l...), append(r.news.Add, l...)
	r.lines = r.lines[max(0, len(r.lines)-roomShown):]
}

func (r *room) drop(ids []uint) {
	out := func(l RoomLine) bool { return slices.Contains(ids, l.ID) }
	r.lines, r.news.Add = slices.DeleteFunc(r.lines, out), slices.DeleteFunc(r.news.Add, out)
	r.news.Gone = append(r.news.Gone, ids...) // also those that were never shown: who wrote them stops waiting
}

// RoomChanged tells the pages that are open about new settings.
func (e *Engine) RoomChanged() {
	c := e.Current().Room
	e.tellRoom(func(r *room) { r.news.Rules, r.news.Off = roomRules(c), !c.Enabled })
}

// EnterRoom gives a nickname to somebody. Who has no key gets one.
func (e *Engine) EnterRoom(key, nick, net string) (string, error) {
	c, db := e.Current().Room, e.app.DB
	nick = strings.Join(strings.Fields(OneLine(nick)), " ")
	if err := e.goodNick(nick, &c); err != nil {
		return "", err
	}
	var p model.RoomPerson
	if key == "" || db.Where("station_id = ? AND key_hash = ?", e.id, HashToken(key)).First(&p).Error != nil {
		key = Token(24)
		p = model.RoomPerson{StationID: e.id, KeyHash: HashToken(key)}
	}
	if err := roomOut(&p, time.Now()); err != nil {
		return "", err
	}
	p.Nick, p.Plain, p.Net, p.SeenAt = nick, look(nick), net, time.Now()
	if err := db.Save(&p).Error; errors.Is(err, gorm.ErrDuplicatedKey) {
		return "", i18n.Err("somebody_has_this_nickname")
	} else if err != nil {
		return "", err
	}
	return key, nil
}

// roomOut tells somebody why they cannot write.
func roomOut(p *model.RoomPerson, now time.Time) error {
	switch {
	case p.BannedUntil != nil && p.BannedUntil.After(now):
		return i18n.Err("you_cannot_write_in_this_room_any_more")
	case p.MutedUntil != nil && p.MutedUntil.After(now):
		return i18n.Err("you_can_write_again_in_n_minutes", "minutes", int(p.MutedUntil.Sub(now)/time.Minute)+1)
	}
	return nil
}

// SayInRoom writes a message. It appears at once only in a room that is free.
func (e *Engine) SayInRoom(key, text, net string) (*model.RoomMessage, error) {
	c, db, now := e.Current().Room, e.app.DB, time.Now()
	if c.Paused {
		return nil, i18n.Err("nobody_can_write_right_now")
	}
	var p model.RoomPerson
	if db.Where("station_id = ? AND key_hash = ?", e.id, HashToken(key)).First(&p).Error != nil {
		return nil, ErrRoomEnter
	}
	if err := roomOut(&p, now); err != nil {
		return nil, err
	}
	text, err := goodText(text, &c)
	if err != nil {
		return nil, err
	}
	m := &model.RoomMessage{StationID: e.id, PersonID: &p.ID, Nick: p.Nick, Text: text, CreatedAt: now}
	if c.Free {
		var banned int64 // whoever comes back with another nickname does not go on as before
		if err := db.Model(&model.RoomPerson{}).Where("station_id = ? AND net = ? AND banned_until > ?", e.id, net, now).Count(&banned).Error; err != nil {
			return nil, err
		}
		if banned == 0 {
			m.ShownAt = &now
		}
	}
	if m.ShownAt == nil {
		var all, own int64
		db.Model(&model.RoomMessage{}).Where("station_id = ? AND shown_at IS NULL", e.id).Count(&all)
		db.Model(&model.RoomMessage{}).Where("person_id = ? AND shown_at IS NULL", p.ID).Count(&own)
		if all >= roomQueue || own >= roomWaiting {
			return nil, i18n.Err("too_many_messages_are_waiting")
		}
	}
	if !e.room.turn(p.ID, time.Duration(c.Slow)*time.Second) {
		return nil, i18n.Err("one_message_every_n_seconds", "seconds", c.Slow)
	}
	if err := db.Create(m).Error; err != nil {
		return nil, err
	}
	db.Model(&p).Updates(map[string]any{"seen_at": now, "net": net})
	e.tellRoom(func(r *room) {
		if m.ShownAt != nil {
			r.add(roomLine(m))
		}
	})
	return m, nil
}

// turn tells whether enough time went by since this person wrote.
func (r *room) turn(id uint, every time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		r.last = map[uint]time.Time{}
	}
	if time.Since(r.last[id]) < every {
		return false
	}
	r.last[id] = time.Now()
	return true
}

// StaffSays writes as who keeps order: at once, also while nobody else can.
func (e *Engine) StaffSays(name, text string) error {
	now := time.Now()
	if text = tidyText(text); text == "" {
		return i18n.Err("write_a_message")
	}
	m := &model.RoomMessage{StationID: e.id, Nick: name, Text: text, ShownAt: &now, CreatedAt: now}
	if err := e.app.DB.Create(m).Error; err != nil {
		return err
	}
	e.tellRoom(func(r *room) { r.add(roomLine(m)) })
	return nil
}

// PassRoom says yes or no to some messages. A no deletes them, also when they are already on the page.
func (e *Engine) PassRoom(ids []uint, yes bool) error {
	now := time.Now()
	var l []model.RoomMessage
	q := e.app.DB.Model(&l).Clauses(clause.Returning{}).Where("station_id = ? AND id IN ?", e.id, ids)
	if !yes {
		return e.dropRoom(q.Delete(&l).Error, l)
	}
	if err := q.Where("shown_at IS NULL").Update("shown_at", now).Error; err != nil {
		return err
	}
	slices.SortFunc(l, func(a, b model.RoomMessage) int { return cmp.Compare(a.ID, b.ID) })
	e.tellRoom(func(r *room) {
		for _, m := range l {
			r.add(roomLine(&m))
		}
	})
	return nil
}

func (e *Engine) dropRoom(err error, l []model.RoomMessage) error {
	if err != nil || len(l) == 0 {
		return err
	}
	ids := make([]uint, len(l))
	for i, m := range l {
		ids[i] = m.ID
	}
	e.tellRoom(func(r *room) { r.drop(ids) })
	return nil
}

// forgetSaid deletes what somebody wrote. id: only that message.
func (e *Engine) forgetSaid(person, id uint) error {
	var l []model.RoomMessage
	q := e.app.DB.Clauses(clause.Returning{}).Where("person_id = ?", person)
	if id > 0 {
		q = q.Where("id = ?", id)
	}
	return e.dropRoom(q.Delete(&l).Error, l)
}

// EmptyRoom deletes every message, also those that wait.
func (e *Engine) EmptyRoom() error {
	if err := e.app.DB.Where("station_id = ?", e.id).Delete(&model.RoomMessage{}).Error; err != nil {
		return err
	}
	e.tellRoom(func(r *room) {
		r.lines, r.news = []RoomLine{}, RoomNews{Empty: true, Rules: r.news.Rules, Off: r.news.Off}
	})
	return nil
}

// RoomPerson mutes somebody, bans them, or lets them write again. A ban takes away what they wrote.
func (e *Engine) RoomPerson(id uint, mute, ban time.Duration) error {
	var p model.RoomPerson
	if err := e.app.DB.Where("station_id = ?", e.id).First(&p, id).Error; err != nil {
		return err
	}
	until := func(d time.Duration) *time.Time {
		if d <= 0 {
			return nil
		}
		t := time.Now().Add(d)
		return &t
	}
	if err := e.app.DB.Model(&p).Updates(map[string]any{"muted_until": until(mute), "banned_until": until(ban)}).Error; err != nil {
		return err
	}
	e.tellRoom(func(*room) {})
	if ban > 0 {
		return e.forgetSaid(p.ID, 0)
	}
	return nil
}

// LeaveRoom deletes what somebody wrote, and them too. Of who was muted or banned the key stays, without the nickname, until the time is over.
func (e *Engine) LeaveRoom(key string, only uint) error {
	var p model.RoomPerson
	if err := e.app.DB.Where("station_id = ? AND key_hash = ?", e.id, HashToken(key)).First(&p).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	} else if err != nil { // who asked to be forgotten must know that it did not happen
		return err
	}
	if only > 0 {
		return e.forgetSaid(p.ID, only)
	}
	return e.forgetPerson(&p)
}

func (e *Engine) forgetPerson(p *model.RoomPerson) error {
	if err := e.forgetSaid(p.ID, 0); err != nil {
		return err
	}
	if roomOut(p, time.Now()) != nil {
		return e.app.DB.Model(p).Updates(map[string]any{"nick": "", "plain": "-" + strconv.Itoa(int(p.ID))}).Error
	}
	return e.app.DB.Delete(p).Error
}

// DeskLine is a message as who keeps order sees it.
type DeskLine struct {
	RoomLine
	Person uint `json:"person"`
	Again  bool `json:"again"` // it comes from the connection of somebody who was banned
}

type DeskPerson struct {
	ID          uint       `json:"id"`
	Nick        string     `json:"nick"`
	MutedUntil  *time.Time `json:"muted_until"`
	BannedUntil *time.Time `json:"banned_until"`
}

type RoomDesk struct {
	Waiting []DeskLine   `json:"waiting"` // oldest first
	Count   int64        `json:"count"`   // how many they are
	Lines   []DeskLine   `json:"lines"`   // newest first
	People  []DeskPerson `json:"people"`  // muted or banned
}

func (e *Engine) RoomDesk() (*RoomDesk, error) {
	db, now := e.app.DB, time.Now()
	d := &RoomDesk{Waiting: []DeskLine{}, Lines: []DeskLine{}, People: []DeskPerson{}}
	if err := db.Model(&model.RoomMessage{}).Where("station_id = ? AND shown_at IS NULL", e.id).Count(&d.Count).Error; err != nil {
		return nil, err
	}
	lines := `SELECT m.id, m.nick, m.text, m.person_id IS NULL AS staff, COALESCE(m.shown_at, m.created_at) AS at, COALESCE(m.person_id, 0) AS person,
		EXISTS (SELECT 1 FROM room_people p JOIN room_people b ON b.station_id = p.station_id AND b.net = p.net AND b.id <> p.id AND b.banned_until > ? WHERE p.id = m.person_id) AS again
		FROM room_messages m WHERE m.station_id = ? AND m.shown_at IS `
	if err := db.Raw(lines+`NULL ORDER BY m.id LIMIT 100`, now, e.id).Scan(&d.Waiting).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(lines+`NOT NULL ORDER BY m.shown_at DESC, m.id DESC LIMIT 100`, now, e.id).Scan(&d.Lines).Error; err != nil {
		return nil, err
	}
	return d, db.Model(&model.RoomPerson{}).Where("station_id = ? AND (muted_until > ? OR banned_until > ?)", e.id, now, now).Order("id DESC").Limit(200).Scan(&d.People).Error
}

// tendRooms deletes the messages whose time is over, and who has not written for as long.
func (a *App) tendRooms() {
	for _, e := range a.Engines() {
		keep := e.Current().Room.Keep
		if keep == 0 {
			continue
		}
		old := time.Now().Add(-time.Duration(keep) * time.Hour)
		var l []model.RoomMessage
		_ = e.dropRoom(a.DB.Clauses(clause.Returning{}).Where("station_id = ? AND COALESCE(shown_at, created_at) < ?", e.id, old).Delete(&l).Error, l)
		a.DB.Where("station_id = ? AND seen_at < ? AND (muted_until IS NULL OR muted_until < now()) AND (banned_until IS NULL OR banned_until < now())", e.id, old).Delete(&model.RoomPerson{})
	}
}

// CheckRoom puts the settings in order before they are saved.
func CheckRoom(c *model.RoomConfig) {
	c.Slow = max(0, min(c.Slow, int(roomSlowest/time.Second)))
	c.Keep = max(1, min(c.Keep, 30*24))
	c.Welcome = short(strings.TrimSpace(Clean(c.Welcome)), 300)
	words := []string{}
	for _, w := range c.Words {
		if w = strings.ToLower(short(OneLine(w), 60)); len(plain(w)) > 0 && !slices.Contains(words, w) && len(words) < 1000 {
			words = append(words, w)
		}
	}
	c.Words = words
}

// ---------------------------------------------------------------- what people write

// twins are the letters that are used to write a word so that it looks the same and is not.
var twins = strings.NewReplacer("0", "o", "1", "i", "l", "i", "3", "e", "4", "a", "5", "s", "7", "t", "8", "b", "@", "a", "$", "s", "|", "i", "!", "i", "€", "e",
	"а", "a", "е", "e", "о", "o", "р", "p", "с", "c", "у", "y", "х", "x", "к", "k", "м", "m", "т", "t", "в", "b", "н", "h", "і", "i", "ѕ", "s", "ј", "j",
	"α", "a", "ο", "o", "ρ", "p", "ν", "v", "κ", "k", "τ", "t", "ι", "i", "ε", "e", "υ", "u", "χ", "x")

// look is a name as the eye reads it in a hurry.
func look(s string) string { return strings.Join(plain(twins.Replace(strings.ToLower(s))), "") }

// titles say that somebody is of the station.
var titles = []string{"admin", "administrator", "amministratore", "amministratrice", "moderator", "moderatore", "moderatrice", "mod", "staff", "openregia", "regia"}

// withoutTitles is a name without what somebody adds to pass for the real one: "the real DJ Anna", "Anna official".
func withoutTitles(s string) string {
	extra := append([]string{"dj", "radio", "official", "ufficiale", "real", "the", "vero", "vera", "il", "la"}, titles...)
	w := slices.DeleteFunc(plain(twins.Replace(strings.ToLower(s))), func(w string) bool { return slices.ContainsFunc(extra, func(x string) bool { return look(x) == w }) })
	return strings.Join(w, "")
}

// impostor tells whether a nickname would pass for the station, for who works there or for one of these people.
func impostor(nick, station string, people []string) bool {
	n, s := look(nick), look(station)
	if s != "" && (n == s || len([]rune(s)) > 4 && strings.Contains(n, s)) || slices.ContainsFunc(titles, func(t string) bool { return look(t) == n }) {
		return true
	}
	bare := withoutTitles(nick)
	if bare == "" { // nothing but titles
		return true
	}
	return slices.ContainsFunc(append(people, station), func(p string) bool { x := withoutTitles(p); return x != "" && x == bare || look(p) == n })
}

func (e *Engine) goodNick(nick string, c *model.RoomConfig) error {
	if n := len([]rune(nick)); n < 2 || n > 24 || look(nick) == "" || strings.ContainsFunc(nick, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && !strings.ContainsRune(" _-.'’", r)
	}) {
		return i18n.Err("a_nickname_has_2_to_24_letters")
	}
	if refusedWord(nick, c.Words) || hasLink(nick) {
		return i18n.Err("this_nickname_is_not_accepted")
	}
	var djs []string
	if err := e.app.DB.Model(&model.Streamer{}).Where("station_id = ?", e.id).Pluck("display_name", &djs).Error; err != nil {
		return err
	}
	if impostor(nick, e.Current().Name, djs) {
		return i18n.Err("this_nickname_belongs_to_the_station")
	}
	return nil
}

func goodText(s string, c *model.RoomConfig) (string, error) {
	switch s = tidyText(s); {
	case s == "":
		return "", i18n.Err("write_a_message")
	case !c.Links && hasLink(s):
		return "", i18n.Err("links_are_not_accepted_here")
	case refusedWord(s, c.Words):
		return "", i18n.Err("a_word_here_is_not_accepted")
	}
	return s, nil
}

// tidyText is a message on one line, without the signs that nobody sees and without towers of accents.
func tidyText(s string) string {
	marks := 0
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) && r != '\ufe0f' {
			if marks++; marks > 2 {
				return -1
			}
			return r
		}
		if marks = 0; unicode.Is(unicode.Cf, r) && r != '\u200d' { // the last one holds some emoji together
			return -1
		}
		return r
	}, OneLine(s))
	return short(strings.Join(strings.Fields(s), " "), roomText)
}

var links = regexp.MustCompile(`(?i)://|\bwww\.|[\pL\d-]+\.(com|net|org|info|biz|xyz|app|dev|site|online|shop|store|club|link|live|top|gg|tv|ly|eu|uk|de|fr|es|ru|cn|br|pl|nl|ch|us|ca|io|co)\b|[\pL\d-]+\.\pL{2,}/|\S@\S+\.\pL{2,}`)

func hasLink(s string) bool { return links.MatchString(s) }

var shouts = regexp.MustCompile(`[!|]+(\s|$)`) // at the end of a word these are not letters

// stretched tells whether a word is another one, maybe with some letters held longer: "baaad" is "bad", but "as" is not "ass".
// open: it can go on after that.
func stretched(said, word string, open bool) bool {
	s, w := []rune(said), []rune(word)
	run := func(l []rune, i int) int {
		n := 0
		for i+n < len(l) && l[i+n] == l[i] {
			n++
		}
		return n
	}
	i := 0
	for j := 0; j < len(w); {
		if i >= len(s) || s[i] != w[j] || run(s, i) < run(w, j) {
			return false
		}
		i, j = i+run(s, i), j+run(w, j)
	}
	return open || i == len(s)
}

// refusedWord tells whether a text holds one of these words. "word*" is also what begins that way. Letters apart, repeated or
// changed for a sign that looks like them do not help.
func refusedWord(text string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	lower := twins.Replace(shouts.ReplaceAllString(strings.ToLower(text), " "))
	tight := strings.Map(func(r rune) rune { // "w.o.r.d"
		if unicode.IsSpace(r) || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return r
		}
		return -1
	}, lower)
	said := [][]string{plain(lower), plain(tight)}
	apart := ""
	for _, w := range said[0] { // "w o r d"
		if len([]rune(w)) > 1 {
			w = " "
		}
		apart += w
	}
	for _, w := range words {
		stem, open := strings.CutSuffix(w, "*")
		want := plain(twins.Replace(stem))
		if all := strings.Join(want, ""); len([]rune(all)) > 2 && strings.Contains(apart, all) {
			return true
		}
		for _, l := range said {
			for i := 0; len(want) > 0 && i+len(want) <= len(l); i++ {
				k := 0
				for k < len(want) && stretched(l[i+k], want[k], open && k == len(want)-1) {
					k++
				}
				if k == len(want) {
					return true
				}
			}
		}
	}
	return false
}
