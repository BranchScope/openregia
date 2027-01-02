package core

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The newsroom: a page where the station writes its news, and the times when a voice reads those that still hold. The headlines
// of other sites are only offered: they become news when somebody has read them and said yes.

const (
	MaxNews   = 200 // in the newsroom
	MaxCast   = 20  // in one newscast
	NewsText  = 600 // letters
	castReady = 10 * time.Minute
	castLate  = 10 * time.Minute // after this it is not that newscast any more
)

// castTimes are the times of a newscast between two moments, both included.
func castTimes(c *model.Newscast, from, to time.Time) (l []time.Time) {
	for d := from.AddDate(0, 0, -1); !d.After(to.AddDate(0, 0, 1)); d = d.AddDate(0, 0, 1) {
		if len(c.Days) > 0 && !slices.Contains(c.Days, (int(d.Weekday())+6)%7+1) {
			continue
		}
		for _, t := range c.Times {
			if at := time.Date(d.Year(), d.Month(), d.Day(), t/100, t%100, 0, 0, from.Location()); !at.Before(from) && !at.After(to) {
				l = append(l, at)
			}
		}
	}
	slices.SortFunc(l, time.Time.Compare)
	return slices.Compact(l)
}

// castDue is the time that has come and that nobody has dealt with yet.
func castDue(c *model.Newscast, now time.Time) (time.Time, bool) {
	l := castTimes(c, now.Add(-castLate), now)
	if len(l) == 0 || c.LastAt != nil && !l[len(l)-1].After(*c.LastAt) {
		return time.Time{}, false
	}
	return l[len(l)-1], true
}

// NextCast is when a newscast is read next. Zero: never.
func (a *App) NextCast(c *model.Newscast) time.Time {
	now := time.Now().In(a.Engine(c.StationID).Loc())
	if l := castTimes(c, now.Add(time.Second), now.AddDate(0, 0, 8)); c.IsEnabled && len(l) > 0 {
		return l[0]
	}
	return time.Time{}
}

// CastNews are the news that a newscast reads at a moment.
func (a *App) CastNews(c *model.Newscast, at time.Time) []model.NewsItem {
	l := []model.NewsItem{}
	a.DB.Where("station_id = ? AND (expires_at IS NULL OR expires_at > ?)", c.StationID, at).Order("position, id").Limit(max(1, min(c.Most, MaxCast))).Find(&l)
	return l
}

// CastWords are what is said before the news and after them, with the time and the name in their place.
func (e *Engine) CastWords(ctx context.Context, c *model.Newscast, at time.Time) (opening, closing string) {
	say := func(s string) string {
		if s == "" {
			return ""
		}
		return e.Words(ctx, &model.Announcement{Text: s, Voice: c.Voice}, at)
	}
	return say(c.Opening), say(c.Closing)
}

func (a *App) castFile(id uint) string { return a.Path("newscasts", utoa(id)+".wav") }

// CastTake is where the newscast read by a person is.
func (a *App) CastTake(id uint) string { return a.Path("newscasts", utoa(id)+".flac") }

// TakeHolds tells whether what a person read can go on air at a moment: nothing in it was changed or taken away afterwards.
func (a *App) TakeHolds(c *model.Newscast, at time.Time) bool {
	t := c.Take
	if t == nil || len(t.News) == 0 {
		return false
	}
	ids := make([]uint, len(t.News))
	for i, n := range t.News {
		ids[i] = n.ID
	}
	if _, err := os.Stat(a.CastTake(c.ID)); err != nil {
		return false
	}
	var now []model.NewsItem
	a.DB.Where("station_id = ? AND id IN ?", c.StationID, ids).Find(&now)
	return takeHolds(t, now, at)
}

func takeHolds(t *model.NewsTake, now []model.NewsItem, at time.Time) bool {
	for _, n := range t.News {
		i := slices.IndexFunc(now, func(x model.NewsItem) bool { return x.ID == n.ID })
		if i < 0 || now[i].Text != n.Text || now[i].ExpiresAt != nil && !now[i].ExpiresAt.After(at) {
			return false
		}
	}
	return true
}

