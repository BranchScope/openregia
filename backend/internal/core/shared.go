package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Shared programs: a show of this radio goes on air on another one too, or the other way around.
//
// The radio that gives it makes a link. The one that takes it reads there the times and the stream, and around those times it
// asks every couple of seconds whether the show has really begun, because a host may be late and a track has to end. The
// stream has only the show, from its first second to its last: nobody can hear what was there before, nor what comes after.
// It is heard some seconds later than over there, and both know how many: the music of this radio comes back that much
// later. If the other radio disappears, it comes back at once.

const (
	sharedEarly = 30 * time.Second // it starts asking before the show, and the show may end this much before its time
	sharedFade  = time.Second      // of the passage between two tracks, how much still belongs to the first one
	sharedOver  = 15 * time.Minute // how long a show may go on after its time
	sharedAsk   = 2 * time.Second
	sharedLost  = 20 * time.Second // without an answer, the clock decides
)

var errUnshared = i18n.Err("the_other_radio_no_longer_shares_it")

// SharedView is what a radio tells about a show to the one that takes it.
type SharedView struct {
	OpenRegia string             `json:"openregia"`
	Station   string             `json:"station"`
	Page      string             `json:"page"`
	Name      string             `json:"name"`
	Text      string             `json:"text"`
	Stream    string             `json:"stream"`
	Times     []model.SharedTime `json:"times"`
	On        bool               `json:"on"`
	Began     float64            `json:"began"` // seconds ago. It counts even when it is over
	Ended     float64            `json:"ended"`
	Heard     float64            `json:"heard"` // how long ago the first second it received was on air here. 0: it is not connected
}

// GiveShow makes the link for another radio.
func (a *App) GiveShow(sh *model.Show) (*model.GivenShow, error) {
	key := Token(24)
	g := &model.GivenShow{StationID: sh.StationID, ShowID: sh.ID, Key: key, Hash: HashToken(key), CreatedAt: time.Now()}
	return g, a.DB.Create(g).Error
}

func (a *App) GivenLink(g *model.GivenShow) string { return a.URL("/api/shared/" + g.Key) }

// Given finds what a link is for. nil: nothing, or not any more.
func (a *App) Given(key string) *model.GivenShow {
	var g model.GivenShow
	if key == "" || a.DB.Preload("Show").Where("hash = ?", HashToken(key)).Limit(1).Find(&g).RowsAffected == 0 || g.Show == nil {
		return nil
	}
	return &g
}

// SharedShow describes a show to the radio that takes it.
func (e *Engine) SharedShow(g *model.GivenShow) *SharedView {
	st, now, sh := e.st.Load(), time.Now(), g.Show
	v := &SharedView{OpenRegia: Version, Station: st.Name, Page: e.app.URL("/" + st.ShortName), Name: sh.Name, Text: sh.Text, Times: []model.SharedTime{}}
	best := 0
	for _, m := range e.Mounts() {
		if rank := m.Bitrate + map[string]int{"flac": 2000, "opus": 60, "aac": 40}[m.Format]; m.IsVisible && rank > best && m.Format != "flac" {
			best, v.Stream = rank, e.app.URL(fmt.Sprintf("/listen/%s/%s?burst=%d&show=%s", st.ShortName, m.Name, liq.SharedBuffer, g.Key))
		}
	}
	for _, s := range schedule.Between(e.app.ShowTimes(sh), now.Add(-12*time.Hour).In(e.Loc()), now.AddDate(0, 0, 8).In(e.Loc())) {
		if !s.Point {
			v.Times = append(v.Times, model.SharedTime{Start: s.Start, End: s.End})
		}
	}
	on, began, ended := e.showSpan(sh, now)
	v.On = on
	if !began.IsZero() {
		v.Began = now.Sub(began).Seconds()
	}
	if !ended.IsZero() {
		v.Ended = now.Sub(ended).Seconds()
	}
	for _, c := range e.app.Hub.Clients(e.id) {
		if at := c.Starts(); c.Tag == g.Tag() && !at.IsZero() && (v.Heard == 0 || now.Sub(at).Seconds() < v.Heard) {
			v.Heard = now.Sub(at).Seconds()
		}
	}
	return v
}

// sharedPart tells which part of the broadcast the radio with this link may receive. Nothing: none, for now or any more.
func (a *App) sharedPart(key string) (from, to time.Time) {
	g := a.Given(key)
	if g == nil || !g.Show.IsEnabled {
		return from, to
	}
	on, began, ended := a.Engine(g.StationID).showSpan(g.Show, time.Now())
	if began.IsZero() || !on && ended.IsZero() {
		return from, to
	}
	if !on {
		to = ended.Add(sharedFade)
	}
	return began.Add(sharedFade), to
}

