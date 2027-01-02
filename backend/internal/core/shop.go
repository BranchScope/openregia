package core

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The radio in a shop, in a bar, in a waiting room: a page that plays by itself on a tablet. What is said only there is put over the
// music by the page, so it costs the server a small file and nobody else hears it. Every twenty seconds the page says how it is doing.

const (
	shopsMost    = 500
	shopAlive    = 50 * time.Second // after this long without news, the page is not there
	shopAhead    = 2 * time.Hour    // how much of what it has to say a page knows
	shopReady    = 4 * time.Minute  // a text with the time in it is read aloud no earlier
	shopLongest  = 180.0            // seconds of a recording: a tablet keeps it in its memory
	shopOftenest = 5                // minutes
)

// ShopReport is what the page of a place says of itself.
type ShopReport struct {
	Device string    `json:"device"`
	State  string    `json:"state"`  // on, wait, hand: somebody stopped it, touch: the browser wants one first, closed
	Volume float64   `json:"volume"` // negative: the page cannot know
	Said   *ShopSaid `json:"said"`   // the last thing it said
	at     time.Time
}

// ShopSaid is something that was heard in a place.
type ShopSaid struct {
	ID uint  `json:"id"`
	At int64 `json:"at"`
}

// ShopNow is how a place is doing, for the station.
type ShopNow struct {
	State   string     `json:"state"` // those of the page, and: gone, never, mute
	Devices int        `json:"devices"`
	Volume  float64    `json:"volume"`
	Said    *ShopSaid  `json:"said"`
	Open    bool       `json:"open"`
	Until   *time.Time `json:"until"` // when it closes, or opens again
}

type shopDesk struct {
	some atomic.Int32 // whether there is a place at all: 0 not known, 1 no, 2 yes
	mu   sync.Mutex
	now  map[uint]map[string]ShopReport
	off  map[uint]time.Time // the last time each station was not on air. Only watchShops uses these two
	from time.Time          // when the program began
}

// ShopsChanged makes it look again.
func (a *App) ShopsChanged() { a.shops.some.Store(0) }

// anyShop costs nothing to who has none.
func (a *App) anyShop() bool {
	if a.shops.some.Load() == 0 {
		var n int64
		if a.DB.Model(&model.ShopPlace{}).Limit(1).Count(&n).Error != nil {
			return false
		}
		a.shops.some.Store(int32(1 + min(n, 1)))
	}
	return a.shops.some.Load() == 2
}

// ---------------------------------------------------------------- hours

