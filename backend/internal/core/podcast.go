package core

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

func Published(e *model.Episode) bool {
	return (e.MediaPath != "" || e.MediaID != nil) && (e.PublishAt == nil || !e.PublishAt.After(time.Now()))
}

// PublishedRows is the same, for the database.
const PublishedRows = `(publish_at IS NULL OR publish_at <= now()) AND (media_path <> '' OR media_id IS NOT NULL)`

// CountPodcasts works out again how much the podcasts of a storage take. The tracks of the library are not theirs.
func (a *App) CountPodcasts(storage uint) {
	a.DB.Exec(`UPDATE storage_locations SET used_bytes = (SELECT coalesce(sum(e.size), 0) FROM episodes e JOIN podcasts p ON p.id = e.podcast_id WHERE p.storage_id = storage_locations.id AND e.media_path <> '') WHERE id = ?`, storage)
}

// SaveSound writes down only the sound of an episode: while it was arriving somebody may have changed the title. The words of the
// one it had before go away.
func (a *App) SaveSound(p *model.Podcast, e *model.Episode) error {
	if err := a.DB.Model(e).Select("MediaPath", "MediaName", "Mime", "Size", "Length", "MediaID", "RecordingID", "Cuts", "Chapters").Updates(e).Error; err != nil {
		return err
	}
	a.ForgetWords(e)
	a.CountPodcasts(p.StorageID)
	return nil
}

// EpisodeFile returns storage, path and name of the audio file of an episode.
func (a *App) EpisodeFile(p *model.Podcast, ep *model.Episode) (storage uint, path, name string, ok bool) {
	if ep.MediaID != nil {
		var m model.Media
		if a.DB.First(&m, *ep.MediaID).Error != nil {
			return
		}
		return m.StorageID, m.Path, m.Path[strings.LastIndex(m.Path, "/")+1:], true
	}
	return p.StorageID, ep.MediaPath, ep.MediaName, ep.MediaPath != ""
}

// FreshSound says how long and how large the tracks behind the episodes are now: their file may have been cut, or written again with other tags.
func (a *App) FreshSound(eps []model.Episode) {
	var ids []uint
	for i := range eps {
		if eps[i].MediaID != nil {
			ids = append(ids, *eps[i].MediaID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var ms []model.Media
	a.DB.Select("id", "size", "length").Where("id IN ?", ids).Find(&ms)
	now := map[uint]*model.Media{}
	for i := range ms {
		now[ms[i].ID] = &ms[i]
	}
	for i := range eps {
		if eps[i].MediaID != nil && now[*eps[i].MediaID] != nil {
			eps[i].Size, eps[i].Length = now[*eps[i].MediaID].Size, now[*eps[i].MediaID].Length
		}
	}
}

type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Itunes  string   `xml:"xmlns:itunes,attr"`
	Atom    string   `xml:"xmlns:atom,attr"`
	Podcast string   `xml:"xmlns:podcast,attr"`
	Channel channel  `xml:"channel"`
}
type channel struct {
	Title       string       `xml:"title"`
	Link        string       `xml:"link"`
	Self        atomLink     `xml:"atom:link"`
	Description string       `xml:"description"`
	Language    string       `xml:"language"`
	Generator   string       `xml:"generator"`
	Author      string       `xml:"itunes:author"`
	Owner       *itunesOwner `xml:"itunes:owner,omitempty"`
	Image       itunesImage  `xml:"itunes:image"`
	Categories  []itunesCat  `xml:"itunes:category"`
	Explicit    string       `xml:"itunes:explicit"`
	GUID        string       `xml:"podcast:guid"`
	Items       []item       `xml:"item"`
}
type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}
type itunesOwner struct {
	Name  string `xml:"itunes:name"`
	Email string `xml:"itunes:email"`
}
type itunesImage struct {
	Href string `xml:"href,attr"`
}
type itunesCat struct {
	Text string     `xml:"text,attr"`
	Sub  *itunesCat `xml:"itunes:category,omitempty"`
}
type item struct {
	Title       string      `xml:"title"`
	Link        string      `xml:"link,omitempty"`
	Description string      `xml:"description"`
	GUID        guid        `xml:"guid"`
	PubDate     string      `xml:"pubDate"`
	Enclosure   enclosure   `xml:"enclosure"`
	Duration    int         `xml:"itunes:duration"`
	Explicit    string      `xml:"itunes:explicit"`
	Season      int         `xml:"itunes:season,omitempty"`
	Episode     int         `xml:"itunes:episode,omitempty"`
	Image       itunesImage `xml:"itunes:image"`
	Chapters    *chapters   `xml:"podcast:chapters"`
	Sources     *sources    `xml:"podcast:alternateEnclosure"`
}

// sources are the places the same file can be taken from, for the apps that know how to look in another.
type sources struct {
	Type    string   `xml:"type,attr"`
	Length  int64    `xml:"length,attr"`
	Default bool     `xml:"default,attr"`
	List    []source `xml:"podcast:source"`
}
type source struct {
	URI string `xml:"uri,attr"`
}
type chapters struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}
type guid struct {
	Perma string `xml:"isPermaLink,attr"`
	V     string `xml:",chardata"`
}
type enclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"` // in bytes, as the standard requires: not in seconds
	Type   string `xml:"type,attr"`
}