// showSpan tells when a show really began and ended: when its host connected, or when the first track of its playlist started.
func (e *Engine) showSpan(sh *model.Show, now time.Time) (on bool, began, ended time.Time) {
	if !e.Running() {
		return false, began, ended
	}
	if l := e.Live(); l != nil {
		for _, id := range sh.Streamers {
			if id == l.StreamerID {
				return true, l.Started, ended
			}
		}
	}
	var s model.LiveSession
	if len(sh.Streamers) > 0 && e.app.DB.Where("station_id = ? AND streamer_id IN ? AND ended_at > ?", e.id, sh.Streamers, now.Add(-time.Hour)).Order("ended_at DESC").Limit(1).Find(&s).RowsAffected > 0 {
		began, ended = s.StartedAt, *s.EndedAt
	}
	if len(sh.Playlists) == 0 {
		return false, began, ended
	}
	var items []model.ScheduleItem
	e.app.DB.Where("playlist_id IN (SELECT id FROM playlists WHERE station_id = ? AND id IN ? AND is_enabled)", e.id, sh.Playlists).Find(&items)
	for _, slot := range schedule.Between(items, now.Add(-sharedOver).In(e.Loc()), now.Add(time.Second).In(e.Loc())) {
		if slot.Point {
			continue
		}
		var first, last model.SongHistory
		q := e.app.DB.Where("station_id = ? AND playlist_id IN ? AND started_at >= ? AND started_at < ?", e.id, sh.Playlists, slot.Start, slot.End).Session(&gorm.Session{})
		if q.Order("started_at").Limit(1).Find(&first).RowsAffected == 0 || q.Order("started_at DESC").Limit(1).Find(&last).RowsAffected == 0 {
			continue
		}
		if last.EndedAt == nil { // the last track plays to its end
			return true, first.StartedAt, time.Time{}
		}
		// What comes after is chosen in advance, by how long things should last: it may start a little before its time.
		over := e.app.DB.Where("station_id = ? AND started_at >= ? AND started_at >= ? AND started_at < ? AND visible AND campaign_id IS NULL AND announce_id IS NULL",
			e.id, *last.EndedAt, slot.End.Add(-sharedEarly), slot.End).Limit(1).Find(&model.SongHistory{}).RowsAffected > 0
		if !over && now.Before(slot.End) {
			return true, first.StartedAt, time.Time{}
		}
		began, ended = first.StartedAt, *last.EndedAt
		if !over && slot.End.After(ended) {
			ended = slot.End
		}
	}
	return false, began, ended
}

// SharedSeen writes down who takes a show, and how many hear it there.
func (a *App) SharedSeen(g *model.GivenShow, name, page string, listeners int, on bool) {
	if g.SeenAt != nil && time.Since(*g.SeenAt) < 20*time.Second && g.OnAir == on && g.Partner == name {
		return
	}
	a.DB.Model(g).Select("Partner", "Page", "Listeners", "OnAir", "SeenAt").Updates(&model.GivenShow{Partner: name, Page: page, Listeners: listeners, OnAir: on, SeenAt: Ptr(time.Now())})
}

// ------------------------------------------------ the radio that takes it

// sharing is the show of another radio that is on now, or about to be.
type sharing struct {
	mu      sync.Mutex
	show    *model.TakenShow // the one it is connected to
	slot    model.SharedTime
	asked   time.Time
	said    *SharedView // the last answer, and when it came
	saidAt  time.Time
	called  bool          // the stream was asked for
	open    bool          // people hear it
	late    time.Duration // what is heard here was heard there that long ago
	closing bool
	gone    bool               // the other radio took it back
	done    map[uint]time.Time // the shows that are over, by the start of their time
}

// TakeShow reads a link for the first time.
func (e *Engine) TakeShow(link string) (*model.TakenShow, error) {
	t := &model.TakenShow{StationID: e.id, Link: strings.TrimSpace(link), IsEnabled: true, CreatedAt: time.Now()}
	u, err := url.Parse(t.Link)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || !strings.Contains(u.Path, "/api/shared/") {
		return nil, i18n.Err("this_is_not_the_link_of_a_program")
	}
	v, err := e.askShared(t, false)
	if err != nil {
		return nil, err
	}
	e.learn(t, v)
	if err := e.app.DB.Create(t).Error; err != nil {
		return nil, err
	}
	e.taken.forget()
	return t, nil
}

