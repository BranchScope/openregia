package core

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/model"
)

// Composer, label and ISRC: what collecting societies want to know and files often do not say. MusicBrainz, an open
// encyclopedia of music, knows them for most published tracks. It accepts one question per second.

var musicBrainz = strings.TrimRight(cmp.Or(os.Getenv("MUSICBRAINZ_URL"), "https://musicbrainz.org/ws/2"), "/")

// Lookup is how a search is going.
type Lookup struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Found   int    `json:"found"`
	Error   string `json:"error"`
}

type lookups struct {
	mu   sync.Mutex
	now  map[uint]*Lookup // by station
	turn sync.Mutex       // one search at a time for the whole server
	pace sync.Mutex       // one question at a time, whoever asks
	last time.Time        // with pace held
}

func (a *App) CreditsLookup(station uint) Lookup {
	a.lookups.mu.Lock()
	defer a.lookups.mu.Unlock()
	if l := a.lookups.now[station]; l != nil {
		return *l
	}
	return Lookup{}
}

// LookUpCredits fills in what is missing in these tracks, without touching what is already written. It returns at once.
func (a *App) LookUpCredits(station uint, media []uint) {
	a.lookups.mu.Lock()
	defer a.lookups.mu.Unlock()
	if l := a.lookups.now[station]; l != nil && l.Running || len(media) == 0 {
		return
	}
	if a.lookups.now == nil {
		a.lookups.now = map[uint]*Lookup{}
	}
	l := &Lookup{Running: true, Total: len(media)}
	a.lookups.now[station] = l
	go func() {
		defer caught("credits")
		a.lookups.turn.Lock()
		defer a.lookups.turn.Unlock()
		wrong := 0
		for _, id := range media {
			var m model.Media
			ok, err := false, error(nil)
			if a.DB.First(&m, id).Error == nil {
				ok, err = a.lookUp(a.ctx, &m)
			}
			if a.ctx.Err() != nil {
				return
			}
			if wrong++; err == nil {
				wrong = 0
			} else {
				slog.Warn("MusicBrainz", "error", err)
			}
			a.lookups.mu.Lock()
			if l.Done++; ok {
				l.Found++
			}
			if wrong >= 5 {
				l.Error = Explain(err)
			}
			a.lookups.mu.Unlock()
			if wrong >= 5 {
				break
			}
		}
		a.lookups.mu.Lock()
		l.Running = false
		a.lookups.mu.Unlock()
	}()
}

type mbRecording struct {
	ID     string   `json:"id"`
	Score  int      `json:"score"`
	Title  string   `json:"title"`
	Length float64  `json:"length"` // ms
	ISRCs  []string `json:"isrcs"`
	Credit []struct {
		Name string `json:"name"`
	} `json:"artist-credit"`
	Releases []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Status string `json:"status"`
		Labels []struct {
			Label struct {
				Name string `json:"name"`
			} `json:"label"`
		} `json:"label-info"`
	} `json:"releases"`
	Relations []mbRelation `json:"relations"`
}

type mbRelation struct {
	Type   string `json:"type"`
	Artist struct {
		Name string `json:"name"`
	} `json:"artist"`
	Work struct {
		Relations []mbRelation `json:"relations"`
	} `json:"work"`
}

const encyclopedia = 1100 * time.Millisecond // between two questions: they ask for no more than one per second

var whoAsks = map[string]string{"User-Agent": "OpenRegia/" + Version + " ( https://github.com/BranchScope/openregia )"}

// inTurn asks one question when it is time to.
func (a *App) inTurn(ctx context.Context, ask func() error) error {
	a.lookups.pace.Lock()
	defer a.lookups.pace.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(encyclopedia - time.Since(a.lookups.last)):
	}
	defer func() { a.lookups.last = time.Now() }()
	return ask()
}

func (a *App) askMusicBrainz(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("fmt", "json")
	return a.patiently(ctx, func() error { return a.do("GET", musicBrainz+path+"?"+q.Encode(), "", nil, whoAsks, out) })
}