// shopSpans are the stretches in which a place plays, from the day before from until to. Those that touch are one.
func shopSpans(h []model.ShopHours, from, to time.Time) [][2]time.Time {
	all := [][2]time.Time{}
	for day := schedule.At(from, 0).AddDate(0, 0, -1); day.Before(to); day = day.AddDate(0, 0, 1) {
		for _, x := range h {
			if len(x.Days) > 0 && !slices.Contains(x.Days, schedule.Weekday(day)) {
				continue
			}
			end := day
			if x.To <= x.From {
				end = day.AddDate(0, 0, 1)
			}
			all = append(all, [2]time.Time{schedule.At(day, x.From), schedule.At(end, x.To)})
		}
	}
	slices.SortFunc(all, func(a, b [2]time.Time) int { return a[0].Compare(b[0]) })
	out := [][2]time.Time{}
	for _, x := range all {
		if n := len(out); n > 0 && !x[0].After(out[n-1][1]) {
			if x[1].After(out[n-1][1]) {
				out[n-1][1] = x[1]
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

// shopOpen tells whether a place plays at a moment, since when, and until when. Zero: there is no such moment.
func shopOpen(h []model.ShopHours, now time.Time) (open bool, since, until time.Time) {
	if len(h) == 0 {
		return true, time.Time{}, time.Time{}
	}
	for _, x := range shopSpans(h, now, now.AddDate(0, 0, 8)) {
		if now.Before(x[0]) {
			return false, since, x[0]
		}
		if since = x[1]; now.Before(x[1]) {
			return true, x[0], x[1]
		}
	}
	return false, since, time.Time{}
}

// sayTimes are the moments of something that is said, from a moment until another.
func sayTimes(s *model.ShopSay, from, to time.Time) []time.Time {
	out := []time.Time{}
	add := func(t time.Time) {
		if !t.Before(from) && t.Before(to) && !slices.ContainsFunc(out, t.Equal) {
			out = append(out, t)
		}
	}
	for day := schedule.At(from, 0).AddDate(0, 0, -1); day.Before(to); day = day.AddDate(0, 0, 1) {
		if len(s.Days) > 0 && !slices.Contains(s.Days, schedule.Weekday(day)) {
			continue
		}
		for _, at := range s.At {
			add(schedule.At(day, at))
		}
		if len(s.At) > 0 || s.Every < shopOftenest {
			continue
		}
		end := day
		if s.To <= s.From {
			end = day.AddDate(0, 0, 1)
		}
		last := schedule.At(end, s.To)
		for t := schedule.At(day, s.From); t.Before(last); t = t.Add(time.Duration(s.Every) * time.Minute) {
			add(t)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// ---------------------------------------------------------------- what the page needs

// ShopPlan is what the page of a place does in the next hours. The moments are in milliseconds.
type ShopPlan struct {
	Name   string     `json:"name"`
	Now    int64      `json:"now"`
	Always bool       `json:"always"`
	Open   [][2]int64 `json:"open"`
	Says   []ShopDue  `json:"says"`
	Voices bool       `json:"voices"` // some of them are natural voices: who hears them has to know that they are not people
}

// ShopDue is something to say at a moment.
type ShopDue struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	At    int64  `json:"at"`
	Sound string `json:"sound"` // what changes when the sound does
	Fresh bool   `json:"fresh"` // it has the time in it: not to be asked before the last minutes
}

// ShopOf finds the place of a link, or nil.
func (a *App) ShopOf(station uint, key string) *model.ShopPlace {
	var p model.ShopPlace
	if key == "" || a.DB.Where("station_id = ? AND hash = ?", station, HashToken(key)).Limit(1).Find(&p).RowsAffected == 0 {
		return nil
	}
	return &p
}

// ShopLink gives a place a new address, and the one before stops working. on false: none.
func (a *App) ShopLink(p *model.ShopPlace, on bool) error {
	if p.Key, p.Hash = "", ""; on {
		p.Key = Token(18)
		p.Hash = HashToken(p.Key)
	}
	a.shops.mu.Lock()
	delete(a.shops.now, p.ID)
	a.shops.mu.Unlock()
	return a.DB.Model(p).Select("Key", "Hash").Updates(p).Error
}

func (e *Engine) ShopURL(p *model.ShopPlace) string {
	if p.Key == "" {
		return ""
	}
	return e.app.URL("/" + e.st.Load().ShortName + "/place/" + p.Key)
}

func (e *Engine) shopSays(place uint) ([]model.ShopSay, error) {
	var l []model.ShopSay
	err := e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&l).Error
	return slices.DeleteFunc(l, func(s model.ShopSay) bool { return len(s.Places) > 0 && !slices.Contains(s.Places, place) }), err
}

// ShopPlan prepares it.
func (e *Engine) ShopPlan(p *model.ShopPlace, now time.Time) (*ShopPlan, error) {
	x := &ShopPlan{Name: p.Name, Now: now.UnixMilli(), Always: len(p.Hours) == 0, Open: [][2]int64{}, Says: []ShopDue{}}
	now = now.In(e.Loc())
	for _, s := range shopSpans(p.Hours, now, now.AddDate(0, 0, 8)) {
		if s[1].After(now) && len(x.Open) < 20 {
			x.Open = append(x.Open, [2]int64{s[0].UnixMilli(), s[1].UnixMilli()})
		}
	}
	says, err := e.shopSays(p.ID)
	if err != nil {
		return nil, err
	}
	for i := range says {
		s := &says[i]
		times := sayTimes(s, now.Add(-30*time.Second), now.Add(shopAhead))
		if len(times) == 0 {
			continue
		}
		a, fresh := e.shopText(s, p)
		if _, _, _, natural := naturalVoice(a.Voice); natural && s.What != "track" {
			x.Voices = true
		}
		sum := sha256.Sum256([]byte(fmt.Sprintln(s.What, a.Text, a.Voice, a.Speed, a.IntroID, a.BedID, ptr(s.MediaID))))
		for _, t := range times {
			x.Says = append(x.Says, ShopDue{s.ID, s.Name, t.UnixMilli(), hex.EncodeToString(sum[:6]), fresh})
		}
	}
	slices.SortStableFunc(x.Says, func(a, b ShopDue) int { return cmp.Compare(a.At, b.At) })
	return x, nil
}

func ptr(id *uint) uint {
	if id == nil {
		return 0
	}
	return *id
}

// shopText is what is read aloud, as an announcement. fresh: it changes with the moment.
func (e *Engine) shopText(s *model.ShopSay, p *model.ShopPlace) (a model.Announcement, fresh bool) {
	a = model.Announcement{StationID: e.id, Text: s.Text, Voice: s.Voice, Speed: s.Speed}
	if s.What == "announcement" {
		e.app.DB.Where("station_id = ?", e.id).Limit(1).Find(&a, ptr(s.SaysID))
	}
	a.Text = strings.ReplaceAll(a.Text, "{place}", p.Name)
	for _, w := range []string{"{time}", "{day}", "{degrees}", "{sky}", "{news}"} {
		fresh = fresh || strings.Contains(a.Text, w)
	}
	return a, fresh && s.What != "track"
}

// ShopSound is the sound of something to say at a moment: only when it is about to be said, or anybody with the link could keep the
// voice busy.
func (e *Engine) ShopSound(ctx context.Context, p *model.ShopPlace, id uint, at, now time.Time) (string, error) {
	says, err := e.shopSays(p.ID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(says, func(s model.ShopSay) bool { return s.ID == id })
	if i < 0 || at.Before(now.Add(-2*time.Minute)) || at.After(now.Add(shopAhead+time.Minute)) {
		return "", os.ErrNotExist
	}
	s, at := &says[i], at.In(e.Loc())
	if _, fresh := e.shopText(s, p); fresh && at.After(now.Add(shopReady)) || !slices.ContainsFunc(sayTimes(s, at.Add(-time.Second), at.Add(time.Second)), at.Equal) {
		return "", os.ErrNotExist
	}
	return e.ShopHear(ctx, s, p, at)
}

// ShopHear makes the sound of something to say, all of them as loud as each other.
func (e *Engine) ShopHear(ctx context.Context, s *model.ShopSay, p *model.ShopPlace, at time.Time) (string, error) {
	if s.What == "track" {
		return e.shopTrack(ctx, ptr(s.MediaID))
	}
	a, _ := e.shopText(s, p)
	if s.What == "announcement" && a.ID == 0 {
		return "", i18n.Err("choose_an_announcement")
	}
	_, file, err := e.Announce(ctx, &a, at)
	if err != nil {
		return "", err
	}
	if !strings.Contains(a.Text, "{news}") { // those with the news have it already
		if file, err = e.dress(ctx, []string{file}, a.IntroID, a.BedID); err != nil {
			return "", err
		}
	}
	return e.shopFile(ctx, file, file, nil)
}

func (e *Engine) shopTrack(ctx context.Context, id uint) (string, error) {
	var m model.Media
	if e.app.DB.Where("storage_id = ?", e.st.Load().MediaStorageID).Limit(1).Find(&m, id).RowsAffected == 0 {
		return "", i18n.Err("choose_a_track")
	}
	d, err := e.app.Driver(m.StorageID)
	if err != nil {
		return "", err
	}
	file, err := fetch(d, m.Path, 20*time.Second)
	if err != nil {
		return "", err
	}
	in, out := cues(&m, e.st.Load().Broadcast)
	return e.shopFile(ctx, file, fmt.Sprint(m.UniqueID, m.Size, m.Mtime, in, out), []string{"-ss", fmt.Sprintf("%.3f", in), "-t", fmt.Sprintf("%.3f", min(out-in, shopLongest))})
}

// shopFile makes the small file that the page plays. Every browser opens an MP3.
func (e *Engine) shopFile(ctx context.Context, file, key string, part []string) (string, error) {
	sum := sha256.Sum256([]byte("shop 1|" + key))
	to := e.app.Path("cache", "speech", hex.EncodeToString(sum[:12])+".mp3")
	if _, err := os.Stat(to); err == nil {
		now := time.Now()
		_ = os.Chtimes(to, now, now)
		return to, nil
	}
	filter := "aresample=44100"
	if part != nil { // what was read aloud is as loud as it has to be
		filter = "loudnorm=I=-16:TP=-1.5:LRA=11," + filter
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	tmp := to + "." + Token(4) + ".mp3"
	defer os.Remove(tmp)
	args := slices.Concat([]string{"-n", "5", "ffmpeg", "-y", "-v", "error"}, part, audio.In(file), []string{"-vn", "-map", "0:a:0", "-af", filter, "-ac", "2", "-c:a", "libmp3lame", "-b:a", "160k", tmp})
	if b, err := exec.CommandContext(ctx, "nice", args...).CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, short(string(b), 300))
	}
	return to, os.Rename(tmp, to)
}

// CheckShop checks what was written of a place.
func CheckShop(p *model.ShopPlace) error {
	if p.Name = Clip(strings.TrimSpace(Clean(p.Name)), 80); p.Name == "" {
		return i18n.Err("give_the_place_a_name")
	}
	if p.Hours == nil {
		p.Hours = []model.ShopHours{}
	}
	if len(p.Hours) > 20 || slices.ContainsFunc(p.Hours, func(h model.ShopHours) bool { return !okTime(h.From) || !okTime(h.To) || !okDays(h.Days) }) {
		return i18n.Err("this_time_is_not_valid")
	}
	if p.Silent < 0 || p.Silent > 1440 {
		return i18n.Err("write_the_minutes_from_to", "from", 0, "to", 1440)
	}
	return nil
}

// CheckShopSay checks what is said in the places.
func (e *Engine) CheckShopSay(s *model.ShopSay) error {
	if s.Name = Clip(strings.TrimSpace(Clean(s.Name)), 80); s.Name == "" {
		return i18n.Err("give_the_announcement_a_name")
	}
	mine := func(m any, id *uint, where string, args ...any) bool {
		var n int64
		e.app.DB.Model(m).Where("id = ?", ptr(id)).Where(where, args...).Count(&n)
		return n == 1
	}
	switch s.What {
	case "text":
		if s.Text = strings.TrimSpace(s.Text); s.Text == "" {
			return i18n.Err("write_what_the_voice_should_say")
		}
		if len([]rune(s.Text)) > 600 {
			return i18n.Err("the_text_is_too_long")
		}
		if _, ok := FindVoice(s.Voice); !ok {
			return i18n.Err("choose_a_voice")
		}
		for _, code := range shopCode(s.Text) {
			if !slices.Contains([]string{"{station}", "{time}", "{day}", "{place}"}, code) {
				return i18n.Err("the_voice_does_not_know_code", "code", code)
			}
		}
	case "track":
		var m model.Media
		if e.app.DB.Where("storage_id = ?", e.st.Load().MediaStorageID).Limit(1).Find(&m, ptr(s.MediaID)).RowsAffected == 0 {
			return i18n.Err("choose_a_track")
		}
		if m.Length > shopLongest {
			return i18n.Err("at_most_n_minutes_long", "n", shopLongest/60)
		}
	case "announcement":
		if !mine(&model.Announcement{}, s.SaysID, "station_id = ?", e.id) {
			return i18n.Err("choose_an_announcement")
		}
	default:
		return i18n.Err("write_what_the_voice_should_say")
	}
	if s.Speed < .5 || s.Speed > 2 {
		s.Speed = 1
	}
	if !okDays(s.Days) || len(s.At) > 60 || !okTime(s.From) || !okTime(s.To) || slices.ContainsFunc(s.At, func(x int) bool { return !okTime(x) }) {
		return i18n.Err("this_time_is_not_valid")
	}
	if slices.Sort(s.At); len(s.At) == 0 && (s.Every < shopOftenest || s.Every > 1440) {
		return i18n.Err("write_the_minutes_from_to", "from", shopOftenest, "to", 1440)
	}
	s.At = slices.Compact(s.At)
	var n int64
	e.app.DB.Model(&model.ShopPlace{}).Where("station_id = ? AND id IN ?", e.id, append([]uint{0}, s.Places...)).Count(&n)
	if int(n) != len(s.Places) {
		return i18n.Err("choose_a_place_of_this_station")
	}
	for _, l := range []*[]int{&s.Days, &s.At} {
		if *l == nil {
			*l = []int{}
		}
	}
	if s.Places == nil {
		s.Places = []uint{}
	}
	return nil
}

func shopCode(text string) (out []string) {
	for {
		_, after, ok := strings.Cut(text, "{")
		code, rest, closed := strings.Cut(after, "}")
		if !ok || !closed {
			return
		}
		out, text = append(out, "{"+code+"}"), rest
	}
}

func okTime(n int) bool { return n >= 0 && n < 2400 && n%100 < 60 }

func okDays(l []int) bool {
	return !slices.ContainsFunc(l, func(d int) bool { return d < 1 || d > 7 })
}

// ---------------------------------------------------------------- how they are doing

// ShopSays keeps what the page of a place said of itself.
func (a *App) ShopSays(p *model.ShopPlace, r ShopReport) {
	r.Device = Clip(Clean(r.Device), 40)
	if !slices.Contains([]string{"on", "wait", "hand", "touch", "closed"}, r.State) {
		r.State = "wait"
	}
	r.at = time.Now()
	d := &a.shops
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.now == nil {
		d.now = map[uint]map[string]ShopReport{}
	}
	all := d.now[p.ID]
	if all == nil {
		all = map[string]ShopReport{}
		d.now[p.ID] = all
	}
	if was, known := all[r.Device]; !known && len(all) >= 8 { // who opens it over and over does not fill the memory
		oldest := slices.MinFunc(slices.Collect(maps.Keys(all)), func(x, y string) int { return all[x].at.Compare(all[y].at) })
		delete(all, oldest)
	} else if r.Said == nil {
		r.Said = was.Said
	}
	all[r.Device] = r
}

// shopDevices are those with the page open, and the last thing that was said there.
func (a *App) shopDevices(id uint, now time.Time) (l []ShopReport, said *ShopSaid) {
	a.shops.mu.Lock()
	defer a.shops.mu.Unlock()
	for _, r := range a.shops.now[id] {
		if r.Said != nil && (said == nil || r.Said.At > said.At) {
			said = r.Said
		}
		if now.Sub(r.at) < shopAlive {
			l = append(l, r)
		}
	}
	return
}

// shopState sums them up: one that plays is enough.
func shopState(l []ShopReport) (state string, volume float64) {
	order := []string{"on", "mute", "wait", "hand", "touch", "closed"}
	best := len(order)
	for _, r := range l {
		s := r.State
		if s == "on" && r.Volume == 0 {
			s = "mute"
		}
		if i := slices.Index(order, s); i < best {
			best, state, volume = i, s, r.Volume
		}
	}
	return
}

// ShopNow is how a place is doing.
func (e *Engine) ShopNow(p *model.ShopPlace, now time.Time) ShopNow {
	l, said := e.app.shopDevices(p.ID, now)
	x := ShopNow{Devices: len(l), Said: said}
	if x.State, x.Volume = shopState(l); len(l) == 0 {
		if x.State = "gone"; p.SeenAt == nil {
			x.State = "never"
		}
	}
	var until time.Time
	if x.Open, _, until = shopOpen(p.Hours, now.In(e.Loc())); !until.IsZero() {
		x.Until = &until
	}
	return x
}

// shopSilent tells since when a place that should play does not, when it is long enough to say it. from: nobody can know what
// happened before.
func shopSilent(p *model.ShopPlace, now, from time.Time) (since time.Time, yes bool) {
	open, began, _ := shopOpen(p.Hours, now)
	if !open || p.Silent == 0 || p.SeenAt == nil {
		return
	}
	since = *p.SeenAt // it was opened, and never played
	if p.PlayedAt != nil {
		since = *p.PlayedAt
	}
	for _, t := range []time.Time{began, from} {
		if t.After(since) {
			since = t
		}
	}
	return since, now.Sub(since) >= time.Duration(p.Silent)*time.Minute
}

// watchShops writes down who plays, and tells the station when a place is silent.
func (a *App) watchShops() {
	if !a.anyShop() {
		return
	}
	var l []model.ShopPlace
	if a.DB.Where("hash <> ''").Find(&l).Error != nil {
		return
	}
	d, now := &a.shops, time.Now()
	if d.off == nil {
		d.off = map[uint]time.Time{}
	}
	for i := range l {
		p := &l[i]
		e := a.Engine(p.StationID)
		if !e.onTheAir() {
			d.off[p.StationID] = now // the place is silent because the station is
			continue
		}
		on, _ := a.shopDevices(p.ID, now)
		state, _ := shopState(on)
		if len(on) > 0 {
			p.SeenAt = &now
			set := map[string]any{"seen_at": now}
			if state == "on" {
				p.PlayedAt, set["played_at"] = &now, now
			}
			a.DB.Model(&model.ShopPlace{}).Where("id = ?", p.ID).Updates(set)
		}
		from := d.off[p.StationID]
		if from.Before(d.from) {
			from = d.from
		}
		since, silent := shopSilent(p, now.In(e.Loc()), from)
		name, place := e.st.Load().Name, p.Name
		page := "\n" + a.URL("/station/"+e.st.Load().UUID+"/places")
		switch {
		case silent && p.ToldAt == nil:
			a.DB.Model(p).Update("told_at", since)
			why := map[string]string{"": i18n.Key("its_tablet_does_not_answer"), "hand": i18n.Key("somebody_stopped_it_there"), "touch": i18n.Key("its_tablet_waits_for_a_touch"), "mute": i18n.Key("its_volume_is_at_zero"), "wait": i18n.Key("its_tablet_does_not_get_the_sound")}[state]
			a.Tell(p.StationID, "profile", func(lang string) string {
				return "🔇 " + name + ": " + i18n.T(lang, "place_is_silent_for_n_minutes", "place", place, "n", int(now.Sub(since).Minutes())) + " " + i18n.T(lang, why) + page
			})
		case p.ToldAt != nil && state == "on":
			long := int(now.Sub(*p.ToldAt).Minutes())
			a.DB.Model(p).Update("told_at", nil)
			a.Tell(p.StationID, "profile", func(lang string) string {
				return "🔊 " + name + ": " + i18n.T(lang, "place_plays_again_after_n_minutes", "place", place, "n", long) + page
			})
		case p.ToldAt != nil:
			if open, _, _ := shopOpen(p.Hours, now.In(e.Loc())); !open { // it closed: tomorrow is another day
				a.DB.Model(p).Update("told_at", nil)
			}
		}
	}
}

// shopAgent is how the page of a place is called among the listeners: one device, with the name of the place, whatever its line and
// its browser are.
func shopAgent(p *model.ShopPlace) string {
	return shopSign + utoa(p.ID) + " " + strings.NewReplacer("/", " ", "(", "", ")", "").Replace(p.Name)
}

const shopSign = "OpenRegia-Place/"
