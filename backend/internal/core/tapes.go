package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/clean"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Old recordings: tapes that somebody copied, many and long. A queue mends the sound of each (openregia tape), writes down what is said
// and proposes a date, a title and the pieces to keep. It works behind everything else, as for the cleaned recordings. Then a person
// confirms, and what they confirm is in the memory of the station. Nobody but the station deletes the original.

const (
	TapeMost   = 32 << 30  // bytes of a file
	TapeLong   = 16 * 3600 // seconds: beyond, it would take too much memory
	tapeBite   = 15 * 60.0 // seconds that are listened to in one go: what is lost when the server stops
	tapeSong   = 60.0      // music and silence longer than this are not listened to
	tapeApart  = 5.0       // a silence this long in the middle of a tape: something else begins
	tapePiece  = 60.0      // a shorter piece is not worth proposing
	tapeScreen = 200       // pieces proposed at most
)

type tapes struct {
	mu      sync.Mutex
	running bool
	id      uint
	state   string // downloading the ears is a state too
	done    float64
	paused  bool
	stop    context.CancelFunc
}

// TapeWork tells how it is going.
type TapeWork struct {
	Progress float64 `json:"progress"`
	Now      bool    `json:"now"`    // it is the one being worked on
	Paused   bool    `json:"paused"` // something more urgent is going on
	Loading  bool    `json:"loading"`
	Left     float64 `json:"left"` // seconds of work, about
}

// TapePace is how long the work takes on this server: seconds for a second of sound.
type TapePace struct {
	Sound float64 `json:"sound"`
	Words float64 `json:"words"`
	Known bool    `json:"known"` // measured, and not a guess
}

func tapeKey(id uint) string { return "t" + utoa(id) }

