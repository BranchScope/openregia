package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/clean"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// The open archive: what the station wants everybody to hear of its past. It is chosen from the memory, one piece at a time. Where there
// is music it is left out, unless the station says otherwise, and what is heard is a file of its own, made without it: nobody can get to
// the rest. While it is off it costs nothing.

const (
	archiveGap   = 4.0                  // seconds of talk between two songs that are not worth keeping
	archiveLeast = 1.0                  // seconds: a shorter stretch is a mistake of who measured it
	askKept      = 180 * 24 * time.Hour // how long the requests stay once somebody has answered
)

type archiveWork struct {
	mu      sync.Mutex
	running bool
	id      uint // what is being made, and how far it is
	p       float64
}

func archiveKey(id uint) string { return "a" + utoa(id) }

// ArchiveArt is the file of a picture.
func (a *App) ArchiveArt(item uint, picture string) string {
	return a.Path("art", "archive", utoa(item)+"-"+picture+".jpg")
}

// ArchiveSource is the sound a piece comes from.
type ArchiveSource struct {
	Tape    uint       `json:"tape"`    // one of the two
	Session uint       `json:"session"` //
	Of      audio.Cut  `json:"of"`      // the stretch of it
	Clean   bool       `json:"clean"`   // a show with a better copy, which is the one that is used
	Sig     string     `json:"-"`
	file    string     // empty: it is not there any more
	key     string     // of its words
	parts   []audioBit // where the music is, when it is known already
	began   time.Time
}

type audioBit = model.TapePart

func (s *ArchiveSource) Here() bool    { return s.file != "" }
func (s *ArchiveSource) long() float64 { return s.Of[1] - s.Of[0] }

// SourceOf finds where the sound of something in the memory is. Episodes are public already: they have their own page.
func (a *App) SourceOf(m *model.MemoryEntry) (*ArchiveSource, error) {
	switch {
	case m.PieceID != 0:
		var p model.ArchivePiece
		var t model.Tape
		if err := a.DB.Where("station_id = ?", m.StationID).Limit(1).Find(&p, m.PieceID).Error; err != nil {
			return nil, err
		}
		if err := a.DB.Where("station_id = ?", m.StationID).Limit(1).Find(&t, p.TapeID).Error; err != nil {
			return nil, err
		}
		s := &ArchiveSource{Tape: t.ID, Of: audio.Cut{p.Start, p.Until}, file: t.CleanPath, key: tapeKey(t.ID), parts: []audioBit{}}
		for _, x := range t.Parts {
			if from, to := max(x.From, p.Start), min(x.To, p.Until); to > from {
				s.parts = append(s.parts, audioBit{From: from - p.Start, To: to - p.Start, Kind: x.Kind})
			}
		}
		s.Sig = fmt.Sprintf("t%d %.2f-%.2f %.1f", t.ID, p.Start, p.Until, t.CleanLong)
		return s, nil
	case m.SessionID != 0:
		var l model.LiveSession
		if err := a.DB.Where("station_id = ?", m.StationID).Limit(1).Find(&l, m.SessionID).Error; err != nil {
			return nil, err
		}
		s := &ArchiveSource{Session: m.SessionID, Of: audio.Cut{0, m.Length}, file: l.Sound(), Clean: l.Sound() != l.RecordingPath, key: recordingKey(m.SessionID), began: m.At}
		s.Sig = "r" + utoa(m.SessionID)
		return s, nil
	}
	return nil, i18n.Err("episodes_have_their_own_page")
}

