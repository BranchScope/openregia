package core

import (
	"cmp"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// Podcasts counted the way advertisers ask for, by the rules of the IAB (Podcast Measurement Technical Guidelines 2.2): a listen is a
// person who in a day took at least one minute of the sound of an episode. Pieces of the same file go together, robots stay out.
// A person is an address and an app: of the two only a fingerprint is kept, good for one day.

const (
	playMinute = 60. // seconds of sound that make a listen
	playPieces = 300 // pieces of an episode kept for each person: some apps skip a lot
	playRobot  = 100 // episodes in one day from the same person: nobody listens to that many
	pageClient = "page"
)

// PodcastAsk is one request for the sound of an episode, when it is over.
type PodcastAsk struct {
	IP, UA string
	Page   bool  // it comes from our own page
	From   int64 // the first byte
	Sent   int64
	Size   int64 // of the whole file
	Since  time.Time
}

type plays struct {
	mu     sync.Mutex
	rows   map[string]*playRow
	starts map[uint]soundStart
	later  *time.Timer
}

type playRow struct {
	model.EpisodePlay
	dirty bool
}

type soundStart struct {
	file string
	at   int64
}

// podcastApps are the apps that say who they are: what to look for in their name, in small letters.
var podcastApps = [][2]string{{"spotify", "Spotify"}, {"overcast", "Overcast"}, {"pocket casts", "Pocket Casts"}, {"pocketcasts", "Pocket Casts"}, {"castbox", "Castbox"}, {"podcastaddict", "Podcast Addict"}, {"podcast addict", "Podcast Addict"}, {"antennapod", "AntennaPod"},
	{"amazonmusic", "Amazon Music"}, {"amazon music", "Amazon Music"}, {"audible", "Audible"}, {"google-podcast", "Google Podcasts"}, {"youtubemusic", "YouTube Music"}, {"deezer", "Deezer"}, {"iheartradio", "iHeartRadio"}, {"tunein", "TuneIn"}, {"player fm", "Player FM"}, {"playerfm", "Player FM"},
	{"podbean", "Podbean"}, {"castro", "Castro"}, {"downcast", "Downcast"}, {"podverse", "Podverse"}, {"fountain", "Fountain"}, {"castamatic", "Castamatic"}, {"podcastguru", "Podcast Guru"}, {"podcast guru", "Podcast Guru"}, {"podimo", "Podimo"}, {"podkicker", "Podkicker"}, {"podcast republic", "Podcast Republic"},
	{"gpodder", "gPodder"}, {"stitcher", "Stitcher"}, {"truefans", "TrueFans"}, {"goodpods", "Goodpods"}, {"snipd", "Snipd"}, {"podcasts/", "Apple Podcasts"}, {"itunes/", "Apple Podcasts"}, {"balados/", "Apple Podcasts"}}

// podcastRobots take the files of podcasts and do not listen to them, besides those that ParseUA knows.
var podcastRobots = []string{"bot", "crawl", "spider", "slurp", "curl/", "wget/", "python", "go-http-client", "java/", "libwww", "httpclient", "headless", "scrapy", "axios", "node-fetch", "facebookexternalhit", "itms", "podcast-sync", "feedfetcher", "trackable", "monitor", "openregia"}

// podcastClient tells which app it is, and whether it is a robot.
func podcastClient(ua string, page bool) (client, device string) {
	u := ParseUA(ua)
	low := strings.ReplaceAll(strings.ToLower(ua), "cubot", "") // a phone
	switch {
	case ua == "", low == "spotify/1.0", // its server, not who listens
		strings.HasPrefix(low, "atc/") && strings.Contains(low, "watchos"), strings.Contains(low, "(null)/(null) watchos"): // an Apple Watch takes again what the phone has
		return u.Client, "bot"
	}
	for _, a := range podcastApps { // before the robots: some apps give the address of their site, as robots do
		if strings.Contains(low, a[0]) {
			return a[1], cmp.Or(strings.TrimPrefix(u.Device, "bot"), "other")
		}
	}
	switch {
	case u.Device == "bot", slices.ContainsFunc(podcastRobots, func(r string) bool { return strings.Contains(low, r) }):
		return u.Client, "bot"
	case page:
		return pageClient, u.Device
	}
	return u.Client, u.Device
}

// join adds a piece to those there already: each second counts once.
func join(pieces [][2]float64, from, to float64) [][2]float64 {
	if to <= from {
		return pieces
	}
	pieces = append(pieces, [2]float64{math.Round(from*100) / 100, math.Round(to*100) / 100})
	slices.SortFunc(pieces, func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	out := pieces[:1]
	for _, p := range pieces[1:] {
		if last := &out[len(out)-1]; p[0] <= last[1]+.05 {
			last[1] = max(last[1], p[1])
		} else {
			out = append(out, p)
		}
	}
	for len(out) > playPieces { // the two nearest become one
		near := 1
		for i := range out[1:] {
			if out[i+1][0]-out[i][1] < out[near][0]-out[near-1][1] {
				near = i + 1
			}
		}
		out[near-1][1] = out[near][1]
		out = slices.Delete(out, near, near+1)
	}
	return out
}

func lasting(pieces [][2]float64) (s float64) {
	for _, p := range pieces {
		s += p[1] - p[0]
	}
	return s
}

// take adds a request to what this person took.
func (r *playRow) take(x PodcastAsk, start int64) {
	r.Asks++
	r.dirty = true
	if x.Sent <= 0 || x.Size <= start || r.Length <= 0 {
		return
	}
	second := func(b int64) float64 { return float64(max(b-start, 0)) / float64(x.Size-start) * r.Length }
	r.Took = join(r.Took, second(x.From), min(second(x.From+x.Sent), r.Length))
	r.Seconds = lasting(r.Took)
	r.Counted = r.Device != "bot" && (r.Seconds >= playMinute || r.Length < playMinute && r.Seconds >= r.Length*.995)
}

// playOf finds the row of a person. With the lock held.
func (a *App) playOf(st *model.Station, e *model.Episode, ip, ua string, page, add bool) *playRow {
	now := time.Now().In(a.Engine(st.ID).Loc())
	day := now.Format("2006-01-02")
	hash := HashToken(NetOf(ip) + "|" + ua + "|" + day + a.Settings().Secret)[:32]
	key := utoa(e.ID) + "|" + hash
	if r := a.plays.rows[key]; r != nil {
		return r
	}
	r := &playRow{}
	a.DB.Where("episode_id = ? AND day = ? AND hash = ?", e.ID, day, hash).Limit(1).Find(&r.EpisodePlay)
	if r.ID == 0 {
		if !add {
			return nil
		}
		fresh := []model.Episode{*e}
		a.FreshSound(fresh)
		r.EpisodePlay = model.EpisodePlay{StationID: st.ID, PodcastID: e.PodcastID, EpisodeID: e.ID, Day: day, Hash: hash, Length: fresh[0].Length, FirstAt: now}
		r.Client, r.Device = podcastClient(ua, page)
		if a.Settings().AnalyticsLevel == "none" {
			r.Client = ""
		} else {
			r.Country = a.Geo.Lookup(ip).Country
		}
	}
	if a.plays.rows == nil {
		a.plays.rows = map[string]*playRow{}
	}
	a.plays.rows[key] = r
	return r
}

// CountEpisode writes down a request for an episode.
func (a *App) CountEpisode(st *model.Station, p *model.Podcast, e *model.Episode, x PodcastAsk) {
	start := int64(0)
	if x.Sent > 0 {
		start = a.soundStart(p, e)
	}
	a.plays.mu.Lock()
	defer a.plays.mu.Unlock()
	r := a.playOf(st, e, x.IP, x.UA, x.Page, true)
	if r.FirstAt.After(x.Since) {
		r.FirstAt = x.Since
	}
	r.take(x, start)
	r.LastAt = time.Now()
	a.savePlaysSoon()
}

// HeardEpisode writes down which seconds came out of the speakers of somebody on our page. Only for who has the file.
func (a *App) HeardEpisode(st *model.Station, e *model.Episode, ip, ua string, pieces [][2]float64) {
	a.plays.mu.Lock()
	defer a.plays.mu.Unlock()
	r := a.playOf(st, e, ip, ua, true, false)
	if r == nil || r.Device == "bot" {
		return
	}
	for _, p := range pieces {
		r.Heard = join(r.Heard, max(p[0], 0), min(p[1], r.Length))
	}
	r.LastAt, r.dirty = time.Now(), true
	a.savePlaysSoon()
}

func (a *App) savePlaysSoon() {
	if a.plays.later == nil {
		a.plays.later = time.AfterFunc(10*time.Second, a.SavePlays)
	}
}

// SavePlays writes what arrived since the last time: an app that asks for a file in a hundred pieces is one row.
func (a *App) SavePlays() {
	a.plays.mu.Lock()
	defer a.plays.mu.Unlock()
	a.plays.later = nil
	for k, r := range a.plays.rows {
		if r.dirty {
			if err := a.DB.Save(&r.EpisodePlay).Error; err != nil {
				slog.Warn("a podcast listen was not saved", "err", err)
				a.savePlaysSoon()
				continue
			}
			r.dirty = false
		} else if time.Since(r.LastAt) > 10*time.Minute {
			delete(a.plays.rows, k)
		}
	}
	if len(a.plays.rows) > 0 && a.plays.later == nil {
		a.plays.later = time.AfterFunc(5*time.Minute, a.SavePlays) // to let go of who has finished
	}
}

// soundStart is where the sound begins in the file of an episode, as it is given to people.
func (a *App) soundStart(p *model.Podcast, e *model.Episode) int64 {
	sid, file, _, ok := a.EpisodeFile(p, e)
	if !ok {
		return 0
	}
	stamp := fmt.Sprint(file, e.Size, e.Length, e.Chapters)
	a.plays.mu.Lock()
	was, known := a.plays.starts[e.ID]
	a.plays.mu.Unlock()
	if known && was.file == stamp {
		return was.at
	}
	d, err := a.Driver(sid)
	if err != nil {
		return 0
	}
	f, err := d.Open(file)
	if err != nil {
		return 0
	}
	defer f.Close()
	at := int64(0)
	if !InFile(e, file) {
		at = audio.SoundStart(f)
	} else if x, err := WithChapters(e, f); err == nil {
		at = audio.SoundStart(x)
	}
	a.plays.mu.Lock()
	defer a.plays.mu.Unlock()
	if a.plays.starts == nil || len(a.plays.starts) > 5000 {
		a.plays.starts = map[uint]soundStart{}
	}
	a.plays.starts[e.ID] = soundStart{stamp, at}
	return at
}

// tendPlays forgets who listened when it is time to: how many they were stays.
func (a *App) tendPlays() {
	s := a.Settings()
	a.SavePlays()
	robots := a.DB.Exec(`UPDATE episode_plays p SET device = 'bot', counted = false FROM (SELECT station_id, day, hash FROM episode_plays WHERE hash <> '' AND counted AND last_at > now() - interval '2 days' GROUP BY 1, 2, 3 HAVING count(*) > ?) x
		WHERE p.station_id = x.station_id AND p.day = x.day AND p.hash = x.hash`, playRobot)
	if robots.RowsAffected > 0 {
		a.plays.mu.Lock()
		clear(a.plays.rows)
		a.plays.mu.Unlock()
	}
	days := s.ListenerDays
	if s.AnalyticsLevel == "none" {
		days = 1
	}
	if days > 0 {
		a.DB.Exec(`UPDATE episode_plays SET hash = '', took = NULL WHERE hash <> '' AND last_at < ?`, time.Now().AddDate(0, 0, -max(days, 1)).Add(-time.Hour))
	}
	// Whoever deletes an episode can put it back for a while, with its numbers.
	a.DB.Exec(`DELETE FROM episode_plays p WHERE last_at < ? AND NOT EXISTS (SELECT 1 FROM episodes e WHERE e.id = p.episode_id)`, time.Now().AddDate(0, 0, -changesDays-1))
}
