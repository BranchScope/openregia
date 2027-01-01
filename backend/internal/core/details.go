package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The details that files do not have: year, genre, cover, codes. They come from MusicBrainz and its Cover Art Archive, for a track
// known by its code or its name. AcoustID recognizes it by its sound, for who has a key. All that is found waits for somebody to agree.

const (
	DetailsOnce   = "once"   // the tracks there are now
	DetailsAlways = "always" // and those that will arrive
	recognizable  = 30.0     // seconds: under this it is a jingle
	tooFar        = 12.0     // seconds between two lengths of the same recording
)

var (
	coverArt = strings.TrimRight(cmp.Or(os.Getenv("COVER_ART_URL"), "https://coverartarchive.org"), "/")
	acoustID = strings.TrimRight(cmp.Or(os.Getenv("ACOUSTID_URL"), "https://api.acoustid.org/v2"), "/")
)

// Details is how the search is going.
type Details struct {
	Mode  string  `json:"mode"`
	Done  int64   `json:"done"`
	Total int64   `json:"total"`
	Left  float64 `json:"left"` // seconds. 0: nobody knows yet
	New   int64   `json:"new"`  // tracks that lack something and nobody looked for
	Key   bool    `json:"key"`  // of AcoustID
	Error string  `json:"error"`
}

type seek struct {
	since time.Time
	done  int64
	err   string
}

var seeking syncState

const (
	lacking  = "length >= 30 AND (year = '' OR genre = '' OR isrc = '' OR art_at = 0 AND NOT has_video)"
	lookedAt = "EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id AND d.state <> 'waiting')"
)

func (a *App) proposedArt(m *model.Media) string { return a.Path("art", "proposed", m.UniqueID+".jpg") }

// ProposedArt is the cover that was found for a track.
func (a *App) ProposedArt(m *model.Media) string { return a.proposedArt(m) }

func (a *App) DetailsOf(storage uint) Details {
	var l model.StorageLocation
	a.DB.Select("id", "details", "acoust_id").First(&l, storage)
	s := Details{Mode: l.Details, Key: l.AcoustID != ""}
	seeking.mu.Lock()
	k := a.seeking[storage]
	seeking.mu.Unlock()
	a.DB.Model(&model.Media{}).Where(huntable, storage).Where(lacking + " AND NOT EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id)").Count(&s.New)
	if s.Mode != "" {
		a.DB.Model(&model.Media{}).Where(huntable, storage).Where("(" + lacking + ") OR EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id)").Count(&s.Total)
		a.DB.Model(&model.Media{}).Where(huntable, storage).Where(lookedAt).Count(&s.Done)
	} else { // only the ones somebody chose
		var left int64
		a.DB.Model(&model.Media{}).Where("storage_id = ? AND EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id AND d.state = 'waiting')", storage).Count(&left)
		if s.Total = left; k != nil {
			s.Done = k.done
			s.Total += k.done
		}
	}
	if k != nil {
		if s.Error = k.err; k.done > 0 {
			s.Left = time.Since(k.since).Seconds() / float64(k.done) * float64(s.Total-s.Done)
		}
	}
	return s
}

// SetDetails turns the search on or off. It returns at once.
func (a *App) SetDetails(storage uint, mode string) error {
	if err := a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Update("details", mode).Error; err != nil {
		return err
	}
	if mode == "" {
		a.Jobs.app.DB.Exec("DELETE FROM media_details WHERE state = 'waiting' AND media_id IN (SELECT id FROM media WHERE storage_id = ?)", storage)
		return nil
	}
	go a.Jobs.app.seekDetails(storage)
	return nil
}

// SetAcoustID keeps the key, or forgets it. What was not found without it is looked for again.
func (a *App) SetAcoustID(ctx context.Context, storage uint, key string) error {
	if key != "" { // an empty fingerprint: they complain about the key first
		if err := a.askAcoustID(ctx, url.Values{"client": {key}, "duration": {"100"}, "fingerprint": {"AQAA"}}, nil); err != nil && codeOf(err) != http.StatusBadRequest {
			return err
		}
	}
	if err := a.DB.Model(&model.StorageLocation{ID: storage}).Select("AcoustID").Updates(&model.StorageLocation{AcoustID: key}).Error; err != nil || key == "" {
		return err
	}
	a = a.Jobs.app
	a.DB.Exec("DELETE FROM media_details WHERE state = 'none' AND media_id IN (SELECT id FROM media WHERE storage_id = ?)", storage)
	go a.seekDetails(storage)
	return nil
}

