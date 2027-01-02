package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (a *App) Driver(storageID uint) (storage.Driver, error) {
	var l model.StorageLocation
	if err := a.DB.First(&l, storageID).Error; err != nil {
		return nil, i18n.Err("storage_not_found")
	}
	d, err := a.Store.For(&l)
	if l.MirrorID == 0 || err != nil {
		return d, err
	}
	var m model.StorageLocation
	if a.DB.First(&m, l.MirrorID).Error != nil {
		return d, nil
	}
	c, err := a.Store.For(&m)
	if err != nil {
		return d, nil
	}
	return a.Store.Mirrored(l.ID, d, c), nil
}

func (a *App) MediaArt(m *model.Media) string     { return a.Path("art", "media", m.UniqueID+".jpg") }
func (a *App) waveformPath(m *model.Media) string { return a.Path("waveforms", m.UniqueID+".json") }

var errBusy = i18n.Err("a_scan_is_already_running")

type syncState struct {
	mu   sync.Mutex
	busy map[uint]bool
}

func (s *syncState) lock(id uint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy == nil {
		s.busy = map[uint]bool{}
	}
	if s.busy[id] {
		return false
	}
	s.busy[id] = true
	return true
}
func (s *syncState) unlock(id uint) { s.mu.Lock(); delete(s.busy, id); s.mu.Unlock() }

var syncing syncState

// moves counts what changes place in a storage. While something moves, for a moment the file is already in the new place and
// the library still says the old one: a scan that looked just then would take the tracks away, with their playlists.
type moves struct {
	sync.Mutex
	n int
}

var inMotion sync.Map // by storage

func movesIn(storage uint) *moves {
	m, _ := inMotion.LoadOrStore(storage, &moves{})
	return m.(*moves)
}

// still tells how many there have been, when nothing is moving right now.
func (m *moves) still() (n int, ok bool) {
	if ok = m.TryLock(); ok {
		n = m.n
		m.Unlock()
	}
	return n, ok
}

// undated is the date of a file that we moved: on S3 it gets a new one, which does not mean that it has changed.
const undated = -1

type SyncResult struct {
	Found, Added, Updated, Moved, Removed, Failed int
	Fresh                                         int // just written: left to the next round
	Kept                                          int // not found, but so many that it must be the disk
}

// SyncStorage brings the database in line with the files.
//
// Three precautions: if the storage does not respond, or is suddenly empty, nothing is deleted, and a file
// just written (upload still in progress) is left to the next round.
func (a *App) SyncStorage(id uint) (*SyncResult, error) { return a.syncStorage(id, false) }