func secs(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func (a *App) TapePace() TapePace {
	p := TapePace{Sound: 1.0 / 45, Words: 1.2 / float64(max(1, min(8, runtime.NumCPU()/2)))}
	var x struct{ S, L, W, H float64 }
	a.DB.Raw(`SELECT coalesce(sum(sound_took), 0) s, coalesce(sum(length), 0) l, coalesce(sum(words_took), 0) w, coalesce(sum(words_long), 0) h FROM tapes WHERE sound_took > 0 AND length > 60`).Scan(&x)
	if p.Known = x.L > 0; p.Known {
		p.Sound = x.S / x.L
	}
	wordsDesk.Lock()
	defer wordsDesk.Unlock()
	if x.H > 60 {
		p.Words = x.W / x.H
	} else if wordsDesk.pace > 0 {
		p.Words = wordsDesk.pace
	}
	return p
}

// TapeWorks tells how the queue of a station is going.
func (a *App) TapeWorks(list []model.Tape) map[uint]TapeWork {
	out := map[uint]TapeWork{}
	pace := a.TapePace()
	a.tapes.mu.Lock()
	defer a.tapes.mu.Unlock()
	for _, t := range list {
		if t.State != "sound" && t.State != "words" {
			continue
		}
		w := TapeWork{}
		if a.tapes.id == t.ID {
			w = TapeWork{Progress: a.tapes.done, Now: true, Paused: a.tapes.paused, Loading: a.tapes.state == "downloading"}
		}
		if t.State == "sound" {
			w.Left = t.Length * pace.Sound * (1 - w.Progress)
			if !t.NoWords {
				w.Left += t.Length * pace.Words
			}
		} else {
			w.Left = listened(t.Parts, t.CleanLong) * pace.Words * (1 - w.Progress)
		}
		out[t.ID] = w
	}
	return out
}

func (a *App) showTape(id uint, state string, done float64, paused bool, stop context.CancelFunc) {
	a.tapes.mu.Lock()
	defer a.tapes.mu.Unlock()
	a.tapes.id, a.tapes.state, a.tapes.done, a.tapes.paused, a.tapes.stop = id, state, done, paused, stop
}

// StopTape leaves one halfway: it goes, or it has to be done in another way.
func (a *App) StopTape(id uint) {
	a.tapes.mu.Lock()
	defer a.tapes.mu.Unlock()
	if a.tapes.id == id && a.tapes.stop != nil {
		a.tapes.stop()
	}
}

// AddTape puts a file that has arrived among the recordings of the station, and in the queue.
func (a *App) AddTape(st *model.Station, name, file, by string, noWords bool) (*model.Tape, error) {
	inf, err := audio.Probe(file)
	if err != nil || inf.Codec == "" {
		return nil, i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	if inf.Duration < 2 {
		return nil, i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	if inf.Duration > TapeLong {
		return nil, i18n.Err("tapes_over_n_hours", "n", TapeLong/3600)
	}
	fi, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return nil, err
	}
	bare := strings.TrimSuffix(name, path.Ext(name))
	t := &model.Tape{StationID: st.ID, Name: name, Size: fi.Size(), Length: inf.Duration, Leave: []string{}, Parts: []model.TapePart{}, State: "sound", NoWords: noWords, ByName: by, CreatedAt: time.Now()}
	t.Found.Hum = []model.TapeHum{}
	t.Days = daysOf(bare, inf.Tags, nil, time.Now())
	t.Title = tapeTitle(bare, nil)
	t.Day = likely(t.Days)
	to, err := FreeName(d, "tapes/"+st.ShortName+"/"+name)
	if err != nil {
		return nil, err
	}
	if l, ok := d.(*storage.Local); !ok || l.Take(to, file) != nil { // on the same disk: a copy would need as much room again
		if err := d.Put(to, file); err != nil {
			return nil, err
		}
	}
	t.Path = to
	if err := a.DB.Create(t).Error; err != nil {
		_ = d.Delete(to)
		return nil, err
	}
	go a.workTapes()
	return t, nil
}

// likely is the day to propose, when something more than the file itself says it.
func likely(l []model.TapeDay) string {
	if len(l) > 0 && l[0].From != "file" && len(l[0].Day) != 5 {
		return l[0].Day
	}
	return ""
}

// AgainTape does one again: the sound, when the station wants a fault left as it is, or only the words.
func (a *App) AgainTape(db *gorm.DB, t *model.Tape, leave []string, noWords bool) error {
	set := map[string]any{"state": "words", "error": "", "no_words": noWords}
	if t.CleanPath == "" || !slices.Equal(leave, t.Leave) {
		if t.Path == "" {
			return i18n.Err("the_original_is_gone")
		}
		set["state"] = "sound"
	}
	b, err := json.Marshal(leave)
	if err != nil {
		return err
	}
	set["leave"] = string(b)
	if err := db.Model(&model.Tape{}).Where("id = ?", t.ID).Updates(set).Error; err != nil {
		return err
	}
	_ = os.Remove(a.halfPath(t.ID))
	a.StopTape(t.ID)
	go a.workTapes()
	return nil
}

// workTapes goes on until there are no more. One at a time, in the order they came.
func (a *App) workTapes() {
	defer caught("tapes")
	q := &a.tapes
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running {
		return
	}
	q.running = true
	defer func() { q.running = false }()
	for a.ctx.Err() == nil {
		var t model.Tape
		r := a.DB.Where("state IN ('sound', 'words')").Order("id").Limit(1).Find(&t)
		if r.Error == nil && r.RowsAffected == 0 {
			return // whoever adds one now waits for the lock, and begins again
		}
		q.mu.Unlock()
		if r.Error == nil && a.spare() && a.clips.turn.TryLock() { // whoever asked for something finishes first
			a.safely("old recordings", func() { a.tapeStep(&t) })
		} else {
			waitFor(a.ctx, cleanLook)
		}
		q.mu.Lock()
	}
}

// tapeStep has the turn, and gives it back.
func (a *App) tapeStep(t *model.Tape) {
	turn := true
	defer func() {
		if turn {
			a.clips.turn.Unlock()
		}
	}()
	ctx, stop := context.WithCancel(a.ctx)
	defer stop()
	a.showTape(t.ID, t.State, 0, false, stop)
	defer a.showTape(0, "", 0, false, nil)
	a.Bus.Publish(t.StationID, "tapes", nil, false)
	defer a.Bus.Publish(t.StationID, "tapes", nil, false)
	var err error
	if t.State == "sound" {
		err = a.mendTape(ctx, t, &turn, stop)
	} else {
		err = a.tapeWords(ctx, t, stop)
	}
	if err != nil && ctx.Err() == nil {
		slog.Warn("old recording not finished", "tape", t.ID, "doing", t.State, "error", err)
		a.DB.Model(t).Where("state = ?", t.State).Updates(map[string]any{"state": "error", "error": i18n.Pack(err)})
	}
}

// mendTape makes the better copy.
func (a *App) mendTape(ctx context.Context, t *model.Tape, turn *bool, stop context.CancelFunc) error {
	st := a.Engine(t.StationID).Station()
	dir := a.Path("tmp", "tape-"+utoa(t.ID))
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	need := int64(t.Length*160_000) + t.Size
	if p, err := d.Local(t.Path); err != nil || p == "" { // it has to be copied here first
		need += t.Size
	}
	if !a.HasRoom(need) {
		return i18n.Err("cleaning_needs_n_gb_free", "n", gb(uint64(need)+backupRoom), "free", gb(a.freeDisk()))
	}
	src, done, err := a.nearFile(st.RecordingsStorageID, t.Path)
	if err != nil {
		return err
	}
	defer done()
	f, err := audio.ProbeFormat(src)
	if err != nil {
		return err
	}
	job := clean.Tape{In: src, Dir: dir, Length: t.Length, Leave: t.Leave}
	var ext string
	job.Encoder, ext = clean.Archival(f)
	job.Out = filepath.Join(dir, "out."+ext)
	start, still := time.Now(), time.Duration(0)
	var since time.Time
	var rep clean.Mended
	if err := a.byItself(ctx, "tape", job, t.Length, turn, func(p float64, paused bool) {
		if paused && since.IsZero() {
			since = time.Now()
		} else if !paused && !since.IsZero() {
			still, since = still+time.Since(since), time.Time{}
		}
		a.showTape(t.ID, "sound", p, paused, stop)
	}, &rep); err != nil {
		return err
	}
	fi, err := os.Stat(job.Out)
	if err != nil || rep.Length == 0 {
		return cmp.Or(err, errors.New("no answer"))
	}
	to, err := FreeName(d, strings.TrimSuffix(t.Path, path.Ext(t.Path))+"-mended."+ext)
	if err != nil {
		return err
	}
	if l, ok := d.(*storage.Local); !ok || l.Take(to, job.Out) != nil {
		if err := d.Put(to, job.Out); err != nil {
			return err
		}
	}
	old, was := t.CleanPath, t.CleanLong
	t.CleanPath, t.CleanSize, t.CleanLong, t.SoundTook, t.State = to, fi.Size(), rep.Length, (time.Since(start) - still).Seconds(), "words"
	t.Found = model.TapeFaults{Hum: []model.TapeHum{}, Hiss: rep.Hiss, Clicks: rep.Clicks, Sides: rep.Sides, Empty: rep.Empty, Speed: rep.Speed}
	for _, h := range rep.Hum {
		t.Found.Hum = append(t.Found.Hum, model.TapeHum{Hz: h.Hz, From: h.From, To: h.To, DB: h.DB})
	}
	t.Parts = []model.TapePart{}
	for _, p := range rep.Parts {
		t.Parts = append(t.Parts, model.TapePart(p))
	}
	r := a.DB.Model(t).Where("state = 'sound' AND path = ?", t.Path).Select("CleanPath", "CleanSize", "CleanLong", "SoundTook", "State", "Found", "Parts").Updates(t)
	if r.Error != nil || r.RowsAffected == 0 { // it was deleted in the meantime
		_ = d.Delete(to)
		return r.Error
	}
	if old != "" {
		_ = d.Delete(old)
		if was > 0 && was != t.CleanLong { // at another speed everything is somewhere else
			a.DB.Exec(`UPDATE archive_pieces SET start = start * ?, until = until * ? WHERE tape_id = ?`, t.CleanLong/was, t.CleanLong/was, t.ID)
		}
	}
	slog.Info("old recording mended", "tape", t.ID, "hours", int(t.Length/3600), "seconds", int(t.SoundTook))
	return nil
}

// ---------------------------------------------------------------- the words

// stretches are what is worth listening to: the long songs and the silences are left out.
func stretches(parts []model.TapePart, long float64) (out []audio.Cut) {
	if len(parts) == 0 && long > 0 {
		return []audio.Cut{{0, long}}
	}
	for _, p := range parts {
		if (p.Kind == "music" || p.Kind == "quiet") && p.To-p.From >= tapeSong {
			continue
		}
		if n := len(out); n > 0 && p.From-out[n-1][1] < 1 {
			out[n-1][1] = p.To
		} else {
			out = append(out, audio.Cut{p.From, p.To})
		}
	}
	return slices.DeleteFunc(out, func(c audio.Cut) bool { // only silence and a bit of music
		return !slices.ContainsFunc(parts, func(p model.TapePart) bool {
			return (p.Kind == "talk" || p.Kind == "both") && p.From < c[1] && p.To > c[0]
		})
	})
}

// listened is how many seconds are listened to.
func listened(parts []model.TapePart, long float64) (n float64) {
	for _, c := range stretches(parts, long) {
		n += c[1] - c[0]
	}
	return n
}

// bite is what to listen to next, from a second on. cut: there is more right after it.
func bite(l []audio.Cut, at float64) (from, to float64, cut, ok bool) {
	for _, c := range l {
		if c[1] <= at+0.5 {
			continue
		}
		from = max(c[0], at)
		if to = c[1]; to-from > tapeBite*1.2 {
			return from, from + tapeBite, true, true
		}
		return from, to, false, true
	}
	return 0, 0, false, false
}

// halfWords are those of a tape that is still being listened to: it can take hours, and the server may have to stop.
type halfWords struct {
	At    float64
	Long  float64 // of the sound they are of
	Took  float64
	Heard float64
	Langs map[string]float64
	Words Transcript
}

func (a *App) halfPath(id uint) string { return a.Path("transcripts", "."+tapeKey(id)+".half") }

func (a *App) tapeWords(ctx context.Context, t *model.Tape, stop context.CancelFunc) error {
	if able, _, _ := a.Hears(); !able || t.NoWords {
		return a.tapeReady(t, nil, nil)
	}
	st := a.Engine(t.StationID).Station()
	h := halfWords{Long: t.CleanLong, Langs: map[string]float64{}, Words: Transcript{Length: t.CleanLong, Phrases: []Phrase{}}}
	if b, err := os.ReadFile(a.halfPath(t.ID)); err == nil {
		var was halfWords
		if json.Unmarshal(b, &was) == nil && was.Long == h.Long && was.Langs != nil {
			h = was
		}
	}
	l := stretches(t.Parts, t.CleanLong)
	all := max(1, listened(t.Parts, t.CleanLong))
	from, to, cut, ok := bite(l, h.At)
	if !ok {
		best := 0.0
		for lang, n := range h.Langs {
			if n > best {
				h.Words.Language, best = lang, n
			}
		}
		h.Words.Best = bestMoments(h.Words.Phrases)
		return a.tapeReady(t, &h.Words, &h)
	}
	before := 0.0
	for _, c := range l {
		before += max(0, min(c[1], from)-c[0])
	}
	src, done, err := a.nearFile(st.RecordingsStorageID, t.CleanPath)
	if err != nil {
		return err
	}
	defer done()
	go func() { // what a person asks for comes first: this piece is done again later
		for waitFor(ctx, time.Second); ctx.Err() == nil; waitFor(ctx, time.Second) {
			if a.clips.asked.Load() > 0 {
				stop()
			}
		}
	}()
	start, still := time.Now(), time.Duration(0)
	var since time.Time
	x, err := a.words(ctx, src, []string{"-ss", secs(from), "-t", secs(to - from)}, st.Words.Precise, func(s string, p float64) {
		if s == "paused" && since.IsZero() {
			since = time.Now()
		} else if s != "paused" && !since.IsZero() {
			still, since = still+time.Since(since), time.Time{}
		}
		a.showTape(t.ID, s, (before+max(p, 0)*(to-from))/all, s == "paused", stop)
	}, a.spare)
	if err != nil {
		return err
	}
	h.At = to
	if n := len(x.Phrases); cut && n > 1 && x.Phrases[n-1].From > (to-from)/2 { // the last sentence may be half of one
		h.At = from + x.Phrases[n-1].From
		x.Phrases = x.Phrases[:n-1]
	}
	for _, p := range x.Phrases {
		p.From, p.To = p.From+from, p.To+from
		for i := range p.Words {
			p.Words[i].From += from
			p.Words[i].To += from
		}
		h.Langs[x.Language] += p.To - p.From
		h.Words.Phrases = append(h.Words.Phrases, p)
	}
	h.Took, h.Heard = h.Took+(time.Since(start)-still).Seconds(), h.Heard+h.At-from
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.Path("transcripts"), 0o755); err != nil {
		return err
	}
	tmp := a.halfPath(t.ID) + ".part"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.halfPath(t.ID))
}