func (e *Engine) askShared(t *model.TakenShow, on bool) (*SharedView, error) {
	st := e.st.Load()
	c, _ := e.app.Hub.Count(e.id)
	q := url.Values{"station": {st.Name}, "page": {e.app.URL("/" + st.ShortName)}, "listeners": {strconv.Itoa(c.Total)}}
	if on {
		q.Set("on", "1")
	}
	req, err := http.NewRequestWithContext(e.app.ctx, http.MethodGet, t.Link+"?"+q.Encode(), nil)
	if err != nil {
		return nil, i18n.Err("this_is_not_the_link_of_a_program")
	}
	r, err := e.app.far.Do(req)
	if err != nil {
		return nil, i18n.Err("the_other_radio_does_not_answer")
	}
	defer r.Body.Close()
	switch {
	case r.StatusCode == http.StatusNotFound:
		return nil, errUnshared
	case r.StatusCode != http.StatusOK:
		return nil, i18n.Err("the_other_radio_does_not_answer")
	}
	v := &SharedView{}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v) != nil || v.OpenRegia == "" || v.Name == "" {
		return nil, i18n.Err("this_is_not_the_link_of_a_program")
	}
	if v.Stream == "" || strings.ContainsAny(v.Stream, " \"\r\n\t") || !strings.HasPrefix(v.Stream, "http") {
		return nil, i18n.Err("the_other_radio_has_no_stream")
	}
	if err := e.app.CheckAddress(v.Stream); err != nil {
		return nil, err
	}
	return v, nil
}

func (e *Engine) learn(t *model.TakenShow, v *SharedView) {
	t.Name, t.Text, t.From, t.Page, t.Stream, t.Times = short(OneLine(v.Name), 120), short(v.Text, 2000), short(OneLine(v.Station), 120), v.Page, v.Stream, v.Times[:min(len(v.Times), 200)]
	t.Error, t.CheckedAt = "", Ptr(time.Now())
	if !strings.HasPrefix(t.Page, "http") {
		t.Page = ""
	}
}

func (e *Engine) readTaken() (l []*model.TakenShow, err error) {
	return l, e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&l).Error
}

// ForgetTaken makes the station read again the shows it takes.
func (e *Engine) ForgetTaken() { e.taken.forget() }

// SharedOn is the show of another radio that people are hearing now, or nil.
func (e *Engine) SharedOn() *model.TakenShow {
	k := &e.sharing
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.open {
		return k.show
	}
	return nil
}

// sharedCalled is the same show, from the moment its sound was asked for: its first title comes together with it.
func (e *Engine) sharedCalled() *model.TakenShow {
	k := &e.sharing
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.called {
		return k.show
	}
	return nil
}

// followShared reads the times of the shows again, every ten minutes.
func (a *App) followShared() {
	for _, e := range a.Engines() {
		var l []*model.TakenShow
		a.DB.Where("station_id = ? AND is_enabled", e.id).Find(&l)
		for _, t := range l {
			v, err := e.askShared(t, false)
			if err != nil {
				a.DB.Model(t).Select("Error", "CheckedAt").Updates(&model.TakenShow{Error: i18n.Pack(err), CheckedAt: Ptr(time.Now())})
				continue
			}
			e.learn(t, v)
			a.DB.Model(t).Select("Name", "Text", "From", "Page", "Stream", "Times", "Error", "CheckedAt").Updates(t)
		}
		if len(l) > 0 {
			e.taken.forget()
		}
	}
}

// share runs every second. It takes no time: what does goes on by itself.
func (e *Engine) share() {
	list := e.taken.get(5*time.Minute, e.readTaken)
	k := &e.sharing
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(list) == 0 && k.show == nil {
		return
	}
	now := time.Now()
	if k.show == nil {
		for _, t := range list {
			for _, s := range t.Times {
				if now.After(s.Start.Add(-sharedEarly)) && now.Before(s.End) && !k.done[t.ID].Equal(s.Start) {
					if _, err := e.command("openregia.shared_url " + t.Stream); err != nil { // the audio engine is starting: in a moment
						return
					}
					k.show, k.slot, k.said, k.saidAt, k.asked, k.late = t, s, nil, time.Time{}, time.Time{}, liq.SharedBuffer*time.Second
					slog.Info("a program of another radio is about to start", "station", e.id, "show", t.Name, "from", t.From)
					return
				}
			}
		}
		return
	}
	t := k.show
	wanted := !k.gone && slices.ContainsFunc(list, func(x *model.TakenShow) bool { return x.ID == t.ID }) // somebody may have turned it off
	if now.Sub(k.asked) >= sharedAsk {
		k.asked = now
		go e.safely(func() {
			v, err := e.askShared(t, e.SharedOn() != nil)
			playing := e.sharedPlaying()
			k.mu.Lock()
			defer k.mu.Unlock()
			if v != nil && v.Heard > 0 && playing > 0 { // the same second, there and here
				if late := v.Heard - playing; late > 0.5 && late < 4*liq.SharedBuffer { // otherwise the line has just come back
					k.late = time.Duration(late * float64(time.Second))
				}
			}
			switch {
			case k.show != t:
			case errors.Is(err, errUnshared):
				k.gone = true
			case err == nil:
				k.said, k.saidAt = v, time.Now()
			}
		})
	}
	from, to := e.sharedHours(now)
	switch {
	case k.closing:
	case !k.open && !wanted, !k.open && !to.IsZero() && now.After(to), !k.open && now.After(k.slot.End):
		k.finish(e)
	case !k.called && !from.IsZero() && !now.Before(from):
		_, err := e.command("openregia.shared_on")
		k.called = err == nil
	case k.called && !k.open && e.sharedPlaying() > 0:
		k.open = true
		e.app.DB.Model(t).Update("aired_at", now)
		go e.safely(func() { e.sharedTitle(t) })
	case k.open && (!wanted || !to.IsZero() && now.After(to.Add(-3*time.Second))): // the music takes a moment to get ready
		k.closing = true
		if !wanted {
			to = now
		}
		go e.safely(func() { e.leaveShared(to) })
	}
}

