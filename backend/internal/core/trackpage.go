package core

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"

	"openregia/internal/model"
	"openregia/internal/video"
)

// Everything about a track on one page. Plays count by name as well as by file: the same song may have more files, and one that a DJ has
// played was never in the library.

// Track is which one it is.
type Track struct {
	SongID  string       `json:"song_id"`
	Title   string       `json:"title"`
	Artist  string       `json:"artist"`
	Album   string       `json:"album"`
	Art     string       `json:"art"`
	Media   *model.Media `json:"media"`   // nil: it is not in the library
	Others  []uint       `json:"-"`       // files with the same name, this one included
	Version string       `json:"version"` // "Live, Remix": what its name says
}

var songKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TrackOf looks for a track by its number in the library, or by its name as the history keeps it.
func (a *App) TrackOf(st *model.Station, ref string) (*Track, error) {
	t := &Track{}
	lib := func() *gorm.DB { return a.DB.Where("storage_id = ?", st.MediaStorageID) }
	var m model.Media
	if songKey.MatchString(ref) { // before the numbers: a key may be made only of digits
		t.SongID = ref
		// The one in rotation first: the others are often left there from before.
		if lib().Where("song_id = ?", ref).Order("EXISTS (SELECT 1 FROM playlist_media pm WHERE pm.media_id = media.id) DESC, id").Limit(1).Find(&m).RowsAffected > 0 {
			t.Media = &m
		}
	} else {
		n, err := strconv.ParseUint(ref, 10, 32)
		if err != nil {
			return nil, gorm.ErrRecordNotFound
		}
		if err := lib().First(&m, n).Error; err != nil {
			return nil, err
		}
		t.Media, t.SongID = &m, m.SongID
	}
	if t.Media != nil {
		t.Title, t.Artist, t.Album, t.Version = m.Title, m.Artist, m.Album, strings.Join(versionOf(&m), ", ")
	} else if err := a.DB.Raw(`SELECT title, artist, album FROM (
			(SELECT title, artist, album, 1 AS n FROM song_histories WHERE station_id = @s AND song_id = @k ORDER BY started_at DESC LIMIT 1)
			UNION ALL (SELECT title, artist, '', 2 FROM hearts WHERE station_id = @s AND song_id = @k LIMIT 1)
			UNION ALL (SELECT title, artist, '', 3 FROM song_votes WHERE station_id = @s AND song_id = @k LIMIT 1)) x ORDER BY n LIMIT 1`, map[string]any{"s": st.ID, "k": ref}).Row().Scan(&t.Title, &t.Artist, &t.Album); err != nil {
		return nil, gorm.ErrRecordNotFound
	}
	t.Art = a.artURL(st, t.Media)
	if err := lib().Model(&model.Media{}).Where("song_id = ?", t.SongID).Pluck("id", &t.Others).Error; err != nil {
		return nil, err
	}
	if t.Media != nil && !slices.Contains(t.Others, m.ID) {
		t.Others = append(t.Others, m.ID)
	}
	return t, nil
}

// played is every time it was on air: with this name, or from this file when it had another one.
func (t *Track) played(db *gorm.DB, station uint) *gorm.DB {
	if t.Media == nil {
		return db.Table("song_histories h").Where("h.station_id = ? AND h.song_id = ?", station, t.SongID)
	}
	return db.Table("song_histories h").Where("h.station_id = ? AND (h.song_id = ? OR h.media_id = ?)", station, t.SongID, t.Media.ID)
}

// ---------------------------------------------------------------- how it goes

// TrackNumbers are for who may see the statistics.
type TrackNumbers struct {
	Plays    int        `json:"plays"`
	First    *time.Time `json:"first"`
	Last     *time.Time `json:"last"`
	Seconds  float64    `json:"seconds"` // listened, by everybody
	Air      float64    `json:"air"`     // it has been on air, of what was counted
	Usual    float64    `json:"usual"`   // listeners there are usually at those hours. 0: not known
	Months   []MonthOf  `json:"months"`
	Hours    []int      `json:"hours"` // plays by hour of the day
	List     []PlayOf   `json:"list"`
	Stay     *Stay      `json:"stay"`
	Likes    int        `json:"likes"`
	Dislikes int        `json:"dislikes"`
	Hearts   int        `json:"hearts"`
	Requests int        `json:"requests"`
	Chart    []ChartOf  `json:"chart"`
	Best     int        `json:"best"` // place in the weekly chart. 0: never
	Weeks    int        `json:"weeks"`
}