// ---------------------------------------------------------------- what is proposed

// tapeReady writes the proposals. What a person has already written stays.
func (a *App) tapeReady(t *model.Tape, words *Transcript, h *halfWords) error {
	name := strings.TrimSuffix(t.Name, path.Ext(t.Name))
	now := time.Now()
	set := model.Tape{State: "ready", DoneAt: &now, Days: t.Days, Day: t.Day, Title: t.Title, WordsTook: t.WordsTook, WordsLong: t.WordsLong}
	if h != nil {
		set.WordsTook, set.WordsLong = h.Took, h.Heard
	}
	if words != nil {
		if err := a.keepWords(tapeKey(t.ID), words); err != nil {
			return err
		}
		tags := map[string]string{}
		if i := slices.IndexFunc(t.Days, func(d model.TapeDay) bool { return d.From == "file" }); i >= 0 {
			tags["date"] = t.Days[i].Day // the original may be gone
		}
		set.Days = daysOf(name, tags, words, now)
		if t.Day == "" || t.Day == likely(t.Days) { // nobody has written another one
			set.Day = likely(set.Days)
		}
		if t.Title == name || t.Title == "" || t.Title == tapeTitle(name, nil) {
			set.Title = tapeTitle(name, words)
		}
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(t).Where("state = ?", t.State).Select("State", "DoneAt", "Days", "Day", "Title", "WordsTook", "WordsLong").Updates(&set)
		if r.Error != nil || r.RowsAffected == 0 {
			return r.Error
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&model.Tape{}, t.ID).Error; err != nil {
			return err
		}
		var kept int64
		if err := tx.Model(&model.ArchivePiece{}).Where("tape_id = ? AND (confirmed OR by_hand)", t.ID).Count(&kept).Error; err != nil || kept > 0 {
			return err // somebody has divided it already
		}
		if err := tx.Where("tape_id = ?", t.ID).Delete(&model.ArchivePiece{}).Error; err != nil {
			return err
		}
		t.Title, t.Day = set.Title, set.Day
		l := piecesOf(t, words)
		if len(l) == 0 {
			return nil
		}
		return tx.Create(&l).Error
	})
	if err != nil {
		return err
	}
	_ = os.Remove(a.halfPath(t.ID))
	a.subjectsAgain(t.ID)
	var left int64
	a.DB.Model(&model.Tape{}).Where("station_id = ? AND state IN ('sound', 'words')", t.StationID).Count(&left)
	if left == 0 {
		a.tapesDone(t.StationID)
	}
	return nil
}