// sharedPlaying tells for how many seconds the sound of the other radio has been coming, since it last connected.
func (e *Engine) sharedPlaying() float64 {
	x, _ := e.command("openregia.shared_playing")
	s, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
	return s
}

// sharedHours tells when to move to the other radio, and when to come back. Nothing: not known yet. With the lock held.
func (e *Engine) sharedHours(now time.Time) (from, to time.Time) {
	k := &e.sharing
	limit := k.slot.End.Add(sharedOver + k.late)
	if k.said == nil || now.Sub(k.saidAt) > sharedLost { // nobody answers over there: the times that were agreed
		if from = k.slot.Start.Add(k.late); now.Sub(k.slot.Start) < sharedLost && !k.open {
			return time.Time{}, limit
		}
		return from, k.slot.End.Add(k.late)
	}
	ago := func(s float64) time.Time {
		return k.saidAt.Add(-time.Duration(s * float64(time.Second))).Add(k.late)
	}
	early := k.slot.Start.Add(-sharedOver)
	if k.said.Began > 0 {
		if b := ago(k.said.Began); b.After(early) {
			from = b
		}
	}
	switch {
	case k.said.On:
		return from, limit
	case !from.IsZero() && k.said.Ended > 0:
		return from, ago(k.said.Ended)
	case k.open:
		return from, now
	}
	return time.Time{}, limit
}

// finish lets the other radio go. With the lock held.
func (k *sharing) finish(e *Engine) {
	if k.done == nil {
		k.done = map[uint]time.Time{}
	}
	k.done[k.show.ID] = k.slot.Start
	k.show, k.said, k.called, k.open, k.closing, k.gone = nil, nil, false, false, false, false
	_, _ = e.command("openregia.shared_stop")
}

// leaveShared comes back to the music of this radio, with a track chosen now.
func (e *Engine) leaveShared(at time.Time) {
	e.locked(func() { e.recalc(true) })
	_, _ = e.command("openregia.refresh")
	e.waitPrepared()
	time.Sleep(time.Until(at))
	_, _ = e.command("openregia.skip")
	time.Sleep(300 * time.Millisecond)
	_, _ = e.command("openregia.shared_off")
	time.Sleep(4 * time.Second) // the end of the transition
	e.sharing.mu.Lock()
	e.sharing.finish(e)
	e.sharing.mu.Unlock()
}

// sharedTitle writes what the other radio is playing: its title went by before it was on air here. A show without titles
// gets its own name.
func (e *Engine) sharedTitle(t *model.TakenShow) {
	time.Sleep(1500 * time.Millisecond)
	said, _ := e.command("openregia.shared_title")
	silent := false
	e.locked(func() { silent = e.now == nil || e.now.QID != 0 && !e.isLive() })
	if s := e.SharedOn(); silent && s != nil && s.ID == t.ID {
		if tags([]byte(said))["title"] != "" {
			e.feedback([]byte(said))
			return
		}
		if b, err := json.Marshal(map[string]string{"title": t.Name, "artist": t.From}); err == nil {
			e.feedback(b)
		}
	}
}

// sharedReset starts over with the program that makes the sound.
func (e *Engine) sharedReset() {
	k := &e.sharing
	k.mu.Lock()
	k.show, k.said, k.called, k.open, k.closing, k.gone = nil, nil, false, false, false, false
	k.mu.Unlock()
}
