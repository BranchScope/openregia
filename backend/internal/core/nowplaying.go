package core

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"openregia/internal/model"
)

// What people are told about the station: the track on air, the next one, the last ones.

type SongView struct {
	SongID    string      `json:"song_id"`
	Title     string      `json:"title"`
	Artist    string      `json:"artist"`
	Artists   []string    `json:"artists,omitempty"` // one by one, when they are more than one
	Album     string      `json:"album"`
	Text      string      `json:"text"`
	Art       string      `json:"art"`
	StartedAt *time.Time  `json:"started_at,omitempty"`
	Duration  float64     `json:"duration"`
	Playlist  string      `json:"playlist,omitempty"`
	Request   bool        `json:"is_request"`
	For       *Dedication `json:"dedication,omitempty"`
	MediaID   *uint       `json:"media_id,omitempty"`
	Votes     int         `json:"votes"`
	Play      string      `json:"play,omitempty"` // for the play button on a past track: empty unless the station allows it
}

type MountView struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Format    string `json:"format"`
	Bitrate   int    `json:"bitrate"`
	IsDefault bool   `json:"is_default"`
	Listeners int    `json:"listeners"`
	Kind      string `json:"kind"` // mount, relay
}

type NowPlaying struct {
	Station struct {
		ID          uint   `json:"id"`
		Name        string `json:"name"`
		ShortName   string `json:"short_name"`
		Description string `json:"description"`
		Genre       string `json:"genre"`
		URL         string `json:"url"`
		Timezone    string `json:"timezone"`
	} `json:"station"`
	Show      *ShowSoon `json:"show,omitempty"` // the one about to start, only in the notices to the integrations
	Online    bool      `json:"online"`
	ListenURL string    `json:"listen_url"`
	HLSURL    string    `json:"hls_url"`
	LowDelay  bool      `json:"low_delay"`             // that address is about three seconds behind
	Aside     int       `json:"aside,omitempty"`       // seconds a phone can stay behind on that address, with ?aside=1
	Rate      int       `json:"sample_rate,omitempty"` // of the sound, when it is not 44100
	// To watch the station, when the public page offers it: the address of a video, or whoever plays the sound draws
	// it with the events of /stage.
	VideoURL      string         `json:"video_url,omitempty"`
	VideoOnDevice bool           `json:"video_on_device,omitempty"`
	PublicURL     string         `json:"public_url"`
	Mounts        []MountView    `json:"mounts"`
	Languages     []LanguageView `json:"languages,omitempty"`
	Listeners     struct {
		Total  int `json:"total"`
		Unique int `json:"unique"`
	} `json:"listeners"`
	Live struct {
		Active   bool       `json:"active"`
		Streamer string     `json:"streamer"`
		Since    *time.Time `json:"since"`
		Art      string     `json:"art"`
	} `json:"live"`
	Now     *SongView  `json:"now"`
	Next    *SongView  `json:"next"`
	History []SongView `json:"history"`
	Back    *PastView  `json:"back,omitempty"` // how far back people can go
	Time    time.Time  `json:"time"`
}

func songText(artist, title string) string {
	if artist != "" && title != "" {
		return artist + " - " + title
	}
	return cmp.Or(title, artist)
}

// artURL is the address of the cover of a track. With nil, or without a cover, it is the one of the station.
func (a *App) artURL(st *model.Station, m *model.Media) string {
	base := a.URL("/api/public/" + st.ShortName + "/art/")
	if m == nil || m.ArtAt == 0 {
		return base + "default"
	}
	return base + m.UniqueID + "?v=" + strconv.FormatInt(m.ArtAt, 10)
}

const songsKept = 4 * time.Second

// airing is the part of "now playing" that comes from the database.
type airing struct {
	now, next *SongView
	past      []SongView
}

// SongsChanged says that what people see about the tracks is no longer true.
func (e *Engine) SongsChanged() {
	e.songs.forget()
	e.pastSongs.forget()
}