// tapesDone tells the station once, when the queue is over: it may have taken days.
func (a *App) tapesDone(station uint) {
	var n int64
	a.DB.Model(&model.Tape{}).Where("station_id = ? AND state = 'ready' AND EXISTS (SELECT 1 FROM archive_pieces p WHERE p.tape_id = tapes.id AND NOT p.confirmed)", station).Count(&n)
	if n == 0 {
		return
	}
	st := a.Engine(station).Station()
	page := a.URL("/station/" + st.UUID + "/tapes")
	a.Tell(station, "podcasts", func(lang string) string {
		return "📼 " + i18n.T(lang, "the_old_recordings_are_ready", "station", st.Name) + "\n\n" + page
	})
}

// tapeTitle is the name of the file without its date, when it says something, or what is talked about.
func tapeTitle(name string, t *Transcript) string {
	_, rest := daysInName(name, time.Now())
	said := 0
	for _, w := range strings.Fields(string(bare(nil, rest))) {
		if !slices.Contains(plainNames, w) && len(w) > 2 && strings.IndexFunc(w, func(r rune) bool { return r >= '0' && r <= '9' }) < 0 {
			said++
		}
	}
	rest = strings.Trim(strings.Join(strings.Fields(strings.ReplaceAll(rest, "_", " ")), " "), " -–,.")
	if said > 0 {
		return upperFirst(rest)
	}
	if t != nil {
		if d := t.Draft(0); d.Title != "" {
			return d.Title
		}
	}
	return name
}

