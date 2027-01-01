package core

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/find"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Music from outside: somebody looks for songs in the sources that the administrator turned on, chooses them, and here they
// are taken one at a time and put in the library. YouTube often refuses the servers people rent: then a computer at home, with
// an OpenRegia of its own, can take the songs and send them here.

const (
	SourceYouTube  = "youtube"
	SourceJamendo  = "jamendo"
	SourceSubsonic = "subsonic"
	SourceHelping  = "helping" // not a place: another OpenRegia, whose songs are taken from here

	fetchWaiting = "waiting"
	fetchTaking  = "taking"
	fetchReady   = "ready"
	fetchError   = "error"

	fetchTime = 10 * time.Minute // for a song
	workWait  = 25 * time.Second // how long whoever helps waits for something to do, before asking again
)

type finder struct {
	program find.Program
	mu      sync.Mutex
	bell    chan struct{} // closed when there is something new to do
	seen    map[uint]time.Time
	doing   map[uint]context.CancelFunc // the songs that this computer is taking
}

// ring wakes up whoever waits for work.
func (f *finder) ring() {
	f.mu.Lock()
	if f.bell != nil {
		close(f.bell)
		f.bell = nil
	}
	f.mu.Unlock()
}

func (f *finder) wait() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bell == nil {
		f.bell = make(chan struct{})
	}
	return f.bell
}

// LastHelp tells when another computer last asked for something to take from a source.
func (a *App) LastHelp(source uint) *time.Time {
	a.find.mu.Lock()
	defer a.find.mu.Unlock()
	if t, ok := a.find.seen[source]; ok {
		return &t
	}
	return nil
}

func (a *App) source(m *model.MusicSource) find.Source {
	switch m.Kind {
	case SourceJamendo:
		return find.Jamendo{Client: a.outside(fetchTime), Key: m.Password}
	case SourceSubsonic:
		return find.Subsonic{Client: a.outside(fetchTime), Address: m.Address, User: m.User, Password: m.Password}
	}
	return find.YouTubeMusic{Program: &a.find.program}
}

// TrySource says whether a source answers. For YouTube Music it also gets the program that takes the songs.
func (a *App) TrySource(ctx context.Context, m *model.MusicSource) error {
	switch s := a.source(m).(type) {
	case interface{ Hello(context.Context) error }:
		return outsideErr(s.Hello(ctx))
	default:
		if m.Kind == SourceHelping {
			_, err := a.askWork(ctx, m, 0)
			return outsideErr(err)
		}
		if !m.Away {
			if err := a.find.program.Ensure(ctx); err != nil {
				return outsideErr(err)
			}
		}
		_, _, err := s.Search(ctx, "radio", "")
		return outsideErr(err)
	}
}

// outsideErr says in the language of people what went wrong outside.
func outsideErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, find.ErrRefused):
		return i18n.Err("youtube_does_not_serve_this_address")
	case errors.Is(err, find.ErrSlow):
		return i18n.Err("it_asks_to_slow_down")
	case errors.Is(err, find.ErrGone):
		return i18n.Err("this_song_cannot_be_taken_from_there")
	case errors.Is(err, find.ErrLarge):
		return i18n.Err("this_file_is_too_large")
	case errors.Is(err, find.ErrChanged):
		return i18n.Err("the_other_side_answers_in_a_new_way")
	case errors.Is(err, find.ErrLink):
		return i18n.Err("this_is_not_a_link_to_songs")
	}
	var m *i18n.Message
	if errors.As(err, &m) {
		return m
	}
	return i18n.Err("the_other_side_said", "error", Explain(err))
}

// Sources are the places where a station can look for music.
func (a *App) Sources() []model.MusicSource {
	out := []model.MusicSource{}
	a.DB.Where("is_enabled AND kind <> ?", SourceHelping).Order("id").Find(&out)
	return out
}

func (a *App) FindSource(id uint) (*model.MusicSource, error) {
	var m model.MusicSource
	err := a.DB.Where("is_enabled AND kind <> ?", SourceHelping).First(&m, id).Error
	return &m, err
}

func (a *App) SearchMusic(ctx context.Context, m *model.MusicSource, query, page string) (songs []find.Song, next string, err error) {
	songs, next, err = a.source(m).Search(ctx, query, page)
	return songs, next, outsideErr(err)
}

