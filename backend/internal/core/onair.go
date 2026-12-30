package core

import (
	"encoding/json"
	"strconv"
	"time"

	"openregia/internal/model"
)

// feedback receives from Liquidsoap the metadata of what is really playing.
func (e *Engine) feedback(body []byte) {
	m := map[string]string{}
	var pairs [][2]string
	if json.Unmarshal(body, &pairs) == nil {
		for _, p := range pairs {
			m[p[0]] = p[1]
		}
	} else {
		_ = json.Unmarshal(body, &m)
	}
	if e.isLive() { // during a live show the DJ is in charge
		return
	}
	e.mu.Lock()
	var o *OnAir
	if s := m["openregia_qid"]; s != "" {
		n, _ := strconv.ParseUint(s, 10, 64)
		qid := uint(n)
		if e.now != nil && e.now.QID == qid {
			e.mu.Unlock()
			return
		}
		if qid != 0 && qid == e.held && e.paused != nil {
			e.mu.Unlock()
			e.goOn(qid)
			return
		}
		if qid != 0 && qid == e.held { // tail of the interrupted track: it arrives right after the next one
			e.held = 0
			e.mu.Unlock()
			time.AfterFunc(2*time.Second, func() {
				e.mu.Lock()
				idle := e.now == nil
				e.mu.Unlock()
				if idle {
					e.feedback(body)
				}
			})
			return
		}
		e.held, e.paused = 0, nil
		q, ok := e.sent[qid]
		if !ok && e.app.DB.First(&q, qid).Error != nil {
			q = model.QueueItem{ID: qid, Title: m["title"], Artist: m["artist"], Album: m["album"]}
		}
		o = &OnAir{QID: qid, SongID: q.SongID, MediaID: q.MediaID, Title: q.Title, Artist: q.Artist, Album: q.Album, PlaylistID: q.PlaylistID,
			RequestID: q.RequestID, CampaignID: q.CampaignID, AnnounceID: q.AnnounceID, Host: q.Host, Duration: q.Duration, Jingle: q.IsJingle}
		e.block = q.Block
		// An item handed over before this one but never played becomes available again.
		for _, r := range e.rows() {
			if r.Sent && r.ID != qid && r.SentAt != nil && q.SentAt != nil && r.SentAt.Before(*q.SentAt) {
				if r.Manual {
					e.app.DB.Model(&r).UpdateColumn("sent", false)
				} else {
					e.restore(r)
				}
			}
		}
		e.app.DB.Delete(&model.QueueItem{}, qid)
		if q.RequestID != nil {
			e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
		}
	} else {
		if m["title"] == "" && m["artist"] == "" {
			e.mu.Unlock()
			return
		}
		if e.now != nil && e.now.QID == 0 && e.now.Title == m["title"] && e.now.Artist == m["artist"] {
			e.mu.Unlock()
			return
		}
		o = &OnAir{Title: m["title"], Artist: m["artist"], Album: m["album"], SongID: SongID(m["artist"], m["title"])}
		if e.remoteOn != 0 {
			id := e.remoteOn
			o.PlaylistID = &id
		}
	}
	e.startSong(o)
	e.fill()
	e.mu.Unlock()
	e.announceSong()
}

// goOn puts back the track that a live show interrupted, from where it was. With 0 it does so only if nothing else is on.
func (e *Engine) goOn(qid uint) {
	e.mu.Lock()
	o := e.paused
	if o == nil || qid == 0 && (e.now != nil || e.isLive()) {
		e.mu.Unlock()
		return
	}
	e.endSong()
	o.StartedAt = o.StartedAt.Add(time.Since(e.pausedAt))
	e.app.DB.Model(&model.SongHistory{}).Where("id = ?", o.HistoryID).Update("ended_at", nil)
	e.held, e.paused, e.now = 0, nil, o
	if !o.Jingle {
		e.visible = o
	}
	e.fill()
	e.mu.Unlock()
	e.announceSong()
}

func (e *Engine) announceSong() {
	np := e.publish()
	e.app.Bus.Publish(e.id, "queue", nil, false)
	e.mu.Lock()
	jingle := e.now != nil && e.now.Jingle
	live := e.now != nil && e.now.Live
	e.mu.Unlock()
	if jingle {
		return
	}
	e.app.Fire(e.id, "song_changed", np)
	if live {
		e.app.Fire(e.id, "song_changed_live", np)
	}
}

