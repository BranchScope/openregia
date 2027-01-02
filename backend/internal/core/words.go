package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/bits"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Everything that was said in a station, and where: a search in the words of its recordings and of its episodes.
//
// The words of 500 hours are 27 MB of letters: reading them all takes less than a tenth of a second, so there is no index in the
// database. Next to each transcript the first search leaves a file with the sentences one after the other, without accents and signs.

const (
	wordsMagic = "orw1"
	wordsRow   = 5 * 4 // bytes for each sentence: from and to in milliseconds, music, where it ends without signs and as it was said
	wordsNear  = 20    // seconds: the words of a question can be in sentences that follow each other
	wordsMost  = 12    // in a question
)

// plainLetters are those that keep their sign when the accents are taken off.
var plainLetters = map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l", 'đ': "d", 'ı': "i"}

func ideogram(r rune) bool { return r >= 0x3040 && r <= 0x30ff || r >= 0x3400 && r <= 0x9fff }

// bare adds a text without accents, signs and capitals, with a space around each word. Where words have no spaces between them, each
// character is a word.
func bare(to []byte, s string) []byte {
	if len(to) == 0 || to[len(to)-1] != ' ' {
		to = append(to, ' ')
	}
	gap := true
	space := func() {
		if !gap {
			to, gap = append(to, ' '), true
		}
	}
	for _, r := range norm.NFD.String(s) {
		switch r = unicode.ToLower(r); {
		case unicode.IsMark(r): // an accent
		case ideogram(r):
			space()
			to = append(utf8.AppendRune(to, r), ' ')
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if p, ok := plainLetters[r]; ok {
				to = append(to, p...)
			} else {
				to = utf8.AppendRune(to, r)
			}
			gap = false
		default:
			space()
		}
	}
	space()
	return to
}

// ---------------------------------------------------------------- the question

// wanted is a word of a question, or some words between quotation marks.
type wanted struct {
	said   string // as it was written
	words  []string
	quoted bool
	open   bool // longer words that begin like this one will do
}

func (w *wanted) needle() []byte {
	b := " " + strings.Join(w.words, " ")
	if !w.open {
		b += " "
	}
	return []byte(b)
}

// question splits what somebody is looking for. Between quotation marks the words have to be those, one after the other.
func question(q string) (out []wanted) {
	quoted := false
	for _, part := range strings.FieldsFunc(strings.NewReplacer(`"`, "\x00\"", "“", "\x00\"", "”", "\x00\"", "„", "\x00\"", "«", "\x00\"", "»", "\x00\"").Replace(q), func(r rune) bool { return r == 0 }) {
		if strings.HasPrefix(part, `"`) {
			part, quoted = part[1:], !quoted
		}
		list := strings.Fields(part)
		if quoted {
			list = []string{strings.TrimSpace(part)}
		}
		for _, s := range list {
			w := wanted{said: s, words: strings.Fields(string(bare(nil, s))), quoted: quoted}
			if len(w.words) == 0 || slices.ContainsFunc(out, func(x wanted) bool { return slices.Equal(x.words, w.words) }) {
				continue
			}
			last := w.words[len(w.words)-1]
			w.open = !quoted && utf8.RuneCountInString(last) > 3
			if out = append(out, w); len(out) == wordsMost {
				return out
			}
		}
	}
	return out
}