func (e *Engine) readSongs() (airing, error) {
	a, st := e.app, e.st.Load()
	if a.behind() {
		return e.songsSeen(), nil
	}
	s := airing{past: []SongView{}}
	var ids []uint
	add := func(id *uint) {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	var cur *OnAir
	var next model.QueueItem
	var nowID uint
	if e.onTheAir() {
		e.locked(func() {
			if cur = e.visible; e.now != nil && !e.now.Jingle {
				cur = e.now
			}
		})
		if cur != nil {
			nowID = cur.HistoryID
			add(cur.MediaID)
		}
		if err := a.DB.Where("station_id = ? AND NOT is_jingle", st.ID).Order("sent DESC, position, id").Limit(1).Find(&next).Error; err != nil {
			return s, err
		}
		add(next.MediaID)
	}
	var past []model.SongHistory
	if st.HistoryItems > 0 {
		if err := a.DB.Where("station_id = ? AND visible AND id <> ?", st.ID, nowID).Order("started_at DESC").Limit(st.HistoryItems).Find(&past).Error; err != nil {
			return s, err
		}
	}
	for i := range past {
		add(past[i].MediaID)
	}
	media := map[uint]*model.Media{}
	if len(ids) > 0 {
		var ms []model.Media
		a.DB.Select("id", "unique_id", "art_at", "artists").Where("id IN ?", ids).Find(&ms)
		for i := range ms {
			media[ms[i].ID] = &ms[i]
		}
	}
	view := func(media *model.Media, song, artist, title, album string, at time.Time, long float64, request *uint) *SongView {
		return &SongView{SongID: song, Title: title, Artist: artist, Album: album, Text: songText(artist, title), Art: a.artURL(st, media), StartedAt: &at, Duration: long, Request: request != nil}
	}
	if cur != nil {
		s.now = e.nowView(cur, media[deref(cur.MediaID)])
		if st.EnableVotes && cur.SongID != "" {
			a.DB.Model(&model.SongVote{}).Where("station_id = ? AND song_id = ?", st.ID, cur.SongID).Select("coalesce(sum(value),0)").Scan(&s.now.Votes)
		}
	}
	if next.ID != 0 {
		s.next = view(media[deref(next.MediaID)], next.SongID, next.Artist, next.Title, next.Album, next.PlayAt, next.Duration, next.RequestID)
	}
	play := a.replayable(st, past)
	for _, h := range past {
		v := view(media[deref(h.MediaID)], h.SongID, h.Artist, h.Title, h.Album, h.StartedAt, h.Duration, h.RequestID)
		v.Play = play[deref(h.MediaID)]
		s.past = append(s.past, *v)
	}
	return s, nil
}

func (e *Engine) nowView(o *OnAir, m *model.Media) *SongView {
	at := o.StartedAt
	v := &SongView{SongID: o.SongID, Title: o.Title, Artist: o.Artist, Album: o.Album, Text: songText(o.Artist, o.Title), Art: e.app.artURL(e.st.Load(), m), StartedAt: &at, Duration: o.Duration,
		Request: o.RequestID != nil, Playlist: o.PlaylistName, MediaID: o.MediaID, For: o.Dedication}
	if m != nil && len(m.Artists) > 1 {
		v.Artists = m.Artists
	}
	return v
}

// songsSeen is the same while the database is away: what people saw before, and what has been on air since. Who calls has the songs
// locked.
func (e *Engine) songsSeen() airing {
	s := e.songs.value
	var cur *OnAir
	var m *model.Media
	if e.Running() {
		e.locked(func() {
			if cur = e.visible; e.now != nil && !e.now.Jingle {
				cur = e.now
			}
			if cur != nil {
				m = e.spans[cur.QID].media
			}
		})
	}
	was := s.now
	s.now, s.next = nil, nil
	switch {
	case cur != nil && was != nil && was.StartedAt.Equal(cur.StartedAt):
		s.now = was
		return s
	case cur != nil:
		s.now = e.nowView(cur, m)
	}
	if n := e.st.Load().HistoryItems; was != nil && n > 0 {
		past := *was
		past.Playlist, past.MediaID, past.For, past.Votes = "", nil, nil, 0
		s.past = append([]SongView{past}, s.past[:min(len(s.past), n-1)]...)
	}
	return s
}

// NowPlaying is what people are told. Many ask for it, every few seconds: the tracks are read from the database once
// for all of them, everything else is already in memory.
func (e *Engine) NowPlaying() *NowPlaying {
	st, a := e.st.Load(), e.app
	np := &NowPlaying{Time: time.Now(), Online: e.onTheAir(), Mounts: []MountView{}}
	np.Station.ID, np.Station.Name, np.Station.ShortName, np.Station.Description = st.ID, st.Name, st.ShortName, st.Description
	np.Station.Genre, np.Station.URL, np.Station.Timezone = st.Genre, st.URL, st.Timezone
	np.PublicURL = a.URL("/" + st.ShortName)
	e.addresses(np)
	if st.EnableHLS {
		np.HLSURL, np.LowDelay = a.URL("/hls/"+st.ShortName+"/live.m3u8"), st.Broadcast.LowDelay
		if st.Broadcast.Aside {
			np.Aside = asideFor
		}
	}
	if hz := e.hz().Num(); hz != 44100 {
		np.Rate = hz
	}
	if np.Online {
		np.Back = e.back(st)
		np.VideoOnDevice = st.Video.OnDevice()
		if e.pageHere(st) {
			np.VideoURL = a.URL("/hls/" + st.ShortName + "/video.m3u8")
		}
	}
	if l := e.Live(); l != nil {
		np.Live.Active, np.Live.Streamer, np.Live.Since = true, l.Name, &l.Started
		if l.ArtAt > 0 {
			np.Live.Art = a.URL("/api/public/" + st.ShortName + "/streamer-art/" + utoa(l.StreamerID) + "?v=" + strconv.FormatInt(l.ArtAt, 10))
		}
	}
	s := e.songs.get(songsKept, e.readSongs)
	np.History = s.past
	if np.Online {
		np.Now, np.Next = s.now, s.next
	}
	if np.Now != nil && np.Live.Art != "" { // while somebody is live, their picture takes the place of the cover
		now := *np.Now
		now.Art, np.Now = np.Live.Art, &now
	}
	return np
}

// addresses fills in where to listen, and how many people do.
func (e *Engine) addresses(np *NowPlaying) {
	st, a := e.st.Load(), e.app
	c, per := a.Hub.Count(st.ID)
	np.Listeners.Total, np.Listeners.Unique = c.Total, c.Unique
	np.Languages = e.Languages()
	for _, m := range e.onAir(slices.DeleteFunc(slices.Clone(e.Mounts()), func(m model.Mount) bool { return !m.IsVisible })) {
		u := cmp.Or(m.CustomURL, a.URL("/listen/"+st.ShortName+"/"+m.Name))
		np.Mounts = append(np.Mounts, MountView{m.ID, cmp.Or(m.DisplayName, m.Name), u, m.Format, m.Bitrate, m.IsDefault, per[st.ShortName+"/"+m.Name].Total, "mount"})
		np.ListenURL = cmp.Or(np.ListenURL, u)
	}
	for _, r := range e.relays.get(planKept, e.readRelays) {
		s := a.relays.get(r.ID)
		np.Mounts = append(np.Mounts, MountView{r.ID, relayName(r), relayListenURL(r), r.Format, r.Bitrate, false, s.Total, "relay"})
		np.Listeners.Total += s.Total
		np.Listeners.Unique += s.Unique
	}
}

func (e *Engine) readRelays() (rs []model.Relay, err error) {
	return rs, e.app.DB.Where("station_id = ? AND is_visible", e.id).Order("id").Find(&rs).Error
}

// Replayable picks the tracks listeners may play whenever they like: those of the playlists that allow it.
const Replayable = `id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND coalesce(p.season_on, p.is_enabled) AND NOT p.is_jingle AND p.source = 'songs' AND p.in_on_demand)`

// replayable gives the public id of the past tracks that can be played again. None, unless the station turned the option on.
func (a *App) replayable(st *model.Station, hs []model.SongHistory) map[uint]string {
	out := map[uint]string{}
	if !st.EnableOnDemand || len(hs) == 0 {
		return out
	}
	var ids []uint
	for _, h := range hs {
		if h.MediaID != nil {
			ids = append(ids, *h.MediaID)
		}
	}
	var ms []model.Media
	a.DB.Select("id", "unique_id").Where("id IN ? AND storage_id = ? AND "+Replayable, ids, st.MediaStorageID, st.ID).Find(&ms)
	for _, m := range ms {
		out[m.ID] = m.UniqueID
	}
	return out
}

// publish tells everybody what is on air now.
func (e *Engine) publish() *NowPlaying {
	e.songs.forget()
	np := e.NowPlaying()
	e.app.Bus.Publish(e.id, "nowplaying", np, true)
	e.showVideo(time.Second)
	return np
}