// SongsOf reads what is in a link.
func (a *App) SongsOf(ctx context.Context, link string) (*find.List, error) {
	l, err := find.Spotify(ctx, link)
	return l, outsideErr(err)
}

// Match is what a source has for a song that is wanted.
type Match struct {
	Found []find.Song `json:"found"` // the best one first
	Sure  bool        `json:"sure"`
	Error string      `json:"error,omitempty"`
}

const others = 5 // to choose from, when the first one is not right

func (a *App) MatchMusic(ctx context.Context, m *model.MusicSource, want find.Song) Match {
	who := ""
	if len(want.Artists) > 0 {
		who = " " + want.Artists[0]
	}
	l, _, err := a.source(m).Search(ctx, want.Title+who, "")
	best, sure := find.Best(want, l)
	// Many servers want every word they are asked for, and "Remastered 2011" is not on every copy.
	if short := find.Plain(want.Title); err == nil && sure < find.Enough && short != want.Title {
		var more []find.Song
		more, _, err = a.source(m).Search(ctx, short+who, "")
		for _, x := range more {
			if !slices.ContainsFunc(l, func(y find.Song) bool { return x.ID == y.ID }) {
				l = append(l, x)
			}
		}
		best, sure = find.Best(want, l)
	}
	if err != nil {
		return Match{Found: []find.Song{}, Error: i18n.Pack(outsideErr(err))}
	}
	if best > 0 {
		l[0], l[best] = l[best], l[0]
	}
	return Match{Found: l[:min(len(l), others)], Sure: best >= 0 && sure >= find.Enough}
}

// Owned tells which of these songs the library already has: the track, or 0.
func (a *App) Owned(storageID uint, songs []find.Song) []uint {
	out := make([]uint, len(songs))
	for i, s := range songs {
		first := find.Plain(s.Title)
		if first == "" {
			continue
		}
		var l []model.Media
		a.DB.Select("id", "title", "artist", "artists", "length").Where("storage_id = ? AND title ILIKE ?", storageID, Like(first)+"%").Limit(50).Find(&l)
		for _, m := range l {
			if find.Alike(s, find.Song{Title: m.Title, Artists: append(m.Artists, m.Artist), Seconds: m.Length}) > 0.85 {
				out[i] = m.ID
				break
			}
		}
	}
	return out
}

// Take puts some songs in line.
func (a *App) Take(l []model.Fetch) error {
	now := time.Now()
	for i := range l {
		l[i].Status, l[i].CreatedAt = fetchWaiting, now
	}
	if err := a.DB.CreateInBatches(&l, 200).Error; err != nil {
		return err
	}
	a.find.ring()
	return nil
}

// SourcesChanged wakes up whoever takes the songs.
func (a *App) SourcesChanged() { a.find.ring() }

// TakeAgain puts back in line what went wrong.
func (a *App) TakeAgain(station uint) {
	a.DB.Model(&model.Fetch{}).Where("station_id = ? AND status = ?", station, fetchError).Updates(map[string]any{"status": fetchWaiting, "error": ""})
	a.find.ring()
}

// nextFetch gives the first song in line, of the sources that this computer takes or of those that another one does.
func (a *App) nextFetch(away bool, only uint) *model.Fetch {
	var f model.Fetch
	q := a.DB.Where("status = ? AND source_id IN (SELECT id FROM music_sources WHERE is_enabled AND away = ? AND (? = 0 OR id = ?))", fetchWaiting, away, only, only).Order("id").Limit(1).Find(&f)
	if q.Error != nil || q.RowsAffected == 0 {
		return nil
	}
	now := time.Now()
	if a.DB.Model(&model.Fetch{}).Where("id = ? AND status = ?", f.ID, fetchWaiting).Updates(map[string]any{"status": fetchTaking, "taken_at": now}).RowsAffected == 0 {
		return nil // somebody took it back in the meantime
	}
	return &f
}

// owned closes a song that the library has already: a second copy would be of no use, but the playlist gets it.
func (a *App) owned(f *model.Fetch) bool {
	var st model.Station
	if a.DB.First(&st, f.StationID).Error != nil {
		return false
	}
	var id uint // the same song of the same place, or else one that is like it
	a.DB.Raw("SELECT m.id FROM fetches f JOIN media m ON m.id = f.media_id WHERE f.source_id = ? AND f.ref = ? AND f.status = ? AND m.storage_id = ? ORDER BY f.id DESC LIMIT 1", f.SourceID, f.Ref, fetchReady, st.MediaStorageID).Scan(&id)
	if id == 0 {
		id = a.Owned(st.MediaStorageID, []find.Song{{Title: f.Title, Artists: f.Artists, Seconds: f.Seconds}})[0]
	}
	if id == 0 {
		return false
	}
	a.intoPlaylist(f, id)
	a.DB.Model(&model.Fetch{}).Where("id = ?", f.ID).Updates(map[string]any{"status": fetchReady, "error": "", "media_id": id})
	a.Bus.Publish(f.StationID, "find", nil, false)
	return true
}