// startSong closes the previous track and opens the new one. With e.mu held.
func (e *Engine) startSong(o *OnAir) {
	e.endSong()
	o.StartedAt = time.Now()
	c, _ := e.app.Hub.Count(e.id)
	if o.PlaylistID != nil {
		var p model.Playlist
		if e.app.DB.Select("name").First(&p, *o.PlaylistID).Error == nil {
			o.PlaylistName = p.Name
		} else {
			o.PlaylistID = nil
		}
	}
	h := &model.SongHistory{StationID: e.id, StartedAt: o.StartedAt, SongID: o.SongID, MediaID: o.MediaID, PlaylistID: o.PlaylistID, StreamerID: o.StreamerID, RequestID: o.RequestID, CampaignID: o.CampaignID, AnnounceID: o.AnnounceID, Host: o.Host,
		Title: o.Title, Artist: o.Artist, Album: o.Album, Duration: o.Duration, ListenersStart: c.Total, Unique: c.Unique, Visible: !o.Jingle}
	e.app.DB.Create(h)
	o.HistoryID = h.ID
	e.now = o
	if !o.Jingle {
		e.visible = o
	}
}

func (e *Engine) endSong() {
	if e.now == nil {
		return
	}
	c, _ := e.app.Hub.Count(e.id)
	var h model.SongHistory
	if e.app.DB.First(&h, e.now.HistoryID).Error == nil {
		now := time.Now()
		if d := now.Sub(h.StartedAt); d < 2*time.Second && d.Seconds() < h.Duration/2 && !e.now.Live { // skipped before it even started
			e.app.DB.Delete(&h)
			e.now = nil
			return
		}
		e.app.DB.Model(&h).Updates(map[string]any{"ended_at": now, "listeners_end": c.Total, "delta": c.Total - h.ListenersStart})
	}
	e.now = nil
}

func (e *Engine) closeSong() { e.mu.Lock(); e.endSong(); e.visible = nil; e.mu.Unlock() }

// ---------------------------------------------------------------- "now playing" data