// syncStorage takes the files that have just arrived too when they are complete: otherwise somebody could still be
// uploading them.
func (a *App) syncStorage(id uint, complete bool) (*SyncResult, error) {
	if !syncing.lock(id) {
		return nil, errBusy
	}
	defer syncing.unlock(id)
	d, err := a.Driver(id)
	if err != nil {
		return nil, err
	}
	mv := movesIn(id)
	before, still := mv.still()
	if !still {
		return nil, errBusy
	}
	files := map[string]storage.Info{}
	var used int64
	err = d.Walk(a.ctx, func(i storage.Info) error {
		if !i.Dir {
			used += i.Size
			if audio.IsAudio(i.Path) {
				files[i.Path] = i
			}
		}
		return nil
	})
	if err != nil {
		return nil, i18n.Err("the_storage_cant_be_read_nothing", "error", err)
	}
	a.DB.Model(&model.StorageLocation{}).Where("id = ?", id).Update("used_bytes", used)
	res := &SyncResult{Found: len(files)}

	var known []model.Media
	a.DB.Select("id", "path", "mtime", "size", "unique_id").Where("storage_id = ?", id).Find(&known)
	if n, still := mv.still(); !still || n != before { // what was read is half old and half new: the next round will tell
		return nil, errBusy
	}
	var bad []model.UnprocessableMedia
	a.DB.Where("storage_id = ?", id).Find(&bad)
	badAt := map[string]int64{}
	for _, b := range bad {
		if _, ok := files[b.Path]; !ok {
			a.DB.Delete(&b)
		} else {
			badAt[b.Path] = b.Mtime
		}
	}
	type job struct {
		info storage.Info
		m    *model.Media
	}
	var jobs []job
	var missing []model.Media
	seen := map[string]bool{}
	for i := range known {
		k := known[i]
		f, ok := files[k.Path]
		if !ok {
			missing = append(missing, k)
			continue
		}
		seen[k.Path] = true
		if k.Mtime == undated && f.Size == k.Size {
			a.DB.Model(&k).UpdateColumn("mtime", f.Mtime)
			continue
		}
		if badAt[k.Path] == f.Mtime && f.Mtime != 0 { // damaged, and already looked at
			continue
		}
		if f.Mtime != k.Mtime || f.Size != k.Size {
			jobs = append(jobs, job{f, &k})
			res.Updated++
		}
	}
	bySig := map[string][]model.Media{}
	for _, m := range missing {
		s := fmt.Sprint(m.Size, "|", m.Mtime)
		bySig[s] = append(bySig[s], m)
	}
	gone := map[uint]bool{}
	for _, m := range missing {
		gone[m.ID] = true
	}
	for p, f := range files {
		if seen[p] || badAt[p] == f.Mtime && f.Mtime != 0 {
			continue
		}
		if !complete && d.IsLocal() && time.Since(time.Unix(f.Mtime, 0)) < 8*time.Second {
			res.Fresh++
			continue
		}
		// File moved from outside the management area: same size and same date. Its details are kept,
		// with playlists, history and cue points, instead of being created from scratch.
		if c := bySig[fmt.Sprint(f.Size, "|", f.Mtime)]; len(c) == 1 && gone[c[0].ID] {
			a.DB.Model(&model.Media{}).Where("id = ?", c[0].ID).Update("path", p)
			delete(gone, c[0].ID)
			a.relinkFolders(id, []model.Media{{ID: c[0].ID, Path: p}})
			res.Moved++
			continue
		}
		jobs = append(jobs, job{f, nil})
		res.Added++
	}
	// Almost nothing is left of the library: a disk that was not mounted, most likely. Without the tracks, their places in the
	// playlists, their points and everything written by hand would be lost for good.
	if len(files)*10 < len(known) {
		res.Kept = len(gone)
		clear(gone)
	}
	sem := make(chan struct{}, a.upTo(min(4, runtime.NumCPU()/2)))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, j := range jobs {
		if a.ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer caught("media")
			defer func() { <-sem; wg.Done() }()
			if _, err := a.ImportFile(id, j.info.Path); err != nil {
				mu.Lock()
				res.Failed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for part := range slices.Chunk(slices.Collect(maps.Keys(gone)), 100) { // a few at a time: whoever wants to move something waits
		mv.Lock()
		var now []model.Media // meanwhile the file may have been moved from the management area: check again
		a.DB.Select("id", "path").Where("id IN ?", part).Find(&now)
		ids, ok := lost(d, now)
		a.removeMedia(ids)
		mv.Unlock()
		if res.Removed += len(ids); !ok {
			break
		}
	}
	if res.Added+res.Updated+res.Moved+res.Removed > 0 {
		a.storageChanged(id)
	}
	return res, nil
}

// lost tells which files are certainly no longer there. false: the storage stopped answering, and the others stay as they are.
func lost(d storage.Driver, ms []model.Media) (ids []uint, ok bool) {
	for _, m := range ms {
		if _, err := d.Stat(m.Path); storage.Missing(err) {
			ids = append(ids, m.ID)
		} else if err != nil && !errors.Is(err, fs.ErrPermission) {
			return ids, false
		}
	}
	return ids, true
}

func (a *App) storageStations(id uint) []uint {
	var ids []uint
	a.DB.Model(&model.Station{}).Where("media_storage_id = ?", id).Pluck("id", &ids)
	return ids
}

func (a *App) storageChanged(id uint) {
	for _, s := range a.storageStations(id) {
		a.Engine(s).MarkDirty()
		a.Bus.Publish(s, "media", nil, false)
	}
	a.smartLater()
}

// ForgetTracks takes the tracks of a storage out of the library, with what was kept for them.
func (a *App) ForgetTracks(storageID uint) {
	var ids []uint
	a.DB.Model(&model.Media{}).Where("storage_id = ?", storageID).Pluck("id", &ids)
	a.removeMedia(ids)
}

func (a *App) removeMedia(ids []uint) {
	for part := range slices.Chunk(ids, 1000) {
		var ms []model.Media
		a.DB.Select("id", "unique_id").Where("id IN ?", part).Find(&ms)
		// The report for the collecting societies is made later: who wrote a track that was played must still be there.
		a.DB.Exec(`INSERT INTO past_credits (media_id, composer, label, isrc) SELECT id, composer, label, isrc FROM media m
			WHERE id IN ? AND (composer <> '' OR label <> '' OR isrc <> '') AND (EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = m.id) OR EXISTS (SELECT 1 FROM instead_plays h WHERE h.media_id = m.id))
			ON CONFLICT (media_id) DO UPDATE SET composer = excluded.composer, label = excluded.label, isrc = excluded.isrc`, part)
		if a.DB.Where("id IN ?", part).Delete(&model.Media{}).Error != nil {
			continue
		}
		a.DB.Exec(`UPDATE episodes SET media_id = NULL, media_name = '', size = 0, length = 0 WHERE media_id IN ?`, part) // without sound they are not published
		for i := range ms {
			a.discardLocal(a.MediaArt(&ms[i]))
			a.discardLocal(a.proposedArt(&ms[i]))
			os.Remove(a.waveformPath(&ms[i]))
			os.Remove(a.printPath(&ms[i]))
		}
	}
}

func firstTag(t map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := OneLine(strings.ReplaceAll(strings.Trim(t[k], "\x00 "), "\x00", "; ")); v != "" {
			return v
		}
	}
	return ""
}

// ImportFile reads a file and creates or updates its details. Cue points, fades, playlists
// and volume chosen by the user are never overwritten.
func (a *App) ImportFile(storageID uint, p string) (*model.Media, error) {
	d, err := a.Driver(storageID)
	if err != nil {
		return nil, err
	}
	info, err := d.Stat(p)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*model.Media, error) {
		a.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "storage_id"}, {Name: "path"}}, DoUpdates: clause.AssignmentColumns([]string{"mtime", "error"})}).
			Create(&model.UnprocessableMedia{StorageID: storageID, Path: p, Mtime: info.Mtime, Error: i18n.Pack(err), CreatedAt: time.Now()})
		return nil, err
	}
	local, err := d.Local(p)
	if err != nil {
		return nil, err
	}
	pr, err := audio.Probe(local)
	if err != nil {
		return fail(err)
	}
	var m model.Media
	err = a.DB.Where("storage_id = ? AND path = ?", storageID, p).First(&m).Error
	isNew := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !isNew {
		return nil, err
	}
	if isNew {
		m = model.Media{StorageID: storageID, Path: p, UniqueID: strings.ToLower(HashToken(Token(16))[:24]), UploadedAt: time.Now(), Custom: map[string]string{}}
	}
	t := pr.Tags
	title := firstTag(t, "title")
	creditTags(t, title, &m)
	m.Title = title
	m.Album, m.Genre = firstTag(t, "album"), firstTag(t, "genre")
	m.ISRC = firstTag(t, "isrc", "tsrc")
	m.Year = firstTag(t, "date", "year", "tyer")
	m.Year = Clip(m.Year, 4)
	m.Label, m.Composer = firstTag(t, "publisher", "label", "organization", "tpub"), firstTag(t, "composer", "tcom")
	for k, v := range t {
		if audio.IsWords(k) {
			m.Lyrics = Clean(v)
		}
	}
	if m.Title == "" { // without tags the file name is used, trying "Artist - Title"
		name := strings.TrimSuffix(path.Base(p), path.Ext(p))
		if ar, ti, ok := strings.Cut(name, " - "); ok && m.Artist == "" {
			m.Artist, m.Title = strings.TrimSpace(ar), strings.TrimSpace(ti)
			m.Artists = SplitArtists(m.Artist)
		} else {
			m.Title = strings.ReplaceAll(name, "_", " ")
		}
		m.Artists = withGuests(m.Artists, m.Title)
	}
	if m.Custom == nil {
		m.Custom = map[string]string{}
	}
	var fields []model.CustomField
	a.DB.Where("auto_tag <> ''").Find(&fields)
	for _, f := range fields {
		if v := firstTag(t, strings.ToLower(f.AutoTag)); v != "" {
			m.Custom[f.ShortName] = v
		}
	}
	if m.Size != info.Size || m.Length != pr.Duration || m.Mtime != info.Mtime { // today's news are as long as yesterday's
		m.Analyzed, m.Measured, m.BPM, m.Key, m.Beats = false, false, 0, "", model.MediaBeats{}
		os.Remove(a.waveformPath(&m))
		a.forgetSound(&m)
	}
	m.Length, m.Size, m.Mtime, m.SongID = pr.Duration, info.Size, info.Mtime, SongID(m.Artist, m.Title)
	m.HasVideo = pr.HasVideo
	if pr.HasArt || pr.HasVideo && m.ArtAt == 0 {
		if err := audio.ExtractArt(local, a.MediaArt(&m), pr); err == nil {
			m.ArtAt = time.Now().Unix()
		} // a broken cover must not prevent the track from playing
	}
	if err := a.DB.Save(&m).Error; err != nil {
		return nil, err
	}
	a.DB.Where("storage_id = ? AND path = ?", storageID, p).Delete(&model.UnprocessableMedia{})
	if isNew {
		a.relinkFolders(storageID, []model.Media{m})
	}
	if !m.Analyzed {
		a.Jobs.Analyze(m.ID)
	}
	return &m, nil
}

