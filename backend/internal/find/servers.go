package find

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Source is a place where songs can be searched and taken from.
type Source interface {
	// Search gives some songs, and the word that asks for those that follow. The first ones have no word, and after the
	// last ones there is none.
	Search(ctx context.Context, query, page string) (songs []Song, next string, err error)
	// Fetch saves the file of a song in a folder, as it is, and tells where.
	Fetch(ctx context.Context, id, dir string) (string, error)
}

const (
	shown   = 20
	FileMax = 300 << 20 // the largest file that is taken
	deepest = 1000      // nobody looks further than this
)

// from is the word of who counts the songs: how many were seen already.
func from(page string) int {
	n, _ := strconv.Atoi(page)
	return min(max(n, 0), deepest)
}

// after is the word for the songs that follow, when this many came.
func after(page string, came int) string {
	if n := from(page) + shown; came >= shown && n < deepest {
		return strconv.Itoa(n)
	}
	return ""
}

// ---------------------------------------------------------------- servers with the OpenSubsonic interface

// Subsonic is somebody's own music server: Navidrome, Gonic, Airsonic, Nextcloud Music and the like.
type Subsonic struct {
	Client                  *http.Client
	Address, User, Password string
}

func (s Subsonic) ask(what string, q url.Values) string {
	salt := rand.Text()[:12]
	sum := md5.Sum([]byte(s.Password + salt)) // the way that interface wants it: the password never travels
	q.Set("u", s.User)
	q.Set("t", hex.EncodeToString(sum[:]))
	q.Set("s", salt)
	q.Set("v", "1.16.1")
	q.Set("c", "OpenRegia")
	q.Set("f", "json")
	return strings.TrimRight(s.Address, "/") + "/rest/" + what + ".view?" + q.Encode()
}

func (s Subsonic) answer(ctx context.Context, what string, q url.Values) (node, error) {
	b, err := read(ctx, s.Client, "GET", s.ask(what, q), nil, nil)
	if err != nil {
		return node{}, plain(err)
	}
	n, err := parse(b)
	if n = n.at("subsonic-response"); err != nil || n.v == nil {
		return node{}, ErrChanged
	}
	if n.at("status").text() != "ok" {
		return node{}, errors.New(n.at("error", "message").text())
	}
	return n, nil
}

// Hello tries the address, the name and the password.
func (s Subsonic) Hello(ctx context.Context) error {
	_, err := s.answer(ctx, "ping", url.Values{})
	return err
}

func (s Subsonic) Search(ctx context.Context, query, page string) ([]Song, string, error) {
	n, err := s.answer(ctx, "search3", url.Values{"query": {query}, "songCount": {strconv.Itoa(shown)}, "songOffset": {strconv.Itoa(from(page))}, "albumCount": {"0"}, "artistCount": {"0"}})
	if err != nil {
		return nil, "", err
	}
	out := []Song{}
	for _, x := range n.at("searchResult3", "song").list() {
		o := Song{ID: x.at("id").text(), Title: x.at("title").text(), Album: x.at("album").text(), Seconds: x.at("duration").num(), Kind: strings.ToUpper(x.at("suffix").text()), Kbps: int(x.at("bitRate").num())}
		for _, a := range x.at("artists").list() {
			o.Artists = append(o.Artists, a.at("name").text())
		}
		if a := x.at("artist").text(); len(o.Artists) == 0 && a != "" {
			o.Artists = []string{a}
		}
		out = append(out, o)
	}
	return out, after(page, len(out)), nil
}

func (s Subsonic) Fetch(ctx context.Context, id, dir string) (string, error) {
	to, err := save(ctx, s.Client, s.ask("download", url.Values{"id": {id}}), dir)
	return to, plain(err)
}

// ---------------------------------------------------------------- Jamendo

// Jamendo is a catalog of music that its authors let people download. Broadcasting it may take a license of its own.
type Jamendo struct {
	Client *http.Client
	Key    string // of whoever runs the station: it is free
}

func (j Jamendo) ask(ctx context.Context, q url.Values) ([]node, error) {
	q.Set("client_id", j.Key)
	q.Set("format", "json")
	q.Set("audiodlformat", "flac")
	b, err := read(ctx, j.Client, "GET", "https://api.jamendo.com/v3.0/tracks/?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, plain(err)
	}
	n, err := parse(b)
	if err != nil {
		return nil, ErrChanged
	}
	if h := n.at("headers"); h.at("status").text() != "success" {
		return nil, errors.New(h.at("error_message").text())
	}
	return n.at("results").list(), nil
}

func (j Jamendo) Hello(ctx context.Context) error {
	_, err := j.ask(ctx, url.Values{"limit": {"1"}})
	return err
}

func (j Jamendo) Search(ctx context.Context, query, page string) ([]Song, string, error) {
	l, err := j.ask(ctx, url.Values{"search": {query}, "limit": {strconv.Itoa(shown)}, "offset": {strconv.Itoa(from(page))}, "imagesize": {"600"}})
	if err != nil {
		return nil, "", err
	}
	out := []Song{}
	for _, x := range l {
		if !x.at("audiodownload_allowed").yes() {
			continue
		}
		out = append(out, Song{ID: x.at("id").text(), Title: x.at("name").text(), Artists: []string{x.at("artist_name").text()}, Album: x.at("album_name").text(), Seconds: x.at("duration").num(), Cover: x.at("image").text(), Kind: "FLAC", License: x.at("license_ccurl").text()})
	}
	return out, after(page, len(l)), nil
}

func (j Jamendo) Fetch(ctx context.Context, id, dir string) (string, error) {
	l, err := j.ask(ctx, url.Values{"id": {id}})
	if err != nil {
		return "", err
	}
	if len(l) == 0 || !l[0].at("audiodownload_allowed").yes() || l[0].at("audiodownload").text() == "" {
		return "", ErrGone
	}
	to, err := save(ctx, j.Client, l[0].at("audiodownload").text(), dir)
	return to, plain(err)
}

// ---------------------------------------------------------------- files

// kinds are the types of sound a server may answer with. The library reads the file anyway: the name only helps.
var kinds = map[string]string{"audio/mpeg": ".mp3", "audio/flac": ".flac", "audio/x-flac": ".flac", "audio/ogg": ".ogg", "audio/opus": ".opus", "audio/mp4": ".m4a", "audio/x-m4a": ".m4a", "audio/aac": ".aac", "audio/wav": ".wav", "audio/x-wav": ".wav", "audio/webm": ".webm", "audio/x-aiff": ".aiff", "audio/aiff": ".aiff"}

func save(ctx context.Context, c *http.Client, address, dir string) (string, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return "", err
	}
	res, err := c.Do(r)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New(res.Status)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	ext := kinds[kind]
	if ext == "" { // the answer does not say it, the name of the file may
		_, p, _ := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
		ext = strings.ToLower(filepath.Ext(p["filename"]))
	}
	if ext == "" || len(ext) > 5 || strings.ContainsAny(ext, `/\`) {
		return "", ErrGone
	}
	to := filepath.Join(dir, "song"+ext)
	f, err := os.Create(to)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, FileMax+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if n > FileMax {
		return "", ErrLarge
	}
	return to, nil
}

// plain takes the address out of an error: it holds the name, or the key, of whoever asks.
func plain(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
