// Package find looks for music outside: it searches YouTube Music, reads what is in a Spotify link, and tells which of the
// songs found is the one that was wanted.
package find

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Song is a track somewhere outside.
type Song struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Artists  []string `json:"artists"`
	Album    string   `json:"album"`
	Seconds  float64  `json:"seconds"` // 0 when it is not known
	Cover    string   `json:"cover"`
	Explicit bool     `json:"explicit"`
	Kind     string   `json:"kind,omitempty"`    // of the file, when it is known before taking it: FLAC, MP3
	Kbps     int      `json:"kbps,omitempty"`    // and its bitrate
	License  string   `json:"license,omitempty"` // the page that tells what may be done with it
}

// List is what a link holds: a playlist, an album or a track alone.
type List struct {
	Kind  string `json:"kind"` // playlist, album, track
	Name  string `json:"name"`
	Cover string `json:"cover"`
	Songs []Song `json:"songs"`
	Cut   bool   `json:"cut"` // the page shows only the first ones
}

// ErrChanged means that the answer no longer looks as it used to: whoever is outside changed it.
var ErrChanged = errors.New("the answer has a shape that is not known")

// ErrLink means that the address does not lead to a list of songs.
var ErrLink = errors.New("this is not the link of a song, an album or a playlist")

var (
	ErrGone    = errors.New("this song cannot be taken from there")
	ErrLarge   = errors.New("this file is too large")
	ErrRefused = errors.New("this address is not served") // it takes this computer for a program that collects everything
	ErrSlow    = errors.New("too many questions in a row")

	errForbidden = errors.New("403 Forbidden")
)

const answerMax = 8 << 20

var client = &http.Client{Timeout: 20 * time.Second}

func read(ctx context.Context, client *http.Client, method, url string, body io.Reader, head map[string]string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	for k, v := range head {
		r.Header.Set(k, v)
	}
	res, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return nil, errForbidden
	case http.StatusTooManyRequests:
		return nil, ErrSlow
	default:
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, answerMax))
}

// ---------------------------------------------------------------- which one it is

// Best tells which of the songs found is the wanted one, and how sure it is, from 0 to 1. -1: none looks like it.
func Best(want Song, found []Song) (best int, sure float64) {
	best = -1
	for i, s := range found {
		if x := Alike(want, s); x > sure {
			best, sure = i, x
		}
	}
	return best, sure
}

// Enough is how sure Best must be to go on without asking anybody.
const Enough = 0.75

// Alike compares the words of the title, the artists and the length. A cover, a live or a sped-up version has the same
// title: the artist and the length tell them apart.
func Alike(a, b Song) float64 {
	title := shared(words(Plain(a.Title)), words(Plain(b.Title)))
	who := 0.0
	for _, x := range a.Artists {
		for _, y := range b.Artists {
			who = max(who, shared(words(x), words(y)))
		}
	}
	long := 0.6 // nobody says how long it is
	if a.Seconds > 0 && b.Seconds > 0 {
		long = max(0, 1-math.Max(0, math.Abs(a.Seconds-b.Seconds)-2)/18)
	}
	x := title * (0.4 + 0.35*who + 0.25*long)
	for _, v := range versions { // one of them is another version
		if slices.Contains(words(a.Title), v) != slices.Contains(words(b.Title), v) {
			x *= 0.7
		}
	}
	return x
}

var versions = []string{"live", "remix", "karaoke", "instrumental", "acoustic", "slowed", "sped", "nightcore", "cover", "demo", "8d"}

var tail = regexp.MustCompile(`(?i) (\(|\[|- |feat\.? |ft\. ).*$`)

// Plain is a title without what comes after it: "(feat. somebody)", "- Remastered 2011", "[Official Video]".
func Plain(title string) string {
	if i := tail.FindStringIndex(title); i != nil && i[0] > 0 {
		title = title[:i[0]]
	}
	return strings.TrimSpace(title)
}

// words are the words of a text, without accents and signs.
func words(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r) || r == '\'' || r == '’':
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

// shared tells how many words two texts have in common, from 0 to 1.
func shared(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	rest, both := slices.Clone(b), 0
	for _, x := range a {
		if i := slices.Index(rest, x); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
			both++
		}
	}
	return 2 * float64(both) / float64(len(a)+len(b))
}

// ---------------------------------------------------------------- answers

// node is a piece of an answer. It never fails: what is not there is empty.
type node struct{ v any }

func parse(b []byte) (node, error) {
	var v any
	err := json.Unmarshal(b, &v)
	return node{v}, err
}

func (n node) at(path ...string) node {
	for _, k := range path {
		m, _ := n.v.(map[string]any)
		n = node{m[k]}
	}
	return n
}

func (n node) list() (out []node) {
	l, _ := n.v.([]any)
	for _, x := range l {
		out = append(out, node{x})
	}
	return out
}

func (n node) text() string { s, _ := n.v.(string); return s }
func (n node) num() float64 { f, _ := n.v.(float64); return f }
func (n node) yes() bool    { b, _ := n.v.(bool); return b }

// all finds every piece with that name, however deep it is.
func (n node) all(name string) (out []node) {
	switch x := n.v.(type) {
	case []any:
		for _, v := range x {
			out = append(out, node{v}.all(name)...)
		}
	case map[string]any:
		if v, ok := x[name]; ok {
			return []node{{v}}
		}
		for _, v := range x {
			out = append(out, node{v}.all(name)...)
		}
	}
	return out
}