// AskDetails looks for the details of some tracks, also of those that were looked for already.
func (a *App) AskDetails(storage uint, ids []uint) (int64, error) {
	a = a.Jobs.app
	r := a.DB.Exec(`INSERT INTO media_details (media_id, state, fields, looked_at) SELECT id, 'waiting', '{}', now() FROM media WHERE storage_id = ? AND id IN ?
		ON CONFLICT (media_id) DO UPDATE SET state = 'waiting' WHERE media_details.state <> 'open'`, storage, ids)
	if r.Error == nil && r.RowsAffected > 0 {
		go a.seekDetails(storage)
	}
	return r.RowsAffected, r.Error
}

func (a *App) resumeDetails() {
	defer caught("details")
	var ids []uint
	a.DB.Raw("SELECT id FROM storage_locations WHERE details <> '' UNION SELECT DISTINCT m.storage_id FROM media_details d JOIN media m ON m.id = d.media_id WHERE d.state = 'waiting' ORDER BY 1").Scan(&ids)
	for _, id := range ids {
		go a.seekDetails(id) // it mostly waits: one library does not hold up the others
	}
}

func (a *App) seekDetails(storage uint) {
	defer caught("details")
	if !seeking.lock(storage) {
		return
	}
	defer seeking.unlock(storage)
	k := &seek{since: time.Now()}
	seeking.mu.Lock()
	if a.seeking == nil {
		a.seeking = map[uint]*seek{}
	}
	a.seeking[storage] = k
	seeking.mu.Unlock()
	set := func(f func()) { seeking.mu.Lock(); f(); seeking.mu.Unlock() }
	forget := func() { set(func() { delete(a.seeking, storage) }) }
	wrong, told := 0, time.Now()
	later, why := []uint{0}, "" // what cannot be asked now does not keep the others waiting
	tell := func() {
		told = time.Now()
		for _, s := range a.storageStations(storage) {
			a.Bus.Publish(s, "media", nil, false)
		}
	}
	for a.ctx.Err() == nil {
		var m model.Media
		mode := ""
		a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Pluck("details", &mode)
		found := a.DB.Omit("lyrics").Joins("JOIN media_details d ON d.media_id = media.id AND d.state = 'waiting'").Where("storage_id = ? AND media.id NOT IN ?", storage, later).Order("media.id").Limit(1).Find(&m).RowsAffected
		if found == 0 && mode != "" {
			found = a.DB.Omit("lyrics").Where(huntable, storage).Where(lacking).Where("id NOT IN ? AND NOT EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id)", later).Order("id").Limit(1).Find(&m).RowsAffected
		}
		if found == 0 && why != "" {
			set(func() { k.err = why })
			tell()
			return
		}
		if found == 0 {
			if mode == DetailsOnce {
				a.DB.Model(&model.StorageLocation{}).Where("id = ? AND details = ?", storage, DetailsOnce).Update("details", "")
			}
			break
		}
		_, err := a.FindDetails(a.ctx, &m)
		if a.ctx.Err() != nil {
			break
		}
		if err != nil {
			slog.Warn("missing details", "file", m.Path, "err", err)
			if codeOf(err) == 0 || codeOf(err) == http.StatusServiceUnavailable && wrong > 0 {
				later, why = append(later, m.ID), ExplainService(err)
			}
			if wrong++; wrong >= 5 || isMessage(err, "acoustid_refuses_the_key") { // it goes on by itself later
				set(func() { k.err = ExplainService(err) })
				tell()
				return
			}
			select {
			case <-time.After(time.Duration(wrong*wrong) * 2 * time.Second): // they are busy
			case <-a.ctx.Done():
			}
			continue
		}
		wrong = 0
		set(func() { k.done++ })
		if time.Since(told) > 10*time.Second {
			tell()
		}
	}
	forget()
	tell()
}

func isMessage(err error, id string) bool {
	var m *i18n.Message
	return errors.As(err, &m) && m.ID == id
}

