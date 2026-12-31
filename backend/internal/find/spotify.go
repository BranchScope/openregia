package find

import (
	"bytes"
	"context"
	"net/url"
	"regexp"
	"strings"
)

var spotifyID = regexp.MustCompile(`^[0-9A-Za-z]{22}$`)

// Link tells what a Spotify link leads to. Only these pages are ever opened.
func Link(s string) (kind, id string, ok bool) {
	s = strings.TrimSpace(s)
	if rest, is := strings.CutPrefix(s, "spotify:"); is {
		s = "https://open.spotify.com/" + strings.ReplaceAll(rest, ":", "/")
	}
	u, err := url.Parse(s)
	if err != nil || u.Host != "open.spotify.com" {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) > 2 { // open.spotify.com/intl-it/track/…
		parts = parts[len(parts)-2:]
	}
	if len(parts) != 2 || !spotifyID.MatchString(parts[1]) {
		return "", "", false
	}
	switch parts[0] {
	case "track", "album", "playlist":
		return parts[0], parts[1], true
	}
	return "", "", false
}

const shownMost = 100 // songs, in the page of a playlist

// Spotify reads the names of the songs behind a link, from the page made to be shown on other sites. Nothing is taken
// from Spotify but the list.
func Spotify(ctx context.Context, link string) (*List, error) {
	kind, id, ok := Link(link)
	if !ok {
		return nil, ErrLink
	}
	b, err := read(ctx, client, "GET", "https://open.spotify.com/embed/"+kind+"/"+id, nil, map[string]string{"User-Agent": "Mozilla/5.0"})
	if err != nil {
		return nil, err
	}
	return spotifyList(b)
}

func spotifyList(page []byte) (*List, error) {
	_, rest, ok := bytes.Cut(page, []byte(`<script id="__NEXT_DATA__"`))
	if ok {
		_, rest, ok = bytes.Cut(rest, []byte(">"))
	}
	data, _, end := bytes.Cut(rest, []byte("</script>"))
	if !ok || !end {
		return nil, ErrChanged
	}
	n, err := parse(data)
	if err != nil {
		return nil, ErrChanged
	}
	n = n.at("props", "pageProps", "state", "data", "entity")
	l := &List{Kind: n.at("type").text(), Name: n.at("name").text(), Songs: []Song{}}
	for _, x := range n.at("coverArt", "sources").list() {
		l.Cover = x.at("url").text()
	}
	for _, x := range n.at("trackList").list() {
		if x.at("entityType").text() != "track" {
			continue
		}
		s := Song{ID: x.at("uri").text(), Title: x.at("title").text(), Artists: names(x.at("subtitle").text()), Seconds: x.at("duration").num() / 1000, Explicit: x.at("isExplicit").yes()}
		if l.Kind == "album" {
			s.Album = l.Name
		}
		l.Songs = append(l.Songs, s)
	}
	if l.Kind == "track" && len(l.Songs) < 2 {
		s := Song{ID: n.at("uri").text(), Title: l.Name, Seconds: n.at("duration").num() / 1000, Cover: l.Cover, Explicit: n.at("isExplicit").yes()}
		for _, x := range n.at("artists").list() {
			s.Artists = append(s.Artists, x.at("name").text())
		}
		if len(s.Artists) == 0 {
			s.Artists = names(n.at("subtitle").text())
		}
		l.Songs = []Song{s}
	}
	l.Cut = l.Kind == "playlist" && len(l.Songs) >= shownMost
	if l.Name == "" || len(l.Songs) == 0 {
		return nil, ErrChanged
	}
	return l, nil
}

// names splits the artists of a song. They come with spaces that do not break the line.
func names(s string) (out []string) {
	for x := range strings.SplitSeq(strings.ReplaceAll(s, "\u00a0", " "), ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}