// patiently is inTurn for a service that is often too busy to answer: it waits a little, and asks again, up to six times. On some
// days two questions out of three come back.
func (a *App) patiently(ctx context.Context, ask func() error) error {
	for wait := 3 * time.Second / 2; ; wait *= 2 {
		err := a.inTurn(ctx, ask)
		if c := codeOf(err); c != http.StatusServiceUnavailable && c != http.StatusTooManyRequests || wait > 30*time.Second {
			return err
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// same compares two texts ignoring case, accents of punctuation and what stands between brackets.
func same(a, b string) bool {
	plain := func(s string) string {
		for _, c := range []string{" (", " [", " - "} {
			if i := strings.Index(s, c); i > 0 {
				s = s[:i]
			}
		}
		return SongID("", s)
	}
	return plain(a) == plain(b)
}

// pickRecording chooses the recording that is certainly this one, or none: a wrong composer is worse than a missing one.
func pickRecording(m *model.Media, list []mbRecording) *mbRecording {
	artists := append([]string{m.Artist}, m.Artists...)
	for i := range list {
		r := &list[i]
		if r.Score < 85 && r.Length == 0 || !same(r.Title, m.Title) || !slices.ContainsFunc(r.Credit, func(c struct {
			Name string `json:"name"`
		}) bool {
			return slices.ContainsFunc(artists, func(x string) bool { return same(x, c.Name) })
		}) {
			continue
		}
		if r.Length > 0 && m.Length > 0 && math.Abs(r.Length/1000-m.Length) > 12 { // another version
			continue
		}
		return r
	}
	return nil
}

func (a *App) lookUp(ctx context.Context, m *model.Media) (bool, error) {
	if m.Title == "" || m.Artist == "" || m.Composer != "" && m.Label != "" && m.ISRC != "" {
		return false, nil
	}
	artist := m.Artist
	if len(m.Artists) > 0 {
		artist = m.Artists[0]
	}
	query := "recording:" + quoted(m.Title) + " AND artist:" + quoted(artist)
	if m.ISRC != "" {
		query = "isrc:" + m.ISRC
	}
	var found struct {
		Recordings []mbRecording `json:"recordings"`
	}
	if err := a.askMusicBrainz(ctx, "/recording", url.Values{"query": {query}, "limit": {"10"}}, &found); err != nil {
		return false, err
	}
	r := pickRecording(m, found.Recordings)
	if r == nil {
		return false, nil
	}
	var full mbRecording
	if err := a.askMusicBrainz(ctx, "/recording/"+url.PathEscape(r.ID), url.Values{"inc": {"isrcs work-rels work-level-rels artist-rels"}}, &full); err != nil {
		return false, err
	}
	up := map[string]any{}
	if m.Composer == "" {
		if names := writers(full.Relations); len(names) > 0 {
			up["composer"] = strings.Join(names, ", ")
		}
	}
	if m.ISRC == "" && len(full.ISRCs) > 0 {
		up["isrc"] = full.ISRCs[0]
	}
	if m.Label == "" {
		best := ""
		for _, x := range r.Releases {
			if m.Album != "" && same(x.Title, m.Album) {
				best = x.ID
				break
			}
			if best == "" && x.Status == "Official" {
				best = x.ID
			}
		}
		if best != "" {
			var rel struct {
				Labels []struct {
					Label struct {
						Name string `json:"name"`
					} `json:"label"`
				} `json:"label-info"`
			}
			if err := a.askMusicBrainz(ctx, "/release/"+url.PathEscape(best), url.Values{"inc": {"labels"}}, &rel); err != nil {
				return false, err
			}
			if len(rel.Labels) > 0 && rel.Labels[0].Label.Name != "" && !strings.HasPrefix(rel.Labels[0].Label.Name, "[") {
				up["label"] = rel.Labels[0].Label.Name
			}
		}
	}
	if len(up) == 0 {
		return false, nil
	}
	return true, a.DB.Model(&model.Media{}).Where("id = ?", m.ID).Updates(up).Error
}

// writers lists who wrote the music and the words, in the order they come.
func writers(rel []mbRelation) (out []string) {
	for _, kind := range []string{"composer", "writer", "lyricist"} {
		for _, r := range rel {
			for _, w := range append([]mbRelation{r}, r.Work.Relations...) {
				if w.Type == kind && w.Artist.Name != "" && !slices.Contains(out, w.Artist.Name) {
					out = append(out, w.Artist.Name)
				}
			}
		}
	}
	return out
}
