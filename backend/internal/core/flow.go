package core

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The curve of a show and of an episode: minute by minute how many are there, who comes in and who leaves, next to what was on and what
// was being said.

const (
	CurveLong = 12 * time.Hour
	curveFew  = 20 // people: with fewer the curve is drawn, and nothing is said about it
)

// flow is what happened among the listeners in every minute of a period.
type flow struct {
	Here []float64 // in the middle of the minute
	In   []int
	Out  []int
	All  []int // minutes when everybody went away at the same instant: the server, or its network
}

// flowOf reads it. Whoever is back within two minutes never left, and who stays less than half a minute never came: as in the advice.
func (e *Engine) flowOf(from, to time.Time) (*flow, error) {
	n := int(math.Ceil(to.Sub(from).Minutes()))
	f := &flow{Here: make([]float64, n), In: make([]int, n), Out: make([]int, n)}
	var rows []struct {
		Kind     string
		M, N, At int
	}
	err := e.app.DB.Raw(`WITH s AS MATERIALIZED (SELECT id, hash, started_at, ended_at, coalesce(ended_at, now()) AS until FROM listeners l
			WHERE station_id = @id AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(CAST(@from AS timestamptz) - interval '3 minutes', CAST(@to AS timestamptz) + interval '3 minutes')),
		came AS (SELECT floor(extract(epoch FROM started_at - @from) / 60)::int AS m FROM s l WHERE started_at >= @from AND started_at < @to AND until - started_at > interval '30 seconds'
			AND NOT EXISTS (SELECT 1 FROM s n WHERE n.hash = l.hash AND n.hash <> '' AND n.id <> l.id AND n.started_at < l.started_at AND n.until > l.started_at - interval '2 minutes')),
		gone AS (SELECT floor(extract(epoch FROM ended_at - interval '5 seconds' - @from) / 60)::int AS m, count(*) OVER (PARTITION BY date_trunc('second', ended_at)) AS same FROM s l
			WHERE ended_at >= CAST(@from AS timestamptz) + interval '5 seconds' AND ended_at < CAST(@to AS timestamptz) + interval '5 seconds' AND until - started_at > interval '30 seconds'
			AND NOT EXISTS (SELECT 1 FROM s n WHERE n.hash = l.hash AND n.hash <> '' AND n.id <> l.id AND n.started_at > l.started_at AND n.started_at < l.ended_at + interval '2 minutes' AND n.until > l.ended_at))
		SELECT 'in' AS kind, m, count(*) AS n, 0 AS at FROM came GROUP BY m
		UNION ALL SELECT 'out', m, count(*), max(same) FROM gone GROUP BY m
		UNION ALL SELECT 'here', 0, count(*), 0 FROM s WHERE started_at < @from AND (ended_at IS NULL OR ended_at >= @from)
		UNION ALL SELECT 'here', GREATEST(ceil(extract(epoch FROM started_at - @from) / 60 - 0.5), 0)::int AS m, count(*), 0 FROM s WHERE started_at >= @from AND started_at < @to GROUP BY 2
		UNION ALL SELECT 'here', GREATEST(ceil(extract(epoch FROM ended_at - @from) / 60 - 0.5), 0)::int AS m, -count(*), 0 FROM s WHERE ended_at >= @from AND ended_at < @to GROUP BY 2`,
		map[string]any{"id": e.id, "from": from, "to": to}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	burst := map[int]int{}
	for _, r := range rows {
		switch {
		case r.M < 0 || r.M >= n:
		case r.Kind == "in":
			f.In[r.M] += r.N
		case r.Kind == "out":
			f.Out[r.M] += r.N
			burst[r.M] = r.At
		default:
			f.Here[r.M] += float64(r.N)
		}
	}
	for m := 1; m < n; m++ {
		f.Here[m] += f.Here[m-1]
	}
	for m := range n {
		f.Here[m] = max(f.Here[m], 0)
		if before := f.Here[max(m-1, 0)]; burst[m] >= max(4, int(before*.3)) {
			f.All = append(f.All, m)
		}
	}
	return f, nil
}

// Curve is what the page draws.
type Curve struct {
	Kind    string      `json:"kind"` // air, episode
	Title   string      `json:"title"`
	From    *time.Time  `json:"from"`
	Length  float64     `json:"length"`
	Here    []float64   `json:"here"`
	In      []int       `json:"in"`
	Out     []int       `json:"out"`
	All     []int       `json:"all"`
	Apps    []float64   `json:"apps"`   // of an episode: who may have got there, from the pieces that the apps asked for
	People  int         `json:"people"` // the curve is made of
	Pieces  int         `json:"pieces"` // people whose app took pieces
	Whole   int         `json:"whole"`  // and those who took everything at once: nobody knows what they heard
	Few     bool        `json:"few"`
	Needed  int         `json:"needed"`
	Marks   []CurveMark `json:"marks"`
	Talk    [][2]int    `json:"talk"`  // seconds when somebody is talking
	Words   []string    `json:"words"` // of each minute. Empty: nobody has written them down
	WordsAt *WordsAt    `json:"words_at"`
	Moments []CurveTurn `json:"moments"`
}

// WordsAt is where the words of a curve can be written down, or read.
type WordsAt struct {
	Recording uint `json:"recording,omitempty"`
	Podcast   uint `json:"podcast,omitempty"`
	Episode   uint `json:"episode,omitempty"`
}

// CurveMark is something that was on.
type CurveMark struct {
	At      float64 `json:"at"`
	Seconds float64 `json:"seconds"`
	Kind    string  `json:"kind"` // track, jingle, sponsor, announcement, host, live, chapter
	Title   string  `json:"title"`
	Artist  string  `json:"artist,omitempty"`
}

// CurveTurn is a minute when many more than usual came in, or left.
type CurveTurn struct {
	Minute int     `json:"minute"`
	Lost   bool    `json:"lost"`
	N      int     `json:"n"`
	Usual  float64 `json:"usual"`
	sure   float64
}

// turns finds the minutes that chance can hardly explain, three of each kind at most.
func (c *Curve) turns() {
	c.Moments = []CurveTurn{}
	if c.Few = c.People < curveFew; c.Few {
		return
	}
	here, out, in, n := 0., 0, 0, 0
	for m := range c.Here {
		if !slices.Contains(c.All, m) {
			here, out, in, n = here+c.Here[m], out+c.Out[m], in+c.In[m], n+1
		}
	}
	look := func(lost bool, count []int, usual func(m int) float64) {
		var l []CurveTurn
		for m, x := range count {
			if u := usual(m); !slices.Contains(c.All, m) && x >= 4 && float64(x) >= 2*u {
				if z := 2 * (math.Sqrt(float64(x)+3./8) - math.Sqrt(u+3./8)); z >= adviceSure {
					l = append(l, CurveTurn{m, lost, x, u, z})
				}
			}
		}
		slices.SortStableFunc(l, func(a, b CurveTurn) int { return cmp.Compare(b.sure, a.sure) })
		var out []CurveTurn
		for _, x := range l {
			if len(out) < 3 && !slices.ContainsFunc(out, func(y CurveTurn) bool { return x.Minute-y.Minute < 3 && y.Minute-x.Minute < 3 }) {
				out = append(out, x)
			}
		}
		c.Moments = append(c.Moments, out...)
	}
	count := c.In
	if c.Kind == "episode" && len(count) > 1 { // everybody begins at the beginning: that says nothing
		count = slices.Clone(count)
		in, count[0] = in-count[0], 0
	}
	if here > 0 && n > 1 {
		look(true, c.Out, func(m int) float64 { return c.Here[max(m-1, 0)] * float64(out) / here })
		look(false, count, func(int) float64 { return float64(in) / float64(n) })
	}
	slices.SortFunc(c.Moments, func(a, b CurveTurn) int { return cmp.Compare(a.Minute, b.Minute) })
}

// say puts next to the curve what was said, from a moment of it on.
func (c *Curve) say(t *Transcript, from float64) {
	if t == nil {
		return
	}
	if c.Words == nil {
		c.Words = make([]string, len(c.Here))
	}
	for _, p := range t.Phrases {
		a, b := p.From+from, p.To+from
		if m := int(a / 60); a >= 0 && m < len(c.Words) && len(c.Words[m]) < 600 {
			c.Words[m] = strings.TrimSpace(c.Words[m] + " " + p.Text)
		}
		if p.Music || b <= 0 || a >= c.Length {
			continue
		}
		if x := [2]int{int(max(a, 0)), int(min(b, c.Length))}; len(c.Talk) > 0 && x[0]-c.Talk[len(c.Talk)-1][1] < 10 {
			c.Talk[len(c.Talk)-1][1] = max(c.Talk[len(c.Talk)-1][1], x[1])
		} else {
			c.Talk = append(c.Talk, x)
		}
	}
}

func newCurve(kind, title string, seconds float64) *Curve {
	n := max(int(math.Ceil((seconds-20)/60)), 1) // the last seconds go with the minute before
	return &Curve{Kind: kind, Title: title, Length: seconds, Needed: curveFew, Here: make([]float64, n), In: make([]int, n), Out: make([]int, n), All: []int{}, Marks: []CurveMark{}, Talk: [][2]int{}}
}

// aired are the tracks and the rest that went on air, as marks that begin at a moment.
func (e *Engine) airedMarks(from, to time.Time) ([]CurveMark, error) {
	var rows []model.SongHistory
	err := e.app.DB.Where("station_id = ? AND started_at < ? AND started_at > ? AND (ended_at IS NULL OR ended_at > ?)", e.id, to, from.Add(-6*time.Hour), from).Order("started_at, id").Find(&rows).Error
	out := make([]CurveMark, 0, len(rows))
	for _, h := range rows {
		kind := "jingle"
		switch {
		case h.CampaignID != nil:
			kind = "sponsor"
		case h.AnnounceID != nil:
			kind = "announcement"
		case h.Host:
			kind = "host"
		case h.Visible:
			kind = "track"
		}
		end := to
		if h.EndedAt != nil && h.EndedAt.Before(to) {
			end = *h.EndedAt
		}
		at := h.StartedAt.Sub(from).Seconds()
		out = append(out, CurveMark{At: max(at, 0), Seconds: end.Sub(from).Seconds() - max(at, 0), Kind: kind, Title: h.Title, Artist: h.Artist})
	}
	return out, err
}

// AirCurve is the curve of what went on air between two instants.
func (e *Engine) AirCurve(from, to time.Time, title string) (*Curve, error) {
	if now := time.Now(); to.After(now) {
		to = now
	}
	if to.Sub(from) < time.Minute || to.Sub(from) > CurveLong {
		return nil, i18n.Err("choose_from_a_minute_to_twelve_hours")
	}
	f, err := e.flowOf(from, to)
	if err != nil {
		return nil, err
	}
	c := newCurve("air", title, to.Sub(from).Seconds())
	c.From, c.Here, c.In, c.Out = &from, f.Here, f.In, f.Out
	c.All = append(c.All, f.All...)
	if err := e.app.DB.Raw(`SELECT count(DISTINCT CASE WHEN hash = '' THEN id::text ELSE hash END) FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(?, ?)`, e.id, from, to).Scan(&c.People).Error; err != nil {
		return nil, err
	}
	marks, err := e.airedMarks(from, to)
	if err != nil {
		return nil, err
	}
	c.Marks = append(c.Marks, marks...)
	var lives []model.LiveSession
	e.app.DB.Preload("Streamer").Where("station_id = ? AND started_at < ? AND (ended_at IS NULL OR ended_at > ?)", e.id, to, from).Order("started_at").Find(&lives)
	for i := range lives {
		l := &lives[i]
		at := l.StartedAt.Sub(from).Seconds()
		end := to
		if l.EndedAt != nil && l.EndedAt.Before(to) {
			end = *l.EndedAt
		}
		c.Marks = append(c.Marks, CurveMark{At: max(at, 0), Seconds: end.Sub(from).Seconds() - max(at, 0), Kind: "live", Title: l.Who()})
		t, _ := e.app.TranscriptOf(l.ID)
		if c.say(t, at); c.WordsAt == nil && (t != nil || l.RecordingPath != "") {
			c.WordsAt = &WordsAt{Recording: l.ID}
		}
	}
	c.turns()
	return c, nil
}

// EpisodeCurve is the curve of an episode. Only our page knows what came out of the speakers. An app that takes the sound in pieces, as
// it plays, tells at most how far somebody got. An app that takes everything at once tells nothing.
func (a *App) EpisodeCurve(st *model.Station, e *model.Episode) (*Curve, error) {
	a.SavePlays()
	fresh := []model.Episode{*e}
	a.FreshSound(fresh)
	c := newCurve("episode", e.Title, fresh[0].Length)
	n := len(c.Here)
	c.Apps = make([]float64, n)
	rows, err := a.DB.Model(&model.EpisodePlay{}).Select("took, heard, length, seconds, first_at, last_at").Where("station_id = ? AND episode_id = ? AND device <> 'bot' AND seconds > 0", st.ID, e.ID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p model.EpisodePlay
		if err := a.DB.ScanRows(rows, &p); err != nil {
			return nil, err
		}
		switch {
		case lasting(p.Heard) >= 5:
			c.People++
			c.hear(p.Heard)
		case p.Took == nil: // old, and forgotten
		case p.Seconds >= p.Length*.98 && p.LastAt.Sub(p.FirstAt).Seconds() < p.Length*.5:
			c.Whole++
		default:
			c.Pieces++
			for m := range n {
				if within(p.Took, float64(m)*60, min(float64(m+1)*60, c.Length)) >= 15 {
					c.Apps[m]++
				}
			}
		}
	}
	for _, x := range Marks(e) {
		c.Marks = append(c.Marks, CurveMark{At: x.At, Kind: "chapter", Title: x.Title})
	}
	for i := range c.Marks {
		end := c.Length
		if i+1 < len(c.Marks) {
			end = c.Marks[i+1].At
		}
		c.Marks[i].Seconds = end - c.Marks[i].At
	}
	if l := a.recordingOf(e); l != nil && l.EndedAt != nil { // the tracks that were on while it was recorded
		if played, err := a.Engine(st.ID).airedMarks(l.StartedAt, *l.EndedAt); err == nil {
			for _, x := range played {
				from, here := afterCuts(x.At, e.Cuts)
				to, still := afterCuts(x.At+x.Seconds, e.Cuts)
				if (here || still) && to-from > 1 && from < c.Length {
					x.At, x.Seconds = from, min(to, c.Length)-from
					c.Marks = append(c.Marks, x)
				}
			}
		}
	}
	t, _ := a.EpisodeWords(e)
	c.say(t, 0)
	c.WordsAt = &WordsAt{Podcast: e.PodcastID, Episode: e.ID}
	c.turns()
	return c, nil
}

func within(pieces [][2]float64, from, to float64) (s float64) {
	for _, p := range pieces {
		s += max(min(p[1], to)-max(p[0], from), 0)
	}
	return s
}

// hear adds what one person heard. Whoever skips some minutes leaves there, and comes in where they start again.
func (c *Curve) hear(pieces [][2]float64) {
	n := len(c.Here)
	for m := range n {
		if within(pieces, float64(m)*60, min(float64(m+1)*60, c.Length)) >= min(15, c.Length/2) {
			c.Here[m]++
		}
	}
	for i := 0; i < len(pieces); i++ {
		a, b := pieces[i][0], pieces[i][1]
		for i+1 < len(pieces) && pieces[i+1][0]-b < 30 { // half a minute forward is not leaving
			i++
			b = pieces[i][1]
		}
		if m := int(a / 60); m < n {
			c.In[m]++
		}
		if m := int(b / 60); m < n && b < c.Length-30 { // the others got to the end
			c.Out[m]++
		}
	}
}

// CurveChoice is something whose curve can be looked at.
type CurveChoice struct {
	Kind    string    `json:"kind"` // live, show, episode
	ID      uint      `json:"id"`
	Title   string    `json:"title"`
	Of      string    `json:"of"` // the podcast, or the DJ
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Listens int64     `json:"listens"`
}

// CurveChoices are the shows of the last weeks, and the episodes somebody listened to.
func (e *Engine) CurveChoices() ([]CurveChoice, error) {
	a, now := e.app, time.Now()
	out := []CurveChoice{}
	var shows []model.Show
	if err := a.DB.Where("station_id = ?", e.id).Order("id").Find(&shows).Error; err != nil {
		return nil, err
	}
	var lives []model.LiveSession
	if err := a.DB.Preload("Streamer").Omit("cuts").Where("station_id = ? AND started_at > ? AND ended_at - started_at > interval '3 minutes'", e.id, now.AddDate(0, 0, -90)).Order("started_at DESC").Limit(150).Find(&lives).Error; err != nil {
		return nil, err
	}
	for i := range lives {
		l := &lives[i]
		x := CurveChoice{Kind: "live", ID: l.ID, Title: l.Who(), From: l.StartedAt, To: *l.EndedAt}
		if k := slices.IndexFunc(shows, func(s model.Show) bool { return slices.Contains(s.Streamers, l.StreamerID) }); k >= 0 {
			x.Title, x.Of = shows[k].Name, x.Title
		}
		out = append(out, x)
	}
	for i := range shows { // those made of playlists: the last two weeks, from the schedule
		if len(shows[i].Playlists) == 0 {
			continue
		}
		var times []model.ScheduleItem
		a.DB.Where("playlist_id IN (SELECT id FROM playlists WHERE station_id = ? AND id IN ?)", e.id, shows[i].Playlists).Find(&times)
		for _, s := range schedule.Between(times, now.AddDate(0, 0, -14).In(e.Loc()), now.In(e.Loc())) {
			if !s.Point && s.End.Before(now) {
				out = append(out, CurveChoice{Kind: "show", ID: shows[i].ID, Title: shows[i].Name, From: s.Start, To: s.End})
			}
		}
	}
	slices.SortStableFunc(out, func(x, y CurveChoice) int { return y.From.Compare(x.From) })
	a.SavePlays()
	var eps []CurveChoice
	err := a.DB.Raw(`SELECT 'episode' AS kind, e.id, e.title, p.title AS of, coalesce(e.publish_at, e.created_at) AS from, coalesce(e.publish_at, e.created_at) AS to, x.n AS listens FROM episodes e JOIN podcasts p ON p.id = e.podcast_id
		JOIN (SELECT episode_id, count(*) FILTER (WHERE counted) AS n, max(last_at) AS last FROM episode_plays WHERE station_id = ? AND device <> 'bot' AND seconds > 0 GROUP BY 1) x ON x.episode_id = e.id ORDER BY x.last DESC LIMIT 200`, e.id).Scan(&eps).Error
	return append(out, eps...), err
}
