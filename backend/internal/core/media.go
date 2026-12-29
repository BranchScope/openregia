package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (a *App) Driver(storageID uint) (storage.Driver, error) {
	var l model.StorageLocation
	if err := a.DB.First(&l, storageID).Error; err != nil {
		return nil, errors.New("archivio non trovato")
	}
	return a.Store.For(&l)
}

func (a *App) MediaArt(m *model.Media) string     { return a.Path("art", "media", m.UniqueID+".jpg") }
func (a *App) waveformPath(m *model.Media) string { return a.Path("waveforms", m.UniqueID+".json") }

var errBusy = errors.New("Scansione già in corso")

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

type SyncResult struct {
	Found, Added, Updated, Moved, Removed, Failed int
	Fresh                                         int // appena scritti: lasciati al giro successivo
}

// SyncStorage allinea il database ai file presenti.
//
// Due cautele: se l'archivio non risponde non si cancella nulla, e un file appena
// scritto (caricamento ancora in corso) si lascia al giro successivo.
func (a *App) SyncStorage(id uint) (*SyncResult, error) {
	if !syncing.lock(id) {
		return nil, errBusy
	}
	defer syncing.unlock(id)
	d, err := a.Driver(id)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("archivio non leggibile, nessuna modifica: %w", err)
	}
	a.DB.Model(&model.StorageLocation{}).Where("id = ?", id).Update("used_bytes", used)
	res := &SyncResult{Found: len(files)}

	var known []model.Media
	a.DB.Select("id", "path", "mtime", "size", "unique_id").Where("storage_id = ?", id).Find(&known)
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
		if d.IsLocal() && time.Since(time.Unix(f.Mtime, 0)) < 8*time.Second {
			res.Fresh++
			continue
		}
		// File spostato fuori dal gestionale: stessa dimensione e stessa data. Si conserva
		// la scheda con playlist, storico e tagli, invece di ricrearla da zero.
		if c := bySig[fmt.Sprint(f.Size, "|", f.Mtime)]; len(c) == 1 && gone[c[0].ID] {
			a.DB.Model(&model.Media{}).Where("id = ?", c[0].ID).Update("path", p)
			delete(gone, c[0].ID)
			a.relinkFolders(id, c[0].ID, p)
			res.Moved++
			continue
		}
		jobs = append(jobs, job{f, nil})
		res.Added++
	}
	sem := make(chan struct{}, max(1, runtime.NumCPU()/2))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, j := range jobs {
		if a.ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			if _, err := a.ImportFile(id, j.info.Path); err != nil {
				mu.Lock()
				res.Failed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for mid := range gone {
		// Nel frattempo il file può essere stato spostato dal gestionale: si ricontrolla.
		var cur model.Media
		if a.DB.Select("id", "path").First(&cur, mid).Error != nil {
			continue
		}
		if _, err := d.Stat(cur.Path); err == nil {
			continue
		}
		a.removeMedia(mid)
		res.Removed++
	}
	if res.Added+res.Updated+res.Moved+res.Removed > 0 {
		a.storageChanged(id)
	}
	return res, nil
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
}

func (a *App) removeMedia(id uint) {
	var m model.Media
	if a.DB.First(&m, id).Error != nil {
		return
	}
	a.DB.Delete(&m)
	os.Remove(a.MediaArt(&m))
	os.Remove(a.waveformPath(&m))
}

func firstTag(t map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(strings.ToValidUTF8(t[k], "")); v != "" {
			return v
		}
	}
	return ""
}