// KeepTake keeps a newscast read by a person for the time it was read for.
func (a *App) KeepTake(c *model.Newscast, t *model.NewsTake, tmp string) error {
	raw := a.Path("newscasts", utoa(c.ID)+"-"+Token(6)+".flac")
	defer os.Remove(raw)
	x, err := a.keepTalk(c.StationID, raw, tmp)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	cut := raw + ".cut.flac"
	defer os.Remove(cut)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	if b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y", "-ss", f(x.From), "-t", f(x.Length)}, audio.In(raw), []string{"-c:a", "flac", cut})...).CombinedOutput(); err != nil {
		slog.Warn("a newscast could not be cut", "station", c.StationID, "error", err, "said", string(b))
		return i18n.Err("the_recording_cant_be_read")
	}
	if err := os.Rename(cut, a.CastTake(c.ID)); err != nil {
		return err
	}
	t.Length = x.Length
	c.Take = t
	return a.DB.Model(c).Select("Take").Updates(c).Error
}

// DropTake forgets what a person read.
func (a *App) DropTake(c *model.Newscast) error {
	c.Take = nil
	_ = os.Remove(a.CastTake(c.ID))
	return a.DB.Model(c).Select("Take").Updates(c).Error
}

// DropCast takes away what a newscast leaves on the disk.
func (a *App) DropCast(id uint) {
	_ = os.Remove(a.castFile(id))
	_ = os.Remove(a.CastTake(id))
}

// CastSound makes the sound of a newscast, and says how many news are in it: with none there is no sound.
func (e *Engine) CastSound(ctx context.Context, c *model.Newscast, at time.Time) (file string, n int, err error) {
	if e.app.TakeHolds(c, at) && !at.After(c.Take.For) {
		to, err := e.takeCopy(c)
		if err != nil {
			return "", 0, err
		}
		file, err = e.dress(ctx, []string{to}, c.IntroID, c.BedID)
		return file, len(c.Take.News), err
	}
	l := e.app.CastNews(c, at)
	if len(l) == 0 {
		return "", 0, nil
	}
	if c.OnlyPeople {
		return "", 0, i18n.Err("nobody_recorded_this_newscast")
	}
	opening, closing := e.CastWords(ctx, c, at)
	parts := []string{opening}
	for _, x := range l {
		parts = append(parts, readable(x.Text, NewsText))
	}
	parts = slices.DeleteFunc(append(parts, closing), func(s string) bool { return strings.TrimSpace(s) == "" })
	file, err = e.bulletin(ctx, &model.Announcement{Voice: c.Voice, Speed: c.Speed, IntroID: c.IntroID, BedID: c.BedID}, parts)
	return file, len(l), err
}

// takeCopy gives what a person read a name that changes with what is in it: the sounds that were made are found by name.
func (e *Engine) takeCopy(c *model.Newscast) (string, error) {
	to := e.app.Path("cache", "speech", "take-"+utoa(c.ID)+"-"+strconv.FormatInt(c.Take.At.UnixMilli(), 36)+".flac")
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	if !copyFile(e.app.CastTake(c.ID), to) {
		return "", i18n.Err("the_recording_cant_be_read")
	}
	return to, nil
}

// PlayCast puts a newscast on air by hand, right away or after the track.
func (e *Engine) PlayCast(ctx context.Context, c *model.Newscast, now bool) error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	file, n, err := e.CastSound(ctx, c, time.Now())
	if err != nil {
		return err
	}
	if n == 0 {
		return i18n.Err("there_is_no_news_to_read")
	}
	log := i18n.Note("chosen_by_hand_next_track")
	if now {
		log = i18n.Note("chosen_by_hand_right_away")
	}
	return e.airCast(c, file, log, now && !e.isLive())
}