type MonthOf struct {
	T       time.Time `json:"t"`
	Plays   int       `json:"plays"`
	Seconds float64   `json:"seconds"`
}

type PlayOf struct {
	ID        uint      `json:"id"`
	StartedAt time.Time `json:"started_at"`
	Source    string    `json:"source"`
	Start     int       `json:"listeners_start"`
	End       int       `json:"listeners_end"`
	Seconds   float64   `json:"seconds"`
	Duration  float64   `json:"duration"`
}

type ChartOf struct {
	MadeAt time.Time `json:"made_at"`
	Place  int       `json:"place"`
}

const playsShown = 50

// TrackNumbers adds them up.
func (a *App) TrackNumbers(st *model.Station, t *Track) (*TrackNumbers, error) {
	a.FillListened()
	n := &TrackNumbers{Months: []MonthOf{}, Hours: make([]int, 24), List: []PlayOf{}, Chart: []ChartOf{}}
	played := func() *gorm.DB { return t.played(a.DB, st.ID) }
	if err := played().Select(`count(*), min(h.started_at), max(h.started_at), coalesce(sum(h.listen_seconds), 0), coalesce(sum(extract(epoch FROM h.ended_at - h.started_at)) FILTER (WHERE h.listen_seconds IS NOT NULL), 0)`).
		Row().Scan(&n.Plays, &n.First, &n.Last, &n.Seconds, &n.Air); err != nil {
		return nil, err
	}
	if n.Plays > 0 {
		// The months from the first time, at most the last twelve.
		if err := a.DB.Raw(`WITH p AS (?), m AS (SELECT generate_series(GREATEST(date_trunc('month', ?::timestamptz AT TIME ZONE ?), date_trunc('month', now() AT TIME ZONE ?) - interval '11 months'), date_trunc('month', now() AT TIME ZONE ?), interval '1 month') AS a)
			SELECT m.a AT TIME ZONE ? AS t, count(p.at) AS plays, coalesce(sum(p.seconds), 0) AS seconds FROM m LEFT JOIN p ON p.at >= m.a AND p.at < m.a + interval '1 month' GROUP BY m.a ORDER BY m.a`,
			played().Select("h.started_at AT TIME ZONE ? AS at, h.listen_seconds AS seconds", st.Timezone).Where("h.started_at > now() - interval '13 months'"), n.First, st.Timezone, st.Timezone, st.Timezone, st.Timezone).Scan(&n.Months).Error; err != nil {
			return nil, err
		}
		var hours []struct{ Hour, N int }
		if err := played().Select("extract(hour FROM h.started_at AT TIME ZONE ?)::int AS hour, count(*) AS n", st.Timezone).Group("hour").Scan(&hours).Error; err != nil {
			return nil, err
		}
		for _, x := range hours {
			n.Hours[x.Hour%24] = x.N
		}
		if err := played().Joins("LEFT JOIN playlists p ON p.id = h.playlist_id").
			Select(`h.id, h.started_at, coalesce(p.name, CASE WHEN h.streamer_id IS NOT NULL THEN 'i18n:["Live shows"]' WHEN h.request_id IS NOT NULL THEN 'i18n:["Requests"]' ELSE '' END) AS source, h.listeners_start AS start, h.listeners_end AS "end", coalesce(h.listen_seconds, 0) AS seconds, h.duration`).
			Order("h.started_at DESC").Limit(playsShown).Scan(&n.List).Error; err != nil {
			return nil, err
		}
		// How many people there usually are at the hours when it is on air, to know whether the track has something to do with it.
		_ = a.DB.Raw(`SELECT coalesce(avg(x.v), 0) FROM (?) p JOIN LATERAL (SELECT sum(avg*samples)/NULLIF(sum(samples), 0) AS v FROM analytics WHERE station_id = ? AND period = 'hour' AND moment > now() - interval '60 days'
			AND extract(hour FROM moment AT TIME ZONE ?) = p.h) x ON true`, played().Select("extract(hour FROM h.started_at AT TIME ZONE ?) AS h", st.Timezone).Order("h.started_at DESC").Limit(100), st.ID, st.Timezone).Row().Scan(&n.Usual)
		var err error
		if n.Stay, err = a.stay(st.ID, t); err != nil {
			return nil, err
		}
	}
	files := t.Others
	if len(files) == 0 {
		files = []uint{0}
	}
	if err := a.DB.Raw(`SELECT (SELECT count(*) FILTER (WHERE value > 0) FROM song_votes WHERE station_id = @s AND song_id = @k), (SELECT count(*) FILTER (WHERE value < 0) FROM song_votes WHERE station_id = @s AND song_id = @k),
		(SELECT count(*) FROM hearts WHERE station_id = @s AND song_id = @k), (SELECT count(*) FROM song_requests WHERE station_id = @s AND media_id IN @m)`, map[string]any{"s": st.ID, "k": t.SongID, "m": files}).Row().Scan(&n.Likes, &n.Dislikes, &n.Hearts, &n.Requests); err != nil {
		return nil, err
	}
	if err := a.DB.Raw(`SELECT w.made_at, (r->>'place')::int AS place FROM chart_weeks w, jsonb_array_elements(w.rows) r WHERE w.station_id = ? AND jsonb_typeof(w.rows) = 'array' AND r->>'song_id' = ? ORDER BY w.made_at DESC`, st.ID, t.SongID).Scan(&n.Chart).Error; err != nil {
		return nil, err
	}
	n.Weeks = len(n.Chart)
	for _, c := range n.Chart {
		if n.Best == 0 || c.Place < n.Best {
			n.Best = c.Place
		}
	}
	n.Chart = n.Chart[:min(len(n.Chart), 12)]
	return n, nil
}