// plainNames say nothing in the name of a file.
var plainNames = strings.Fields("tape side cassette audio rec recording track untitled new file copy digitized digitised reel part cassetta nastro lato bobina registrazione traccia parte copia nuovo senza titolo cinta lado bande face kassette seite band aufnahme fita gravacao wav mp3 flac side-a side-b")

// piecesOf divides a tape where something else begins: after a long silence, and where somebody says that it is another day.
func piecesOf(t *model.Tape, words *Transcript) []model.ArchivePiece {
	now := time.Now()
	type edge struct {
		at  float64
		day string
	}
	end := t.CleanLong
	edges := []edge{{}}
	start := 0.0
	for i, p := range t.Parts {
		if p.Kind != "quiet" || p.To-p.From > end-1 { // a tape where nothing is heard is still there to be looked at
			continue
		}
		switch {
		case i == 0:
			start = max(0, p.To-0.5)
		case i == len(t.Parts)-1:
			end = min(end, p.From+0.5)
		case p.To-p.From >= tapeApart:
			edges = append(edges, edge{at: p.To - 0.5})
		}
	}
	edges[0].at = start
	if words != nil {
		named, _ := daysInName(strings.TrimSuffix(t.Name, path.Ext(t.Name)), now)
		cal, last := calendars[words.Language], ""
		for _, p := range words.Phrases {
			for _, d := range daysSaid(strings.Fields(string(bare(nil, p.Text))), cal, false, now) {
				if !d.today || d.day == 0 {
					continue
				}
				if d.year == 0 && len(named) > 0 {
					d.year = named[0].year
				}
				if s := d.String(); s != last {
					at := p.From
					for _, q := range t.Parts { // the show began with its jingle, a little before
						if q.From <= p.From && p.From-q.From < 180 && q.Kind != "talk" {
							at = q.From
							break
						}
					}
					i := len(edges) - 1
					for i > 0 && edges[i].at > p.From {
						i--
					}
					if last == "" || p.From-edges[i].at < 300 && edges[i].day == "" {
						edges[i].day = s
					} else {
						edges = slices.Insert(edges, i+1, edge{at, s})
					}
					last = s
				}
			}
		}
	}
	out := []model.ArchivePiece{}
	for i, e := range edges {
		to := end
		if i+1 < len(edges) {
			to = edges[i+1].at
		}
		if to-e.at < tapePiece && len(edges) > 1 || to <= e.at || len(out) == tapeScreen {
			continue
		}
		x := model.ArchivePiece{StationID: t.StationID, TapeID: t.ID, Start: e.at, Until: to, Title: t.Title, Day: t.Day, CreatedAt: now}
		if len(e.day) > 5 {
			x.Day = e.day
		}
		out = append(out, x)
	}
	if len(out) > 1 {
		for i := range out {
			if x := words.inside(out[i].Start, out[i].Until); x != nil {
				if d := x.Draft(0); d.Title != "" {
					out[i].Title = d.Title
					continue
				}
			}
			out[i].Title = t.Title + " (" + utoa(uint(i+1)) + ")"
		}
	}
	return out
}

