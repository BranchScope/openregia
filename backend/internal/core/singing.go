package core

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Where the singing starts: whoever talks over the beginning of a track has to stop there. What people put on the waveform wins,
// then the lyrics, when they have their times, then what was heard in the sound.

// Singing is what is known of a track. At is in seconds from the beginning of the file: none when nobody sings, or when From is
// empty and nobody knows.
type Singing struct {
	At   *float64 `json:"at"`
	From string   `json:"from"` // hand, lyrics, sound
}

func sung(at float64, from string) Singing {
	if at < 0 {
		return Singing{From: from}
	}
	return Singing{At: &at, From: from}
}

func (a *App) SingingOf(m *model.Media) Singing {
	return a.SingingOfAll([]model.Media{*m})[0]
}

// SingingOfAll does the same for many tracks, with the same two questions to the database.
func (a *App) SingingOfAll(ms []model.Media) []Singing {
	out := make([]Singing, len(ms))
	ids := make([]uint, len(ms))
	for i := range ms {
		ids[i] = ms[i].ID
	}
	var heard []model.MediaSinging
	a.DB.Where("media_id IN ?", ids).Find(&heard)
	found := a.foundLyrics(ms)
	for i := range ms {
		m := &ms[i]
		if m.Vocals != nil {
			out[i] = sung(*m.Vocals, "hand")
		} else if at, ok := firstLine(m, found[m.ID]); ok {
			out[i] = sung(at, "lyrics")
		} else if k := slices.IndexFunc(heard, func(h model.MediaSinging) bool { return h.MediaID == m.ID }); k >= 0 {
			out[i] = sung(heard[k].At, "sound")
		}
	}
	return out
}

// foundLyrics are those that the archive of the lyrics had for these tracks.
func (a *App) foundLyrics(ms []model.Media) map[uint]string {
	ids, song := make([]uint, len(ms)), map[uint]string{}
	for i := range ms {
		ids[i], song[ms[i].ID] = ms[i].ID, ms[i].SongID
	}
	var l []model.TrackLyrics
	a.DB.Where("media_id IN ? AND text <> ''", ids).Find(&l)
	out := map[uint]string{}
	for _, x := range l {
		if song[x.MediaID] == x.SongID {
			out[x.MediaID] = x.Text
		}
	}
	return out
}

// credits are the lines that some lyrics begin with, and that nobody sings.
var credits = regexp.MustCompile(`(?i)^\W*(lyrics?|lyricist|words|music|written|composed?r?|composer|arrang\w+|producer|produced|vocals?|artist|title|album|testo|musica|autore|letra|paroles|作词|作曲|编曲|作詞|編曲)\b?[^a-z]*(:|by\b|di\b|：)|^\W*(instrumental|intro|strumentale)\W*$`)