func (a *App) analyzeMedia(id uint) {
	var m model.Media
	if a.DB.First(&m, id).Error != nil || m.Analyzed {
		return
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return
	}
	p, err := d.Local(m.Path)
	if err != nil {
		return
	}
	up := map[string]any{"analyzed": true}
	var r *audio.Analysis
	wanted := a.wantsXray(&m)
	if wanted && !a.calm() {
		defer func() { go a.takeXrays(m.StorageID) }() // it waits for its moment
	} else if wanted { // everything in one pass
		var x *audio.Examined
		if x, err = a.examine(a.ctx, &m, p, true); err == nil {
			r = x.Analysis
		}
	}
	if r == nil {
		r, err = audio.Analyze(a.aside(a.ctx), p, m.Length)
	}
	if a.ctx.Err() != nil { // it was stopped halfway: the next time
		return
	}
	if err == nil {
		up["loudness"], up["true_peak"], up["auto_cue_in"], up["auto_cue_out"] = r.Loudness, r.TruePeak, r.CueIn, r.CueOut
	} else {
		slog.Warn("analysis failed", "file", m.Path, "err", err)
	}
	a.DB.Model(&m).Updates(up)
	a.measureLater(id)
	a.huntAgain(m.StorageID)
}

// relinkFolders updates the playlists linked to folders when some files arrive or move. Only id and path of the tracks matter.
func (a *App) relinkFolders(storageID uint, tracks []model.Media) {
	var fs []model.PlaylistFolder
	a.DB.Raw(`SELECT f.* FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = ? ORDER BY f.id`, storageID).Scan(&fs)
	belongs := func(path, folder string) bool { return storage.Under(path, folder) && (folder != "" || !IsApart(path)) }
	for part := range slices.Chunk(tracks, 1000) {
		ids, paths := make([]uint, len(part)), make(map[uint]string, len(part))
		for i, m := range part {
			ids[i], paths[m.ID] = m.ID, m.Path
		}
		var links []model.PlaylistMedia
		a.DB.Select("id", "playlist_id", "media_id", "from_folder").Where("media_id IN ?", ids).Find(&links)
		var wrong []uint
		in := make(map[[2]uint]bool, len(links)) // already there: with the music of all the stations it is almost everything
		for _, l := range links {
			if in[[2]uint{l.PlaylistID, l.MediaID}] = true; l.FromFolder && !slices.ContainsFunc(fs, func(f model.PlaylistFolder) bool {
				return f.PlaylistID == l.PlaylistID && belongs(paths[l.MediaID], f.Path)
			}) {
				wrong = append(wrong, l.ID)
			}
		}
		if len(wrong) > 0 {
			a.DB.Where("id IN ?", wrong).Delete(&model.PlaylistMedia{})
		}
		for _, f := range fs {
			var add []uint
			for _, m := range part {
				if belongs(m.Path, f.Path) && !in[[2]uint{f.PlaylistID, m.ID}] {
					add = append(add, m.ID)
				}
			}
			a.AddToPlaylist(f.PlaylistID, add, true)
		}
	}
	a.dropJingles(fs)
}