// inside is what is said in a stretch, with the times from its beginning.
func (t *Transcript) inside(from, to float64) *Transcript {
	if t == nil {
		return nil
	}
	return t.without([]audio.Cut{{0, from}, {to, max(t.Length, to) + 1}})
}

// ---------------------------------------------------------------- what a person confirms

// SavePiece writes a piece and, if it is confirmed, what the memory of the station says of it.
func (a *App) SavePiece(db *gorm.DB, p *model.ArchivePiece, people []MemoryGuest) error {
	at, known := DayTime(p.Day, a.Engine(p.StationID).Loc())
	if p.Confirmed && !known {
		return i18n.Err("write_at_least_the_year")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(p).Error; err != nil {
			return err
		}
		if !p.Confirmed {
			return a.forgetPiece(tx, p)
		}
		var m model.MemoryEntry
		tx.Where("station_id = ? AND piece_id = ?", p.StationID, p.ID).Limit(1).Find(&m)
		m.StationID, m.PieceID, m.At, m.Length, m.Title, m.Summary, m.MusicIn, m.Hidden = p.StationID, p.ID, at, p.Until-p.Start, p.Title, p.Story, true, false
		if m.Music == nil {
			m.Music = []string{}
		}
		if !m.ByHand {
			m.Subjects = a.pieceSubjects(p)
		}
		if err := tx.Save(&m).Error; err != nil {
			return err
		}
		return a.SetMemoryPeople(tx, &m, people)
	})
}