// marked splits a sentence where the words of the question are: the odd pieces are those.
func marked(text string, want []wanted) []string {
	type word struct {
		from, to int
		bare     string
	}
	var all []word
	from := -1
	end := func(at int) {
		if from >= 0 {
			if b := strings.TrimSpace(string(bare(nil, text[from:at]))); b != "" {
				all = append(all, word{from, at, b})
			}
			from = -1
		}
	}
	for i, r := range text {
		switch {
		case ideogram(r):
			end(i)
			from = i
			end(i + utf8.RuneLen(r))
		case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) && from >= 0:
			if from < 0 {
				from = i
			}
		default:
			end(i)
		}
	}
	end(len(text))
	hit := make([]bool, len(all)+1)
	joined := make([]bool, len(all)+1) // with the one before: a sentence between quotation marks is one piece
	for _, w := range want {
		for i := 0; i+len(w.words) <= len(all); i++ {
			ok := true
			for k, x := range w.words {
				b := all[i+k].bare
				ok = ok && (b == x || w.open && k == len(w.words)-1 && strings.HasPrefix(b, x))
			}
			for k := range w.words {
				hit[i+k] = hit[i+k] || ok
				joined[i+k] = joined[i+k] || ok && k > 0
			}
		}
	}
	out, last := []string{}, 0
	for i := 0; i < len(all); i++ {
		if !hit[i] {
			continue
		}
		a := i
		for joined[i+1] {
			i++
		}
		out = append(out, text[last:all[a].from], text[all[a].from:all[i].to])
		last = all[i].to
	}
	return append(out, text[last:])
}

// ---------------------------------------------------------------- the sentences on the disk

// sentences are those of a recording, as a search reads them.
type sentences struct {
	rows, plain, text []byte
}

func (s *sentences) len() int { return len(s.rows) / wordsRow }
func (s *sentences) at(i, field int) uint32 {
	if i < 0 {
		return 0
	}
	return binary.LittleEndian.Uint32(s.rows[i*wordsRow+field*4:])
}
func (s *sentences) from(i int) float64 { return float64(s.at(i, 0)) / 1000 }
func (s *sentences) said(i int) string  { return string(s.text[s.at(i-1, 4):s.at(i, 4)]) }

// sentencesOf reads them, and writes them first if the words are newer. room is used again from one file to the next.
func (a *App) sentencesOf(key string, room *[]byte) (*sentences, error) {
	fi, err := os.Stat(a.transcriptPath(key))
	if err != nil {
		return nil, err
	}
	name := a.Path("transcripts", "."+key) // the backups leave out what begins with a dot: this can be made again
	head := binary.LittleEndian.AppendUint64([]byte(wordsMagic), uint64(fi.ModTime().UnixNano()^fi.Size()))
	if b, err := readInto(name, room); err == nil && bytes.HasPrefix(b, head) && len(b) >= len(head)+8 {
		n, p := int(binary.LittleEndian.Uint32(b[len(head):])), int(binary.LittleEndian.Uint32(b[len(head)+4:]))
		if b = b[len(head)+8:]; len(b) >= n*wordsRow+p {
			return &sentences{b[:n*wordsRow], b[n*wordsRow : n*wordsRow+p], b[n*wordsRow+p:]}, nil
		}
	}
	b, err := os.ReadFile(a.transcriptPath(key))
	if err != nil {
		return nil, err
	}
	var t struct {
		Phrases []struct {
			From, To float64
			Text     string
			Music    bool
		}
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	s := &sentences{}
	for _, p := range t.Phrases {
		s.plain = bare(s.plain, p.Text)
		s.text = append(s.text, p.Text...)
		music := uint32(0)
		if p.Music {
			music = 1
		}
		for _, v := range []uint32{uint32(max(p.From, 0) * 1000), uint32(max(p.To, 0) * 1000), music, uint32(len(s.plain)), uint32(len(s.text))} {
			s.rows = binary.LittleEndian.AppendUint32(s.rows, v)
		}
	}
	head = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(head, uint32(s.len())), uint32(len(s.plain)))
	tmp := name + ".part"
	if err := os.WriteFile(tmp, slices.Concat(head, s.rows, s.plain, s.text), 0o644); err == nil { // on a full disk the search works all the same
		_ = os.Rename(tmp, name)
	}
	return s, nil
}

func readInto(name string, room *[]byte) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if n := int(fi.Size()); cap(*room) < n {
		*room = make([]byte, n+n/4)
	}
	b := (*room)[:fi.Size()]
	_, err = io.ReadFull(f, b)
	return b, err
}