func (e *Engine) airCast(c *model.Newscast, file, log string, skip bool) error {
	to := e.app.castFile(c.ID)
	if !copyFile(file, to) {
		return errors.New("the newscast could not be kept")
	}
	i, err := audio.Probe(to)
	if err != nil {
		return err
	}
	return e.PlayFirst([]*model.QueueItem{{NewscastID: &c.ID, Title: c.Name, Duration: i.Duration, IsJingle: true, Log: []string{log}}}, skip)
}

// newscast is the sound of an item of the queue: it was made before it got there.
func (e *Engine) newscast(id uint) (*model.Media, string, error) {
	file := e.app.castFile(id)
	if _, err := os.Stat(file); err != nil {
		return nil, "", errors.New("the newscast was deleted")
	}
	m, _ := e.voiceFile(file)
	return m, file, nil
}

var makingCasts sync.Mutex

// readNews runs every minute: it sends on air the newscasts whose time has come, and gets the next ones ready.
func (a *App) readNews() {
	var l []model.Newscast
	a.DB.Where("is_enabled").Order("id").Find(&l)
	soon := []func(){}
	for i := range l {
		c := &l[i]
		e := a.Engine(c.StationID)
		if !e.Running() {
			continue
		}
		now := time.Now().In(e.Loc())
		if at, ok := castDue(c, now); ok {
			e.tendCast(c, at, now)
		}
		if next := castTimes(c, now, now.Add(castReady)); len(next) > 0 && (c.OnlyPeople || a.BotsOn()) {
			soon = append(soon, func() {
				ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
				defer cancel()
				if _, _, err := e.CastSound(ctx, c, next[0]); err != nil && !c.OnlyPeople {
					slog.Warn("a newscast is not ready", "station", c.StationID, "name", c.Name, "error", err)
				}
			})
		}
		a.remindCast(c, now)
	}
	if len(soon) > 0 && makingCasts.TryLock() { // the voice takes its time, and the clock does not wait
		go func() {
			defer caught("newsroom")
			defer makingCasts.Unlock()
			for _, f := range soon {
				f()
			}
		}()
	}
}

// tendCast sends a newscast on air, or says why it did not go.
func (e *Engine) tendCast(c *model.Newscast, at, now time.Time) {
	done := func(note string) {
		e.app.DB.Model(&model.Newscast{}).Where("id = ?", c.ID).UpdateColumns(map[string]any{"last_at": at, "last_note": note})
		e.app.Bus.Publish(c.StationID, "newsroom", nil, false)
	}
	why, relay, end := "", false, now
	e.locked(func() { relay, end = e.remoteOn != 0, e.currentEnd() })
	switch {
	case e.isLive():
		why = i18n.Note("news_skipped_live")
	case relay:
		why = i18n.Note("news_skipped_relay")
	case !c.Sharp && end.After(at.Add(castLate+5*time.Minute)):
		why = i18n.Note("news_skipped_long")
	}
	if why != "" { // it may end in time
		if now.Sub(at) >= castLate-time.Minute {
			done(why)
		}
		return
	}
	ctx, cancel := context.WithTimeout(e.app.ctx, 50*time.Second)
	defer cancel()
	file, n, err := e.CastSound(ctx, c, at)
	switch {
	case err != nil && now.Sub(at) < 3*time.Minute && !c.OnlyPeople: // the voice may be still at work
		slog.Info("a newscast waits for its voice", "station", c.StationID, "name", c.Name, "error", err)
	case err != nil:
		done(Explain(err))
	case n == 0:
		done(i18n.Note("there_was_no_news_to_read"))
	default:
		if err := e.airCast(c, file, i18n.Note("the_news_at_time", "time", i18n.Clock(at)), c.Sharp); err != nil {
			done(Explain(err))
			return
		}
		done(i18n.Note("on_air_with_n_news", "n", n))
	}
}