// firstLine finds the first words of some lyrics that are sung.
func firstLine(m *model.Media, found string) (float64, bool) {
	l := video.ParseLRC(m.Lyrics)
	if l == nil {
		l = video.ParseLRC(found)
	}
	title, artist := strings.ToLower(m.Title), strings.ToLower(m.Artist)
	for _, x := range l {
		said := strings.ToLower(x.Text)
		named := x.At < 1 && (artist != "" && strings.Contains(said, artist) || said == title) // some begin with the name of the song
		if strings.ContainsFunc(x.Text, unicode.IsLetter) && !credits.MatchString(x.Text) && !named {
			return x.At, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------- listening

var listening syncState

// SingHunt is how the search is going, and how often it was right where somebody else knows the answer.
type SingHunt struct {
	Mode    string `json:"mode"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Checked int    `json:"checked"` // tracks with lyrics that have their times, or with a point put by hand
	Right   int    `json:"right"`   // of those, within a second
}

// singable are the tracks that are long enough to have a beginning somebody talks over: not the jingles.
const singable = huntable + " AND length >= 30"

const notSung = " AND NOT EXISTS (SELECT 1 FROM media_singings s WHERE s.media_id = media.id)"

func (a *App) SingHuntOf(storage uint) SingHunt {
	var l model.StorageLocation
	a.DB.Select("id", "singing").First(&l, storage)
	h := SingHunt{Mode: l.Singing}
	a.DB.Model(&model.Media{}).Where(singable, storage).Count(&h.Total)
	var left int64
	a.DB.Model(&model.Media{}).Where(singable+notSung, storage).Count(&left)
	h.Done = h.Total - left
	if h.Done == 0 {
		return h
	}
	var ms []model.Media
	a.DB.Select("id", "song_id", "title", "artist", "lyrics", "vocals").Where(singable, storage).
		Where("id IN (SELECT media_id FROM media_singings) AND (vocals IS NOT NULL OR lyrics LIKE '%[0%' OR id IN (SELECT media_id FROM track_lyrics WHERE text <> ''))").
		Order("id DESC").Limit(1000).Find(&ms)
	if len(ms) == 0 {
		return h
	}
	ids := make([]uint, len(ms))
	for i := range ms {
		ids[i] = ms[i].ID
	}
	var heard []model.MediaSinging
	a.DB.Where("media_id IN ?", ids).Find(&heard)
	at := map[uint]float64{}
	for _, x := range heard {
		at[x.MediaID] = x.At
	}
	for i, s := range a.SingingOfAll(ms) {
		if s.From == "hand" || s.From == "lyrics" {
			h.Checked++
			if x := at[ms[i].ID]; s.At == nil && x < 0 || s.At != nil && x >= 0 && max(x-*s.At, *s.At-x) <= 1 {
				h.Right++
			}
		}
	}
	return h
}

// LookForSinging turns the search on or off. It returns at once.
func (a *App) LookForSinging(storage uint, mode string) error {
	if err := a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Update("singing", mode).Error; err != nil || mode == "" {
		return err
	}
	go a.findSinging(storage)
	return nil
}

func (a *App) resumeSinging() {
	defer caught("singing")
	var ids []uint
	a.DB.Model(&model.StorageLocation{}).Where("singing <> ''").Order("id").Pluck("id", &ids)
	for _, id := range ids {
		a.findSinging(id)
	}
}

func (a *App) findSinging(storage uint) {
	defer caught("singing")
	if !listening.lock(storage) {
		return
	}
	defer listening.unlock(storage)
	mode := ""
	for last := uint(0); ; {
		mode = ""
		a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Pluck("singing", &mode)
		if mode == "" || a.ctx.Err() != nil {
			return
		}
		var m model.Media
		err := a.DB.Omit("lyrics").Where(singable+notSung, storage).Where("id > ?", last).Order("id").First(&m).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			break
		}
		if err != nil {
			return
		}
		last = m.ID
		for range 15 { // what is on air comes first: when the processor is busy, a track every half a minute
			if a.room() || a.ctx.Err() != nil {
				break
			}
			time.Sleep(2 * time.Second)
		}
		start := time.Now()
		if err := a.Listen(a.ctx, &m); err != nil { // the storage does not answer: it is for another time
			slog.Warn("where the singing starts", "file", m.Path, "err", err)
			return
		}
		time.Sleep(min(time.Since(start)/2, 5*time.Second)) // who waits to measure something else goes in between
	}
	if mode == DoublesOnce {
		a.DB.Model(&model.StorageLocation{}).Where("id = ? AND singing = ?", storage, DoublesOnce).Update("singing", "")
	}
}

// Listen looks for the first words in the sound of a track. In one that cannot be read nobody is heard, until it changes.
func (a *App) Listen(ctx context.Context, m *model.Media) error {
	a.measuring.Lock() // one at a time in the whole server, together with the tempo
	defer a.measuring.Unlock()
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return err
	}
	p, err := d.Local(m.Path)
	if err != nil {
		if _, e := d.Stat(m.Path); errors.Is(e, fs.ErrNotExist) { // the next scan of the library finds out
			return nil
		}
		return err
	}
	at, err := audio.Singing(a.aside(ctx), p)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.Info("nobody heard singing", "file", m.Path, "why", err)
		at = -1
	}
	return a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&model.MediaSinging{MediaID: m.ID, At: at}).Error
}

// ---------------------------------------------------------------- talking until then

const (
	singBreath = 0.4 // seconds between the last word and the first one that is sung
	firstWord  = 0.8 // of the voice, that is heard alone
	longTalk   = 25
)

// runUp is how long a voice can stay over the beginning of a track before somebody sings.
func runUp(at, in float64) float64 { return max(0, min(at-in-singBreath, longTalk)) }

// talkUp makes the last word of a voice come just before somebody sings in the next track. It says no when nobody knows where that
// is, or when they sing at once. said is when the voice has finished, inside its file.
func (e *Engine) talkUp(voice *model.Media, said float64, next uint) bool {
	var m model.Media
	if e.app.DB.First(&m, next).Error != nil {
		return false
	}
	in, _ := cues(&m, e.st.Load().Broadcast)
	s := e.app.SingingOf(&m)
	if s.At == nil {
		return false
	}
	at := min(max(said-runUp(*s.At, in), firstWord), said-0.05) // never with the join that every jingle has: it would cover who sings at once
	voice.CueOut, voice.StartNext, voice.Path = &said, &at, VoiceDir+"/"
	return true
}

// Cues is where a track starts and ends on air.
func Cues(m *model.Media, b model.BroadcastConfig) (in, out float64) { return cues(m, b) }

const withTimes = `(media.lyrics LIKE '%[0%' OR EXISTS (SELECT 1 FROM track_lyrics l WHERE l.media_id = media.id AND l.song_id = media.song_id AND l.text <> ''))`

// TracksBySinging lists the tracks by who said where the singing starts: hand, lyrics, heard, and nobody when nobody was heard.
func (a *App) TracksBySinging(storage uint, kind string, offset, limit int) ([]model.Media, int64, error) {
	q := a.DB.Model(&model.Media{}).Where(singable, storage)
	switch kind {
	case "hand":
		q = q.Where("vocals IS NOT NULL")
	case "lyrics":
		q = q.Where("vocals IS NULL AND " + withTimes)
	default:
		q = q.Where("vocals IS NULL AND NOT "+withTimes+" AND EXISTS (SELECT 1 FROM media_singings s WHERE s.media_id = media.id AND (s.at < 0) = ?)", kind == "nobody")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	ms := []model.Media{}
	err := q.Order("artist, title, id").Offset(offset).Limit(limit).Find(&ms).Error
	return ms, total, err
}