// ImportFile legge un file e crea o aggiorna la sua scheda. Tagli, dissolvenze,
// playlist e volume scelti dall'utente non vengono mai sovrascritti.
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
			Create(&model.UnprocessableMedia{StorageID: storageID, Path: p, Mtime: info.Mtime, Error: err.Error(), CreatedAt: time.Now()})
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
	m.Title = firstTag(t, "title")
	m.Artist = firstTag(t, "artist", "album_artist", "albumartist")
	m.Album, m.Genre = firstTag(t, "album"), firstTag(t, "genre")
	m.ISRC = firstTag(t, "isrc", "tsrc")
	m.Year = firstTag(t, "date", "year", "tyer")
	if len(m.Year) > 4 {
		m.Year = m.Year[:4]
	}
	m.Label, m.Composer = firstTag(t, "publisher", "label", "organization", "tpub"), firstTag(t, "composer", "tcom")
	for k, v := range t {
		if strings.HasPrefix(k, "lyrics") || k == "unsyncedlyrics" || k == "uslt" {
			m.Lyrics = strings.ToValidUTF8(v, "")
		}
	}
	if m.Title == "" { // senza tag si usa il nome del file, provando "Artista - Titolo"
		name := strings.TrimSuffix(path.Base(p), path.Ext(p))
		if ar, ti, ok := strings.Cut(name, " - "); ok && m.Artist == "" {
			m.Artist, m.Title = strings.TrimSpace(ar), strings.TrimSpace(ti)
		} else {
			m.Title = strings.ReplaceAll(name, "_", " ")
		}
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
	if m.Size != info.Size || m.Length != pr.Duration {
		m.Analyzed = false
		os.Remove(a.waveformPath(&m))
	}
	m.Length, m.Size, m.Mtime, m.SongID = pr.Duration, info.Size, info.Mtime, SongID(m.Artist, m.Title)
	if pr.HasArt {
		if err := audio.ExtractArt(local, a.MediaArt(&m)); err == nil {
			m.ArtAt = time.Now().Unix()
		} // una copertina rovinata non deve impedire di suonare il brano
	}
	if err := a.DB.Save(&m).Error; err != nil {
		return nil, err
	}
	a.DB.Where("storage_id = ? AND path = ?", storageID, p).Delete(&model.UnprocessableMedia{})
	if isNew {
		a.relinkFolders(storageID, m.ID, p)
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
	if r, err := audio.Analyze(p, m.Length); err == nil {
		up["loudness"], up["true_peak"], up["auto_cue_in"], up["auto_cue_out"] = r.Loudness, r.TruePeak, r.CueIn, r.CueOut
	} else {
		slog.Warn("analisi non riuscita", "file", m.Path, "err", err)
	}
	a.DB.Model(&m).Updates(up)
}

// relinkFolders aggiorna le playlist collegate alle cartelle quando un file arriva o si sposta.
func (a *App) relinkFolders(storageID, mediaID uint, p string) {
	var fs []model.PlaylistFolder
	a.DB.Raw(`SELECT f.* FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = ?`, storageID).Scan(&fs)
	in := map[uint]bool{}
	for _, f := range fs {
		if f.Path != "" && storage.Under(p, f.Path) {
			in[f.PlaylistID] = true
		}
	}
	for _, f := range fs {
		if f.Path == "" && !strings.HasPrefix(p, VoiceDir+"/") {
			in[f.PlaylistID] = true
		}
	}
	var links []model.PlaylistMedia
	a.DB.Where("media_id = ? AND from_folder", mediaID).Find(&links)
	for _, l := range links {
		if !in[l.PlaylistID] {
			a.DB.Delete(&l)
		}
	}
	for pid := range in {
		a.AddToPlaylist(pid, []uint{mediaID}, true)
	}
	a.dropJingles(fs)
}

// VoiceDir raccoglie le voci registrate dallo studio.
const VoiceDir = "Voci"

// dropJingles toglie dalle playlist «tutta la musica» (collegate alla radice dell'archivio)
// quello che nella stessa stazione fa da sigla: altrimenti suonerebbe anche come un brano.
func (a *App) dropJingles(fs []model.PlaylistFolder) {
	for _, f := range fs {
		if f.Path == "" {
			a.DB.Exec(`DELETE FROM playlist_media pm USING playlists p WHERE p.id = pm.playlist_id AND p.id = ? AND NOT p.is_jingle AND pm.from_folder AND EXISTS (
				SELECT 1 FROM playlist_media j JOIN playlists jp ON jp.id = j.playlist_id WHERE j.media_id = pm.media_id AND jp.station_id = p.station_id AND jp.is_jingle)`, f.PlaylistID)
		}
	}
}

// DropJingles fa lo stesso per tutte le playlist di una stazione.
func (a *App) DropJingles(station uint) {
	var fs []model.PlaylistFolder
	a.DB.Raw(`SELECT f.* FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id WHERE p.station_id = ? AND f.path = ''`, station).Scan(&fs)
	a.dropJingles(fs)
}

// Relink ricontrolla le cartelle collegate per i brani usciti da una playlist.
func (a *App) Relink(media []uint) {
	var ms []model.Media
	a.DB.Select("id", "path", "storage_id").Where("id IN ?", append(media, 0)).Find(&ms)
	for _, m := range ms {
		a.relinkFolders(m.StorageID, m.ID, m.Path)
	}
}

func (a *App) AddToPlaylist(pid uint, media []uint, folder bool) int64 {
	var last int
	a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", pid).Select("coalesce(max(position),0)").Scan(&last)
	r := newRand()
	var rows []model.PlaylistMedia
	for i, m := range media {
		rows = append(rows, model.PlaylistMedia{PlaylistID: pid, MediaID: m, Position: last + i + 1, ShufflePos: r.Intn(2000000000), Pending: true, FromFolder: folder})
	}
	if len(rows) == 0 {
		return 0
	}
	return a.DB.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 500).RowsAffected
}

