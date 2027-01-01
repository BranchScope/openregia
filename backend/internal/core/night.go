package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Updates at night. When somebody asks for it, OpenRegia installs the new versions by itself: in the hour with the fewest listeners,
// and never near a live. The helper does what it does for the button, and then waits for the new version to say that every station is
// heard again. If one is not, it puts back the version and the data of before.

const (
	nightAhead = 90 * time.Minute // a live that begins within this long is too near
	nightTries = 3                // nights, for a version that does not even arrive
	nightLeast = 3                // minutes of the hour between which it begins: at the turn of the hour there is the news
	nightMost  = 57
	heardSoon  = 3 * time.Minute  // what a station may take to start
	heardLast  = 16 * time.Minute // more than the longest stock: see leave.go
)

// NightRun is an update that OpenRegia did by itself.
type NightRun struct {
	Version  string    `json:"version"`
	From     string    `json:"from"`
	At       time.Time `json:"at"`
	Stations []uint    `json:"stations"`         // on air before
	Result   string    `json:"result"`           // empty while it goes on, heard, silent (it is about to go back), back, missing (nothing was changed)
	Silent   []string  `json:"silent,omitempty"` // the stations that were not heard again
	Tries    int       `json:"tries"`
}

// nightNotes is what OpenRegia writes to itself. Next to the requests and not in the database, which goes back to how it was together
// with the version.
type nightNotes struct {
	Last    *NightRun `json:"last"`
	Refused []string  `json:"refused"` // they did not work here: only by hand
}

// Night is what the page shows.
type Night struct {
	Version string    `json:"version"` // the one it will install
	Next    time.Time `json:"next"`
	Clock   string    `json:"clock"` // the time of the server, which the hours follow
	Why     string    `json:"why"`   // what kept it from doing so, the last time it could
	Last    *NightRun `json:"last"`
	Refused bool      `json:"refused"` // the last version was tried, and does not work here
}

func nightFile() string { return filepath.Join(updatesDir(), "night.json") }

func readNight() (n nightNotes) {
	if b, err := os.ReadFile(nightFile()); err == nil {
		_ = json.Unmarshal(b, &n)
	}
	return
}

func (n *nightNotes) write() error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if err := os.WriteFile(nightFile()+".new", b, 0o644); err != nil {
		return err
	}
	return os.Rename(nightFile()+".new", nightFile())
}

// byItself is the version to install without asking anybody: of the same year of life, and with "fixes" one that adds nothing new.
func byItself(now, mode string, news []News, refused []string) (v string) {
	part := strings.Split(now, ".")
	if mode == "" || !numbered.MatchString(now) {
		return ""
	}
	same := part[0] + "."
	if mode == "fixes" {
		same += part[1] + "."
	}
	for _, n := range news {
		if strings.HasPrefix(n.Version, same) && Newer(n.Version, now) && !slices.Contains(refused, n.Version) && (v == "" || Newer(n.Version, v)) {
			v = n.Version
		}
	}
	return
}

// nightHours are the hours between two, the second left out. The same twice is the whole day.
func nightHours(from, to int) (l []int) {
	for h := from; ; h = (h + 1) % 24 {
		if l = append(l, h); (h+1)%24 == to {
			return l
		}
	}
}

// quietHour is when to do it: in the hour with the fewest people among those left of this night, or of the next one.
func quietHour(now time.Time, from, to int, people [24]float64) (best time.Time) {
	hours := nightHours(from, to)
	first := 0
	if now.Minute() > nightMost {
		first = 1
	}
	for i := first; i < first+24; i++ {
		t := now.Add(time.Duration(i) * time.Hour)
		t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), nightLeast, 0, 0, t.Location())
		if !slices.Contains(hours, t.Hour()) {
			if best.IsZero() {
				continue
			}
			break // the night is over
		}
		if best.IsZero() || people[t.Hour()] < people[best.Hour()] {
			best = t
		}
	}
	return
}

// peopleByHour adds up the last four weeks of all the stations.
func (a *App) peopleByHour() (sum [24]float64) {
	var rows []struct {
		Moment time.Time
		People float64
	}
	a.DB.Raw(`SELECT moment, avg * samples AS people FROM analytics WHERE station_id = 0 AND period = 'hour' AND moment > ?`, time.Now().AddDate(0, 0, -28)).Scan(&rows)
	for _, r := range rows {
		sum[r.Moment.Local().Hour()] += r.People
	}
	return
}