// played are the tracks of a live show, by their titles, in its seconds.
func (a *App) played(station uint, s *ArchiveSource) []model.Stretch {
	out := []model.Stretch{}
	if s.Session == 0 {
		return out
	}
	var l []model.SongHistory
	a.DB.Select("started_at", "ended_at", "duration", "artist", "title").Where("station_id = ? AND duration > 0 AND campaign_id IS NULL AND announce_id IS NULL AND started_at > ? AND started_at < ?", station, s.began.Add(-15*time.Minute), s.began.Add(time.Duration(s.long()*float64(time.Second)))).
		Order("started_at").Limit(2000).Find(&l)
	for _, x := range l {
		from := x.StartedAt.Sub(s.began).Seconds()
		to := from + x.Duration
		if x.EndedAt != nil {
			to = min(to, x.EndedAt.Sub(s.began).Seconds())
		}
		if from, to = max(from, 0), min(to, s.long()); to-from >= archiveLeast {
			out = append(out, model.Stretch{From: from, To: to, Kind: "song", Name: songLine(x.Artist, x.Title)})
		}
	}
	return out
}

// musicIn puts together what was heard and what the titles say. Two stretches that almost touch are one.
func musicIn(parts []audioBit, songs []model.Stretch, long float64) []model.Stretch {
	l := slices.Clone(songs)
	for _, p := range parts {
		if p.Kind == "music" || p.Kind == "both" {
			l = append(l, model.Stretch{From: p.From, To: min(p.To, long), Kind: p.Kind})
		}
	}
	slices.SortStableFunc(l, func(x, y model.Stretch) int { return cmp.Compare(x.From, y.From) })
	out, most := []model.Stretch{}, 0.0 // the longest of those put together gives its name to all
	for _, s := range l {
		if s.To-s.From < archiveLeast {
			continue
		}
		if n := len(out) - 1; n >= 0 && s.From-out[n].To < archiveGap {
			was := &out[n]
			if s.To-s.From > most {
				was.Kind, most = s.Kind, s.To-s.From
			}
			if was.To = max(was.To, s.To); s.Name != "" && was.Name == "" {
				was.Name = s.Name
			} else if s.Name != "" && !strings.Contains(was.Name, s.Name) && len(was.Name) < 300 {
				was.Name += ", " + s.Name
			}
			continue
		}
		out, most = append(out, s), s.To-s.From
	}
	for i := range out {
		if out[i].From < archiveGap {
			out[i].From = 0
		}
		if long-out[i].To < archiveGap {
			out[i].To = long
		}
		out[i].From, out[i].To = math.Round(out[i].From*100)/100, math.Round(out[i].To*100)/100
	}
	return out
}

// leftOut are the cuts of a piece, and how long they are.
func leftOut(l []model.Stretch, long float64) (cuts []audio.Cut, n float64) {
	for _, s := range l {
		if !s.Keep {
			cuts = append(cuts, audio.Cut{s.From, s.To})
		}
	}
	cuts = audio.TidyCuts(cuts, long)
	for _, c := range cuts {
		n += c[1] - c[0]
	}
	return cuts, n
}

// OpenPiece puts something of the memory in the archive, for the station to look at: nobody else sees it yet.
func (a *App) OpenPiece(db *gorm.DB, m *model.MemoryEntry) (*model.ArchiveItem, error) {
	var x model.ArchiveItem
	if db.Where("station_id = ? AND entry_id = ?", m.StationID, m.ID).Limit(1).Find(&x).RowsAffected == 1 {
		return &x, nil
	}
	src, err := a.sourceFor(m)
	if err != nil {
		return nil, err
	}
	v := a.memoryViews([]model.MemoryEntry{*m})[0]
	x = model.ArchiveItem{StationID: m.StationID, EntryID: m.ID, Title: v.Name, Day: v.Day, Story: m.Summary, People: []string{}, Pictures: []model.ArchivePicture{}, Stretches: []model.Stretch{}, State: "look", CreatedAt: time.Now()}
	if x.Day == "" {
		x.Day = m.At.In(a.Engine(m.StationID).Loc()).Format(time.DateOnly)
	}
	for _, p := range a.ArchivePeople(m) {
		if p.Shown {
			x.People = append(x.People, p.Name)
		}
	}
	a.findMusic(&x, src)
	if err := db.Create(&x).Error; err != nil {
		return nil, err
	}
	go a.workArchive()
	return &x, nil
}