// codeOf is the status a service answered with, when that is what went wrong.
func codeOf(err error) int {
	var m *i18n.Message
	if errors.As(err, &m) && m.ID == "the_service_answered_with_status_code" && len(m.Args) > 1 {
		n, _ := m.Args[1].(int)
		return n
	}
	return 0
}

// ExplainService is Explain for the services the details come from: what they write when they cannot answer is a page for a browser.
func ExplainService(err error) string {
	if c := codeOf(err); c > 0 {
		return i18n.Note("the_service_is_busy", "code", c)
	}
	return Explain(err)
}

// FindDetails looks for one track, and writes down what there is to propose.
func (a *App) FindDetails(ctx context.Context, m *model.Media) (*model.MediaDetail, error) {
	a = a.Jobs.app
	d, cover, err := a.recognize(ctx, m)
	if c := codeOf(err); c == http.StatusNotFound || c == http.StatusBadRequest { // nobody knows it, or its name cannot be asked for
		d, cover, err = &model.MediaDetail{Fields: map[string]string{}}, nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.MediaID, d.LookedAt = m.ID, time.Now()
	if cover != nil {
		if d.Cover, err = a.fetchCover(ctx, cover, a.proposedArt(m)); err != nil {
			if ctx.Err() != nil || len(d.Fields) == 0 {
				return nil, err
			}
			slog.Warn("no cover", "file", m.Path, "err", err) // the archive of the covers is another service: the rest is not lost
		}
	}
	if d.State = model.DetailOpen; len(d.Fields) == 0 && !d.Cover {
		d.State = model.DetailNone
	}
	err = a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(d).Error
	return d, err
}

type mbGenre struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type mbCredit struct {
	Name   string `json:"name"`
	Join   string `json:"joinphrase"`
	Artist struct {
		Genres []mbGenre `json:"genres"`
	} `json:"artist"`
}

type mbCandidate struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Length    float64      `json:"length"` // ms
	About     string       `json:"disambiguation"`
	First     string       `json:"first-release-date"`
	Genres    []mbGenre    `json:"genres"`
	ISRCs     []string     `json:"isrcs"`
	Artists   []mbCredit   `json:"artist-credit"`
	Releases  []mbRelease  `json:"releases"`
	Relations []mbRelation `json:"relations"`
}

type mbRelease struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Status  string     `json:"status"`
	Date    string     `json:"date"`
	Artists []mbCredit `json:"artist-credit"`
	Group   struct {
		ID     string    `json:"id"`
		Title  string    `json:"title"`
		Type   string    `json:"primary-type"`
		Others []string  `json:"secondary-types"`
		First  string    `json:"first-release-date"`
		Genres []mbGenre `json:"genres"`
	} `json:"release-group"`
}

func (c *mbCandidate) artist() string {
	s := ""
	for i, x := range c.Artists {
		if s += x.Name; i < len(c.Artists)-1 {
			s += cmp.Or(x.Join, ", ")
		}
	}
	return s
}

func (c *mbCandidate) by(m *model.Media) bool {
	return slices.ContainsFunc(append([]string{m.Artist}, m.Artists...), func(x string) bool {
		return x != "" && (same(x, c.artist()) || slices.ContainsFunc(c.Artists, func(y mbCredit) bool { return same(x, y.Name) }))
	})
}

// worth is how good a release is to say where a track comes from: the record it was made for, not a collection.
func (r *mbRelease) worth(album string) int {
	n := map[string]int{"Album": 3, "EP": 2, "Single": 2}[r.Group.Type] - 3*len(r.Group.Others)
	if r.ofMany() && len(r.Group.Others) == 0 {
		n -= 3
	}
	if r.Status == "Official" {
		n += 4
	}
	if album != "" && same(r.Title, album) {
		n += 10
	}
	return n
}

// proper tells whether a release says when a track came out and where: a collection of old songs does not.
func (r *mbRelease) proper(m *model.Media) bool {
	odd := func(x string) bool { return x != "Live" || !slices.Contains(versionOf(m), "live") }
	return r.worth(m.Album) >= 1 && (m.Album != "" && same(r.Title, m.Album) || r.Group.Type != "Other" && !r.ofMany() && !slices.ContainsFunc(r.Group.Others, odd))
}