// ---------------------------------------------------------------- who stays

const (
	stayParts  = 20  // of a track, from its beginning to its end
	stayPlays  = 200 // the latest ones are enough, and the listens of years ago are not kept
	stayFew    = 20  // people who were there. With fewer, one who goes away looks like a crowd
	stayOthers = 300 // tracks as long as this one
)

// Stay says how many of those who were there when it began are still there, a twentieth of the track after the other.
type Stay struct {
	People int       `json:"people"` // when it began, all the plays together
	Plays  int       `json:"plays"`
	Left   []float64 `json:"left"`   // share of them, from 1 down
	Usual  []float64 `json:"usual"`  // the same for the other tracks as long as this. Empty: too few
	Joined int       `json:"joined"` // who arrived while it was on air
	Length float64   `json:"length"`
}

// staying turns how many left in each part into how many were still there at its end.
func staying(people int, left []int) []float64 {
	out := make([]float64, 0, len(left)+1)
	still := people
	out = append(out, 1)
	for _, n := range left {
		still -= n
		out = append(out, float64(still)/float64(max(people, 1)))
	}
	return out
}

func (a *App) stay(station uint, t *Track) (*Stay, error) {
	if a.Settings().AnalyticsLevel == "none" { // the single listens are not saved
		return nil, nil
	}
	const whole = "h.ended_at > h.started_at + interval '20 seconds' AND h.started_at > now() - interval '180 days'"
	// What was cut by a live show, or skipped, would say that everybody had left.
	read := func(plays *gorm.DB) (s Stay, err error) {
		left := make([]int, stayParts)
		var rows []struct{ Part, N int }
		if err = a.DB.Raw(`WITH p AS MATERIALIZED (?) SELECT CASE WHEN l.started_at > p.a THEN -1 WHEN l.ended_at IS NULL OR l.ended_at >= p.b THEN ? ELSE LEAST(floor(extract(epoch FROM l.ended_at - p.a) / extract(epoch FROM p.b - p.a) * ?)::int, ?) END AS part, count(*) AS n
			FROM p JOIN listeners l ON l.station_id = ? AND l.device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(p.a, p.b) GROUP BY 1`, plays, stayParts, stayParts, stayParts-1, station).Scan(&rows).Error; err != nil {
			return
		}
		for _, r := range rows {
			switch {
			case r.Part < 0:
				s.Joined = r.N
			case r.Part < stayParts:
				left[r.Part] = r.N
				s.People += r.N
			default:
				s.People += r.N
			}
		}
		s.Left = staying(s.People, left)
		return
	}
	mine := t.played(a.DB, station).Where(whole).Order("h.started_at DESC").Limit(stayPlays)
	var n int
	var length float64
	if err := a.DB.Raw("SELECT count(*), coalesce(avg(extract(epoch FROM b - a)), 0) FROM (?) x", mine.Session(&gorm.Session{}).Select("h.started_at AS a, h.ended_at AS b")).Row().Scan(&n, &length); err != nil || n == 0 {
		return nil, err
	}
	s, err := read(mine.Session(&gorm.Session{}).Select("h.started_at AS a, h.ended_at AS b"))
	if err != nil || s.People < stayFew {
		return nil, err
	}
	s.Plays, s.Length = n, length
	others, err := read(a.DB.Table("song_histories h").Select("h.started_at AS a, h.ended_at AS b").Where("h.station_id = ? AND h.song_id <> ? AND h.campaign_id IS NULL AND NOT h.host", station, t.SongID).Where(whole).
		Where("extract(epoch FROM h.ended_at - h.started_at) BETWEEN ? AND ?", length*0.75, length*1.33).Order("h.started_at DESC").Limit(stayOthers))
	if err != nil {
		return nil, err
	}
	if s.Usual = []float64{}; others.People >= stayFew*5 {
		s.Usual = others.Left
	}
	return &s, nil
}