// badMoment says what would be spoiled now. Empty: nothing.
func (a *App) badMoment(now time.Time) string {
	for _, e := range a.running() {
		st := e.Current()
		e.mu.Lock()
		relay := e.remoteOn != 0
		e.mu.Unlock()
		if l := e.Live(); l != nil {
			return i18n.Note("name_was_live_on_station", "name", l.Name, "station", st.Name)
		}
		if relay || e.SharedOn() != nil {
			return i18n.Note("station_was_rebroadcasting", "station", st.Name)
		}
		if l := a.Turns(e.id, 0, now, now.Add(nightAhead)); len(l) > 0 {
			return i18n.Note("name_was_about_to_go_live_on_station", "name", l[0].Name, "station", st.Name)
		}
		pls, _ := e.readPlaylists()
		taken, _ := e.readTaken()
		if slices.ContainsFunc(pls, func(p *model.Playlist) bool {
			return p.Source == model.SourceRemote && p.RemoteType != "playlist" && len(schedule.Between(p.Schedule, now.In(e.Loc()), now.In(e.Loc()).Add(nightAhead))) > 0
		}) || slices.ContainsFunc(taken, func(t *model.TakenShow) bool {
			return slices.ContainsFunc(t.Times, func(x model.SharedTime) bool { return x.End.After(now) && x.Start.Before(now.Add(nightAhead)) })
		}) {
			return i18n.Note("station_was_about_to_rebroadcast", "station", st.Name)
		}
	}
	if a.CrowdWork() != nil {
		return i18n.Note("a_test_of_the_server_was_running")
	}
	return ""
}

// Night says what will happen, and what happened.
func (a *App) Night() *Night {
	s := a.Settings()
	n := readNight()
	out := &Night{Last: n.Last, Refused: slices.Contains(n.Refused, a.UpdateReady())}
	if s.AutoUpdate == "" {
		return out
	}
	a.upd.mu.Lock()
	out.Version, out.Why = byItself(Version, s.AutoUpdate, a.upd.news, n.Refused), a.upd.why
	a.upd.mu.Unlock()
	now := time.Now()
	out.Clock = now.Format("15:04")
	if n.Last != nil && now.Sub(n.Last.At) < 12*time.Hour { // once a night
		now = n.Last.At.Add(12 * time.Hour)
	}
	out.Next = quietHour(now, s.AutoUpdateFrom, s.AutoUpdateTo, a.peopleByHour())
	if t := time.Now(); out.Next.Before(t) { // in a moment
		out.Next = t
	}
	return out
}

// tendNight runs every minute.
func (a *App) tendNight() {
	s := a.Settings()
	n := readNight()
	if n.Last != nil && (n.Last.Result == "" || n.Last.Result == "silent") {
		a.nightOver(&n)
		return
	}
	now := time.Now()
	if s.AutoUpdate == "" || !slices.Contains(nightHours(s.AutoUpdateFrom, s.AutoUpdateTo), now.Hour()) || now.Minute() < nightLeast || now.Minute() > nightMost || n.Last != nil && now.Sub(n.Last.At) < 12*time.Hour {
		return
	}
	a.upd.mu.Lock()
	v := byItself(Version, s.AutoUpdate, a.upd.news, n.Refused)
	a.upd.mu.Unlock()
	if v == "" || quietHour(now, s.AutoUpdateFrom, s.AutoUpdateTo, a.peopleByHour()).Hour() != now.Hour() {
		return
	}
	u := a.Updates()
	if u.State == "running" || u.Bots == "running" {
		return
	}
	why := a.badMoment(now)
	if u.Way != "button" {
		why = i18n.Note("the_helper_of_the_updates_was_off")
	}
	a.upd.mu.Lock()
	a.upd.why = why
	a.upd.mu.Unlock()
	if why != "" {
		return
	}
	last := &NightRun{Version: v, From: Version, At: now, Tries: 1}
	if n.Last != nil && n.Last.Version == v {
		last.Tries += n.Last.Tries
	}
	for _, e := range a.running() {
		e.mu.Lock()
		silent := e.silent
		e.mu.Unlock()
		if !silent {
			last.Stations = append(last.Stations, e.id)
		}
	}
	n.Last = last
	err := n.write()
	if err == nil {
		err = askHelper("auto " + v)
	}
	if err != nil {
		slog.Error("the update of the night could not begin", "version", v, "err", err)
		return
	}
	slog.Info("updating by itself", "from", Version, "to", v, "stations", len(last.Stations))
}