// VoiceDir collects the clips recorded in the studio. They never enter a playlist by
// themselves.
const VoiceDir = "Voice clips"

func IsVoice(p string) bool {
	return strings.HasPrefix(p, VoiceDir+"/") || strings.HasPrefix(p, "Voci/") // folder used by version 1.0
}

// aside are the folders of what goes on air only when somebody says so: what is said, the shows recorded in pieces, what the editing
// desk makes, the effects, the installments and the moments of the past.
var aside = []string{VoiceDir, "Voci", PreparedDir, ReelDir, EffectsDir, SerialDir, PastDir}

// IsApart tells the files that a playlist of all the music leaves out.
func IsApart(p string) bool {
	return slices.ContainsFunc(aside, func(dir string) bool { return strings.HasPrefix(p, dir+"/") })
}

// dropJingles takes out of the "all the music" playlists (linked to the root of the storage)
// whatever is a jingle in the same station: otherwise it would also play as a track.
func (a *App) dropJingles(fs []model.PlaylistFolder) {
	for _, f := range fs {
		if f.Path == "" {
			a.DB.Exec(`DELETE FROM playlist_media pm USING playlists p WHERE p.id = pm.playlist_id AND p.id = ? AND NOT p.is_jingle AND pm.from_folder AND EXISTS (
				SELECT 1 FROM playlist_media j JOIN playlists jp ON jp.id = j.playlist_id WHERE j.media_id = pm.media_id AND jp.station_id = p.station_id AND jp.is_jingle)`, f.PlaylistID)
		}
	}
	// A track of the listening test stays out of every folder: the station has yet to decide, or has decided. A jingle made from a sentence is never a song.
	a.DB.Exec(`DELETE FROM playlist_media pm USING playlists p, auditions x WHERE p.id = pm.playlist_id AND pm.from_folder AND x.media_id = pm.media_id AND x.station_id = p.station_id`)
	a.DB.Exec(`DELETE FROM playlist_media pm USING playlists p, playlist_folders f, jingles g WHERE p.id = pm.playlist_id AND NOT p.is_jingle AND pm.from_folder AND f.playlist_id = p.id AND f.path = '' AND g.media_id = pm.media_id`)
}

