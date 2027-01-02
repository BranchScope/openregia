package api

import (
	"fmt"
	"os"
	"path"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
)

// What listeners do from the public page: requests, votes, messages.

const requestableSQL = `id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND coalesce(p.season_on, p.is_enabled) AND NOT p.is_jingle AND p.source = 'songs' AND p.%s)`

type songView struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Album  string  `json:"album"`
	Length float64 `json:"length"`
	Art    string  `json:"art"`
}

const firstSongs = 100 // what the page shows before anybody searches

// songList is the beginning of a list, kept for a moment: everybody who opens the page asks for it, and it goes through the whole
// library.
type songList struct {
	mu    sync.Mutex
	at    time.Time
	total int64
	rows  []songView
}

func publicSongs(c *Ctx, flag string) error {
	q, from, n := c.Q("q"), c.QInt("offset", 0, 1<<30), c.QInt("limit", 50, firstSongs)
	if q != "" || from > 0 {
		if !c.S.limit.Allow("songs:"+c.Net(), 200, 10*time.Minute) {
			return errSlow
		}
		total, rows := openSongs(c, flag, q, from, n)
		return c.JSON(map[string]any{"total": total, "rows": rows})
	}
	v, _ := c.S.lists.LoadOrStore(flag+itoa(c.Station.ID), &songList{})
	l := v.(*songList)
	l.mu.Lock()
	if time.Since(l.at) > 5*time.Second {
		if l.total, l.rows = openSongs(c, flag, "", 0, firstSongs); c.R.Context().Err() == nil { // whoever left halfway has an empty list
			l.at = time.Now()
		}
	}
	total, rows := l.total, l.rows
	l.mu.Unlock()
	return c.JSON(map[string]any{"total": total, "rows": rows[:min(n, len(rows))]})
}

func openSongs(c *Ctx, flag, text string, from, n int) (total int64, out []songView) {
	q := searchMedia(c.DB.Model(&model.Media{}).Where("storage_id = ? AND "+fmt.Sprintf(requestableSQL, flag), c.Station.MediaStorageID, c.Station.ID), text)
	q.Session(&gorm.Session{}).Count(&total)
	var ms []model.Media
	q.Order("lower(artist), lower(title), id").Limit(n).Offset(from).Find(&ms)
	out = []songView{}
	for _, m := range ms {
		out = append(out, songView{m.UniqueID, m.Title, m.Artist, m.Album, m.Length, fmt.Sprintf("/api/public/%s/art/%s?v=%d", c.Station.ShortName, m.UniqueID, m.ArtAt)})
	}
	return total, out
}

func requestable(c *Ctx) error {
	if !c.Station.EnableRequests {
		return bad("requests_are_closed")
	}
	return publicSongs(c, "in_requests")
}

func onDemand(c *Ctx) error {
	if !c.Station.EnableOnDemand {
		return errNotFound
	}
	return publicSongs(c, "in_on_demand")
}

func onDemandAudio(c *Ctx) error {
	st := c.Station
	dl := c.Q("download") == "1"
	if !st.EnableOnDemand || dl && !st.EnableOnDemandDownload {
		return errNotFound
	}
	var m model.Media
	if err := c.DB.Where("storage_id = ? AND unique_id = ? AND "+core.Replayable, st.MediaStorageID, c.R.PathValue("id"), st.ID).First(&m).Error; err != nil {
		return err
	}
	d, err := c.App.Driver(m.StorageID)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", audio.Mime(m.Path))
	return serveFile(c, d, m.Path, core.SafeName(songLine(&m))+path.Ext(m.Path), dl)
}

func (s *Server) requestSong(c *Ctx) error {
	var in struct{ ID, Name, Message string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	st := c.Station
	if !st.EnableRequests {
		return bad("requests_are_closed")
	}
	var m model.Media
	if c.DB.Where("storage_id = ? AND unique_id = ? AND "+fmt.Sprintf(requestableSQL, "in_requests"), st.MediaStorageID, in.ID, st.ID).First(&m).Error != nil {
		return bad("this_track_cant_be_requested")
	}
	s.asking.Lock()
	defer s.asking.Unlock()
	var n int64
	// One that nobody answered for a day does not stand in the way of the others.
	old := time.Now().Add(-24 * time.Hour)
	if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND played_at IS NULL AND (accepted OR created_at > ?) AND media_id = ?", st.ID, old, m.ID).Count(&n); n > 0 {
		return bad("this_track_is_already_requested")
	}
	if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND ip_hash = ? AND (played_at IS NULL AND (accepted OR created_at > ?) OR created_at > ?)", st.ID, c.IPHash(), old, time.Now().Add(-5*time.Minute)).Count(&n); n > 0 {
		return bad("you_already_have_a_pending_request")
	}
	if st.RequestThreshold > 0 {
		c.DB.Model(&model.SongHistory{}).Where("station_id = ? AND song_id = ? AND started_at > ?", st.ID, m.SongID, time.Now().Add(-time.Duration(st.RequestThreshold)*time.Minute)).Count(&n)
		if n > 0 {
			return bad("this_track_aired_recently_try_again")
		}
	}
	if !s.limit.Allow("req:"+c.Net(), 6, time.Hour) {
		return errSlow
	}
	r := &model.SongRequest{StationID: st.ID, MediaID: m.ID, IPHash: c.IPHash(), Name: clip(in.Name, 60), Message: clip(in.Message, 280), CreatedAt: time.Now()}
	if err := c.DB.Create(r).Error; err != nil {
		return err
	}
	e := c.App.Engine(st.ID)
	e.MarkDirty()
	c.App.Bus.Publish(st.ID, "request", nil, false)
	c.App.TellRequests(st.ID)
	return c.OK()
}