func (a *App) pieceSubjects(p *model.ArchivePiece) []string {
	out := []string{}
	t, _ := a.transcript(tapeKey(p.TapeID))
	if t = t.inside(p.Start, p.Until); t == nil {
		return out
	}
	for _, c := range t.Draft(0).Chapters {
		if s := strings.TrimSpace(c.Title); s != "" && len(out) < memorySubs && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// subjectsAgain is for words that came after somebody had confirmed the pieces.
func (a *App) subjectsAgain(tape uint) {
	var l []model.ArchivePiece
	a.DB.Where("tape_id = ? AND confirmed", tape).Find(&l)
	for i := range l {
		b, _ := json.Marshal(a.pieceSubjects(&l[i]))
		a.DB.Model(&model.MemoryEntry{}).Where("station_id = ? AND piece_id = ? AND NOT by_hand", l[i].StationID, l[i].ID).Update("subjects", string(b))
	}
}

// DropPiece takes a piece away, and what the memory said of it. The tape stays.
func (a *App) DropPiece(db *gorm.DB, p *model.ArchivePiece) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := a.forgetPiece(tx, p); err != nil {
			return err
		}
		return tx.Delete(p).Error
	})
}

func (a *App) forgetPiece(tx *gorm.DB, p *model.ArchivePiece) error {
	var m model.MemoryEntry
	if r := tx.Where("station_id = ? AND piece_id = ?", p.StationID, p.ID).Limit(1).Find(&m); r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	if err := a.DropArchiveOf(tx, p.StationID, m.ID); err != nil {
		return err
	}
	if err := tx.Where("entry_id = ?", m.ID).Delete(&model.MemoryVisit{}).Error; err != nil {
		return err
	}
	return tx.Delete(&m).Error
}