// DropJingles does the same for every playlist of a station.
func (a *App) DropJingles(station uint) {
	var fs []model.PlaylistFolder
	a.DB.Raw(`SELECT f.* FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id WHERE p.station_id = ? AND f.path = ''`, station).Scan(&fs)
	a.dropJingles(fs)
}

// Relink checks the linked folders again for the tracks that left a playlist.
func (a *App) Relink(media []uint) {
	byStorage := map[uint][]model.Media{}
	for part := range slices.Chunk(media, 1000) {
		var ms []model.Media
		a.DB.Select("id", "path", "storage_id").Where("id IN ?", part).Order("id").Find(&ms)
		for _, m := range ms {
			byStorage[m.StorageID] = append(byStorage[m.StorageID], m)
		}
	}
	for id, ms := range byStorage {
		a.relinkFolders(id, ms)
	}
}

func (a *App) AddToPlaylist(pid uint, media []uint, folder bool) int64 {
	if len(media) == 0 {
		return 0
	}
	var last int
	a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", pid).Select("coalesce(max(position),0)").Scan(&last)
	r := newRand()
	var rows []model.PlaylistMedia
	for i, m := range media {
		rows = append(rows, model.PlaylistMedia{PlaylistID: pid, MediaID: m, Position: last + i + 1, ShufflePos: r.Intn(2000000000), Pending: true, FromFolder: folder})
	}
	return a.DB.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 500).RowsAffected
}

