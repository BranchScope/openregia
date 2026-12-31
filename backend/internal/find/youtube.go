package find

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	youtubeSearch = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false"
	onlySongs     = "EgWKAQIIAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D" // no videos, albums or playlists
)

var (
	youtubeGate   gate
	youtubeMemory memory
)

// YouTube searches the songs of YouTube Music, the way its own page does: there is no official way to ask.
func YouTube(ctx context.Context, query string) ([]Song, error) {
	if l, ok := youtubeMemory.get(query); ok {
		return l, nil
	}
	if err := youtubeGate.enter(ctx); err != nil {
		return nil, err
	}
	l, err := askYouTube(ctx, query)
	if errors.Is(err, ErrSlow) {
		youtubeGate.close()
	} else if err == nil {
		youtubeMemory.put(query, l)
	}
	return l, err
}

func askYouTube(ctx context.Context, query string) ([]Song, error) {
	version := "1." + time.Now().AddDate(0, 0, -7).Format("20060102") + ".01.00"
	body, err := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]string{"hl": "en", "clientName": "WEB_REMIX", "clientVersion": version}},
		"query":   query, "params": onlySongs,
	})
	if err != nil {
		return nil, err
	}
	b, err := read(ctx, client, "POST", youtubeSearch, bytes.NewReader(body), map[string]string{"Content-Type": "application/json"})
	if errors.Is(err, errForbidden) { // there is nothing to be let into: it is how this one says "not so fast"
		return nil, ErrSlow
	}
	if err != nil {
		return nil, err
	}
	return youtubeSongs(b)
}

var coverSize = regexp.MustCompile(`=w\d+-h\d+`)

func youtubeSongs(b []byte) ([]Song, error) {
	n, err := parse(b)
	if err != nil {
		return nil, err
	}
	if n.at("contents").v == nil {
		return nil, ErrChanged
	}
	out := []Song{}
	for _, row := range n.all("musicResponsiveListItemRenderer") {
		s := Song{ID: row.at("playlistItemData", "videoId").text()}
		for i, column := range row.at("flexColumns").list() {
			for _, run := range column.at("musicResponsiveListItemFlexColumnRenderer", "text", "runs").list() {
				text := run.at("text").text()
				kind := run.at("navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType").text()
				switch {
				case i == 0:
					s.Title += text
				case strings.HasSuffix(kind, "_ARTIST"):
					s.Artists = append(s.Artists, text)
				case strings.HasSuffix(kind, "_ALBUM"):
					s.Album = text
				case i == 1 && s.Seconds == 0:
					if s.Seconds = clock(text); s.Seconds == 0 && len(s.Artists) == 0 && s.Album == "" && strings.Trim(text, " •&,") != "" {
						s.Artists = []string{text} // an artist without a page
					}
				}
			}
		}
		if pictures := row.at("thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails").list(); len(pictures) > 0 {
			s.Cover = coverSize.ReplaceAllString(pictures[len(pictures)-1].at("url").text(), "=w1000-h1000")
		}
		for _, badge := range row.at("badges").list() {
			s.Explicit = s.Explicit || badge.at("musicInlineBadgeRenderer", "icon", "iconType").text() == "MUSIC_EXPLICIT_BADGE"
		}
		if s.ID != "" && s.Title != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// clock reads "5:21" and "1:02:03". 0: it is something else.
func clock(s string) float64 {
	n := 0
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	for _, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return 0
		}
		n = n*60 + v
	}
	return float64(n)
}