// ofMany tells whether a record holds songs of different artists.
func (r *mbRelease) ofMany() bool {
	return slices.ContainsFunc(r.Artists, func(x mbCredit) bool { return x.Name == "Various Artists" })
}

// out is when a record came out for the first time.
func (r *mbRelease) out() string {
	if before(r.Group.First, r.Date) {
		return r.Group.First
	}
	return r.Date
}

// bestRelease is the record that a track was made for. One that came out years after the first is a collection, even when nobody wrote it.
func bestRelease(l []mbRelease, album string) *mbRelease {
	first := ""
	for i := range l {
		if x := l[i].out(); before(x, first) {
			first = x
		}
	}
	since, _ := strconv.Atoi(Clip(first, 4))
	worth := func(r *mbRelease) int {
		if y, _ := strconv.Atoi(Clip(r.out(), 4)); since > 0 && y > since+2 {
			return r.worth(album) - 4
		}
		return r.worth(album)
	}
	var best *mbRelease
	for i := range l {
		r := &l[i]
		if best == nil || worth(r) > worth(best) || worth(r) == worth(best) && before(r.out(), best.out()) {
			best = r
		}
	}
	return best
}

// before compares dates of which only a part may be known.
func before(a, b string) bool { return a != "" && (b == "" || a < b) }

// the same thing said in other ways, and what does not make another recording.
var alias = map[string]string{"dal vivo": "live", "rmx": "remix", "acustico": "acoustic", "acustica": "acoustic", "unplugged": "acoustic", "strumentale": "instrumental", "remaster": "", "remastered": "", "remasterizzato": "", "explicit": "", "clean": ""}

