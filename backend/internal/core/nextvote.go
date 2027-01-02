package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// The listeners choose the next track among a few, from the public page and from the comments of the live videos.

// Choice is one of the tracks people can vote for.
type Choice struct {
	MediaID uint   `json:"-"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Art     string `json:"art"`
	Votes   int    `json:"votes"`
}

// Ballot is a vote, open or just closed.
type Ballot struct {
	ID      string    `json:"id"`
	Choices []Choice  `json:"choices"`
	Ends    time.Time `json:"ends"`
	Total   int       `json:"total"`
	Winner  int       `json:"winner"` // -1 while people are voting, or when nobody did
	Open    bool      `json:"open"`
}

type voting struct {
	mu     sync.Mutex
	now    *Ballot
	voters map[string]int // who voted, and for which one: a second vote changes the first
	song   uint           // the last track counted
	songs  int            // tracks since the last vote
	told   time.Time      // when people last saw the votes change
	stale  bool           // and whether they changed again since
	drawn  time.Time      // the same for the video, which costs more
	redraw bool
	shown  time.Time // until when the result stays
}

const (
	voteCloses  = 22 * time.Second // before the end of the track: the winner has to be ready
	voteLasts   = 25 * time.Second // at least
	voteResults = 18 * time.Second
)

// NextVote is the vote people see now, nil without.
func (e *Engine) NextVote() *Ballot {
	v := &e.voting
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.now == nil {
		return nil
	}
	b := *v.now
	b.Choices = slices.Clone(b.Choices)
	return &b
}

// Vote takes the vote of somebody. A second one replaces the first.
func (e *Engine) Vote(id, who string, choice int) (*Ballot, error) {
	v := &e.voting
	v.mu.Lock()
	if v.now == nil || !v.now.Open || id != "" && id != v.now.ID {
		v.mu.Unlock()
		return nil, i18n.Err("this_vote_is_over")
	}
	if choice < 0 || choice >= len(v.now.Choices) {
		v.mu.Unlock()
		return nil, i18n.Err("choose_one_of_the_tracks")
	}
	if old, ok := v.voters[who]; ok {
		if old == choice {
			v.mu.Unlock()
			return e.NextVote(), nil
		}
		v.now.Choices[old].Votes--
		v.now.Total--
	}
	v.voters[who] = choice
	v.now.Choices[choice].Votes++
	v.now.Total++
	v.stale, v.redraw = true, true
	v.mu.Unlock()
	return e.NextVote(), nil
}

var chatVote = regexp.MustCompile(`^[#!]?\s*([1-4])\x{fe0f}?\x{20e3}?[.!]*$`)

// voteFromChat tells whether a comment was a vote.
func (e *Engine) voteFromChat(m *ChatMessage) bool {
	s := chatVote.FindStringSubmatch(strings.TrimSpace(m.Text))
	if s == nil || !e.st.Load().NextVote.Chat {
		return false
	}
	n, _ := strconv.Atoi(s[1])
	_, err := e.Vote("", m.Platform+" "+m.Author, n-1)
	return err == nil
}

// poll runs every second: it opens a vote when its time has come, keeps everybody up to date, and closes it.
func (e *Engine) poll() {
	st := e.st.Load()
	c := &st.NextVote
	v := &e.voting
	var now *OnAir
	var end time.Time
	e.locked(func() {
		if e.now != nil {
			x := *e.now
			now = &x
		}
		end = e.currentEnd().Add(-e.overlap())
	})
	left := time.Until(end)
	quiet := now == nil || now.Live || e.isLive()

	v.mu.Lock()
	if now != nil && !now.Jingle && !now.Live && now.HistoryID != v.song {
		v.song = now.HistoryID
		v.songs++
	}
	b := v.now
	switch {
	case b == nil:
		if !c.Enabled || quiet || now.Jingle || v.songs < max(c.Every, 1) || left < voteCloses+voteLasts {
			v.mu.Unlock()
			return
		}
		v.songs = 0 // also when there is nothing to choose from: it tries again later
		v.mu.Unlock()
		l := e.candidates(c, now)
		if len(l) < 2 {
			return
		}
		v.mu.Lock()
		v.now, v.voters = &Ballot{ID: Token(8), Choices: l, Ends: end.Add(-voteCloses), Winner: -1, Open: true}, map[string]int{}
		v.stale, v.redraw, v.told, v.drawn = true, true, time.Time{}, time.Time{}
	case !c.Enabled || b.Open && quiet:
		v.now, v.stale, v.redraw, v.told, v.drawn = nil, true, true, time.Time{}, time.Time{}
	case b.Open:
		if x := end.Add(-voteCloses); x.Sub(b.Ends).Abs() > 2*time.Second { // the track was changed or skipped
			b.Ends, v.stale = x, true
		}
		if left > voteCloses {
			break
		}
		b.Open = false
		for i, x := range b.Choices {
			if x.Votes > 0 && (b.Winner < 0 || x.Votes > b.Choices[b.Winner].Votes) {
				b.Winner = i
			}
		}
		v.stale, v.redraw, v.told, v.drawn, v.shown = true, true, time.Time{}, time.Time{}, time.Now().Add(voteResults)
		if b.Winner >= 0 {
			w := b.Choices[b.Winner]
			go e.safely(func() { e.playVoted(w) })
		} else {
			v.shown = time.Now()
		}
	case time.Now().After(v.shown):
		v.now, v.stale, v.redraw, v.told, v.drawn = nil, true, true, time.Time{}, time.Time{}
	}
	tell, draw := v.stale && time.Since(v.told) > 2*time.Second, v.redraw && time.Since(v.drawn) > 8*time.Second
	if tell {
		v.stale, v.told = false, time.Now()
	}
	if draw {
		v.redraw, v.drawn = false, time.Now()
	}
	v.mu.Unlock()
	if tell {
		e.app.Bus.Publish(e.id, "next-vote", e.NextVote(), true)
	}
	if draw && c.Video {
		e.RefreshVideo()
	}
}

func (e *Engine) playVoted(c Choice) {
	var m model.Media
	if e.app.DB.First(&m, c.MediaID).Error != nil {
		return
	}
	q := e.itemFor(&m, nil)
	q.Log = []string{i18n.Note("chosen_by_the_listeners_with_n_votes", "n", c.Votes)}
	_ = e.PlayFirst([]*model.QueueItem{q}, false)
}

// candidates draws the tracks to choose from: different artists, and nothing heard a short while ago.
func (e *Engine) candidates(c *model.NextVote, now *OnAir) []Choice {
	st := e.st.Load()
	q := e.app.DB.Table("media AS m").Select("DISTINCT m.id, m.unique_id, m.song_id, m.title, m.artist, m.art_at").
		Joins("JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id").
		Where("p.station_id = ? AND coalesce(p.season_on, p.is_enabled) AND NOT p.is_jingle AND p.source = ? AND m.length > 30 AND m.title <> ''", e.id, model.SourceSongs)
	if c.PlaylistID > 0 {
		q = q.Where("p.id = ?", c.PlaylistID)
	} else {
		q = q.Where("p.in_requests")
	}
	var ms []model.Media
	e.app.DB.Table("(?) AS x", q).Order("random()").Limit(60).Scan(&ms)
	heard := map[string]bool{now.SongID: true}
	artists := map[string]bool{artistKey(now.Artist): true}
	var recent []played
	e.locked(func() { recent = e.recent(nil) })
	gap := max(time.Duration(st.Broadcast.DuplicateWindow)*time.Minute, time.Hour)
	for _, h := range recent {
		if time.Since(h.At) < gap {
			heard[h.SongID] = true
		}
	}
	n := max(2, min(c.Choices, 4))
	out := []Choice{}
	for _, strict := range []bool{true, false} { // a small library repeats rather than have nothing to offer
		for _, m := range ms {
			if len(out) == n || heard[m.SongID] && (strict || m.SongID == now.SongID) || strict && artists[artistKey(m.Artist)] || slices.ContainsFunc(out, func(c Choice) bool { return c.MediaID == m.ID }) {
				continue
			}
			artists[artistKey(m.Artist)] = true
			out = append(out, Choice{MediaID: m.ID, Title: m.Title, Artist: m.Artist, Art: e.app.artURL(st, &m)})
		}
	}
	return out
}

// Poll is the vote as the video shows it, nil without.
func (e *Engine) Poll() *video.Poll {
	c := &e.st.Load().NextVote
	b := e.NextVote()
	if b == nil || !c.Video {
		return nil
	}
	p := &video.Poll{Label: e.app.T("choose_the_next_track"), Winner: b.Winner}
	if b.Winner >= 0 {
		p.Label = e.app.T("you_chose_the_next_track")
	} else if c.Chat {
		p.Label = e.app.T("choose_the_next_track_comment", "n", len(b.Choices))
	}
	for _, x := range b.Choices {
		share := 0.0
		if b.Total > 0 {
			share = float64(x.Votes) / float64(b.Total)
		}
		p.Rows = append(p.Rows, video.PollRow{Title: x.Title, Artist: x.Artist, Share: share, Votes: x.Votes})
	}
	return p
}

// CheckNextVote puts the settings in order.
func CheckNextVote(c *model.NextVote) {
	c.Every, c.Choices = max(1, min(c.Every, 50)), max(2, min(first0(c.Choices, 3), 4))
}

func first0(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}