// SyncFolder collega a una playlist tutti i brani già presenti in una cartella.
func (a *App) SyncFolder(storageID, playlist uint, dir string) int64 {
	var ms []model.Media
	a.DB.Select("id", "path").Where("storage_id = ?", storageID).Order("path").Find(&ms)
	var ids []uint
	for _, m := range ms {
		if storage.Under(m.Path, dir) && !(dir == "" && strings.HasPrefix(m.Path, VoiceDir+"/")) {
			ids = append(ids, m.ID)
		}
	}
	return a.AddToPlaylist(playlist, ids, true)
}

// StoreUpload sposta nell'archivio un file già ricevuto per intero.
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
		return nil, errors.New("Spazio esaurito: l'archivio ha raggiunto la quota impostata")
	}
	d, err := a.Store.For(&l)
	if err != nil {
		return nil, err
	}
	// Si controlla prima di salvare: un file non valido non resta orfano nell'archivio.
	if _, err := audio.Probe(tmp); err != nil {
		return nil, errors.New("Il file non è un audio valido oppure è danneggiato")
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

// SaveTags riporta nel file le informazioni modificate nel gestionale.
func (a *App) SaveTags(m *model.Media, withArt bool) error {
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
	if m.ISRC != "" {
		tags["TSRC"] = m.ISRC
		if ext := strings.ToLower(path.Ext(m.Path)); ext != ".mp3" {
			delete(tags, "TSRC")
			tags["ISRC"] = m.ISRC
		}
	}
	if m.Lyrics != "" {
		tags["lyrics"] = m.Lyrics
	}
	art := ""
	if withArt && m.ArtAt > 0 {
		art = a.MediaArt(m)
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
	pts, err := audio.Waveform(local, 1600, m.Length)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(pts)
	_ = os.WriteFile(p, b, 0o644)
	return b, nil
}

// SaveImage converte e salva un'immagine caricata.
func (a *App) SaveImage(r io.Reader, dst string, max int, png bool) error {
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
	if png {
		err = audio.NormalizePNG(tmp.Name(), out, max)
	} else {
		err = audio.NormalizeImage(tmp.Name(), out, max)
	}
	if err != nil {
		return errors.New("L'immagine non è leggibile: usa un file JPG, PNG o WebP")
	}
	return os.Rename(out, dst)
}

// ---------------------------------------------------------------- lavori in background

type Jobs struct {
	app     *App
	analyze chan uint
}

func newJobs(a *App) *Jobs { return &Jobs{a, make(chan uint, 10000)} }

func (j *Jobs) Analyze(id uint) {
	select {
	case j.analyze <- id:
	default: // coda piena: ci pensa il controllo periodico
	}
}

func (j *Jobs) Start() {
	for range max(1, runtime.NumCPU()/4) {
		go func() {
			for {
				select {
				case id := <-j.analyze:
					j.app.analyzeMedia(id)
				case <-j.app.ctx.Done():
					return
				}
			}
		}()
	}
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

var _ = context.Background