// findMusic writes what to leave out, when the old tape knows it already. Somebody has to hear a live show first.
func (a *App) findMusic(x *model.ArchiveItem, src *ArchiveSource) {
	x.Of, x.State, x.Error, x.Length, x.LeftOut = "", "look", "", src.long(), 0
	if src.parts != nil {
		x.Of, x.Stretches, x.State = src.Sig, musicIn(src.parts, nil, src.long()), "ready"
	}
}

// ArchivePerson is somebody of the memory, and whether their name can be read by everybody already: a DJ, or who said yes to a page.
type ArchivePerson struct {
	Name  string `json:"name"`
	Shown bool   `json:"shown"`
	Page  uint   `json:"page"` // their public page
}

func (a *App) ArchivePeople(m *model.MemoryEntry) []ArchivePerson {
	out := []ArchivePerson{}
	a.DB.Raw(`SELECT p.name, (p.streamer_id IS NOT NULL OR p.public AND p.person_yes IS NOT NULL) AS shown, CASE WHEN p.public AND p.person_yes IS NOT NULL THEN p.id ELSE 0 END AS page FROM memory_visits v JOIN memory_people p ON p.id = v.person_id
		WHERE v.entry_id = ? AND NOT v.gone ORDER BY v.host DESC, v.id`, m.ID).Scan(&out)
	return out
}

// SaveArchive writes what the station decided, and makes the sound again when it has to.
func (a *App) SaveArchive(db *gorm.DB, x *model.ArchiveItem) error {
	var m model.MemoryEntry
	if err := a.DB.Limit(1).Find(&m, x.EntryID).Error; err != nil {
		return err
	}
	if x.Public {
		if x.Of == "" { // nobody knows yet where the music is
			return i18n.Err("wait_until_the_music_is_found")
		}
		if m.SessionID != 0 && a.Against(x.StationID, m.SessionID, "podcast") > 0 {
			return i18n.Err("a_guest_does_not_want_it_published")
		}
		if madeOf(x) == x.Made && x.Path != "" {
			x.State, x.Error = "ready", ""
		} else {
			src, err := a.sourceFor(&m)
			if err != nil {
				return err
			}
			if src.Sig != x.Of {
				return i18n.Err("the_piece_has_changed")
			}
			if _, n := leftOut(x.Stretches, src.long()); src.long()-n < 3 {
				return i18n.Err("nothing_would_be_left")
			}
			x.State, x.Error = "make", ""
		}
	}
	cols := []string{"Day", "Story", "People", "Pictures", "Public", "State", "Error"}
	if x.Of != "" { // otherwise somebody is writing them right now
		cols = append(cols, "Stretches")
	}
	if err := db.Model(x).Select("Title", cols).Updates(x).Error; err != nil {
		return err
	}
	go a.workArchive()
	return nil
}

// sourceFor is SourceOf when the sound is needed.
func (a *App) sourceFor(m *model.MemoryEntry) (*ArchiveSource, error) {
	gone := i18n.Err("the_recording_is_no_longer_there")
	if m.ID == 0 {
		return nil, gone
	}
	s, err := a.SourceOf(m)
	if err == nil && !s.Here() {
		return nil, gone
	}
	return s, err
}

// madeOf tells two sounds of the same piece apart: what is heard has to be without all that is left out now.
func madeOf(x *model.ArchiveItem) string {
	out := x.Of
	for _, s := range x.Stretches {
		if !s.Keep {
			out += fmt.Sprintf(" %.2f-%.2f", s.From, s.To)
		}
	}
	return out
}

// Showing tells whether everybody can hear it.
func Showing(x *model.ArchiveItem) bool {
	return x.Public && x.State == "ready" && x.Path != "" && x.Made == madeOf(x)
}