// nightOver looks at how the last one ended, when this is still the version of before.
func (a *App) nightOver(n *nightNotes) {
	l := n.Last
	u := a.Updates()
	if Version == l.Version || u.State == "running" {
		return // the new one is listening, or the helper is at work
	}
	var s struct {
		Version string
		Back    bool
	}
	if b, err := os.ReadFile(filepath.Join(updatesDir(), "state")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	l.Result = "missing"
	if s.Back && s.Version == l.Version {
		l.Result = "back"
	}
	if l.Result == "back" || l.Tries >= nightTries {
		n.Refused = append(n.Refused, l.Version)
	}
	a.nightTell(n)
}

// nightTell writes the end of an update down, and tells it to who looks after the server.
func (a *App) nightTell(n *nightNotes) {
	l := n.Last
	if err := n.write(); err != nil {
		slog.Error("the result of the update of the night could not be written", "err", err)
		return // it would be told every minute
	}
	slog.Info("the update of the night is over", "version", l.Version, "result", l.Result, "silent", strings.Join(l.Silent, ", "))
	icon, head, text := "🌙", i18n.Key("openregia_updated_itself_to_version"), []string{i18n.Note("it_had_version_and_every_station_is_heard", "version", l.From)}
	switch {
	case l.Result == "back":
		icon, head, text = "⚠️", i18n.Key("version_did_not_work_here"), []string{i18n.Note("openregia_went_back_by_itself", "version", l.From)}
		if len(l.Silent) > 0 {
			text = append([]string{i18n.Note("not_heard_any_more_names", "names", strings.Join(l.Silent, ", "))}, text...)
		}
		text = append(text, i18n.Note("it_will_not_try_this_version_again"))
	case l.Result == "missing":
		icon, head, text = "⚠️", i18n.Key("version_could_not_be_installed"), []string{i18n.Note("nothing_was_changed_the_reason_is_in_updates")}
		if slices.Contains(n.Refused, l.Version) {
			text = append(text, i18n.Note("it_will_not_try_this_version_again"))
		} else {
			text = append(text, i18n.Note("it_tries_again_tomorrow_night"))
		}
	}
	in := func(lang string) (string, string) {
		var b []string
		for _, x := range text {
			b = append(b, i18n.Show(lang, x))
		}
		return i18n.T(lang, head, "version", l.Version), strings.Join(b, " ")
	}
	a.Audit(nil, "update", "system", "", l.From+" → "+l.Version+": "+l.Result, 0, nil)
	a.Tell(0, "logs", func(lang string) string { h, b := in(lang); return icon + " " + h + "\n" + b })
	h, b := in(a.Settings().Locale)
	go a.tellAdmins(h, b)
}

// checkHeard is for the version that has just arrived: the stations that were on air must be heard again.
func (a *App) checkHeard() {
	defer caught("night")
	n := readNight()
	if n.Last == nil || n.Last.Result != "" || n.Last.Version != Version {
		return
	}
	silent := make([]string, len(n.Last.Stations))
	jobs := make(chan struct{}, 2)
	done := make(chan struct{})
	for i, id := range n.Last.Stations {
		go func() {
			defer caught("night")
			defer func() { done <- struct{}{} }()
			if e := a.Engine(id); !e.heardAgain(a.ctx, jobs) {
				silent[i] = cmp.Or(e.Current().Name, utoa(id))
			}
		}()
	}
	for range n.Last.Stations {
		<-done
	}
	if a.ctx.Err() != nil {
		return
	}
	n.Last.Result = "heard"
	if n.Last.Silent = slices.DeleteFunc(silent, func(s string) bool { return s == "" }); len(n.Last.Silent) > 0 {
		n.Last.Result = "silent" // the version of before will tell it
		slog.Error("not every station is heard after the update", "silent", strings.Join(n.Last.Silent, ", "))
		if err := n.write(); err != nil {
			slog.Error("the result of the update of the night could not be written", "err", err)
		}
		return
	}
	a.nightTell(&n)
}

// heardAgain waits for the station to play its own sound, and not what the version before had left, and listens to it.
func (e *Engine) heardAgain(ctx context.Context, turn chan struct{}) bool {
	for since := time.Now(); time.Since(since) < heardSoon; sleep(ctx, 3*time.Second) {
		if ctx.Err() != nil {
			return false
		}
		if c := e.away.Load(); c != nil {
			if c.ready() { // it goes on at the end of the track
				since = time.Now()
			}
			continue
		}
		if !e.Status().Running {
			continue
		}
		m := e.Mount("")
		if m == nil { // only the automatic quality
			e.mu.Lock()
			silent := e.silent || e.now == nil
			e.mu.Unlock()
			if !silent {
				return true
			}
			continue
		}
		_, port, _ := net.SplitHostPort(e.app.Cfg.StreamAddr)
		u := (&url.URL{Scheme: "http", Host: "127.0.0.1:" + port, Path: "/listen/" + e.Current().ShortName + "/" + strings.TrimPrefix(m.Name, "/")}).String()
		turn <- struct{}{}
		lufs, err := audio.Hear(ctx, u, 6*time.Second)
		<-turn
		if err == nil && lufs > -60 && !math.IsInf(lufs, 0) && !math.IsNaN(lufs) {
			return true
		}
	}
	return false
}

// ready tells whether Liquidsoap has asked for its first track.
func (c *comeback) ready() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.asked }

// WaitHeard is for the script that updates: it ends when the new version has listened to its stations.
func WaitHeard() error {
	for end := time.Now().Add(heardLast); time.Now().Before(end); time.Sleep(2 * time.Second) {
		switch n := readNight(); {
		case n.Last == nil:
			return errors.New("nobody asked for this update")
		case n.Last.Result == "heard":
			return nil
		case n.Last.Result == "silent":
			return errors.New("not heard any more: " + strings.Join(n.Last.Silent, ", "))
		}
	}
	return errors.New("the new version did not say whether the stations are heard")
}