// versionOf says which version of a song its name talks about.
func versionOf(m *model.Media) []string {
	set := map[string]bool{}
	for _, w := range wordsOf(m) {
		if x, ok := alias[w]; ok {
			w = x
		}
		if w != "" {
			set[w] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// choose picks the recording that is this one, and the year in which it came out for the first time. There are often dozens with the
// same name: concerts, collections, other versions.
func choose(m *model.Media, list []mbCandidate, heard []string) (best *mbCandidate, year string, sure bool) {
	words, top := versionOf(m), math.Inf(-1)
	for i := range list {
		c := &list[i]
		known := slices.Contains(heard, c.ID)
		if !known && (!same(c.Title, m.Title) || !c.by(m)) { // their score is low for every song with a guest: it is not looked at
			continue
		}
		apart := math.Abs(c.Length/1000 - m.Length)
		if c.Length > 0 && apart > tooFar {
			continue
		}
		version := slices.Equal(words, versionOf(&model.Media{Title: c.Title + " " + c.About}))
		score := 0.0
		if r := bestRelease(c.Releases, m.Album); r != nil {
			score = float64(r.worth(m.Album))
			if !slices.Contains(words, "live") && slices.Contains(r.Group.Others, "Live") {
				version = false
			}
		}
		if !version {
			score -= 20
		}
		if known {
			score += 15
		}
		if c.Length > 0 {
			score += 3 - apart/3
		}
		if version && before(c.First, year) {
			year = c.First
		}
		if score > top || score == top && before(c.First, best.First) {
			r := bestRelease(c.Releases, m.Album)
			best, top, sure = c, score, version && c.Length > 0 && apart <= 5 && r != nil && r.proper(m)
		}
	}
	return
}

var capitals = map[string]string{"r&b": "R&B", "idm": "IDM", "edm": "EDM", "ebm": "EBM", "dj": "DJ", "uk": "UK", "us": "US", "mpb": "MPB", "aor": "AOR"}

// genreOf takes the genre that most people gave to a track, or else to its record or its artist. One that the library already uses
// wins over one that is only a little more popular: the playlists with rules look for it.
func genreOf(used map[string]string, lists ...[]mbGenre) string {
	for _, l := range lists {
		l = slices.Clone(l)
		slices.SortStableFunc(l, func(x, y mbGenre) int { return cmp.Compare(y.Count, x.Count) })
		if len(l) == 0 || l[0].Count < 1 {
			continue
		}
		for _, g := range l {
			if u := used[strings.ToLower(g.Name)]; u != "" && g.Count*3 >= l[0].Count {
				return u
			}
		}
		words := strings.Fields(l[0].Name)
		for i, w := range words {
			if i > 0 && (w == "and" || w == "of" || w == "the" || w == "'n'") {
				continue
			}
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			words[i] = cmp.Or(capitals[w], string(r))
		}
		return strings.Join(words, " ")
	}
	return ""
}

// recognize finds out which track this is and what it lacks. The cover is for the release group and the release, in this order.
func (a *App) recognize(ctx context.Context, m *model.Media) (d *model.MediaDetail, cover []string, err error) {
	d = &model.MediaDetail{Fields: map[string]string{}}
	var list []mbCandidate
	look := func(query string) error {
		var found struct {
			Recordings []mbCandidate `json:"recordings"`
		}
		err := a.askMusicBrainz(ctx, "/recording", url.Values{"query": {query}, "limit": {"100"}}, &found)
		list = found.Recordings
		return err
	}
	var best *mbCandidate
	year, who := "", *m // by what name it is known
	var heard []string
	if m.ISRC != "" {
		if err = look("isrc:" + quoted(strings.NewReplacer("-", "", " ", "").Replace(m.ISRC))); err != nil {
			return
		}
		ids := make([]string, 0, len(list))
		for _, c := range list {
			if same(c.Title, m.Title) || c.by(m) {
				ids = append(ids, c.ID)
			}
		}
		if best, year, d.Sure = choose(m, list, ids); best != nil {
			d.How = "code"
		}
	}
	if best == nil {
		sounds, e := a.recognizeSound(ctx, m)
		if e != nil {
			return d, nil, e
		}
		if len(sounds) > 0 {
			d.How = "sound"
			s := sounds[0]
			if who.Title, who.Artist, who.Artists = s.Title, s.artist(), nil; len(s.Artists) > 0 {
				who.Artists = []string{s.Artists[0].Name}
			}
			for _, s := range sounds {
				heard = append(heard, s.ID)
			}
		}
		if who.Title == "" || who.Artist == "" {
			return
		}
		artist := who.Artist
		if len(who.Artists) > 0 {
			artist = who.Artists[0]
		}
		query := "recording:" + quoted(openTitle(who.Title)) + " AND artist:" + quoted(artist)
		// A famous song has hundreds of recordings, and only the first hundred come: first those as long as this one, on a proper record.
		narrow := fmt.Sprintf(" AND status:official AND dur:[%.0f TO %.0f]", max(0, m.Length-tooFar)*1000, (m.Length+tooFar)*1000)
		if !slices.Contains(versionOf(&who), "live") {
			narrow += " AND primarytype:(album OR single OR ep)"
		}
		for _, q := range []string{query + narrow, query} {
			if err = look(q); err != nil {
				return
			}
			if best, year, d.Sure = choose(&who, list, heard); best != nil {
				break
			}
		}
		if best == nil && len(sounds) > 0 {
			best, year = &sounds[0], ""
		}
		if d.How == "" {
			d.How = "name"
		} else if m.Artist != "" && (!same(who.Title, m.Title) || !best.by(m)) { // it sounds like something else
			d.Sure = false
		}
	}
	if best == nil {
		d.How = ""
		return
	}
	var full mbCandidate
	if err = a.askMusicBrainz(ctx, "/recording/"+url.PathEscape(best.ID), url.Values{"inc": {"artist-credits releases release-groups isrcs genres work-rels work-level-rels artist-rels"}}, &full); err != nil {
		return
	}
	d.Recording, d.Heard = full.ID, Clip(OneLine(full.artist()+" - "+full.Title), 300)
	set := func(k, now, v string) {
		if v = Clip(OneLine(v), 250); now == "" && v != "" && !strings.HasPrefix(v, "[") {
			d.Fields[k] = v
		}
	}
	if m.Artist == "" && d.How != "name" {
		set("artist", "", full.artist())
		if !same(full.Title, m.Title) {
			set("title", "", full.Title)
		}
	}
	r := bestRelease(full.Releases, m.Album)
	good := r != nil && r.proper(m)
	if before(full.First, year) {
		year = full.First
	}
	if y := Clip(year, 4); len(y) == 4 && good {
		set("year", m.Year, y)
	}
	if m.Genre == "" {
		var group, artists []mbGenre
		if r != nil {
			group = r.Group.Genres
		}
		for _, x := range full.Artists {
			artists = append(artists, x.Artist.Genres...)
		}
		var used []string
		a.DB.Raw("SELECT genre FROM media WHERE storage_id = ? AND genre <> '' GROUP BY genre ORDER BY count(*)", m.StorageID).Scan(&used)
		names := map[string]string{}
		for _, g := range used { // the most used spelling comes last
			names[strings.ToLower(g)] = g
		}
		set("genre", "", genreOf(names, full.Genres, group, artists))
	}
	set("composer", m.Composer, strings.Join(writers(full.Relations), ", "))
	if len(full.ISRCs) > 0 {
		set("isrc", m.ISRC, full.ISRCs[0])
	}
	if !good {
		d.Sure = false
		return
	}
	if r.out() == "" && !same(r.Title, m.Album) { // a record that came out nobody knows when: most often a collection
		return
	}
	set("album", m.Album, r.Title)
	if m.Label == "" {
		var rel struct {
			Labels []struct {
				Label struct {
					Name string `json:"name"`
				} `json:"label"`
			} `json:"label-info"`
		}
		if err = a.askMusicBrainz(ctx, "/release/"+url.PathEscape(r.ID), url.Values{"inc": {"labels"}}, &rel); err != nil {
			return
		}
		if len(rel.Labels) > 0 {
			set("label", "", rel.Labels[0].Label.Name)
		}
	}
	if m.ArtAt == 0 && !m.HasVideo {
		cover = []string{"release-group/" + url.PathEscape(r.Group.ID), "release/" + url.PathEscape(r.ID)}
	}
	return
}

// openTitle is a title without what stands between brackets, when there is something else.
func openTitle(s string) string {
	if i := strings.IndexAny(s, "(["); i > 1 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// recognizeSound asks AcoustID, if the station has a key: the recordings that sound like this file, the most likely first.
func (a *App) recognizeSound(ctx context.Context, m *model.Media) ([]mbCandidate, error) {
	var l model.StorageLocation
	if a.DB.Select("id", "acoust_id").First(&l, m.StorageID).Error != nil || l.AcoustID == "" || m.Length < recognizable {
		return nil, nil
	}
	print, err := a.printForAcoustID(ctx, m)
	if err != nil || print == "" {
		return nil, err
	}
	var out struct {
		Results []struct {
			Score      float64 `json:"score"`
			Recordings []struct {
				ID       string  `json:"id"`
				Title    string  `json:"title"`
				Duration float64 `json:"duration"`
				Sources  int     `json:"sources"`
				Artists  []struct {
					Name string `json:"name"`
					Join string `json:"joinphrase"`
				} `json:"artists"`
			} `json:"recordings"`
		} `json:"results"`
	}
	form := url.Values{"client": {l.AcoustID}, "duration": {strconv.Itoa(int(math.Round(m.Length)))}, "fingerprint": {print}, "meta": {"recordings sources"}}
	if err = a.askAcoustID(ctx, form, &out); err != nil {
		return nil, err
	}
	type scored struct {
		mbCandidate
		score float64
	}
	var all []scored
	for _, r := range out.Results {
		if r.Score < 0.85 {
			continue
		}
		for _, x := range r.Recordings {
			c := scored{mbCandidate{ID: x.ID, Title: x.Title, Length: x.Duration * 1000}, r.Score + math.Log10(float64(1+x.Sources))}
			if x.Title == "" || x.Duration > 0 && math.Abs(x.Duration-m.Length) > tooFar {
				continue
			}
			for _, y := range x.Artists {
				c.Artists = append(c.Artists, mbCredit{Name: y.Name, Join: y.Join})
			}
			if same(c.Title, m.Title) && c.by(m) { // what the file says and what it sounds like agree
				c.score += 100
			}
			all = append(all, c)
		}
	}
	slices.SortStableFunc(all, func(x, y scored) int { return cmp.Compare(y.score, x.score) })
	list := make([]mbCandidate, 0, len(all))
	for _, c := range all {
		if len(list) == 0 || same(c.Title, list[0].Title) {
			list = append(list, c.mbCandidate)
		}
	}
	return list, nil
}

func (a *App) askAcoustID(ctx context.Context, form url.Values, out any) error {
	form.Set("format", "json")
	err := a.patiently(ctx, func() error {
		return a.do("POST", acoustID+"/lookup", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), whoAsks, out)
	})
	if err != nil && strings.Contains(err.Error(), "API key") {
		return i18n.Err("acoustid_refuses_the_key")
	}
	return err
}

func (a *App) printForAcoustID(ctx context.Context, m *model.Media) (string, error) {
	a.measuring.Lock() // one at a time in the whole server, like everything that decodes
	defer a.measuring.Unlock()
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return "", err
	}
	p, err := d.Local(m.Path)
	if err != nil {
		if _, e := d.Stat(m.Path); errors.Is(e, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	s, err := audio.Recognizable(ctx, p)
	if err != nil && ctx.Err() == nil {
		slog.Info("no fingerprint", "file", m.Path, "why", err)
		return "", nil
	}
	return s, err
}

// fetchCover takes the first cover there is.
func (a *App) fetchCover(ctx context.Context, from []string, dst string) (ok bool, err error) {
	for _, x := range from {
		err = a.patiently(ctx, func() error {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, "GET", coverArt+"/"+x+"/front-500", nil)
			if err != nil {
				return err
			}
			for k, v := range whoAsks {
				req.Header.Set(k, v)
			}
			res, err := a.far.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			switch {
			case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest:
				return nil
			case res.StatusCode != http.StatusOK:
				return i18n.Err("the_service_answered_with_status_code", "code", res.StatusCode, "text", "")
			}
			os.Remove(dst)
			if err := a.SaveImage(io.LimitReader(res.Body, 10<<20), dst, 1200); err != nil {
				slog.Info("cover not readable", "release", x, "err", err)
				return nil
			}
			ok = true
			return nil
		})
		if ok || err != nil {
			return
		}
	}
	return
}

// Detailed is a track with what is proposed for it.
type Detailed struct {
	model.Media
	Details model.MediaDetail `gorm:"-" json:"details"`
}

// Detailed lists the proposals in a state, the sure ones first.
func (a *App) Detailed(storage uint, state string, offset, limit int) (list []Detailed, total int64, err error) {
	list = []Detailed{}
	q := a.DB.Table("media_details d").Joins("JOIN media m ON m.id = d.media_id").Where("m.storage_id = ? AND d.state = ?", storage, state)
	if err = q.Count(&total).Error; err != nil {
		return
	}
	var ds []model.MediaDetail
	if err = q.Select("d.*").Order("d.sure DESC, lower(m.artist), lower(m.title), m.id").Offset(offset).Limit(limit).Scan(&ds).Error; err != nil || len(ds) == 0 {
		return
	}
	ids := make([]uint, len(ds))
	for i, d := range ds {
		ids[i] = d.MediaID
	}
	var ms []model.Media
	if err = a.DB.Omit("lyrics").Where("id IN ?", ids).Find(&ms).Error; err != nil {
		return
	}
	for _, d := range ds {
		if i := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == d.MediaID }); i >= 0 {
			list = append(list, Detailed{ms[i], d})
		}
	}
	return
}

// DetailCounts says how many tracks are in each state, and how many of the open ones are sure.
func (a *App) DetailCounts(storage uint) map[string]int64 {
	out := map[string]int64{}
	var rows []struct {
		State string
		N, S  int64
	}
	a.DB.Raw("SELECT d.state, count(*) AS n, count(*) FILTER (WHERE d.sure) AS s FROM media_details d JOIN media m ON m.id = d.media_id WHERE m.storage_id = ? GROUP BY 1", storage).Scan(&rows)
	for _, r := range rows {
		if out[r.State] = r.N; r.State == model.DetailOpen {
			out["sure"] = r.S
		}
	}
	return out
}

// Answer is a yes to a proposal. Without fields it is to all of it.
type Answer struct {
	ID     uint
	Fields []string
}

// AcceptDetails writes what was proposed where there is nothing yet. With sure, all those that leave no doubt.
func (a *App) AcceptDetails(storage uint, yes []Answer, sure, tags bool) (int, error) {
	if sure {
		var ids []uint
		if err := a.DB.Raw("SELECT d.media_id FROM media_details d JOIN media m ON m.id = d.media_id WHERE m.storage_id = ? AND d.state = 'open' AND d.sure ORDER BY 1", storage).Scan(&ids).Error; err != nil {
			return 0, err
		}
		yes = nil
		for _, id := range ids {
			yes = append(yes, Answer{ID: id})
		}
	}
	type job struct {
		id  uint
		art bool
	}
	var changed []job
	done := 0
	for part := range slices.Chunk(yes, 500) {
		err := a.DB.Transaction(func(tx *gorm.DB) error {
			for _, y := range part {
				var m model.Media
				var d model.MediaDetail
				if tx.Where("storage_id = ?", storage).Limit(1).Find(&m, y.ID).RowsAffected == 0 || tx.Where("state = 'open'").Limit(1).Find(&d, y.ID).RowsAffected == 0 {
					continue
				}
				art := a.fill(&m, &d, y.Fields)
				if err := tx.Model(&m).Select("Title", "Artist", "Artists", "SongID", "Album", "Genre", "Year", "Label", "Composer", "ISRC", "ArtAt").Updates(&m).Error; err != nil {
					return err
				}
				if err := tx.Model(&d).Update("state", model.DetailAccepted).Error; err != nil {
					return err
				}
				done++
				changed = append(changed, job{m.ID, art})
			}
			return nil
		})
		if err != nil {
			return done, err
		}
	}
	if done == 0 {
		return 0, errListChanged
	}
	a.storageChanged(storage)
	if tags {
		root := a.Jobs.app // the files are written afterwards, with what is true by then: also after an Undo
		go func() {
			defer caught("details")
			for _, c := range changed {
				var m model.Media
				if root.ctx.Err() != nil || root.DB.First(&m, c.id).Error != nil {
					continue
				}
				if err := root.SaveTags(&m, c.art); err != nil {
					slog.Warn("the tags were not written", "file", m.Path, "err", err)
				}
			}
		}()
	}
	return done, nil
}

// fill puts what was proposed in the empty places, and says whether there is a new cover.
func (a *App) fill(m *model.Media, d *model.MediaDetail, only []string) (art bool) {
	old := *m
	wanted := func(k string) bool { return len(only) == 0 || slices.Contains(only, k) }
	if m.Artist == "" && wanted("artist") && d.Fields["artist"] != "" {
		m.Artist = d.Fields["artist"]
		if t := d.Fields["title"]; t != "" && wanted("title") {
			m.Title = t
		}
		Credit(&old, m)
		m.SongID = SongID(m.Artist, m.Title)
	}
	places := map[string]*string{"album": &m.Album, "genre": &m.Genre, "year": &m.Year, "label": &m.Label, "composer": &m.Composer, "isrc": &m.ISRC}
	for _, k := range slices.Sorted(maps.Keys(places)) {
		if *places[k] == "" && wanted(k) {
			*places[k] = d.Fields[k]
		}
	}
	if !d.Cover || m.ArtAt != 0 || !wanted("cover") {
		return false
	}
	from, to := a.proposedArt(m), a.MediaArt(m)
	a.discardLocal(to)
	if os.Link(from, to) != nil { // the same file twice takes no more room
		b, err := os.ReadFile(from)
		if err != nil || os.MkdirAll(filepath.Dir(to), 0o755) != nil || os.WriteFile(to, b, 0o644) != nil {
			return false
		}
	}
	m.ArtAt = time.Now().Unix()
	return true
}

// RefuseDetails puts some proposals aside, or takes them back.
func (a *App) RefuseDetails(storage uint, ids []uint, no bool) (int64, error) {
	from, to := model.DetailOpen, model.DetailRefused
	if !no {
		from, to = to, from
	}
	r := a.DB.Model(&model.MediaDetail{}).Where("state = ? AND media_id IN ? AND media_id IN (SELECT id FROM media WHERE storage_id = ?)", from, ids, storage).Update("state", to)
	return r.RowsAffected, r.Error
}

// Lacks lists the details a track does not have.
func Lacks(m *model.Media) []string {
	out := []string{}
	for _, x := range [][2]string{{"artist", m.Artist}, {"year", m.Year}, {"genre", m.Genre}, {"album", m.Album}, {"isrc", m.ISRC}, {"label", m.Label}, {"composer", m.Composer}} {
		if x[1] == "" {
			out = append(out, x[0])
		}
	}
	if m.ArtAt == 0 && !m.HasVideo {
		out = append(out, "cover")
	}
	return out
}