// SyncFolder links to a playlist every track already in a folder.
func (a *App) SyncFolder(storageID, playlist uint, dir string) int64 {
	var ms []model.Media
	a.DB.Select("id", "path").Where("storage_id = ?", storageID).Order("path").Find(&ms)
	var ids []uint
	for _, m := range ms {
		if storage.Under(m.Path, dir) && !(dir == "" && IsApart(m.Path)) {
			ids = append(ids, m.ID)
		}
	}
	return a.AddToPlaylist(playlist, ids, true)
}

// StoreUpload moves a fully received file to the storage.
func (a *App) StoreUpload(storageID uint, dst, tmp string) (*model.Media, error) {
	var l model.StorageLocation
	if err := a.DB.First(&l, storageID).Error; err != nil {
		return nil, err
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		return nil, err
	}
	if l.QuotaBytes > 0 && l.UsedBytes+fi.Size() > l.QuotaBytes {
		return nil, i18n.Err("no_space_left_the_storage_has")
	}
	d, err := a.Store.For(&l)
	if err != nil {
		return nil, err
	}
	// Checked before saving: an invalid file is not left orphaned in the storage.
	if _, err := audio.Probe(tmp); err != nil {
		return nil, i18n.Err("the_file_isnt_valid_audio_or_its_damaged")
	}
	if err := d.Put(dst, tmp); err != nil {
		return nil, err
	}
	a.DB.Model(&l).Update("used_bytes", modelExpr(fmt.Sprintf("used_bytes + %d", fi.Size())))
	m, err := a.ImportFile(storageID, dst)
	if err == nil {
		a.storageChanged(storageID)
	}
	return m, err
}

// SaveTags writes the details edited in the management area back to the file. With the cover, also when it has just been taken away.
func (a *App) SaveTags(m *model.Media, withArt bool) error {
	if m.HasVideo { // rewriting a video would be slow, and its picture is not a cover
		return nil
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return err
	}
	src, err := d.Local(m.Path)
	if err != nil {
		return err
	}
	tmp := a.Path("tmp", Token(8)+strings.ToLower(path.Ext(m.Path)))
	defer os.Remove(tmp)
	tags := map[string]string{"title": m.Title, "artist": m.Artist, "album": m.Album, "genre": m.Genre, "date": m.Year, "composer": m.Composer, "publisher": m.Label}
	tags["ARTISTS"] = ""                                                                          // an old list goes away
	if len(m.Artists) > 1 || len(withGuests(SplitArtists(m.Artist), m.Title)) != len(m.Artists) { // also a single one, when it looks like there are more
		tags["ARTISTS"] = strings.Join(m.Artists, ";")
	}
	tags["lyrics"] = m.Lyrics
	if strings.ToLower(path.Ext(m.Path)) == ".mp3" {
		tags["TSRC"] = m.ISRC
	} else {
		tags["ISRC"] = m.ISRC
	}
	art := ""
	if withArt && m.ArtAt > 0 {
		art = a.MediaArt(m)
	} else if withArt {
		art = audio.NoCover
	}
	if err := audio.WriteTags(src, tmp, tags, art); err != nil {
		return err
	}
	if err := d.Put(m.Path, tmp); err != nil {
		return err
	}
	i, err := d.Stat(m.Path)
	if err != nil {
		return err
	}
	return a.DB.Model(m).Updates(map[string]any{"mtime": i.Mtime, "size": i.Size}).Error
}