// find says which of the words each sentence has, one bit for each, and adds up in how many sentences each word is. Nothing when
// there are none.
func (s *sentences) find(needles [][]byte, count []int) []uint16 {
	var has []uint16
	for w, needle := range needles {
		row := 0
		for at := 0; ; {
			i := bytes.Index(s.plain[at:], needle)
			if i < 0 {
				break
			}
			at += i + 1 // from the first letter: the space before it can be the end of another sentence
			for int(s.at(row, 3)) <= at {
				row++
			}
			if has == nil {
				has = make([]uint16, s.len())
			}
			if has[row]&(1<<w) == 0 {
				has[row] |= 1 << w
				count[w]++
			}
		}
	}
	return has
}

// answers are the sentences to show: where all the words are, in one sentence or in some that follow each other. Of those, the one
// that says most: each word has its weight.
func (s *sentences) answers(has []uint16, need uint16, weight []float64) (out []int) {
	says := func(row int) (n float64) {
		for w, x := range weight {
			if has[row]&need&(1<<w) != 0 {
				n += x
			}
		}
		return n
	}
	for i := 0; i < len(has); i++ {
		if has[i]&need == 0 {
			continue
		}
		k, all, best := i, uint16(0), i
		for ; k < len(has) && all != need && s.from(k) <= s.from(i)+wordsNear; k++ {
			all |= has[k] & need
			if says(k) > says(best) {
				best = k
			}
		}
		if all == need {
			out = append(out, best)
			i = k - 1
		}
	}
	return out
}

// ---------------------------------------------------------------- what to look through

// Spoken is a recording or an episode whose words are written, or could be.
type Spoken struct {
	Kind    string         `json:"kind"` // recording, episode, tape
	ID      uint           `json:"id"`
	Title   string         `json:"title"`
	Date    time.Time      `json:"date"`
	Day     string         `json:"day,omitempty"` // of an old tape: it can be only a year
	Podcast uint           `json:"podcast,omitempty"`
	Here    bool           `json:"here"`              // its sound is there
	Clean   bool           `json:"clean"`             // a recording with a better copy
	Episode *SpokenEpisode `json:"episode,omitempty"` // the one made from this recording

	key  string
	long float64 // seconds
	file string
	cuts []audio.Cut
}

type SpokenEpisode struct {
	ID      uint     `json:"id"`
	Podcast uint     `json:"podcast"`
	Title   string   `json:"title"`
	At      *float64 `json:"at"` // where the same words are in there: nowhere, if they were taken out
}