// ---------------------------------------------------------------- words and versions

// Lyrics are the words of a track.
type Lyrics struct {
	Lines []LyricsLine `json:"lines"` // with their times, when they are known
	Text  string       `json:"text"`  // without
	Found bool         `json:"found"` // on LRCLIB, and not in the file
}

type LyricsLine struct {
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

var lrcMark = regexp.MustCompile(`(?m)^(\s*\[[^\]\n]*\])+[ \t]*|<\d+:\d+(\.\d+)?>`)

// TrackWords gives the lyrics that are here already. It asks nobody: opening a page does not tell others which track it is.
func (a *App) TrackWords(m *model.Media) *Lyrics {
	text, found := m.Lyrics, false
	if strings.TrimSpace(text) == "" {
		var known model.TrackLyrics
		if a.DB.Limit(1).Find(&known, "media_id = ? AND song_id = ?", m.ID, m.SongID).RowsAffected == 0 || known.Text == "" {
			return nil
		}
		text, found = known.Text, true
	}
	w := &Lyrics{Lines: []LyricsLine{}, Found: found}
	for _, l := range video.ParseLRC(text) {
		w.Lines = append(w.Lines, LyricsLine{l.At, l.Text})
	}
	if len(w.Lines) == 0 {
		w.Text = strings.TrimSpace(lrcMark.ReplaceAllString(text, ""))
		if w.Text == "" {
			return nil
		}
	}
	return w
}

// TrackVersion is another file with the same song.
type TrackVersion struct {
	ID       uint    `json:"id"`
	UniqueID string  `json:"unique_id"`
	ArtAt    int64   `json:"art_updated_at"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Album    string  `json:"album"`
	Year     string  `json:"year"`
	Length   float64 `json:"length"`
	Words    string  `json:"version"`
	Why      string  `json:"why"` // same: the same recording; artist: the same song by the same artist; title: the same title by somebody else
	Plays    int64   `json:"plays"`
}

var (
	aboutVersion  = regexp.MustCompile(`(?i)\s*[(\[][^)\]]*\b(live|dal vivo|remix|rmx|mix|edit|extended|acoustic|acustic[ao]|unplugged|instrumental|strumentale|karaoke|clean|explicit|remaster(?:ed|izzato)?|demo|cover|version|versione|radio|single|album|mono|stereo|bonus|feat|ft|with|con|\d{4})\b[^)\]]*[)\]]`)
	afterDash     = regexp.MustCompile(`(?i)\s+[-–—]\s+[^-–—]*\b(live|dal vivo|remix|rmx|mix|edit|extended|acoustic|acustic[ao]|unplugged|instrumental|strumentale|karaoke|remaster(?:ed|izzato)?|demo|version|versione|mono|stereo|\d{4})\b.*$`)
	guestsInTitle = regexp.MustCompile(`(?i)\s+(feat|ft)\.?\s.*$`)
)

// songOf takes away from a title what says which version it is.
func songOf(title string) string {
	s := strings.TrimSpace(guestsInTitle.ReplaceAllString(afterDash.ReplaceAllString(aboutVersion.ReplaceAllString(title, ""), ""), ""))
	return cmp.Or(s, strings.TrimSpace(title))
}

// letters are what is left of a name when two are compared.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

var likeSigns = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// TrackVersions looks in the library for the same song in other files: first what sounds the same, then what has the same title.
func (a *App) TrackVersions(st *model.Station, m *model.Media) ([]TrackVersion, error) {
	var same []uint
	if err := a.DB.Raw("SELECT CASE WHEN a_id = ? THEN b_id ELSE a_id END FROM media_pairs WHERE (a_id = ? OR b_id = ?) AND same AND NOT apart", m.ID, m.ID, m.ID).Scan(&same).Error; err != nil {
		return nil, err
	}
	song := songOf(m.Title)
	var l []model.Media
	q := a.DB.Where("storage_id = ? AND id <> ?", st.MediaStorageID, m.ID)
	if letters(song) == "" {
		if len(same) == 0 {
			return []TrackVersion{}, nil
		}
		q = q.Where("id IN ?", same)
	} else {
		q = q.Where("id IN ? OR lower(title) LIKE lower(?)", append([]uint{0}, same...), likeSigns.Replace(song)+"%")
	}
	if err := q.Order("id").Limit(500).Find(&l).Error; err != nil {
		return nil, err
	}
	out := []TrackVersion{}
	for i := range l {
		x := &l[i]
		v := TrackVersion{ID: x.ID, UniqueID: x.UniqueID, ArtAt: x.ArtAt, Title: cmp.Or(x.Title, x.Path), Artist: x.Artist, Album: x.Album, Year: x.Year, Length: x.Length, Words: strings.Join(versionOf(x), ", ")}
		switch {
		case slices.Contains(same, x.ID):
			v.Why = "same"
		case letters(songOf(x.Title)) != letters(song):
			continue
		case sameHands(m, x):
			v.Why = "artist"
		default:
			v.Why = "title"
		}
		out = append(out, v)
	}
	order := []string{"same", "artist", "title"}
	slices.SortStableFunc(out, func(x, y TrackVersion) int { return slices.Index(order, x.Why) - slices.Index(order, y.Why) })
	out = out[:min(len(out), 30)]
	ids := make([]uint, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	var plays []struct {
		MediaID uint
		N       int64
	}
	if len(ids) > 0 {
		if err := a.DB.Raw("SELECT media_id, count(*) AS n FROM song_histories WHERE station_id = ? AND media_id IN ? GROUP BY 1", st.ID, ids).Scan(&plays).Error; err != nil {
			return nil, err
		}
	}
	for _, p := range plays {
		out[slices.Index(ids, p.MediaID)].Plays = p.N
	}
	return out, nil
}

// sameHands tells whether two tracks have an artist in common.
func sameHands(x, y *model.Media) bool {
	names := func(m *model.Media) []string {
		l := m.Artists
		if len(l) == 0 {
			l = []string{m.Artist}
		}
		out := []string{}
		for _, n := range l {
			if n = letters(n); n != "" {
				out = append(out, n)
			}
		}
		return out
	}
	other := names(y)
	return slices.ContainsFunc(names(x), func(n string) bool { return slices.Contains(other, n) })
}