func (a *App) intoPlaylist(f *model.Fetch, media uint) {
	var p model.Playlist
	if f.PlaylistID != nil && a.DB.Where("station_id = ? AND source = ?", f.StationID, model.SourceSongs).First(&p, *f.PlaylistID).Error == nil {
		a.AddToPlaylist(p.ID, []uint{media}, false)
		a.Engine(f.StationID).MarkDirty()
	}
}

// DropFetches takes songs off the list: one, all, or only those that are over. The one that is arriving stops too.
func (a *App) DropFetches(station, only uint, over bool) error {
	q := a.DB.Where("station_id = ?", station)
	if only != 0 {
		q = q.Where("id = ?", only)
	}
	if over {
		q = q.Where("status IN ?", []string{fetchReady, fetchError})
	}
	var gone []model.Fetch
	if err := q.Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}}}).Delete(&gone).Error; err != nil {
		return err
	}
	a.find.mu.Lock()
	for _, f := range gone {
		if stop := a.find.doing[f.ID]; stop != nil {
			stop()
		}
	}
	a.find.mu.Unlock()
	a.Bus.Publish(station, "find", nil, false)
	return nil
}

func (a *App) runFinder() {
	a.DB.Model(&model.Fetch{}).Where("status = ?", fetchTaking).Update("status", fetchWaiting) // the server stopped halfway
	for {
		bell := a.find.wait()
		if a.Passive() {
			bell = nil
		} else if f := a.nextFetch(false, 0); f != nil {
			a.safely("find", func() { a.take(f) })
			continue
		}
		select {
		case <-a.ctx.Done():
			return
		case <-bell:
		case <-time.After(5 * time.Minute): // something may have been left behind
			if !a.Passive() {
				a.DB.Model(&model.Fetch{}).Where("status = ? AND taken_at < ?", fetchTaking, time.Now().Add(-2*fetchTime)).Update("status", fetchWaiting)
			}
		}
	}
}

func (a *App) take(f *model.Fetch) {
	ctx, cancel := context.WithTimeout(a.ctx, fetchTime)
	defer cancel()
	a.find.mu.Lock()
	if a.find.doing == nil {
		a.find.doing = map[uint]context.CancelFunc{}
	}
	a.find.doing[f.ID] = cancel
	a.find.mu.Unlock()
	defer func() {
		a.find.mu.Lock()
		delete(a.find.doing, f.ID)
		a.find.mu.Unlock()
	}()
	if a.owned(f) {
		return
	}
	m, err := a.FindSource(f.SourceID)
	if err != nil {
		a.fetched(f, "", i18n.Err("this_source_is_off"))
		return
	}
	dir, err := os.MkdirTemp(a.Path("tmp"), "find-*")
	if err != nil {
		a.fetched(f, "", err)
		return
	}
	defer os.RemoveAll(dir)
	file, err := a.source(m).Fetch(ctx, f.Ref, dir)
	a.fetched(f, file, err)
	if m.Kind == SourceYouTube { // one song after the other, without haste
		select {
		case <-a.ctx.Done():
		case <-time.After(4*time.Second + rand.N(4*time.Second)):
		}
	}
}

// fetched closes a song: it goes in the library, or the reason why it cannot is written down.
func (a *App) fetched(f *model.Fetch, file string, err error) {
	if a.ctx.Err() != nil { // the server is stopping: it starts again from here
		return
	}
	if a.DB.Select("id").Limit(1).Find(&model.Fetch{}, f.ID).RowsAffected == 0 { // somebody changed their mind while it was arriving
		return
	}
	refused := errors.Is(err, find.ErrRefused)
	var m *model.Media
	if err == nil {
		m, err = a.keepFetch(f, file)
	} else {
		err = outsideErr(err)
	}
	set := map[string]any{"status": fetchReady, "error": ""}
	if err != nil {
		slog.Warn("a song was not taken", "id", f.ID, "err", err)
		set = map[string]any{"status": fetchError, "error": i18n.Pack(err)}
	} else {
		set["media_id"] = m.ID
	}
	a.DB.Model(&model.Fetch{}).Where("id = ?", f.ID).Updates(set)
	if refused { // the others would hear the same answer
		a.DB.Model(&model.Fetch{}).Where("source_id = ? AND status = ?", f.SourceID, fetchWaiting).Updates(set)
	}
	a.Bus.Publish(f.StationID, "find", nil, false)
}