// remindCast tells on Telegram that a newscast only a person reads is still to be recorded.
func (a *App) remindCast(c *model.Newscast, now time.Time) {
	l := castTimes(c, now, now.Add(30*time.Minute))
	if !c.OnlyPeople || len(l) == 0 || c.Reminded != nil && !l[0].After(*c.Reminded) {
		return
	}
	a.DB.Model(&model.Newscast{}).Where("id = ?", c.ID).UpdateColumn("reminded", l[0])
	if a.TakeHolds(c, l[0]) && !l[0].After(c.Take.For) || len(a.CastNews(c, l[0])) == 0 {
		return
	}
	name, page := a.Engine(c.StationID).Station().Name, a.URL("/station/"+a.Engine(c.StationID).Station().UUID+"/newsroom")
	a.Tell(c.StationID, "studio", func(lang string) string {
		return "🗞️ " + i18n.T(lang, "nobody_has_read_the_news_yet", "name", c.Name, "time", i18n.Clock(l[0]), "station", name) + "\n\n" + page
	})
}

// Outside is a headline of another site.
type Outside struct {
	Key   string    `json:"key"`
	Title string    `json:"title"`
	More  string    `json:"more"`
	Site  string    `json:"site"`
	At    time.Time `json:"at"`
}

// NewsOutside are the headlines of the last day on the sites that the newsroom reads, without those somebody dealt with.
func (a *App) NewsOutside(ctx context.Context, station uint) []Outside {
	var d model.NewsDesk
	a.DB.Where("station_id = ?", station).Limit(1).Find(&d)
	var used []string
	a.DB.Model(&model.NewsItem{}).Where("station_id = ? AND origin <> ''", station).Pluck("origin", &used)
	all := make([][]Outside, len(d.Feeds))
	var wait sync.WaitGroup
	for i, f := range d.Feeds {
		wait.Go(func() {
			l, err := a.feedOf(ctx, f)
			if err != nil {
				slog.Info("no headlines", "from", f, "error", err)
				return
			}
			site := f
			if u, err := url.Parse(f); err == nil {
				site = strings.TrimPrefix(u.Hostname(), "www.")
			}
			for _, h := range l {
				if h.At.IsZero() || time.Since(h.At) < 26*time.Hour {
					all[i] = append(all[i], Outside{Key: HashToken(f + "\n" + h.Title)[:16], Title: h.Title, More: h.More, Site: site, At: h.At})
				}
			}
		})
	}
	wait.Wait()
	out := slices.DeleteFunc(slices.Concat(all...), func(x Outside) bool {
		return slices.Contains(used, x.Key) || slices.Contains(d.Refused, x.Key)
	})
	slices.SortStableFunc(out, func(x, y Outside) int { return y.At.Compare(x.At) })
	return slices.CompactFunc(out[:min(len(out), 40)], func(x, y Outside) bool { return x.Key == y.Key })
}

// readsAloud tells whether a natural voice reads the news of a station, or what happened before in its installments.
func (e *Engine) readsAloud() bool {
	natural := func(v any, when string) bool {
		return e.app.DB.Select("id").Where("station_id = ? AND voice LIKE 'st3-%' AND "+when, e.id).Limit(1).Find(v).RowsAffected == 1
	}
	return natural(&model.Newscast{}, "is_enabled AND NOT only_people") || natural(&model.Serial{}, "is_on")
}

// tendTakes deletes what was read for a time that is long gone.
func (a *App) tendTakes() {
	files, _ := filepath.Glob(a.Path("newscasts", "*"))
	for _, f := range files {
		id, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSuffix(filepath.Base(f), ".flac"), ".wav"), 10, 0)
		fi, err := os.Stat(f)
		if err != nil || time.Since(fi.ModTime()) < 9*24*time.Hour {
			continue
		}
		var c model.Newscast
		if a.DB.Limit(1).Find(&c, id).Error != nil || c.Take != nil && c.Take.For.After(time.Now()) {
			continue
		}
		_ = os.Remove(f)
		if c.Take != nil && strings.HasSuffix(f, ".flac") {
			_ = a.DropTake(&c)
		}
	}
}