// AgainArchive looks for the music again: the piece has changed, or something went wrong. Until then nobody hears it.
func (a *App) AgainArchive(db *gorm.DB, x *model.ArchiveItem) error {
	var m model.MemoryEntry
	if err := db.Limit(1).Find(&m, x.EntryID).Error; err != nil {
		return err
	}
	src, err := a.sourceFor(&m)
	if err != nil {
		return err
	}
	a.findMusic(x, src)
	x.Public = false
	if err := db.Model(x).Select("Stretches", "Of", "State", "Error", "Public", "Length", "LeftOut").Updates(x).Error; err != nil {
		return err
	}
	go a.workArchive()
	return nil
}

// archivePutBack is for after an undo: a sound that is not what was decided then is made again.
func (a *App) archivePutBack() {
	var l []model.ArchiveItem
	a.DB.Where("public AND state = 'ready'").Find(&l)
	for i := range l {
		if !Showing(&l[i]) {
			a.DB.Model(&l[i]).Update("state", "make")
		}
	}
	a.workArchive()
}

// workArchive goes on until there is nothing left to look at and nothing left to make.
func (a *App) workArchive() {
	defer caught("archive")
	q := &a.opened
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running {
		return
	}
	q.running = true
	defer func() { q.running = false }()
	for a.ctx.Err() == nil {
		var x model.ArchiveItem
		if r := a.DB.Where("state IN ('look', 'make')").Order("state DESC, id").Limit(1).Find(&x); r.Error != nil || r.RowsAffected == 0 {
			return // whoever adds one now waits for the lock, and begins again
		}
		q.id, q.p = x.ID, 0
		q.mu.Unlock()
		a.safely("open archive", func() { a.archiveStep(&x) })
		q.mu.Lock()
		q.id = 0
	}
}

func (a *App) archiveStep(x *model.ArchiveItem) {
	said := func(p float64) { a.opened.mu.Lock(); a.opened.p = p; a.opened.mu.Unlock() }
	ctx, stop := context.WithTimeout(a.ctx, 12*time.Hour)
	defer stop()
	was := x.State
	err := func() error {
		var m model.MemoryEntry
		if err := a.DB.Limit(1).Find(&m, x.EntryID).Error; err != nil {
			return err
		}
		src, err := a.sourceFor(&m)
		if err != nil {
			return err
		}
		if was == "look" {
			return a.hearArchive(ctx, x, src, said)
		}
		return a.makeArchive(ctx, x, src, said)
	}()
	var now model.ArchiveItem
	if err != nil && a.ctx.Err() == nil {
		slog.Warn("the open archive has a piece that is not ready", "piece", x.ID, "doing", was, "error", err)
		a.DB.Model(x).Where("state = ?", was).Updates(map[string]any{"state": "error", "error": i18n.Pack(err)})
	} else if a.DB.Limit(1).Find(&now, x.ID); now.Public && now.State == "ready" && !Showing(&now) { // somebody has changed it in the meantime
		a.DB.Model(&now).Update("state", "make")
	}
	a.Bus.Publish(x.StationID, "archive", nil, false)
}

// hearArchive listens to a live show, to find where the music is. It waits while somebody is live.
func (a *App) hearArchive(ctx context.Context, x *model.ArchiveItem, src *ArchiveSource, said func(float64)) error {
	songs := a.played(x.StationID, src)
	parts := src.parts
	if parts == nil {
		file, done, err := a.nearFile(a.Engine(x.StationID).Station().RecordingsStorageID, src.file)
		if err != nil {
			return err
		}
		defer done()
		inf, err := audio.Probe(file)
		if err != nil {
			return err
		}
		src.Of[1] = inf.Duration
		var rep clean.Mended
		for !a.spare() {
			if waitFor(ctx, cleanLook); ctx.Err() != nil {
				return ctx.Err()
			}
		}
		release, turn := a.clips.mine(), true
		err = a.byItself(ctx, "tape", clean.Tape{In: file, Length: inf.Duration, Leave: []string{"hum", "hiss", "clicks", "sides", "speed"}}, inf.Duration, &turn, func(p float64, _ bool) { said(p / 0.4) }, &rep)
		if turn {
			release()
		}
		if err != nil {
			return err
		}
		for _, p := range rep.Parts {
			parts = append(parts, audioBit(p))
		}
	}
	x.Stretches, x.Of, x.State, x.Length = musicIn(parts, songs, src.long()), src.Sig, "ready", src.long()
	return a.DB.Model(x).Where("state = 'look'").Select("Stretches", "Of", "State", "Length").Updates(x).Error
}

