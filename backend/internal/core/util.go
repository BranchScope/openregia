package core

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"math/rand"
	"net"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mileusna/useragent"
	"github.com/oschwald/maxminddb-golang"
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
	return strings.Trim(unsafe.ReplaceAllString(strings.ToLower(out), "-"), "-")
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

var radioApps = []string{"VLC", "Winamp", "foobar2000", "iTunes", "AppleCoreMedia", "Sonos", "TuneIn", "RadioDroid", "ExoPlayer", "Lavf", "mpv", "MPlayer", "Kodi", "AIMP", "Clementine", "Audacious",
	"BASS", "GStreamer", "NSPlayer", "Alexa", "Google-Cast", "CrKey", "Roku", "Squeezebox", "stagefright", "VSaudio", "curl", "Wget"}

func ParseUA(s string) UA {
	u := UA{Device: "other"}
	if s == "" {
		return u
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
	for _, a := range radioApps {
		if strings.Contains(strings.ToLower(s), strings.ToLower(a)) && !strings.Contains(s, "Mozilla/") {
			u.Client = a
			return u
		}
	}
	if len(u.Client) > 60 {
		u.Client = u.Client[:60]
	}
	return u
}

// ---------------------------------------------------------------- geolocation

type GeoInfo struct {
	Country, Region, City string
	Lat, Lon              float64
}

// Geo reads an MMDB database (DB-IP Lite or GeoLite2) saved locally: listeners' addresses
// are never sent to external services.
type Geo struct {
	mu   sync.RWMutex
	path string
	db   *maxminddb.Reader
}

func NewGeo(dir string) *Geo {
	g := &Geo{path: path.Join(dir, "city.mmdb")}
	_ = g.Load()
	return g
}

func (g *Geo) Load() error {
	db, err := maxminddb.Open(g.path) // the file stays on disk: reading all of it would take 120 MB of memory, or twice that
	if err != nil {
		return err
	}
	g.set(db)
	return nil
}

func (g *Geo) set(db *maxminddb.Reader) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.db != nil {
		_ = g.db.Close()
	}
	g.db = db
}

func (g *Geo) Info() map[string]any {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.db == nil {
		return map[string]any{"installed": false}
	}
	return map[string]any{"installed": true, "type": g.db.Metadata.DatabaseType, "built_at": time.Unix(int64(g.db.Metadata.BuildEpoch), 0)}
}

func (g *Geo) Lookup(ip string) (out GeoInfo) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	a := net.ParseIP(ip)
	if g.db == nil || a == nil {
		return
	}
	var r struct {
		Country struct {
			ISO string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
		Subdivisions []struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"subdivisions"`
		City struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"city"`
		Location struct {
			Lat float64 `maxminddb:"latitude"`
			Lon float64 `maxminddb:"longitude"`
		} `maxminddb:"location"`
	}
	if g.db.Lookup(a, &r) != nil {
		return
	}
	out.Country, out.Lat, out.Lon, out.City = r.Country.ISO, r.Location.Lat, r.Location.Lon, r.City.Names["en"]
	if len(r.Subdivisions) > 0 {
		out.Region = r.Subdivisions[0].Names["en"]
	}
	return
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