type SongView struct {
	SongID    string     `json:"song_id"`
	Title     string     `json:"title"`
	Artist    string     `json:"artist"`
	Artists   []string   `json:"artists,omitempty"` // one by one, when they are more than one
	Album     string     `json:"album"`
	Text      string     `json:"text"`
	Art       string     `json:"art"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Duration  float64    `json:"duration"`
	Playlist  string     `json:"playlist,omitempty"`
	Request   bool       `json:"is_request"`
	MediaID   *uint      `json:"media_id,omitempty"`
	Votes     int        `json:"votes"`
	Play      string     `json:"play,omitempty"` // for the play button on a past track: empty unless the station allows it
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
	// To watch the station, when the public page offers it: the address of a video, or whoever plays the sound draws
	// it with the events of /stage.
	VideoURL      string      `json:"video_url,omitempty"`
	VideoOnDevice bool        `json:"video_on_device,omitempty"`
	PublicURL     string      `json:"public_url"`
	Mounts        []MountView `json:"mounts"`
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
	Time    time.Time  `json:"time"`
}

func songText(artist, title string) string {
	switch {
	case artist != "" && title != "":
		return artist + " - " + title
	case title != "":
		return title
	}
	return artist
}

func (a *App) ArtURL(st *model.Station, media *uint) string {
	if media != nil {
		var m model.Media
		if a.DB.Select("unique_id", "art_at").First(&m, *media).Error == nil && m.ArtAt > 0 {
			return a.URL("/api/public/" + st.ShortName + "/art/" + m.UniqueID + "?v=" + strconv.FormatInt(m.ArtAt, 10))
		}
	}
	return a.URL("/api/public/" + st.ShortName + "/art/default")
}

func (e *Engine) NowPlaying() *NowPlaying {
	st := e.Station()
	a := e.app
	np := &NowPlaying{Time: time.Now(), Online: e.Running(), Mounts: []MountView{}, History: []SongView{}}
	np.Station.ID, np.Station.Name, np.Station.ShortName, np.Station.Description = st.ID, st.Name, st.ShortName, st.Description
	np.Station.Genre, np.Station.URL, np.Station.Timezone = st.Genre, st.URL, st.Timezone
	np.PublicURL = a.URL("/" + st.ShortName)
	c, per := a.Hub.Count(st.ID)
	np.Listeners.Total, np.Listeners.Unique = c.Total, c.Unique
	var mounts []model.Mount
	a.DB.Where("station_id = ? AND is_visible", st.ID).Order("is_default DESC, id").Find(&mounts)
	for _, m := range mounts {
		u := m.CustomURL
		if u == "" {
			u = a.URL("/listen/" + st.ShortName + "/" + m.Name)
		}
		name := m.DisplayName
		if name == "" {
			name = m.Name
		}
		np.Mounts = append(np.Mounts, MountView{m.ID, name, u, m.Format, m.Bitrate, m.IsDefault, per[st.ShortName+"/"+m.Name].Total, "mount"})
		if np.ListenURL == "" {
			np.ListenURL = u
		}
	}
	var relays []model.Relay
	a.DB.Where("station_id = ? AND is_visible", st.ID).Order("id").Find(&relays)
	for _, r := range relays {
		s := a.relays.get(r.ID)
		np.Mounts = append(np.Mounts, MountView{r.ID, relayName(r), relayListenURL(r), r.Format, r.Bitrate, false, s.Total, "relay"})
		np.Listeners.Total += s.Total
		np.Listeners.Unique += s.Unique
	}
	if st.EnableHLS {
		np.HLSURL = a.URL("/hls/" + st.ShortName + "/live.m3u8")
	}
	if np.Online {
		np.VideoOnDevice = st.Video.OnDevice()
		if e.pageHere(&st) {
			np.VideoURL = a.URL("/hls/" + st.ShortName + "/video.m3u8")
		}
	}
	if l := e.Live(); l != nil {
		np.Live.Active, np.Live.Streamer, np.Live.Since = true, l.Name, &l.Started
		if l.ArtAt > 0 {
			np.Live.Art = a.URL("/api/public/" + st.ShortName + "/streamer-art/" + strconv.Itoa(int(l.StreamerID)) + "?v=" + strconv.FormatInt(l.ArtAt, 10))
		}
	}
	e.mu.Lock()
	cur := e.visible
	if e.now != nil && !e.now.Jingle {
		cur = e.now
	}
	e.mu.Unlock()
	curHist := uint(0)
	if cur != nil && np.Online {
		started := cur.StartedAt
		np.Now = &SongView{SongID: cur.SongID, Title: cur.Title, Artist: cur.Artist, Album: cur.Album, Text: songText(cur.Artist, cur.Title), Art: a.ArtURL(&st, cur.MediaID),
			StartedAt: &started, Duration: cur.Duration, Playlist: cur.PlaylistName, Request: cur.RequestID != nil, MediaID: cur.MediaID}
		if cur.MediaID != nil {
			np.Now.Artists = a.together([]uint{*cur.MediaID})[*cur.MediaID]
		}
		if cur.Live && np.Live.Art != "" {
			np.Now.Art = np.Live.Art
		}
		if st.EnableVotes && cur.SongID != "" {
			a.DB.Model(&model.SongVote{}).Where("station_id = ? AND song_id = ?", st.ID, cur.SongID).Select("coalesce(sum(value),0)").Scan(&np.Now.Votes)
		}
		curHist = cur.HistoryID
	}
	var q model.QueueItem
	if np.Online && a.DB.Where("station_id = ? AND NOT is_jingle", st.ID).Order("sent DESC, position, id").First(&q).Error == nil {
		at := q.PlayAt
		np.Next = &SongView{SongID: q.SongID, Title: q.Title, Artist: q.Artist, Album: q.Album, Text: songText(q.Artist, q.Title), Art: a.ArtURL(&st, q.MediaID), StartedAt: &at, Duration: q.Duration, Request: q.RequestID != nil}
	}
	n := st.HistoryItems
	if n > 0 {
		var hs []model.SongHistory
		a.DB.Where("station_id = ? AND visible AND id <> ?", st.ID, curHist).Order("started_at DESC").Limit(n).Find(&hs)
		play := a.replayable(&st, hs)
		for _, h := range hs {
			t, again := h.StartedAt, ""
			if h.MediaID != nil {
				again = play[*h.MediaID]
			}
			np.History = append(np.History, SongView{Play: again, SongID: h.SongID, Title: h.Title, Artist: h.Artist, Album: h.Album, Text: songText(h.Artist, h.Title), Art: a.ArtURL(&st, h.MediaID), StartedAt: &t, Duration: h.Duration, Request: h.RequestID != nil})
		}
	}
	return np
}

// Replayable picks the tracks listeners may play whenever they like: those of the playlists that allow it.
const Replayable = `id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND p.is_enabled AND NOT p.is_jingle AND p.source = 'songs' AND p.in_on_demand)`

// replayable gives the public id of the past tracks that can be played again. None, unless the station turned the option on.
func (a *App) replayable(st *model.Station, hs []model.SongHistory) map[uint]string {
	out := map[uint]string{}
	if !st.EnableOnDemand {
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

func (e *Engine) publish() *NowPlaying {
	np := e.NowPlaying()
	e.app.Bus.Publish(e.id, "nowplaying", np, true)
	e.showVideo(time.Second)
	return np
}

// OnAirNow returns what is really playing, jingles included (management area only).
func (e *Engine) OnAirNow() *OnAir {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.now == nil {
		return nil
	}
	c := *e.now
	return &c
}