// makeArchive writes the sound that everybody hears, and its words.
func (a *App) makeArchive(ctx context.Context, x *model.ArchiveItem, src *ArchiveSource, said func(float64)) error {
	if src.Sig != x.Of {
		return i18n.Err("the_piece_has_changed")
	}
	storageID := a.Engine(x.StationID).Station().RecordingsStorageID
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	if !a.HasRoom(int64(src.long() * 16_000)) {
		return i18n.Err("the_disk_is_full")
	}
	defer a.clips.mine()()
	file, done, err := a.nearFile(storageID, src.file)
	if err != nil {
		return err
	}
	defer done()
	if src.Session != 0 {
		if inf, err := audio.Probe(file); err == nil {
			src.Of[1] = inf.Duration
		}
	}
	cuts, out := leftOut(x.Stretches, src.long())
	tmp := a.Path("tmp", "archive-"+utoa(x.ID)+".mp3")
	defer os.Remove(tmp)
	if err := audio.Extract(ctx, file, tmp, src.Of, cuts, said); err != nil {
		return err
	}
	inf, err := audio.Probe(tmp)
	if err != nil {
		return err
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	// Its name cannot be guessed from that of the recording, nor the other way round.
	to := path.Join("archive", a.Engine(x.StationID).Station().ShortName, utoa(x.ID)+"-"+Token(6)+".mp3")
	if err := d.Put(to, tmp); err != nil {
		return err
	}
	old := x.Path
	x.Path, x.Size, x.Length, x.LeftOut, x.Made, x.State, x.MadeAt = to, fi.Size(), inf.Duration, out, madeOf(x), "ready", time.Now().Unix()
	r := a.DB.Model(x).Where("state = 'make'").Select("Path", "Size", "Length", "LeftOut", "Made", "State", "MadeAt").Updates(x)
	if r.Error != nil || r.RowsAffected == 0 { // it was deleted in the meantime
		_ = d.Delete(to)
		return r.Error
	}
	if old != "" {
		_ = d.Delete(old)
	}
	a.archiveWords(x, src, cuts)
	return nil
}

// archiveWords keeps what is said in the copy, so that it can be found.
func (a *App) archiveWords(x *model.ArchiveItem, src *ArchiveSource, cuts []audio.Cut) {
	t, _ := a.transcript(src.key)
	if t != nil && (src.Of[0] > 0 || src.Of[1] < t.Length) {
		t = t.inside(src.Of[0], src.Of[1])
	}
	if t = t.without(cuts); t == nil {
		a.discardWords(archiveKey(x.ID))
		return
	}
	if err := a.keepWords(archiveKey(x.ID), t); err != nil {
		slog.Warn("the words of a piece of the open archive were not kept", "piece", x.ID, "error", err)
	}
}

// freshWords is for the words that were written after the sound was made.
func (a *App) freshWords(x *model.ArchiveItem) bool {
	mine, err := os.Stat(a.transcriptPath(archiveKey(x.ID)))
	var m model.MemoryEntry
	if a.DB.Limit(1).Find(&m, x.EntryID); m.ID != 0 {
		if src, e := a.SourceOf(&m); e == nil && src.Sig == x.Of {
			if fi, e := os.Stat(a.transcriptPath(src.key)); e == nil && (err != nil || fi.ModTime().After(mine.ModTime())) {
				cuts, _ := leftOut(x.Stretches, x.Length+x.LeftOut)
				src.Of[1] = max(src.Of[1], src.Of[0]+x.Length+x.LeftOut)
				a.archiveWords(x, src, cuts)
				return true
			}
		}
	}
	return err == nil
}

// DropArchive takes something out of the archive, with its sound, its pictures and its words.
func (a *App) DropArchive(db *gorm.DB, x *model.ArchiveItem) error {
	if x.Path != "" {
		id := a.Engine(x.StationID).Station().RecordingsStorageID
		d, err := a.Driver(id)
		if err != nil {
			return err
		}
		if err := a.Discard(id, d, x.Path); err != nil && !storage.Missing(err) {
			return err
		}
	}
	for _, p := range x.Pictures {
		a.discardLocal(a.ArchiveArt(x.ID, p.ID))
	}
	a.discardWords(archiveKey(x.ID))
	return db.Delete(x).Error
}

// DropArchiveOf is for something that the memory forgets because somebody asked: everybody stops hearing it too.
func (a *App) DropArchiveOf(db *gorm.DB, station uint, entries ...uint) error {
	var l []model.ArchiveItem
	if err := db.Where("station_id = ? AND entry_id IN ?", station, entries).Find(&l).Error; err != nil {
		return err
	}
	for i := range l {
		if err := a.DropArchive(db, &l[i]); err != nil {
			return err
		}
	}
	return nil
}

// Making tells how far the piece that is being made is.
func (a *App) Making(id uint) (p float64, now bool) {
	a.opened.mu.Lock()
	defer a.opened.mu.Unlock()
	return min(a.opened.p, 1), a.opened.id == id
}

// Opened lists the pieces that everybody can hear, the newest first.
func (a *App) Opened(station uint) ([]model.ArchiveItem, error) {
	l := []model.ArchiveItem{}
	if err := a.DB.Where("station_id = ? AND public", station).Order("day DESC, id DESC").Limit(5000).Find(&l).Error; err != nil {
		return nil, err
	}
	return a.stillYes(station, slices.DeleteFunc(l, func(x model.ArchiveItem) bool { return !Showing(&x) }))
}

// stillYes looks again at who was there, each time: they can change their mind when they want. A recording that one of the guests
// does not want published any more is left out, and so is the name of who said no to a page with it.
func (a *App) stillYes(station uint, l []model.ArchiveItem) ([]model.ArchiveItem, error) {
	ids := []uint{0}
	for _, x := range l {
		ids = append(ids, x.EntryID)
	}
	var who []struct {
		EntryID uint
		Name    string
		Others  []string `gorm:"serializer:json"`
	}
	if err := a.DB.Table("memory_visits v").Select("v.entry_id, p.name, p.others").Joins("JOIN memory_people p ON p.id = v.person_id").
		Where("p.station_id = ? AND v.entry_id IN ? AND p.person_no IS NOT NULL", station, ids).Find(&who).Error; err != nil {
		return nil, err
	}
	no := map[uint][]string{}
	for _, w := range who {
		for _, n := range append(w.Others, w.Name) {
			no[w.EntryID] = append(no[w.EntryID], strings.ToLower(n))
		}
	}
	against := map[uint]bool{}
	if a.Engine(station).Station().Consent.Since != nil {
		var ms []model.MemoryEntry
		if err := a.DB.Select("id", "session_id").Where("station_id = ? AND id IN ? AND session_id > 0", station, ids).Find(&ms).Error; err != nil {
			return nil, err
		}
		sessions := []uint{0}
		for _, m := range ms {
			sessions = append(sessions, m.SessionID)
		}
		said := a.GuestsIn(station, sessions)
		for _, m := range ms {
			against[m.ID] = slices.ContainsFunc(said[m.SessionID], func(s Said) bool { return s.Waiting || slices.Contains(s.No, "podcast") })
		}
	}
	l = slices.DeleteFunc(l, func(x model.ArchiveItem) bool { return against[x.EntryID] })
	for i := range l {
		l[i].People = slices.DeleteFunc(l[i].People, func(n string) bool { return slices.Contains(no[l[i].EntryID], strings.ToLower(n)) })
	}
	return l, nil
}

// OpenedOne is one of them.
func (a *App) OpenedOne(station, id uint) (*model.ArchiveItem, error) {
	var x model.ArchiveItem
	if err := a.DB.Where("station_id = ? AND public", station).First(&x, id).Error; err != nil {
		return nil, err
	}
	if !Showing(&x) {
		return nil, gorm.ErrRecordNotFound
	}
	l, err := a.stillYes(station, []model.ArchiveItem{x})
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &l[0], nil
}

// HasArchive tells whether there is something to see.
func (a *App) HasArchive(st *model.Station) bool {
	return st.Archive.On && a.DB.Select("id").Where("station_id = ? AND public AND path <> ''", st.ID).Limit(1).Find(&model.ArchiveItem{}).RowsAffected == 1
}

// FindOpened looks for some words in what is said in them.
func (a *App) FindOpened(ctx context.Context, station uint, q string, offset, limit int) (*WordsFound, error) {
	l, err := a.Opened(station)
	if err != nil {
		return nil, err
	}
	list := []Spoken{}
	for i := range l {
		if x := &l[i]; a.freshWords(x) {
			at, _ := DayTime(x.Day, time.Local)
			list = append(list, Spoken{Kind: "archive", ID: x.ID, Title: x.Title, Date: at, Day: x.Day, Here: true, key: archiveKey(x.ID), long: x.Length})
		}
	}
	return a.findIn(ctx, list, q, offset, limit)
}

// AskArchive writes down that somebody wants to be taken out, and tells the station. Nothing changes until somebody there decides.
func (a *App) AskArchive(x *model.ArchiveItem, name, contact, text string) error {
	var n int64
	a.DB.Model(&model.ArchiveAsk{}).Where("station_id = ? AND done_at IS NULL", x.StationID).Count(&n)
	if n >= 500 {
		return i18n.Err("too_many_requests_try_later")
	}
	if err := a.DB.Create(&model.ArchiveAsk{StationID: x.StationID, ItemID: x.ID, Title: x.Title, Name: name, Contact: contact, Text: text, CreatedAt: time.Now()}).Error; err != nil {
		return err
	}
	a.Bus.Publish(x.StationID, "archive", nil, false)
	st := a.Engine(x.StationID).Station()
	page := a.URL("/station/" + st.UUID + "/archive")
	a.Tell(x.StationID, "podcasts", func(lang string) string {
		return "🗂️ " + i18n.T(lang, "somebody_wants_out_of_the_archive", "title", x.Title, "station", st.Name) + "\n\n" + page
	})
	return nil
}

// tendArchive deletes what is not needed any more: the answered requests after a while, and the pictures nobody uses.
func (a *App) tendArchive() {
	a.DB.Where("done_at < ?", time.Now().Add(-askKept)).Delete(&model.ArchiveAsk{})
	l, err := os.ReadDir(a.Path("art", "archive"))
	if err != nil || len(l) == 0 {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("the pictures of the archive cannot be read", "error", err)
		}
		return
	}
	var all []model.ArchiveItem
	if a.DB.Select("id", "pictures").Find(&all).Error != nil {
		return
	}
	used := map[string]bool{}
	for _, x := range all {
		for _, p := range x.Pictures {
			used[filepath.Base(a.ArchiveArt(x.ID, p.ID))] = true
		}
	}
	for _, f := range l {
		if i, err := f.Info(); err == nil && !used[f.Name()] && time.Since(i.ModTime()) > 24*time.Hour { // one may have just arrived
			a.discardLocal(a.Path("art", "archive", f.Name()))
		}
	}
}
