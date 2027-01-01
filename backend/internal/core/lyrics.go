package core

import (
	"cmp"
	"log/slog"
	"math"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"openregia/internal/model"
	"openregia/internal/video"
)

// The lyrics that scroll in the live video. They come from the track itself, when it has them with their times (LRC
// format), or from LRCLIB, a free archive. The station decides whether to ask LRCLIB, which learns artist and title.

var lrclib = cmp.Or(os.Getenv("LRCLIB_URL"), "https://lrclib.net")

type lyricsDesk struct {
	mu   sync.Mutex
	busy map[uint]bool
	one  sync.Mutex // LRCLIB asks for one request at a time
}

const tryAgain = 30 * 24 * time.Hour // people keep adding songs to the archive

// lyricsOf returns the lyrics of a track. If they must be looked for, it does so aside and then calls ready.
func (a *App) lyricsOf(m *model.Media, online bool, ready func()) []video.Line {
	if l := video.ParseLRC(m.Lyrics); l != nil {
		return l
	}
	if !online || m.Title == "" || m.Artist == "" {
		return nil
	}
	var known model.TrackLyrics
	if a.DB.Limit(1).Find(&known, "media_id = ?", m.ID).RowsAffected > 0 && known.SongID == m.SongID && (known.Text != "" || time.Since(known.CheckedAt) < tryAgain) {
		return video.ParseLRC(known.Text)
	}
	d := &a.lyrics
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy[m.ID] {
		return nil
	}
	if d.busy == nil {
		d.busy = map[uint]bool{}
	}
	d.busy[m.ID] = true
	track := *m
	go func() {
		defer caught("lyrics")
		defer func() { d.mu.Lock(); delete(d.busy, track.ID); d.mu.Unlock() }()
		d.one.Lock()
		defer d.one.Unlock()
		text, err := a.askLRCLIB(track.Artist, track.Title, track.Length)
		if err != nil {
			slog.Info("lyrics not available now", "error", err)
			time.Sleep(20 * time.Second) // no insisting
			return
		}
		if a.DB.Save(&model.TrackLyrics{MediaID: track.ID, SongID: track.SongID, Text: text, CheckedAt: time.Now()}).Error == nil && text != "" && ready != nil {
			ready()
		}
	}()
	return nil
}

var titleExtras = regexp.MustCompile(`(?i)\s*[(\[][^)\]]*(remaster|version|edit|live|mix|feat|ft\.|bonus|mono|stereo)[^)\]]*[)\]]|\s+-\s+.*(remaster|version|edit|mix).*$|\s+(feat|ft)\.?\s.*$`)

// askLRCLIB looks for lyrics with times, for a recording as long as ours: with another length they would drift.
func (a *App) askLRCLIB(artist, title string, length float64) (string, error) {
	type song struct {
		Duration float64 `json:"duration"`
		Synced   string  `json:"syncedLyrics"`
	}
	search := func(title string) (string, error) {
		var list []song
		q := url.Values{"artist_name": {artist}, "track_name": {title}}
		if err := a.do("GET", lrclib+"/api/search?"+q.Encode(), "", nil, nil, &list); err != nil {
			return "", err
		}
		best, off := "", 3.0
		for _, s := range list {
			if d := math.Abs(s.Duration - length); d < off && video.ParseLRC(s.Synced) != nil {
				best, off = s.Synced, d
			}
		}
		return best, nil
	}
	text, err := search(title)
	if short := strings.TrimSpace(titleExtras.ReplaceAllString(title, "")); err == nil && text == "" && short != "" && short != title {
		return search(short)
	}
	return text, err
}

// prepareLyrics looks for the lyrics of the next track ahead of time, so they are there from the first second.
func (e *Engine) prepareLyrics(np *NowPlaying, st *model.Station) {
	if st.Video.Lyrics && st.Video.LyricsOnline && np.Next != nil && np.Next.MediaID != nil {
		var m model.Media
		if e.app.DB.First(&m, *np.Next.MediaID).Error == nil {
			e.app.lyricsOf(&m, true, nil)
		}
	}
}