// spokenIn lists the recordings and the episodes of a station, the newest first, and says which ones have their words. An episode made
// from a recording that is still there is not listed: its words are the same.
func (a *App) spokenIn(station uint) (written, blank []Spoken, err error) {
	files, err := os.ReadDir(a.Path("transcripts"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	have := map[string]bool{}
	for _, f := range files {
		if k, ok := strings.CutSuffix(f.Name(), ".json"); ok {
			have[k] = true
		}
	}
	var ls []model.LiveSession
	if err := a.DB.Preload("Streamer").Omit("cuts").Where("station_id = ? AND ended_at IS NOT NULL", station).Find(&ls).Error; err != nil {
		return nil, nil, err
	}
	var es []model.Episode
	if err := a.DB.Omit("description").Where("podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", station).Find(&es).Error; err != nil {
		return nil, nil, err
	}
	made := map[uint]*model.Episode{}
	for i := range es {
		if r := es[i].RecordingID; r != nil {
			made[*r] = &es[i]
		}
	}
	known := map[uint]bool{}
	add := func(s Spoken) {
		if have[s.key] {
			written = append(written, s)
		} else if s.Here {
			blank = append(blank, s)
		}
	}
	for i := range ls {
		l := &ls[i]
		s := Spoken{Kind: "recording", ID: l.ID, Title: l.Who(), Date: l.StartedAt, key: recordingKey(l.ID), long: l.EndedAt.Sub(l.StartedAt).Seconds(), Here: l.RecordingPath != "", Clean: l.Sound() != l.RecordingPath, file: l.Sound()}
		if e := made[l.ID]; e != nil {
			s.Episode, s.cuts = &SpokenEpisode{ID: e.ID, Podcast: e.PodcastID, Title: e.Title}, e.Cuts
		}
		known[l.ID] = s.Here || have[s.key]
		add(s)
	}
	for i := range es {
		e := &es[i]
		if e.RecordingID != nil && known[*e.RecordingID] {
			continue
		}
		at := e.CreatedAt
		if e.PublishAt != nil && e.PublishAt.Year() < 9999 { // that is how a draft is written
			at = *e.PublishAt
		}
		add(Spoken{Kind: "episode", ID: e.ID, Title: e.Title, Date: at, Podcast: e.PodcastID, key: episodeKey(e.ID), long: e.Length, Here: e.MediaPath != "" || e.MediaID != nil})
	}
	var ts []model.Tape
	if err := a.DB.Select("id", "title", "day", "clean_path", "clean_long", "created_at").Where("station_id = ?", station).Find(&ts).Error; err != nil {
		return nil, nil, err
	}
	for _, t := range ts { // the others are in a queue of their own
		if k := tapeKey(t.ID); have[k] {
			at, ok := DayTime(t.Day, time.Local)
			if !ok {
				at = t.CreatedAt
			}
			written = append(written, Spoken{Kind: "tape", ID: t.ID, Title: t.Title, Date: at, Day: t.Day, Here: t.CleanPath != "", key: k, long: t.CleanLong, file: t.CleanPath})
		}
	}
	for _, l := range [][]Spoken{written, blank} {
		slices.SortStableFunc(l, func(x, y Spoken) int { return y.Date.Compare(x.Date) })
	}
	return written, blank, nil
}

// SpokenHit is a sentence that answers.
type SpokenHit struct {
	Spoken
	From   float64  `json:"from"`
	Music  bool     `json:"music"`
	Text   []string `json:"text"` // in pieces: the odd ones are the words that were asked for
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// WordsFound is what a search gives.
type WordsFound struct {
	Total  int         `json:"total"`
	In     int         `json:"in"`     // recordings and episodes
	Common []string    `json:"common"` // words of a long question that are everywhere, so they say nothing
	Left   []string    `json:"left"`   // words that had to be left out to find something
	Hits   []SpokenHit `json:"hits"`
}

var errNoSound = i18n.Err("this_episode_has_no_sound_yet")

var looking sync.Mutex // one search at a time

// FindWords looks for some words in all that was said, the newest first.
func (a *App) FindWords(ctx context.Context, station uint, q string, offset, limit int) (*WordsFound, error) {
	list, _, err := a.spokenIn(station)
	if err != nil {
		return nil, err
	}
	return a.findIn(ctx, list, q, offset, limit)
}

func (a *App) findIn(ctx context.Context, list []Spoken, q string, offset, limit int) (*WordsFound, error) {
	out := &WordsFound{Common: []string{}, Left: []string{}, Hits: []SpokenHit{}}
	want := question(q)
	if len(want) == 0 {
		return out, nil
	}
	looking.Lock()
	defer looking.Unlock()
	var room []byte
	needles := make([][]byte, len(want))
	for i := range want {
		needles[i] = want[i].needle()
	}
	rows, count, has := 0, make([]int, len(want)), make([][]uint16, len(list))
	for i := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s, err := a.sentencesOf(list[i].key, &room)
		if err != nil {
			slog.Warn("words not read", "of", list[i].key, "err", err)
			continue
		}
		has[i] = s.find(needles, count)
		rows += s.len()
	}
	type place struct{ of, row int }
	var all []place
	need, weight := uint16(1)<<len(want)-1, make([]float64, len(want))
	for i := range want { // a rare word says more than a common one, and a long one more than a short one
		weight[i] = float64(len(want[i].needle())) / float64(count[i]+1)
	}
	look := func() error {
		for i := range list {
			if has[i] == nil || !slices.ContainsFunc(has[i], func(m uint16) bool { return m&need != 0 }) {
				continue
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s, err := a.sentencesOf(list[i].key, &room)
			if err != nil || s.len() != len(has[i]) { // written again right now
				continue
			}
			rows := s.answers(has[i], need, weight)
			for _, r := range rows {
				all = append(all, place{i, r})
			}
			out.In += min(len(rows), 1)
		}
		return nil
	}
	// When no place has them all, a word at a time is left out: those nobody ever said, then the most common ones.
	order := []int{}
	for i := range want {
		if !want[i].quoted {
			order = append(order, i)
		} else if count[i] == 0 {
			return out, nil
		}
	}
	// Of a whole question, like "when did we talk about the festival", only the rare words count: the others are everywhere.
	if len(order) > 3 {
		rare := 0
		for _, i := range order {
			if want[i].open && count[i] > 0 && (rare == 0 || count[i] < rare) {
				rare = count[i]
			}
		}
		order = slices.DeleteFunc(order, func(i int) bool {
			common := rare > 0 && (!want[i].open || count[i] > max(2*rare, rows/500))
			if common {
				need &^= 1 << i
				out.Common = append(out.Common, want[i].said)
			}
			return common
		})
	}
	slices.SortStableFunc(order, func(x, y int) int {
		if (count[x] == 0) != (count[y] == 0) {
			return cmp.Compare(count[x], count[y])
		}
		return cmp.Compare(count[y], count[x])
	})
	for {
		missing := slices.ContainsFunc(order, func(i int) bool { return count[i] == 0 })
		if !missing {
			if err := look(); err != nil {
				return nil, err
			}
		}
		if len(all) > 0 || len(order) == 0 || bits.OnesCount16(need) == 1 {
			break
		}
		out.Left = append(out.Left, want[order[0]].said)
		need &^= 1 << order[0]
		order = order[1:]
	}
	if len(all) == 0 {
		out.Left = []string{}
		return out, nil
	}
	out.Total = len(all)
	used := []wanted{}
	for i := range want {
		if need&(1<<i) != 0 {
			used = append(used, want[i])
		}
	}
	var was *sentences
	for i, of := min(offset, len(all)), -1; i < min(offset+limit, len(all)); i++ {
		p := all[i]
		if of != p.of {
			s, err := a.sentencesOf(list[p.of].key, &room)
			if err != nil || len(has[p.of]) != s.len() {
				continue
			}
			was, of = s, p.of
		}
		h := SpokenHit{Spoken: list[p.of], From: a.wordAt(list[p.of].key, was, p.row, used), Music: was.at(p.row, 2) == 1, Text: marked(was.said(p.row), used), Before: []string{}, After: []string{}}
		if p.row > 0 && was.from(p.row)-was.from(p.row-1) < wordsNear {
			h.Before = marked(was.said(p.row-1), used)
		}
		if p.row+1 < was.len() && was.from(p.row+1)-was.from(p.row) < wordsNear {
			h.After = marked(was.said(p.row+1), used)
		}
		if e := h.Episode; e != nil {
			here := *e
			if at, ok := afterCuts(h.From, h.cuts); ok {
				here.At = &at
			}
			h.Episode = &here
		}
		out.Hits = append(out.Hits, h)
	}
	return out, nil
}

// wordAt is the second to start from: where the sentence begins or, if it is a long one, just before the words.
func (a *App) wordAt(key string, s *sentences, row int, want []wanted) float64 {
	from := s.from(row)
	if float64(s.at(row, 1))/1000-from < 8 {
		return from
	}
	t, _ := a.transcript(key)
	if t == nil || row >= len(t.Phrases) {
		return from
	}
	for _, w := range t.Phrases[row].Words {
		for _, b := range strings.Fields(string(bare(nil, w.Text))) {
			for i := range want {
				if x := want[i].words[0]; b == x || want[i].open && len(want[i].words) == 1 && strings.HasPrefix(b, x) {
					return max(from, w.From-2)
				}
			}
		}
	}
	return from
}

// afterCuts tells where a moment of a recording is in a copy without some pieces, if it is still there.
func afterCuts(at float64, cuts []audio.Cut) (float64, bool) {
	gone := 0.
	for _, c := range cuts {
		if at >= c[1] {
			gone += c[1] - c[0]
		} else if at >= c[0] {
			return c[0] - gone, false
		}
	}
	return at - gone, true
}

// without is what is left to say in a copy of the recording without some pieces.
func (t *Transcript) without(cuts []audio.Cut) *Transcript {
	if len(cuts) == 0 {
		return t
	}
	out := &Transcript{Language: t.Language, Phrases: []Phrase{}}
	out.Length, _ = afterCuts(t.Length, cuts)
	for _, p := range t.Phrases {
		x := Phrase{Music: p.Music}
		var said []string
		for _, w := range p.Words {
			if _, ok := afterCuts((w.From+w.To)/2, cuts); ok {
				w.From, _ = afterCuts(w.From, cuts)
				w.To, _ = afterCuts(w.To, cuts)
				x.Words, said = append(x.Words, w), append(said, w.Text)
			}
		}
		if len(x.Words) > 0 {
			x.From, x.To, x.Text = x.Words[0].From, x.Words[len(x.Words)-1].To, strings.Join(said, " ")
			out.Phrases = append(out.Phrases, x)
		}
	}
	out.Best = bestMoments(out.Phrases)
	return out
}

// ---------------------------------------------------------------- the words of the episodes

// recordingOf is the recording an episode was made from, if its sound or its words are still there.
func (a *App) recordingOf(e *model.Episode) *model.LiveSession {
	var l model.LiveSession
	if e.RecordingID == nil || a.DB.Limit(1).Find(&l, *e.RecordingID).Error != nil || l.ID == 0 {
		return nil
	}
	if _, err := os.Stat(a.transcriptPath(recordingKey(l.ID))); err != nil && l.RecordingPath == "" {
		return nil
	}
	return &l
}

// EpisodeWords are those of the recording it was made from, without what was taken out of it, or its own.
func (a *App) EpisodeWords(e *model.Episode) (*Transcript, Listening) {
	if l := a.recordingOf(e); l != nil {
		t, now := a.TranscriptOf(l.ID)
		if t != nil {
			t = t.without(e.Cuts)
		}
		return t, now
	}
	return a.transcript(episodeKey(e.ID))
}

// ListenToEpisode starts to write down what is said in an episode.
func (a *App) ListenToEpisode(p *model.Podcast, e *model.Episode, precise bool) error {
	if l := a.recordingOf(e); l != nil {
		return a.ListenTo(l, precise)
	}
	storage, file, _, ok := a.EpisodeFile(p, e)
	if !ok {
		return errNoSound
	}
	return a.askWords(episodeKey(e.ID), precise, func() (string, func(), error) { return a.nearFile(storage, file) })
}

func (a *App) discardWords(key string) {
	a.discardLocal(a.transcriptPath(key))
	_ = os.Remove(a.Path("transcripts", "."+key))
}

// ForgetWords is for an episode that goes away, or that has another sound.
func (a *App) ForgetWords(e *model.Episode) { a.discardWords(episodeKey(e.ID)) }

func (a *App) ForgetPodcastWords(podcast uint) {
	var ids []uint
	a.DB.Model(&model.Episode{}).Where("podcast_id = ?", podcast).Pluck("id", &ids)
	for _, id := range ids {
		a.discardWords(episodeKey(id))
	}
}

// leaveWords takes the words of a recording away with it. The episodes made from it keep them.
func (a *App) leaveWords(l *model.LiveSession) {
	if t, _ := a.TranscriptOf(l.ID); t != nil {
		var es []model.Episode
		a.DB.Where("recording_id = ?", l.ID).Find(&es)
		for i := range es {
			if err := a.keepWords(episodeKey(es[i].ID), t.without(es[i].Cuts)); err != nil {
				slog.Warn("the episode loses its words", "episode", es[i].ID, "err", err)
			}
		}
	}
	a.discardWords(recordingKey(l.ID))
}

// ---------------------------------------------------------------- all in one go

// WordsWork is how the writing of all the words of a station is going.
type WordsWork struct {
	model.WordsHunt
	Done   int     `json:"done"`
	Left   int     `json:"left"`
	Long   float64 `json:"long"`   // seconds of sound that are left
	Time   float64 `json:"time"`   // and about how long they will take, once the server has written something
	Failed int     `json:"failed"` // that cannot be read
	Now    string  `json:"now"`    // what it is listening to
	State  string  `json:"state"`  // as in Listening, or paused when the server has something better to do
	Part   float64 `json:"part"`
	Error  string  `json:"error"` // what keeps it from going on: it tries again in some minutes
}

var wordsDesk struct {
	syncState
	sync.Mutex
	stop   map[uint]context.CancelFunc // by station
	now    map[uint]Spoken
	failed map[string]bool
	error  string
	pace   float64 // seconds of work for a second of sound
}

func (a *App) WordsWork(station uint) (*WordsWork, error) {
	done, left, err := a.spokenIn(station)
	if err != nil {
		return nil, err
	}
	var st model.Station
	if err := a.DB.Select("id", "words").First(&st, station).Error; err != nil {
		return nil, err
	}
	w := &WordsWork{WordsHunt: st.Words, Done: len(done), Left: len(left)}
	wordsDesk.Lock()
	defer wordsDesk.Unlock()
	for _, s := range left {
		if wordsDesk.failed[s.key] {
			w.Failed++
			continue
		}
		w.Long += s.long
	}
	w.Time = w.Long * wordsDesk.pace
	if w.Mode != "" {
		w.Error = wordsDesk.error
	}
	if s, ok := wordsDesk.now[station]; ok {
		w.Now, w.State = s.Title, "waiting"
		a.clips.mu.Lock()
		if x := a.clips.now[s.key]; x != nil {
			w.State, w.Part = x.Status, x.Progress
		}
		a.clips.mu.Unlock()
	} else if w.Mode != "" && w.Left > w.Failed {
		w.State = "paused"
	}
	return w, nil
}

// WriteWords turns the writing of all the words on or off. It returns at once.
func (a *App) WriteWords(station uint, h model.WordsHunt) error {
	if err := a.DB.Model(&model.Station{ID: station}).Select("Words").Updates(&model.Station{Words: h}).Error; err != nil {
		return err
	}
	wordsDesk.Lock()
	defer wordsDesk.Unlock()
	if h.Mode == "" {
		if stop := wordsDesk.stop[station]; stop != nil {
			stop()
		}
		return nil
	}
	wordsDesk.failed, wordsDesk.error = nil, "" // who starts it again wants them tried again
	go a.writeWords(station)
	return nil
}

func (a *App) resumeWords() {
	defer caught("words")
	var ids []uint
	a.DB.Model(&model.Station{}).Where("words->>'mode' <> ''").Order("id").Pluck("id", &ids)
	for _, id := range ids {
		go a.writeWords(id)
	}
}

// writeWords goes through what has no words yet, the newest first, while nobody is live and the processor has room.
func (a *App) writeWords(station uint) {
	defer caught("words")
	if able, _, _ := a.Hears(); !able || !wordsDesk.lock(station) {
		return
	}
	defer wordsDesk.unlock(station)
	ctx, stop := context.WithCancel(a.ctx)
	defer stop()
	wordsDesk.Lock()
	if wordsDesk.stop == nil {
		wordsDesk.stop, wordsDesk.now = map[uint]context.CancelFunc{}, map[uint]Spoken{}
	}
	wordsDesk.stop[station] = stop
	wordsDesk.Unlock()
	defer func() {
		wordsDesk.Lock()
		delete(wordsDesk.stop, station)
		delete(wordsDesk.now, station)
		wordsDesk.Unlock()
	}()
	var st model.Station
	for ctx.Err() == nil {
		if err := a.DB.Select("id", "words", "recordings_storage_id").First(&st, station).Error; err != nil || st.Words.Mode == "" {
			return
		}
		_, left, err := a.spokenIn(station)
		if err != nil {
			return
		}
		wordsDesk.Lock()
		i := slices.IndexFunc(left, func(s Spoken) bool {
			return !wordsDesk.failed[s.key] && !(s.Kind == "recording" && a.waits(s.ID, "recording"))
		})
		wordsDesk.Unlock()
		if i < 0 {
			break
		}
		if a.spare() && a.clips.turn.TryLock() {
			ok := a.writeOne(ctx, &st, left[i])
			a.clips.turn.Unlock()
			if !ok {
				return
			}
			continue
		}
		waitFor(ctx, 10*time.Second)
	}
	if ctx.Err() == nil && st.Words.Mode == DoublesOnce {
		a.DB.Model(&model.Station{}).Where("id = ? AND words->>'mode' = ?", station, DoublesOnce).Update("words", gorm.Expr(`words || '{"mode": ""}'`))
	}
}

func waitFor(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// writeOne holds the turn. When somebody asks for something it leaves it to them, and begins again later. It says whether it makes
// sense to go on with the others.
func (a *App) writeOne(ctx context.Context, st *model.Station, s Spoken) bool {
	set, end := a.hearing(s.key)
	if set == nil { // somebody has just asked for it
		waitFor(ctx, 2*time.Second)
		return true
	}
	wordsDesk.Lock()
	wordsDesk.now[st.ID] = s
	wordsDesk.Unlock()
	ctx, stop := context.WithTimeout(ctx, 24*time.Hour)
	defer stop()
	go func() {
		for waitFor(ctx, time.Second); ctx.Err() == nil; waitFor(ctx, time.Second) {
			if a.clips.asked.Load() > 0 {
				stop()
			}
		}
	}()
	start := time.Now()
	err := a.listen(ctx, s.key, st.Words.Precise, func() (string, func(), error) {
		if s.Kind == "recording" {
			return a.nearFile(st.RecordingsStorageID, s.file)
		}
		var e model.Episode
		if err := a.DB.Preload("Podcast").First(&e, s.ID).Error; err != nil {
			return "", nil, err
		}
		storage, file, _, ok := a.EpisodeFile(e.Podcast, &e)
		if !ok {
			return "", nil, errNoSound
		}
		return a.nearFile(storage, file)
	}, set, func() bool { return a.spare() || a.clips.wanted(s.key) })
	if err != nil && ctx.Err() != nil { // what was stopped did not go wrong
		err = ctx.Err()
	}
	end(err)
	wordsDesk.Lock()
	defer wordsDesk.Unlock()
	delete(wordsDesk.now, st.ID)
	switch {
	case err == nil:
		wordsDesk.error = ""
		if s.long > 0 {
			wordsDesk.pace = time.Since(start).Seconds() / s.long
		}
	case errors.Is(err, errNoEars):
		wordsDesk.error = i18n.Pack(err)
		return false
	case err != nil && !errors.Is(err, context.Canceled):
		if wordsDesk.failed == nil {
			wordsDesk.failed = map[string]bool{}
		}
		wordsDesk.failed[s.key] = true
	}
	return true
}