func (s *Server) voteSong(c *Ctx) error {
	var in struct {
		SongID string `json:"song_id"`
		Value  int
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !c.Station.EnableVotes {
		return bad("voting_is_off")
	}
	if !s.limit.Allow("vote:"+c.Net(), 60, time.Hour) {
		return errSlow
	}
	var h model.SongHistory // only what aired recently can be voted
	if in.SongID == "" || c.DB.Where("station_id = ? AND song_id = ? AND started_at > ?", c.Station.ID, in.SongID, time.Now().Add(-3*time.Hour)).Order("started_at DESC").First(&h).Error != nil {
		return bad("this_track_is_no_longer")
	}
	if in.Value == 0 {
		c.DB.Where("station_id = ? AND song_id = ? AND ip_hash = ?", c.Station.ID, in.SongID, c.IPHash()).Delete(&model.SongVote{})
	} else {
		v := &model.SongVote{StationID: c.Station.ID, SongID: in.SongID, IPHash: c.IPHash(), Value: 1, Title: h.Title, Artist: h.Artist, CreatedAt: time.Now()}
		if in.Value < 0 {
			v.Value = -1
		}
		c.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "station_id"}, {Name: "song_id"}, {Name: "ip_hash"}}, DoUpdates: clause.AssignmentColumns([]string{"value", "created_at"})}).Create(v)
	}
	var sum int
	c.DB.Model(&model.SongVote{}).Where("station_id = ? AND song_id = ?", c.Station.ID, in.SongID).Select("coalesce(sum(value),0)").Scan(&sum)
	return c.JSON(map[string]int{"votes": sum})
}

func (s *Server) voteNext(c *Ctx) error {
	var in struct {
		ID     string
		Choice int
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.ID == "" || !s.limit.Allow("next:"+c.Net(), 60, 10*time.Minute) {
		return errSlow
	}
	b, err := c.App.Engine(c.Station.ID).Vote(in.ID, "page "+c.IPHash(), in.Choice)
	if err != nil {
		return &Error{400, err, ""}
	}
	return c.JSON(b)
}

func (s *Server) writeMessage(c *Ctx) error {
	var in struct{ Name, Text string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !c.Station.EnableMessages {
		return bad("messages_are_off")
	}
	if in.Text = clip(in.Text, 500); in.Text == "" {
		return bad("write_a_message")
	}
	if !s.limit.Allow("msg:"+c.Net(), 5, 10*time.Minute) {
		return errSlow
	}
	m := &model.StudioMessage{StationID: c.Station.ID, Name: clip(in.Name, 60), Text: in.Text, IPHash: c.IPHash(), CreatedAt: time.Now()}
	if err := c.DB.Create(m).Error; err != nil {
		return err
	}
	c.App.NewMessage(m)
	return c.OK()
}

func (s *Server) sendVoice(c *Ctx) error {
	if !c.Station.EnableVoiceMessages || !c.Station.EnableMessages {
		return bad("voice_messages_are_off")
	}
	if !s.limit.Allow("voice:"+c.Net(), 6, 10*time.Minute) || !s.limit.Allow("voices:"+itoa(c.Station.ID), 60, time.Hour) {
		return errSlow
	}
	var waiting int64 // whoever wants to fill the disk finds it closed
	if c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND length > 0", c.Station.ID).Count(&waiting); waiting >= 1000 {
		return bad("the_studio_has_too_many_messages_to_listen_to")
	}
	f, err := saveTemp(c, 6<<20)
	if err != nil {
		return err
	}
	defer os.Remove(f)
	m := &model.StudioMessage{StationID: c.Station.ID, Name: clip(c.Q("name"), 60), IPHash: c.IPHash(), CreatedAt: time.Now()}
	if err := c.App.VoiceMessage(c.R.Context(), m, f); err != nil {
		return &Error{400, err, ""}
	}
	c.App.NewMessage(m)
	return c.OK()
}
