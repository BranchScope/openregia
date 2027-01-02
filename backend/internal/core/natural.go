package core

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The natural voices are ten people who all speak every language, and share the same files (Supertonic 3, by Supertone:
// bots/natural.py). They understand *words to stress* and [en: words of another language].
//
// The key of a voice says everything: st3-it-F1 is the first woman in Italian, st3-it-F1-lively the same one in high spirits, and
// st3-it-F1-lively-care the same again when she takes her time (bots/care.py).

//go:embed natural.json
var naturalFile []byte

type naturalPiece struct {
	Path string
	Size int64
	Sum  string
}

var naturalFiles = sync.OnceValue(func() (f struct {
	Sources []string
	Files   []naturalPiece
	size    int64
}) {
	_ = json.Unmarshal(naturalFile, &f)
	for _, p := range f.Files {
		f.size += p.Size
	}
	return
})

const naturalLicense = "OpenRAIL-M"

// NaturalLangs are the languages of OpenRegia that these voices speak: in the others they would say the time in English.
var NaturalLangs = []string{"de", "en", "es", "fr", "it", "ja", "nl", "pl", "pt", "ro", "ru", "tr", "uk"}

var naturalKey = regexp.MustCompile(`^st3-([a-z]{2})-([FM][1-5])(?:-(calm|lively))?(?:-care)?$`)

func naturalVoice(key string) (lang, name, tone string, ok bool) {
	m := naturalKey.FindStringSubmatch(key)
	if m == nil || !slices.Contains(NaturalLangs, m[1]) {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// withCare tells whether a voice reads every sentence a few times and keeps the best one.
func withCare(key string) bool {
	return strings.HasPrefix(key, "st3-") && strings.HasSuffix(key, "-care")
}

// Natural is what the control panel has to know about them.
type Natural struct {
	Langs    []string `json:"langs"`
	Size     int64    `json:"size"`
	License  string   `json:"license"`
	Ready    bool     `json:"ready"`
	Progress *float64 `json:"progress"` // from 0 to 1, while they are being downloaded
	Fits     bool     `json:"fits"`     // the server has the memory for them
}

type naturals struct {
	mu   sync.Mutex
	done chan struct{} // closed when the download ends
	err  error
	got  atomic.Int64
}

func (a *App) naturalPath(p naturalPiece) string { return a.Path("voices", "st3", path.Base(p.Path)) }

func (a *App) naturalReady() bool {
	for _, p := range naturalFiles().Files {
		if st, err := os.Stat(a.naturalPath(p)); err != nil || st.Size() != p.Size {
			return false
		}
	}
	return true
}

func (a *App) NaturalVoices() Natural {
	f, n := naturalFiles(), &a.speech.natural
	out := Natural{Langs: NaturalLangs, Size: f.size, License: naturalLicense, Ready: a.naturalReady(), Fits: totalMemory() == 0 || totalMemory() > 2500<<20}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.done != nil && !out.Ready {
		p := float64(n.got.Load()) / float64(f.size)
		out.Progress = &p
	}
	return out
}

// prepareNatural downloads them, unless they are here. The download goes on also when nobody waits for it any more.
func (a *App) prepareNatural(ctx context.Context) error {
	if a.naturalReady() {
		return nil
	}
	n := &a.speech.natural
	n.mu.Lock()
	if n.done == nil {
		n.done, n.err = make(chan struct{}), nil
		n.got.Store(0)
		go func() {
			defer caught("natural")
			err := a.downloadNatural()
			if err != nil {
				slog.Warn("the natural voices", "err", err)
			}
			n.mu.Lock()
			defer n.mu.Unlock()
			n.err = err
			close(n.done)
			n.done = nil
		}()
	}
	done := n.done
	n.mu.Unlock()
	select {
	case <-done:
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.err != nil {
			return i18n.Err("the_voice_could_not_be_downloaded", "error", n.err.Error())
		}
		return nil
	case <-ctx.Done():
		return i18n.Err("the_voices_are_still_arriving", "percent", n.got.Load()*100/naturalFiles().size)
	}
}

func (a *App) downloadNatural() error {
	f, n := naturalFiles(), &a.speech.natural
	before := int64(0)
	for _, p := range f.Files {
		to := a.naturalPath(p)
		if st, err := os.Stat(to); err != nil || st.Size() != p.Size {
			var wrong []error
			for _, src := range f.Sources { // the second is there for the day when the first is not
				ctx, cancel := context.WithTimeout(a.ctx, time.Hour)
				err := download(ctx, src+p.Path, to, sha256.New(), p.Sum, p.Size+1, func(got int64) { n.got.Store(before + got) })
				cancel()
				if err == nil {
					wrong = nil
					break
				}
				wrong = append(wrong, err)
			}
			if err := errors.Join(wrong...); err != nil {
				return err
			}
		}
		before += p.Size
		n.got.Store(before)
	}
	return nil
}

// naturalFilePath is where one of their files is, by its name.
func (a *App) naturalFilePath(name string) (string, bool) {
	for _, p := range naturalFiles().Files {
		if path.Base(p.Path) == name {
			return a.naturalPath(p), true
		}
	}
	return "", false
}

// ---------------------------------------------------------------- how a text is written for them

var (
	otherWords  = regexp.MustCompile(`\[([a-z]{2}): ?([^\[\]]{1,120})\]`)
	stressWords = regexp.MustCompile(`\*(\S(?:[^*\n]{0,80}\S)?)\*`)
)

// Plain is a text without the marks for the voice: the way it is shown, and read by the voices that do not know them.
func Plain(s string) string {
	return stressWords.ReplaceAllString(otherWords.ReplaceAllString(s, "$2"), "$1")
}

// named writes the title of a track or the name of an artist so that a voice reads it in its own language, and stresses it if asked.
func named(voice, s string, stress bool) string {
	lang, _, tone, ok := naturalVoice(voice)
	if !ok {
		return s
	}
	s = strings.TrimSpace(strings.NewReplacer("*", " ", "[", "(", "]", ")").Replace(s))
	if s == "" {
		return s
	}
	short := len([]rune(s)) <= 80
	if l := tongue(s, lang); l != lang && slices.Contains(NaturalLangs, l) && short {
		s = "[" + l + ": " + s + "]"
	}
	if stress && tone != "calm" && short {
		s = "*" + s + "*"
	}
	return s
}

// Pronounce writes some words the way the station wants them to be said.
func Pronounce(text string, l []model.Pronunciation) string {
	for _, p := range l {
		if p.Word == "" || p.Say == "" {
			continue
		}
		word := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(p.Word) + `($|[^\pL\pN])`)
		say := strings.ReplaceAll(p.Say, "$", "$$")
		put := func(s string) string {
			return word.ReplaceAllString(word.ReplaceAllString(s, "${1}"+say+"${2}"), "${1}"+say+"${2}")
		}
		if word.MatchString(p.Say) { // "Rai" said as "Rai Uno": once is enough
			put = func(s string) string { return word.ReplaceAllString(s, "${1}"+say+"${2}") }
		}
		out, at := "", 0
		for _, m := range otherWords.FindAllStringSubmatchIndex(text, -1) {
			out += put(text[at:m[0]])
			switch in := text[m[4]:m[5]]; {
			case strings.EqualFold(in, p.Word):
				out += p.Say
			case Plain(p.Say) == p.Say:
				out += text[m[0]:m[4]] + put(in) + "]"
			default: // marks do not fit inside other marks
				out += text[m[0]:m[1]]
			}
			at = m[1]
		}
		text = strings.ReplaceAll(out+put(text[at:]), "**", "*")
	}
	return text
}

// CheckPronunciations puts the list of a station in order.
func CheckPronunciations(l []model.Pronunciation) []model.Pronunciation {
	out := []model.Pronunciation{}
	for _, p := range l {
		p.Word, p.Say = strings.TrimSpace(short(OneLine(p.Word), 60)), strings.TrimSpace(short(OneLine(p.Say), 120))
		if p.Word != "" && p.Say != "" && len(out) < 200 {
			out = append(out, p)
		}
	}
	return out
}

// speak reads a text aloud with the pronunciations of the station.
func (e *Engine) speak(ctx context.Context, voice, text string, speed float64) (string, error) {
	return e.app.Speak(ctx, voice, Pronounce(text, e.st.Load().Pronunciations), speed)
}

// Synthetic tells whether listeners may hear a natural voice: its license wants them to know that it is not a person.
func (e *Engine) Synthetic() bool {
	st := e.st.Load()
	natural := func(key string) bool { _, _, _, ok := naturalVoice(key); return ok }
	return st.Host.Enabled && natural(st.Host.Voice) || st.Chart.Enabled && st.Chart.Air && natural(st.Chart.Voice) ||
		e.app.DB.Select("id").Where("station_id = ? AND is_enabled AND voice LIKE 'st3-%'", e.id).Limit(1).Find(&model.Announcement{}).RowsAffected == 1 || e.readsAloud()
}

// voiceSoon tells whether a natural voice is about to speak: it needs a couple of seconds to get ready.
func (e *Engine) voiceSoon() bool {
	st := e.st.Load()
	_, _, _, host := naturalVoice(st.Host.Voice)
	var n int64
	e.app.DB.Model(&model.QueueItem{}).Joins("LEFT JOIN announcements a ON a.id = queue_items.announce_id").
		Where("queue_items.station_id = ? AND NOT queue_items.sent AND queue_items.play_at < ?", e.id, time.Now().Add(6*time.Minute)).
		Where("a.voice LIKE 'st3-%' OR queue_items.says->>'voice' LIKE 'st3-%' OR (queue_items.host AND ?)", host).Limit(1).Count(&n)
	return n > 0
}

// totalMemory is how much memory the computer has. 0: unknown.
var totalMemory = sync.OnceValue(func() int64 {
	var i syscall.Sysinfo_t
	if syscall.Sysinfo(&i) != nil {
		return 0
	}
	return int64(i.Totalram) * int64(i.Unit)
})
