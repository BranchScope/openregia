package core

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"log/slog"
	"math/rand"
	"os"
	"path"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
	"unicode"

	"github.com/mileusna/useragent"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func newRand() *rand.Rand            { return rand.New(rand.NewSource(time.Now().UnixNano())) }
func modelExpr(s string) clause.Expr { return gorm.Expr(s) }
func Ptr[T any](v T) *T              { return &v }

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return
}

// SongID identifies a track by artist and title. It keeps letters and digits of every
// alphabet: dropping non-Latin characters would make different tracks look the same.
func SongID(artist, title string) string {
	n := func(s string) string {
		s = strings.ToLower(norm.NFKC.String(s))
		return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }), " ")
	}
	a, t := n(artist), n(title)
	if a == "" && t == "" { // titles made only of symbols: the text is used as it is
		a, t = strings.TrimSpace(artist), strings.TrimSpace(title)
	}
	h := md5.Sum([]byte(a + "\x00" + t))
	return hex.EncodeToString(h[:])
}

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

// Slug creates a short name suitable for addresses: "Radio Però!" becomes "radio-pero".
func Slug(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	out = strings.Trim(unsafe.ReplaceAllString(strings.ToLower(out), "-"), "-")
	return strings.TrimRight(out[:min(len(out), 100)], "-") // it is the name of folders too, and a disk refuses long ones
}

func SafeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(s))
	s = strings.Trim(s, ". ")
	if s == "" {
		return "untitled"
	}
	if len(s) > 200 {
		ext := path.Ext(s)
		s = strings.ToValidUTF8(s[:200-len(ext)], "") + ext
	}
	return s
}

type UA struct{ Client, OS, Device string }

var radioApps = []string{"VLC", "Winamp", "foobar2000", "iTunes", "AppleCoreMedia", "TuneIn", "RadioDroid", "ExoPlayer", "Lavf", "mpv", "MPlayer", "Kodi", "AIMP", "Clementine", "Audacious",
	"BASS", "GStreamer", "NSPlayer", "Squeezebox", "stagefright", "VSaudio", "curl", "Wget"}

// rooms are the speakers and the televisions that say who they are. Many also call themselves a browser.
var rooms = []struct{ says, client, device string }{{"crkey", "Chromecast", "tv"}, {"google-cast", "Chromecast", "tv"}, {"(apple tv", "Apple TV", "tv"}, {"appletv", "Apple TV", "tv"}, {"homepod", "HomePod", "speaker"},
	{"audioaccessory", "HomePod", "speaker"}, {"alexa", "Alexa", "speaker"}, {"sonos", "Sonos", "speaker"}, {"roku", "Roku", "tv"}}

func ParseUA(s string) UA {
	u := UA{Device: "other"}
	if s == "" {
		return u
	}
	if x, ok := strings.CutPrefix(s, shopSign); ok {
		_, name, _ := strings.Cut(x, " ")
		return UA{Client: Clip(name, 60), Device: "shop"}
	}
	p := useragent.Parse(s)
	if p.OS != "" {
		u.OS = p.OS
	}
	switch {
	case p.Bot:
		u.Device = "bot"
	case p.Mobile || p.Tablet:
		u.Device = "mobile"
	case p.Desktop:
		u.Device = "desktop"
	}
	if p.Name != "" {
		u.Client = p.Name
	}
	low := strings.ToLower(s)
	for _, r := range rooms {
		if p.Bot { // one of them was called Alexa too
			break
		}
		if strings.Contains(low, r.says) {
			u.Client, u.Device = r.client, r.device
			if strings.Contains(low, "speaker") {
				u.Device = "speaker"
			}
			return u
		}
	}
	for _, a := range radioApps {
		if strings.Contains(low, strings.ToLower(a)) && !strings.Contains(s, "Mozilla/") {
			u.Client = a
			return u
		}
	}
	u.Client = Clip(u.Client, 60)
	return u
}

// Tail reads the last lines of a log file.
func Tail(p string, max int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	off := fi.Size() - max
	if off < 0 {
		off = 0
	}
	b := make([]byte, fi.Size()-off)
	n, _ := f.ReadAt(b, off)
	b = b[:n]
	if off > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return strings.ToValidUTF8(string(b), "?")
}

// caught goes after defer in a job that lives on its own: if it breaks, it ends there and the station goes on.
func caught(where string) {
	if r := recover(); r != nil {
		slog.Error("internal error", "where", where, "err", r, "stack", string(debug.Stack()))
	}
}