var clockTime = regexp.MustCompile(`\d:[0-5]\d`)

// PodcastFeed writes the feed with its addresses on base. spare: where the sound is too, or nothing.
func (a *App) PodcastFeed(st *model.Station, p *model.Podcast, base, spare string) ([]byte, error) {
	var eps []model.Episode
	// Without the error, a database that fails for a moment would be an empty feed: and podcast apps take away what is no longer in there.
	if err := a.DB.Where("podcast_id = ? AND "+PublishedRows, p.ID).Order("coalesce(publish_at, created_at) DESC").Limit(1000).Find(&eps).Error; err != nil {
		return nil, err
	}
	a.FreshSound(eps)
	page := fmt.Sprintf("%s/%s/podcast/%d", base, st.ShortName, p.ID)
	api := fmt.Sprintf("%s/api/public/%s/podcasts/%d", base, st.ShortName, p.ID)
	link := p.Link
	if link == "" {
		link = page
	}
	author := p.Author
	if author == "" {
		author = st.Name
	}
	f := rss{Version: "2.0", Itunes: "http://www.itunes.com/dtds/podcast-1.0.dtd", Atom: "http://www.w3.org/2005/Atom", Podcast: "https://podcastindex.org/namespace/1.0",
		Channel: channel{Title: p.Title, Link: link, Self: atomLink{page + "/feed", "self", "application/rss+xml"}, Description: p.Description, Language: p.Language, Generator: "OpenRegia",
			Author: author, Image: itunesImage{fmt.Sprintf("%s/art.jpg?v=%d", api, p.ArtAt)}, Explicit: strconv.FormatBool(p.Explicit), GUID: p.GUID}}
	if p.Email != "" {
		f.Channel.Owner = &itunesOwner{author, p.Email}
	}
	for _, c := range p.Categories {
		m, s, ok := strings.Cut(c, "|")
		cat := itunesCat{Text: m}
		if ok && s != "" {
			cat.Sub = &itunesCat{Text: s}
		}
		f.Channel.Categories = append(f.Channel.Categories, cat)
	}
	for i := range eps {
		e := &eps[i]
		d := e.CreatedAt
		if e.PublishAt != nil {
			d = *e.PublishAt
		}
		ext := "mp3"
		if j := strings.LastIndex(e.MediaName, "."); j > 0 {
			ext = strings.ToLower(e.MediaName[j+1:])
		}
		l := e.Link
		if l == "" {
			l = fmt.Sprintf("%s?episode=%d", page, e.ID)
		}
		about, size, marks := e.Description, e.Size, (*chapters)(nil)
		if m := Marks(e); len(m) > 0 {
			marks = &chapters{fmt.Sprintf("%s/episodes/%d/chapters.json", api, e.ID), "application/json+chapters"}
			if !clockTime.MatchString(about) { // who already wrote the times by hand keeps their own
				about = strings.TrimSpace(about + "\n\n" + ChapterList(m))
			}
			if InFile(e, e.MediaName) {
				size += audio.ChapterBytes(fileMarks(e), e.Length)
			}
		}
		f.Channel.Items = append(f.Channel.Items, item{Title: e.Title, Link: l, Description: about, Chapters: marks, GUID: guid{"false", e.GUID}, PubDate: d.UTC().Format(time.RFC1123Z),
			Enclosure: enclosure{fmt.Sprintf("%s/episodes/%d/audio.%s", api, e.ID, ext), size, e.Mime}, Duration: int(e.Length + .5), Explicit: strconv.FormatBool(e.Explicit || p.Explicit),
			Season: e.Season, Episode: e.Number, Image: itunesImage{fmt.Sprintf("%s/episodes/%d/art.jpg?v=%d", api, e.ID, e.ArtAt)}})
		if spare != "" {
			x := &f.Channel.Items[i]
			x.Sources = &sources{e.Mime, size, true, []source{{x.Enclosure.URL}, {spare + strings.TrimPrefix(x.Enclosure.URL, base)}}}
		}
	}
	b, err := xml.MarshalIndent(f, "", "  ")
	return append([]byte(xml.Header), b...), err
}