func (a *App) Waveform(m *model.Media) ([]byte, error) {
	p := a.waveformPath(m)
	if b, err := os.ReadFile(p); err == nil {
		return b, nil
	}
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return nil, err
	}
	local, err := d.Local(m.Path)
	if err != nil {
		return nil, err
	}
	pts, err := audio.Waveform(local, waves, m.Length)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(pts)
	_ = os.WriteFile(p, b, 0o644)
	return b, nil
}

// SaveImage converts an uploaded image to what the name of `dst` says: .jpg, .png or .webp.
func (a *App) SaveImage(r io.Reader, dst string, max int) error {
	tmp, err := os.CreateTemp(a.Path("tmp"), "img-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, io.LimitReader(r, 25<<20))
	tmp.Close()
	if err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	out := tmp.Name() + ".out"
	defer os.Remove(out)
	switch filepath.Ext(dst) {
	case ".png":
		err = audio.NormalizePNG(tmp.Name(), out, max)
	case ".webp":
		err = audio.NormalizeWebP(tmp.Name(), out, max)
	default:
		err = audio.NormalizeImage(tmp.Name(), out, max)
	}
	if err != nil {
		return i18n.Err("the_image_cant_be_read_use")
	}
	a.discardLocal(dst)
	return os.Rename(out, dst)
}

// ---------------------------------------------------------------- background jobs

type Jobs struct {
	app     *App
	analyze chan uint
	measure chan uint // tempo and key
	line    sync.Mutex
}

// manySongs is how many tracks wait when they begin to go one at a time.
const manySongs = 4

func newJobs(a *App) *Jobs {
	return &Jobs{app: a, analyze: make(chan uint, 10000), measure: make(chan uint, 10000)}
}

func (j *Jobs) Analyze(id uint) {
	select {
	case j.analyze <- id:
	default: // full queue: the periodic check takes care of it
	}
}

func (j *Jobs) Start() {
	for range j.app.upTo(min(4, runtime.NumCPU()/4)) {
		go func() {
			for {
				select {
				case id := <-j.analyze:
					done := j.turn()
					j.app.analyzeMedia(id)
					done()
				case id := <-j.measure:
					j.app.measureMedia(id)
				case <-j.app.ctx.Done():
					return
				}
			}
		}()
	}
}

// turn is for who is about to analyze a track. When many wait nobody is in a hurry for one of them: they go one at a time, and only while
// the calls, the videos and the rest leave some of the processor. Otherwise an evening of uploads would be an evening of holes.
func (j *Jobs) turn() (done func()) {
	if j.Pending() < manySongs {
		return func() {}
	}
	j.line.Lock()
	j.app.giveWay(j.app.calm)
	return j.line.Unlock
}

func (j *Jobs) Pending() int { return len(j.analyze) }

func (j *Jobs) requeue() {
	if len(j.analyze) > 0 {
		return
	}
	var ids []uint
	j.app.DB.Model(&model.Media{}).Where("NOT analyzed").Limit(5000).Pluck("id", &ids)
	for _, id := range ids {
		j.Analyze(id)
	}
}