// DropOriginal is for a station that is happy with the mended copy.
func (a *App) DropOriginal(t *model.Tape) error {
	if t.Path == "" {
		return nil
	}
	if t.State != "ready" || t.CleanPath == "" {
		return i18n.Err("wait_until_the_file_is_ready")
	}
	id := a.Engine(t.StationID).Station().RecordingsStorageID
	d, err := a.Driver(id)
	if err != nil {
		return err
	}
	if there, err := storage.Exists(d, t.CleanPath); err != nil || !there {
		return i18n.Err("the_recording_is_no_longer_there")
	}
	if err := a.Discard(id, d, t.Path); err != nil {
		return err
	}
	return a.DB.Model(t).Update("path", "").Error
}

// DropTape takes away a tape with its pieces. What the memory says of them stays, as for every other recording.
func (a *App) DropTape(t *model.Tape) error {
	a.StopTape(t.ID)
	id := a.Engine(t.StationID).Station().RecordingsStorageID
	d, err := a.Driver(id)
	if err != nil {
		return err
	}
	for _, p := range []string{t.CleanPath, t.Path} {
		if p == "" {
			continue
		}
		if err := a.Discard(id, d, p); err != nil && !storage.Missing(err) {
			return err
		}
	}
	a.discardWords(tapeKey(t.ID))
	_ = os.Remove(a.halfPath(t.ID))
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tape_id = ?", t.ID).Delete(&model.ArchivePiece{}).Error; err != nil {
			return err
		}
		return tx.Delete(t).Error
	})
}

// TapeWords are the words of a tape.
func (a *App) TapeWords(id uint) *Transcript { t, _ := a.transcript(tapeKey(id)); return t }

// TapeRoom is what to know before bringing some: how much fits, and how long it takes.
type TapeRoom struct {
	Free     uint64   `json:"free"` // bytes
	Pace     TapePace `json:"pace"`
	Hears    bool     `json:"hears"`    // the words can be written down
	Download int64    `json:"download"` // bytes that have to arrive first for that
	Most     int64    `json:"most"`     // bytes of a file
	Long     int      `json:"long"`     // hours of a file
}

func (a *App) TapeRoom(st *model.Station) TapeRoom {
	r := TapeRoom{Free: a.freeDisk(), Pace: a.TapePace(), Most: TapeMost, Long: TapeLong / 3600}
	if d, err := a.Driver(st.RecordingsStorageID); err == nil {
		if p, err := d.Local("."); err == nil && p != "" {
			r.Free = min(r.Free, freeAt(p))
		}
	}
	r.Free -= min(r.Free, backupRoom)
	able, fast, precise := a.Hears()
	if r.Hears, r.Download = able, fast; st.Words.Precise {
		r.Download = precise
	}
	return r
}

// SplitPiece makes two of one: the second keeps what was written.
func (a *App) SplitPiece(db *gorm.DB, p *model.ArchivePiece, at float64) error {
	m := a.PieceMemory(p)
	var people []MemoryGuest
	if m != nil {
		people = m.People
	}
	second := *p
	second.ID, second.Start, second.CreatedAt, second.ByHand, second.Confirmed = 0, at, time.Now(), true, false // somebody has to look at it
	p.Until, p.ByHand = at, true
	if err := a.SavePiece(db, p, people); err != nil {
		return err
	}
	return db.Create(&second).Error
}

// PieceMemory is what the memory says of a piece.
func (a *App) PieceMemory(p *model.ArchivePiece) *MemoryView {
	var m model.MemoryEntry
	if !p.Confirmed || a.DB.Where("station_id = ? AND piece_id = ?", p.StationID, p.ID).Limit(1).Find(&m).RowsAffected == 0 {
		return nil
	}
	return &a.memoryViews([]model.MemoryEntry{m})[0]
}

// Opening is how a stretch begins, for who has to recognize it.
func (t *Transcript) Opening(from, to float64) string {
	return t.between(from, min(to, from+120))
}