var feeding sync.Mutex

// SyncPodcasts creates the episodes of podcasts linked to a playlist.
func (a *App) SyncPodcasts() {
	var ps []model.Podcast
	a.DB.Where("source = 'playlist' AND playlist_id IS NOT NULL").Find(&ps)
	for _, p := range ps {
		a.SyncPodcast(&p)
	}
}

func (a *App) SyncPodcast(p *model.Podcast) (added int) {
	if p.PlaylistID == nil {
		return
	}
	feeding.Lock() // the one of every ten minutes and the one of who saves the podcast would both add the same tracks
	defer feeding.Unlock()
	var ms []model.Media
	var eps []model.Episode
	if r := a.DB.Select("id").Limit(1).Find(&model.Playlist{}, *p.PlaylistID); r.Error != nil || r.RowsAffected == 0 {
		return // without its playlist, a podcast keeps the episodes it has
	}
	if a.DB.Raw(`SELECT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id WHERE pm.playlist_id = ? ORDER BY pm.position`, *p.PlaylistID).Scan(&ms).Error != nil ||
		a.DB.Where("podcast_id = ?", p.ID).Find(&eps).Error != nil {
		return // it is not known what is in there: nothing may be deleted for that
	}
	have := map[uint]bool{}
	in := map[uint]bool{}
	for _, m := range ms {
		in[m.ID] = true
	}
	for _, e := range eps {
		if e.MediaID != nil {
			have[*e.MediaID] = true
			if !in[*e.MediaID] {
				a.ForgetWords(&e)
				a.DB.Delete(&model.Episode{}, e.ID)
			}
		}
	}
	for _, m := range ms {
		if have[m.ID] {
			continue
		}
		e := a.EpisodeFromMedia(p, &m)
		a.numberEpisode(p, e)
		if p.AutoPublish {
			e.PublishAt = Ptr(time.Now())
		} else {
			e.PublishAt = Ptr(time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)) // a draft until it gets published
		}
		if a.DB.Create(e).Error == nil {
			added++
		}
	}
	return
}

func (a *App) EpisodeFromMedia(p *model.Podcast, m *model.Media) *model.Episode {
	t := m.Title
	if t == "" {
		t = m.Path
	}
	return &model.Episode{PodcastID: p.ID, GUID: Token(12), Title: t, Description: m.Artist, MediaID: &m.ID, MediaName: m.Path[strings.LastIndex(m.Path, "/")+1:], Mime: audio.Mime(m.Path), Size: m.Size, Length: m.Length, CreatedAt: time.Now()}
}
