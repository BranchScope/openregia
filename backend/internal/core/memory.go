package core

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The memory of the station: who was there, what was talked about and what was played, episode by episode. It is gathered from what
// OpenRegia knows already: the live shows, the answers of the guests, the words of the recordings, the history of the tracks. It begins
// when somebody opens its page, and from then on it goes on by itself. A recording that is deleted stays in the memory.

const (
	memoryLeast = 60  // seconds: a shorter live show was a try
	memorySongs = 150 // of an entry
	memorySubs  = 12
)

// nameKey makes the same thing of two ways of writing a name.
func nameKey(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }), " ")
}

var gathering sync.Mutex // one at a time

// GatherMemory adds what is new: shows, episodes and who was there. It is quick; the words and the music come after, with fillMemory.
func (a *App) GatherMemory(station uint) error {
	gathering.Lock()
	defer gathering.Unlock()
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO memory_entries (station_id, session_id, episode_id, at, length, title, subjects, summary, music, by_hand, hidden, music_in)
			SELECT l.station_id, l.id, 0, l.started_at, extract(epoch FROM l.ended_at - l.started_at), '', '[]', '', '[]', false, false, false FROM live_sessions l
			WHERE l.station_id = ? AND l.ended_at - l.started_at >= make_interval(secs => ?) ON CONFLICT DO NOTHING`, station, memoryLeast).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO memory_entries (station_id, session_id, episode_id, at, length, title, subjects, summary, music, by_hand, hidden, music_in)
			SELECT p.station_id, 0, e.id, coalesce(e.publish_at, e.created_at), e.length, '', '[]', '', '[]', false, false, true FROM episodes e JOIN podcasts p ON p.id = e.podcast_id
			WHERE p.station_id = ? AND (e.media_path <> '' OR e.media_id IS NOT NULL) AND coalesce(e.publish_at, e.created_at) <= now()
			AND NOT EXISTS (SELECT 1 FROM memory_entries m WHERE m.station_id = p.station_id AND m.session_id = e.recording_id) ON CONFLICT DO NOTHING`, station).Error; err != nil {
			return err
		}
		var people []model.MemoryPerson
		tx.Select("id", "streamer_id", "name", "others").Where("station_id = ?", station).Order("id").Find(&people)
		byName, byDJ := map[string]uint{}, map[uint]uint{}
		know := func(p *model.MemoryPerson) {
			if p.StreamerID != nil {
				byDJ[*p.StreamerID] = p.ID
			}
			for _, n := range append([]string{p.Name}, p.Others...) {
				if k := nameKey(n); k != "" && byName[k] == 0 {
					byName[k] = p.ID
				}
			}
		}
		for i := range people {
			know(&people[i])
		}
		who := func(name string, dj *uint) (uint, error) {
			if dj != nil && byDJ[*dj] != 0 {
				return byDJ[*dj], nil
			}
			if id := byName[nameKey(name)]; id != 0 {
				if dj != nil { // a guest of before who is a DJ now
					byDJ[*dj] = id
					return id, tx.Model(&model.MemoryPerson{}).Where("id = ?", id).Update("streamer_id", *dj).Error
				}
				return id, nil
			}
			p := model.MemoryPerson{StationID: station, StreamerID: dj, Name: name, Others: []string{}, CreatedAt: time.Now()}
			err := tx.Create(&p).Error
			know(&p)
			return p.ID, err
		}

		// Who was live.
		var shows []struct {
			EntryID    uint
			StreamerID *uint
			Name, Host string
		}
		tx.Raw(`SELECT m.id entry_id, s.id streamer_id, coalesce(nullif(s.display_name, ''), s.username, '') name, l.host FROM memory_entries m JOIN live_sessions l ON l.id = m.session_id LEFT JOIN streamers s ON s.id = l.streamer_id
			WHERE m.station_id = ? AND NOT EXISTS (SELECT 1 FROM memory_visits v WHERE v.entry_id = m.id AND v.host AND v.consent_id = 0) ORDER BY m.id`, station).Scan(&shows)
		for _, x := range shows {
			name := x.Name
			if x.StreamerID == nil {
				name = x.Host
			}
			if nameKey(name) == "" {
				continue
			}
			id, err := who(name, x.StreamerID)
			if err != nil {
				return err
			}
			if err := tx.Create(&model.MemoryVisit{StationID: station, EntryID: x.EntryID, PersonID: id, Host: true}).Error; err != nil {
				return err
			}
		}

		// Their guests, by the name they gave.
		var guests []struct {
			ConsentID, EntryID uint
			Name               string
		}
		tx.Raw(`SELECT g.id consent_id, m.id entry_id, g.name FROM guest_consents g CROSS JOIN LATERAL jsonb_array_elements(CASE jsonb_typeof(g.sessions) WHEN 'array' THEN g.sessions ELSE '[]' END) x JOIN memory_entries m ON m.station_id = g.station_id AND m.session_id = x::bigint
			WHERE g.station_id = ? AND g.name <> '' AND NOT EXISTS (SELECT 1 FROM memory_visits v WHERE v.entry_id = m.id AND v.consent_id = g.id) ORDER BY g.id`, station).Scan(&guests)
		for _, x := range guests {
			if nameKey(x.Name) == "" {
				continue
			}
			id, err := who(strings.TrimSpace(x.Name), nil)
			if err != nil {
				return err
			}
			// Who came back in the same show gave two answers: the second is only written down.
			twice := tx.Select("id").Where("entry_id = ? AND person_id = ? AND NOT gone", x.EntryID, id).Limit(1).Find(&model.MemoryVisit{}).RowsAffected == 1
			if err := tx.Create(&model.MemoryVisit{StationID: station, EntryID: x.EntryID, PersonID: id, ConsentID: x.ConsentID, Gone: twice}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

var filling sync.Mutex

// fillMemory looks for what was played and, where the words are written, for what was talked about.
func (a *App) fillMemory(station uint) {
	if !filling.TryLock() {
		return
	}
	defer filling.Unlock()
	written := map[string]time.Time{}
	files, _ := os.ReadDir(a.Path("transcripts"))
	for _, f := range files {
		if k, ok := strings.CutSuffix(f.Name(), ".json"); ok {
			if i, err := f.Info(); err == nil {
				written[k] = i.ModTime().Truncate(time.Second)
			}
		}
	}
	var l []model.MemoryEntry
	a.DB.Where("station_id = ? AND NOT hidden", station).Order("at DESC").Find(&l)
	done := 0
	for i := range l {
		if a.ctx.Err() != nil {
			return
		}
		m := &l[i]
		key := recordingKey(m.SessionID)
		if m.SessionID == 0 {
			key = episodeKey(m.EpisodeID)
		}
		at, has := written[key]
		words := has && !m.ByHand && (m.WordsAt == nil || !m.WordsAt.Equal(at))
		if m.MusicIn && !words {
			continue
		}
		if !m.MusicIn {
			m.Music, m.MusicIn = a.playedIn(m), true
		}
		if words {
			m.Subjects, m.Summary = a.saidIn(m, key)
			m.WordsAt = &at
			time.Sleep(50 * time.Millisecond) // the music comes first
		}
		q := a.DB.Model(m).Select("Music", "MusicIn", "Subjects", "Summary", "WordsAt")
		if words { // somebody may be writing them right now
			q = q.Where("NOT by_hand")
		}
		if q.Updates(m).Error == nil {
			done++
		}
	}
	if done > 0 {
		a.Bus.Publish(station, "memory", nil, false)
	}
}

// playedIn are the tracks of a show, in order.
func (a *App) playedIn(m *model.MemoryEntry) []string {
	var l []model.SongHistory
	a.DB.Select("artist", "title").Where("station_id = ? AND started_at >= ? AND started_at < ? AND visible AND title <> '' AND (media_id IS NOT NULL OR artist <> '')", m.StationID, m.At.Add(-2*time.Second), m.At.Add(time.Duration(m.Length*float64(time.Second)))).
		Where("NOT EXISTS (SELECT 1 FROM live_sessions l LEFT JOIN streamers s ON s.id = l.streamer_id WHERE l.id = ? AND song_histories.media_id IS NULL AND song_histories.artist IN (s.display_name, s.username, l.host))", m.SessionID).
		Order("started_at").Limit(3 * memorySongs).Find(&l)
	out := []string{}
	for _, x := range l {
		if s := songLine(x.Artist, x.Title); !slices.Contains(out, s) && len(out) < memorySongs {
			out = append(out, s)
		}
	}
	return out
}

// saidIn is what was talked about: the chapters somebody published or, without them, what the words propose.
func (a *App) saidIn(m *model.MemoryEntry, key string) (subjects []string, summary string) {
	subjects = []string{}
	var e model.Episode
	a.DB.Where("id = ? OR (recording_id = ? AND recording_id > 0)", m.EpisodeID, m.SessionID).Order("id").Limit(1).Find(&e)
	add := func(l []model.Chapter) {
		for _, c := range l {
			if s := strings.TrimSpace(c.Title); s != "" && len(subjects) < memorySubs && !slices.Contains(subjects, s) {
				subjects = append(subjects, s)
			}
		}
	}
	add(e.Chapters)
	t, _ := a.transcript(key)
	if t == nil {
		return subjects, ""
	}
	d := t.Draft(0)
	if len(subjects) == 0 {
		if add(d.Chapters); len(subjects) == 0 && d.Title != "" {
			subjects = append(subjects, d.Title)
		}
	}
	return subjects, readable(d.Description, 600)
}

// TendMemory goes on with the stations that have opened it.
func (a *App) TendMemory() {
	var ids []uint
	a.DB.Model(&model.MemoryEntry{}).Distinct("station_id").Pluck("station_id", &ids)
	for _, id := range ids {
		if err := a.GatherMemory(id); err != nil {
			slog.Warn("the memory of a station was not updated", "station", id, "error", err)
			continue
		}
		a.fillMemory(id)
	}
	// The picture of somebody who was deleted goes too.
	dir := a.Path("art", "person")
	l, _ := os.ReadDir(dir)
	for _, f := range l {
		if id, ok := strings.CutSuffix(f.Name(), ".jpg"); ok && a.DB.Select("id").Where("CAST(id AS text) = ?", id).Limit(1).Find(&model.MemoryPerson{}).RowsAffected == 0 {
			a.discardLocal(a.Path("art", "person", f.Name()))
		}
	}
}

// OpenMemory brings it up to date for who looks at it.
func (a *App) OpenMemory(station uint) error {
	err := a.GatherMemory(station)
	go func() { defer caught("memory"); a.fillMemory(station) }()
	return err
}

func (a *App) PersonArt(id uint) string { return a.Path("art", "person", utoa(id)+".jpg") }

// ---------------------------------------------------------------- what is shown

// MemoryGuest is somebody in an entry.
type MemoryGuest struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Host  bool   `json:"host"`
	ArtAt int64  `json:"art_at"`
}

// MemoryView is an entry with what goes around it.
type MemoryView struct {
	model.MemoryEntry
	Name      string        `json:"name"` // what it is called
	People    []MemoryGuest `json:"people"`
	Here      bool          `json:"here"`  // the recording is still there
	Words     bool          `json:"words"` // and its words
	Podcast   uint          `json:"podcast"`
	Published uint          `json:"published"` // its episode
	Tape      uint          `json:"tape"`      // it is a piece of this old tape
	Start     float64       `json:"start"`     // and this is where
	Day       string        `json:"day"`       // it can be only a year
	Open      uint          `json:"open"`      // it is in the open archive: this is its number there
}

// MemoryOf lists the entries, the newest first: those with some words in them, or of a person.
func (a *App) MemoryOf(ctx context.Context, station uint, text string, person uint, offset, limit int) (out []MemoryView, total int64, err error) {
	q := a.DB.WithContext(ctx).Model(&model.MemoryEntry{}).Where("memory_entries.station_id = ? AND NOT memory_entries.hidden", station)
	if person != 0 {
		q = q.Where("EXISTS (SELECT 1 FROM memory_visits v WHERE v.entry_id = memory_entries.id AND v.person_id = ? AND NOT v.gone)", person)
	}
	for _, w := range strings.Fields(text) { // each word somewhere
		like := "%" + Like(w) + "%"
		q = q.Where(`(memory_entries.title ILIKE @w OR memory_entries.summary ILIKE @w OR CAST(memory_entries.subjects AS text) ILIKE @w OR CAST(memory_entries.music AS text) ILIKE @w
			OR EXISTS (SELECT 1 FROM memory_visits v JOIN memory_people p ON p.id = v.person_id WHERE v.entry_id = memory_entries.id AND NOT v.gone AND (p.name ILIKE @w OR CAST(p.others AS text) ILIKE @w))
			OR EXISTS (SELECT 1 FROM episodes e WHERE (e.id = memory_entries.episode_id OR e.recording_id = memory_entries.session_id AND memory_entries.session_id > 0) AND e.title ILIKE @w))`, map[string]any{"w": like})
	}
	if err = q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var l []model.MemoryEntry
	if err = q.Order("memory_entries.at DESC, memory_entries.id DESC").Offset(offset).Limit(limit).Find(&l).Error; err != nil {
		return nil, 0, err
	}
	return a.memoryViews(l), total, nil
}

func (a *App) memoryViews(l []model.MemoryEntry) []MemoryView {
	out := make([]MemoryView, len(l))
	if len(l) == 0 {
		return out
	}
	ids, lives, eps, old := []uint{}, []uint{}, []uint{}, []uint{}
	for i := range l {
		ids, lives, eps, old = append(ids, l[i].ID), append(lives, l[i].SessionID), append(eps, l[i].EpisodeID), append(old, l[i].PieceID)
	}
	var vs []struct {
		EntryID, ID uint
		Name        string
		Host        bool
		ArtAt       int64
	}
	a.DB.Raw(`SELECT v.entry_id, p.id, p.name, v.host, p.art_at FROM memory_visits v JOIN memory_people p ON p.id = v.person_id WHERE v.entry_id IN ? AND NOT v.gone ORDER BY v.host DESC, v.id`, ids).Scan(&vs)
	people := map[uint][]MemoryGuest{}
	for _, v := range vs {
		people[v.EntryID] = append(people[v.EntryID], MemoryGuest{v.ID, v.Name, v.Host, v.ArtAt})
	}
	var ls []model.LiveSession
	a.DB.Select("id", "recording_path").Where("id IN ?", lives).Find(&ls)
	here := map[uint]bool{}
	for _, x := range ls {
		here[x.ID] = x.RecordingPath != ""
	}
	var es []model.Episode
	a.DB.Select("id", "podcast_id", "title", "recording_id").Where("id IN ? OR recording_id IN ?", eps, slices.DeleteFunc(slices.Clone(lives), func(id uint) bool { return id == 0 })).Order("id").Find(&es)
	var ps []struct {
		ID, TapeID uint
		Start      float64
		Day        string
		Here       bool
	}
	a.DB.Raw(`SELECT p.id, p.tape_id, p.start, p.day, coalesce(t.clean_path, '') <> '' AS here FROM archive_pieces p JOIN tapes t ON t.id = p.tape_id WHERE p.id IN ?`, old).Scan(&ps)
	var open []model.ArchiveItem
	a.DB.Select("id", "entry_id").Where("entry_id IN ?", ids).Find(&open)
	for i := range l {
		v := MemoryView{MemoryEntry: l[i], People: people[l[i].ID], Here: here[l[i].SessionID]}
		for _, x := range open {
			if x.EntryID == v.ID {
				v.Open = x.ID
			}
		}
		if v.People == nil {
			v.People = []MemoryGuest{}
		}
		key := recordingKey(v.SessionID)
		if v.SessionID == 0 {
			key, v.Here = episodeKey(v.EpisodeID), false
		}
		for _, p := range ps {
			if p.ID == v.PieceID {
				key, v.Tape, v.Start, v.Day, v.Here = tapeKey(p.TapeID), p.TapeID, p.Start, p.Day, p.Here
			}
		}
		if _, err := os.Stat(a.transcriptPath(key)); err == nil {
			v.Words = true
		}
		v.Name = v.Title
		for _, e := range es {
			if e.ID == v.EpisodeID || e.RecordingID != nil && *e.RecordingID == v.SessionID && v.SessionID != 0 {
				if v.Published, v.Podcast = e.ID, e.PodcastID; v.Name == "" {
					v.Name = e.Title
				}
				break
			}
		}
		if v.Name == "" {
			var hosts []string
			for _, p := range v.People {
				if p.Host {
					hosts = append(hosts, p.Name)
				}
			}
			v.Name = strings.Join(hosts, ", ")
		}
		out[i] = v
	}
	return out
}

// PersonView is a person in the list.
type PersonView struct {
	model.MemoryPerson
	Times int        `json:"times"`
	First *time.Time `json:"first"`
	Last  *time.Time `json:"last"`
}

// MemoryPeople lists who came to the microphone, the last ones first.
func (a *App) MemoryPeople(station uint, text string, one uint) []PersonView {
	out := []PersonView{}
	q := a.DB.Table("memory_people AS p").Select(`p.*, count(m.id) AS times, min(m.at) AS "first", max(m.at) AS "last"`).
		Joins("LEFT JOIN memory_visits v ON v.person_id = p.id AND NOT v.gone").Joins("LEFT JOIN memory_entries m ON m.id = v.entry_id AND NOT m.hidden").
		Where("p.station_id = ?", station).Group("p.id").Order("max(m.at) DESC NULLS LAST, p.id DESC")
	if one != 0 {
		q = q.Where("p.id = ?", one)
	}
	for _, w := range strings.Fields(text) {
		q = q.Where("(p.name ILIKE @w OR CAST(p.others AS text) ILIKE @w OR p.notes ILIKE @w OR p.bio ILIKE @w)", map[string]any{"w": "%" + Like(w) + "%"})
	}
	q.Limit(2000).Scan(&out)
	return out
}

// ---------------------------------------------------------------- what people change

// PersonCalled finds somebody by name, or writes them down.
func (a *App) PersonCalled(db *gorm.DB, station uint, name string) (*model.MemoryPerson, error) {
	k := nameKey(name)
	if k == "" {
		return nil, i18n.Err("write_a_name")
	}
	var l []model.MemoryPerson
	db.Where("station_id = ?", station).Order("id").Find(&l)
	for i := range l {
		if nameKey(l[i].Name) == k || slices.ContainsFunc(l[i].Others, func(o string) bool { return nameKey(o) == k }) {
			return &l[i], nil
		}
	}
	p := &model.MemoryPerson{StationID: station, Name: strings.TrimSpace(name), Others: []string{}, CreatedAt: time.Now()}
	return p, db.Create(p).Error
}

// SetMemoryPeople says who was in an entry. Who is not there any more is not put back by itself.
func (a *App) SetMemoryPeople(db *gorm.DB, m *model.MemoryEntry, l []MemoryGuest) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var was []model.MemoryVisit
		tx.Where("entry_id = ?", m.ID).Order("id").Find(&was)
		keep := map[uint]bool{}
		for _, g := range l {
			var p *model.MemoryPerson
			if g.ID != 0 {
				p = &model.MemoryPerson{}
				if err := tx.Where("station_id = ?", m.StationID).First(p, g.ID).Error; err != nil {
					return err
				}
			} else {
				var err error
				if p, err = a.PersonCalled(tx, m.StationID, g.Name); err != nil {
					return err
				}
			}
			if keep[p.ID] {
				continue
			}
			keep[p.ID] = true
			i := slices.IndexFunc(was, func(v model.MemoryVisit) bool { return v.PersonID == p.ID && !v.Gone })
			if i < 0 {
				i = slices.IndexFunc(was, func(v model.MemoryVisit) bool { return v.PersonID == p.ID })
			}
			if i < 0 {
				if err := tx.Create(&model.MemoryVisit{StationID: m.StationID, EntryID: m.ID, PersonID: p.ID, Host: g.Host}).Error; err != nil {
					return err
				}
			} else if was[i].Gone {
				if err := tx.Model(&was[i]).Update("gone", false).Error; err != nil {
					return err
				}
			}
		}
		for i := range was {
			if !was[i].Gone && !keep[was[i].PersonID] {
				if err := tx.Model(&was[i]).Update("gone", true).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// JoinPeople makes one person of two: the same one, with two names. What is public has to be agreed again.
func (a *App) JoinPeople(db *gorm.DB, keep, other *model.MemoryPerson) error {
	if keep.ID == other.ID {
		return i18n.Err("choose_another_person")
	}
	if keep.StreamerID != nil && other.StreamerID != nil && *keep.StreamerID != *other.StreamerID {
		return i18n.Err("they_are_two_djs")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, n := range append([]string{other.Name}, other.Others...) {
			if nameKey(n) != nameKey(keep.Name) && !slices.ContainsFunc(keep.Others, func(o string) bool { return nameKey(o) == nameKey(n) }) {
				keep.Others = append(keep.Others, n)
			}
		}
		if keep.StreamerID == nil {
			keep.StreamerID = other.StreamerID
		}
		if other.Notes != "" {
			keep.Notes = strings.TrimSpace(keep.Notes + "\n" + other.Notes)
		}
		if keep.Bio == "" && other.Bio != "" {
			keep.Bio, keep.PersonYes = other.Bio, nil // they said yes to another page
		}
		// Where both were, once.
		if err := tx.Exec(`UPDATE memory_visits v SET gone = true WHERE v.person_id = ? AND EXISTS (SELECT 1 FROM memory_visits o WHERE o.entry_id = v.entry_id AND o.person_id = ? AND NOT o.gone)`, other.ID, keep.ID).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.MemoryVisit{}).Where("person_id = ?", other.ID).Update("person_id", keep.ID).Error; err != nil {
			return err
		}
		if err := tx.Delete(other).Error; err != nil {
			return err
		}
		return tx.Model(keep).Select("Others", "StreamerID", "Notes", "Bio", "PersonYes").Updates(keep).Error
	})
}

// DropPerson deletes somebody. That they were there is not said any more, and does not come back from their answers.
func (a *App) DropPerson(db *gorm.DB, p *model.MemoryPerson) error {
	if p.StreamerID != nil && a.DB.Select("id").Limit(1).Find(&model.Streamer{}, *p.StreamerID).RowsAffected == 1 {
		return i18n.Err("this_is_one_of_the_djs")
	}
	if err := a.forgetFace(db, p); err != nil {
		return err
	}
	a.discardLocal(a.PersonArt(p.ID))
	return nil
}

func (a *App) forgetFace(db *gorm.DB, p *model.MemoryPerson) error {
	if err := db.Model(&model.MemoryVisit{}).Where("person_id = ?", p.ID).Updates(map[string]any{"gone": true, "person_id": 0}).Error; err != nil {
		return err
	}
	return db.Delete(p).Error
}

// ---------------------------------------------------------------- the public page

// PersonPublic is what everybody can read of a person: only the episodes that are published, and nothing of what the station keeps for itself.
type PersonPublic struct {
	ID       uint            `json:"id"`
	Name     string          `json:"name"`
	Bio      string          `json:"bio"`
	Link     string          `json:"link"`
	ArtAt    int64           `json:"art_at"`
	Episodes []PublicEpisode `json:"episodes"`
}

type PublicEpisode struct {
	ID      uint      `json:"id"`
	Podcast uint      `json:"podcast"`
	Title   string    `json:"title"`
	Show    string    `json:"show"`
	Date    time.Time `json:"date"`
}

// Shown tells whether the page of a person is public: both want it.
func Shown(p *model.MemoryPerson) bool { return p.Public && p.PersonYes != nil }

// PublicPerson gathers the page of a person as everybody would see it.
func (a *App) PublicPerson(p *model.MemoryPerson) PersonPublic {
	out := PersonPublic{ID: p.ID, Name: p.Name, Bio: p.Bio, Link: p.Link, ArtAt: p.ArtAt, Episodes: []PublicEpisode{}}
	var l []struct {
		ID, PodcastID, SessionID uint
		Title, Show              string
		At                       time.Time
	}
	a.DB.Raw(`SELECT DISTINCT e.id, e.podcast_id, e.title, p.title AS show, m.session_id, coalesce(e.publish_at, e.created_at) AS at FROM memory_visits v JOIN memory_entries m ON m.id = v.entry_id AND NOT m.hidden
		JOIN episodes e ON e.id = m.episode_id OR (e.recording_id = m.session_id AND m.session_id > 0) JOIN podcasts p ON p.id = e.podcast_id AND p.station_id = m.station_id
		WHERE v.person_id = ? AND NOT v.gone AND p.is_enabled AND (e.publish_at IS NULL OR e.publish_at <= now()) AND (e.media_path <> '' OR e.media_id IS NOT NULL) ORDER BY at DESC LIMIT 200`, p.ID).Scan(&l)
	for _, x := range l {
		if x.SessionID != 0 && a.Against(p.StationID, x.SessionID, "podcast") > 0 {
			continue
		}
		out.Episodes = append(out.Episodes, PublicEpisode{x.ID, x.PodcastID, x.Title, x.Show, x.At})
	}
	return out
}

// PublicGuests are, for some episodes, the people with a public page.
func (a *App) PublicGuests(station uint, episodes []uint) map[uint][]MemoryGuest {
	out := map[uint][]MemoryGuest{}
	if len(episodes) == 0 || a.DB.Select("id").Where("station_id = ? AND public AND person_yes IS NOT NULL", station).Limit(1).Find(&model.MemoryPerson{}).RowsAffected == 0 {
		return out
	}
	var l []struct {
		Episode, ID uint
		Name        string
		ArtAt       int64
	}
	a.DB.Raw(`SELECT DISTINCT e.id episode, p.id, p.name, p.art_at FROM episodes e JOIN memory_entries m ON m.station_id = ? AND NOT m.hidden AND (m.episode_id = e.id OR (m.session_id = e.recording_id AND m.session_id > 0))
		JOIN memory_visits v ON v.entry_id = m.id AND NOT v.gone JOIN memory_people p ON p.id = v.person_id AND p.public AND p.person_yes IS NOT NULL WHERE e.id IN ? ORDER BY p.name`, station, episodes).Scan(&l)
	for _, x := range l {
		out[x.Episode] = append(out[x.Episode], MemoryGuest{ID: x.ID, Name: x.Name, ArtAt: x.ArtAt})
	}
	return out
}

// AskPerson gives the private address where a person says yes or no. The one before stops working.
func (a *App) AskPerson(p *model.MemoryPerson) (string, error) {
	code := Token(18)
	p.Public, p.Code = true, HashToken(code)
	if err := a.DB.Model(p).Select("Public", "Code").Updates(p).Error; err != nil {
		return "", err
	}
	return a.URL("/" + a.Engine(p.StationID).Station().ShortName + "/my-page#" + code), nil
}

// PersonByCode finds who has the code.
func (a *App) PersonByCode(station uint, code string) (*model.MemoryPerson, error) {
	var p model.MemoryPerson
	gone := i18n.Err("this_page_is_no_longer_valid")
	if code == "" {
		return nil, gone
	}
	if err := a.DB.Where("station_id = ? AND code = ?", station, HashToken(code)).First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, gone
		}
		return nil, err
	}
	return &p, nil
}

// PersonAnswers writes what they decided. They can change their mind when they want.
func (a *App) PersonAnswers(p *model.MemoryPerson, yes bool) error {
	now := time.Now()
	if p.PersonYes, p.PersonNo = nil, &now; yes {
		p.PersonYes, p.PersonNo = &now, nil
	}
	if err := a.DB.Model(p).Clauses(clause.Returning{}).Select("PersonYes", "PersonNo").Updates(p).Error; err != nil {
		return err
	}
	a.Bus.Publish(p.StationID, "memory", nil, false)
	st := a.Engine(p.StationID).Station()
	page := a.URL("/station/" + st.UUID + "/memory/people/" + utoa(p.ID))
	a.Tell(p.StationID, "podcasts", func(lang string) string {
		if yes {
			return "🗄️ " + i18n.T(lang, "name_said_yes_to_their_page", "name", p.Name, "station", st.Name) + "\n\n" + page
		}
		return "🗄️ " + i18n.T(lang, "name_said_no_to_their_page", "name", p.Name, "station", st.Name) + "\n\n" + page
	})
	return nil
}