// keepFetch puts the file of a song in the library, with its name, its cover and its playlist.
func (a *App) keepFetch(f *model.Fetch, file string) (*model.Media, error) {
	var st model.Station
	if err := a.DB.First(&st, f.StationID).Error; err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(file), ".webm") { // the same sound, in the file that players and the library like more
		if to := strings.TrimSuffix(file, filepath.Ext(file)) + ".opus"; audio.Rewrap(file, to) == nil {
			file = to
		}
	}
	info, err := audio.Probe(file)
	if err != nil {
		return nil, i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	if ext := strings.ToLower(filepath.Ext(file)); f.MP3 && ext != ".mp3" {
		to := filepath.Join(filepath.Dir(file), "loud.mp3")
		if err := audio.Convert(file, to, "mp3", 320); err != nil {
			return nil, err
		}
		file = to
	}
	if info.Tags["title"] == "" || f.MP3 {
		tags := map[string]string{"title": f.Title, "artist": strings.Join(f.Artists, ", "), "artists": strings.Join(f.Artists, "; "), "album": f.Album}
		if to := filepath.Join(filepath.Dir(file), "named"+filepath.Ext(file)); audio.WriteTags(file, to, tags, "") == nil {
			file = to
		}
	}
	d, err := a.Driver(st.MediaStorageID)
	if err != nil {
		return nil, err
	}
	name := f.Title
	if len(f.Artists) > 0 {
		name = f.Artists[0] + " - " + name
	}
	dst, err := FreeName(d, storage.Clean(path.Join(f.Folder, SafeName(Clip(name, 150))+filepath.Ext(file))))
	if err != nil {
		return nil, err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, file)
	if err != nil {
		return nil, err
	}
	if m.ArtAt == 0 && f.Cover != "" {
		a.coverFrom(m, f.Cover)
	}
	a.intoPlaylist(f, m.ID)
	return m, nil
}

// coverFrom takes the cover of a track from an address. Without it, the track is fine all the same.
func (a *App) coverFrom(m *model.Media, address string) {
	res, err := a.outside(30 * time.Second).Get(address)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || a.SaveImage(res.Body, a.MediaArt(m), 1200) != nil {
		return
	}
	m.ArtAt = time.Now().Unix()
	a.DB.Model(m).Update("art_at", m.ArtAt)
	if err := a.SaveTags(m, true); err != nil {
		slog.Debug("the cover stays out of the file", "track", m.ID, "err", err)
	}
}

// ---------------------------------------------------------------- a computer that helps

// Errand is a song that somebody else has to take.
type Errand struct {
	ID  uint   `json:"id"`
	Ref string `json:"ref"`
}

// Helped finds the source that a code belongs to.
func (a *App) Helped(code string) *model.MusicSource {
	var l []model.MusicSource
	a.DB.Where("is_enabled AND away AND kind = ?", SourceYouTube).Find(&l)
	for i := range l {
		if code != "" && subtle.ConstantTimeCompare([]byte(l[i].Password), []byte(code)) == 1 {
			return &l[i]
		}
	}
	return nil
}

// WorkFor gives whoever helps the next song, or nil after a while without any.
func (a *App) WorkFor(ctx context.Context, m *model.MusicSource, wait time.Duration) *Errand {
	end := time.After(wait)
	for {
		a.find.mu.Lock()
		if a.find.seen == nil {
			a.find.seen = map[uint]time.Time{}
		}
		a.find.seen[m.ID] = time.Now()
		a.find.mu.Unlock()
		bell := a.find.wait()
		if wait > 0 {
			for f := a.nextFetch(true, m.ID); f != nil; f = a.nextFetch(true, m.ID) {
				if !a.owned(f) {
					return &Errand{f.ID, f.Ref}
				}
			}
		}
		select {
		case <-bell:
		case <-end:
			return nil
		case <-ctx.Done():
			return nil
		case <-a.ctx.Done():
			return nil
		}
	}
}

// reasons are what can go wrong elsewhere, as they travel.
var reasons = map[string]error{"refused": find.ErrRefused, "gone": find.ErrGone, "large": find.ErrLarge}

// WorkDone receives a song from whoever helps, or why there is none.
func (a *App) WorkDone(m *model.MusicSource, id uint, reason, ext string, body io.Reader) error {
	var f model.Fetch
	if err := a.DB.Where("source_id = ? AND status = ?", m.ID, fetchTaking).First(&f, id).Error; err != nil {
		return err
	}
	if reason != "" {
		err := reasons[reason]
		if err == nil {
			err = errors.New(Clip(OneLine(reason), 200))
		}
		a.fetched(&f, "", err)
		return nil
	}
	if ext = strings.ToLower(filepath.Ext("x" + ext)); !audio.IsAudio("x" + ext) { // only the end of the name: it could say to go elsewhere
		return i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	dir, err := os.MkdirTemp(a.Path("tmp"), "find-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	to, err := os.Create(filepath.Join(dir, "song"+ext))
	if err != nil {
		return err
	}
	n, err := io.Copy(to, io.LimitReader(body, find.FileMax+1))
	if err = errors.Join(err, to.Close()); err != nil {
		return err
	}
	if n > find.FileMax {
		err = find.ErrLarge
	}
	a.fetched(&f, to.Name(), err)
	return nil
}

// askWork asks another OpenRegia for a song to take. nil: there is none now.
func (a *App) askWork(ctx context.Context, m *model.MusicSource, wait time.Duration) (*Errand, error) {
	ctx, cancel := context.WithTimeout(ctx, wait+20*time.Second)
	defer cancel()
	res, err := a.workCall(ctx, m, http.MethodGet, "?wait="+strconv.Itoa(int(wait.Seconds())), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	var w Errand
	return &w, json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&w)
}

func (a *App) workCall(ctx context.Context, m *model.MusicSource, method, rest string, body io.Reader) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(m.Address, "/")+"/api/find/work"+rest, body)
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Code", m.Password)
	res, err := a.outside(fetchTime).Do(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		res.Body.Close()
		if res.StatusCode == http.StatusUnauthorized {
			return nil, i18n.Err("that_server_does_not_know_this_code")
		}
		return nil, errors.New(res.Status)
	}
	return res, nil
}

// runHelper takes songs for another OpenRegia, when this computer was asked to.
func (a *App) runHelper() {
	for a.ctx.Err() == nil {
		bell := a.find.wait()
		var m model.MusicSource
		if a.Passive() || a.DB.Where("is_enabled AND kind = ?", SourceHelping).Order("id").Limit(1).Find(&m).RowsAffected == 0 {
			select {
			case <-a.ctx.Done():
			case <-bell:
			case <-time.After(5 * time.Minute):
			}
			continue
		}
		w, err := a.askWork(a.ctx, &m, workWait)
		if err != nil {
			a.pause(time.Minute)
			continue
		}
		if w != nil && w.ID != 0 {
			a.safely("helper", func() { a.help(&m, w) })
			a.pause(4*time.Second + rand.N(4*time.Second))
		}
	}
}

func (a *App) pause(d time.Duration) {
	select {
	case <-a.ctx.Done():
	case <-time.After(d):
	}
}

func (a *App) help(m *model.MusicSource, w *Errand) {
	ctx, cancel := context.WithTimeout(a.ctx, fetchTime)
	defer cancel()
	dir, err := os.MkdirTemp(a.Path("tmp"), "find-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	file, err := find.YouTubeMusic{Program: &a.find.program}.Fetch(ctx, w.Ref, dir)
	q, body := url.Values{}, []byte(nil)
	if err == nil {
		q.Set("ext", filepath.Ext(file))
		body, err = os.ReadFile(file)
	}
	if err != nil {
		q.Set("error", err.Error())
		for k, x := range reasons {
			if errors.Is(err, x) {
				q.Set("error", k)
			}
		}
	}
	for range 3 { // the network may be having a bad moment
		res, err := a.workCall(ctx, m, http.MethodPost, "/"+utoa(w.ID)+"?"+q.Encode(), bytes.NewReader(body))
		if err == nil {
			res.Body.Close()
			return
		}
		slog.Warn("a song was not sent", "err", err)
		a.pause(5 * time.Second)
	}
}
