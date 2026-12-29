package core

import (
	"errors"
	"path"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
	"openregia/internal/storage"
)

// MovePath rinomina o sposta un file o una cartella e aggiorna in un colpo solo le
// schede dei brani e le cartelle collegate alle playlist.
func (a *App) MovePath(storageID uint, from, to string) error {
	from, to = storage.Clean(from), storage.Clean(to)
	if from == "" || to == "" {
		return errors.New("Percorso non valido")
	}
	if from == to {
		return nil
	}
	if storage.Under(to, from) {
		return errors.New("Non puoi spostare una cartella dentro sé stessa")
	}
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	if _, err := d.Stat(from); err != nil {
		return errors.New("Il file o la cartella non esiste più")
	}
	if _, err := d.Stat(to); err == nil && !strings.EqualFold(from, to) {
		return errors.New("Esiste già un elemento chiamato «" + path.Base(to) + "»")
	}
	if err := d.Rename(from, to); err != nil {
		return err
	}
	n := len([]rune(from)) + 1
	var moved []model.Media
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE media SET path = ? || substr(path, ?) WHERE storage_id = ? AND (path = ? OR starts_with(path, ?))`, to, n, storageID, from, from+"/").Error; err != nil {
			return err
		}
		tx.Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, from, from+"/").Delete(&model.UnprocessableMedia{})
		if err := tx.Exec(`UPDATE playlist_folders f SET path = ? || substr(f.path, ?) FROM playlists p JOIN stations s ON s.id = p.station_id
			WHERE p.id = f.playlist_id AND s.media_storage_id = ? AND (f.path = ? OR starts_with(f.path, ?))`, to, n, storageID, from, from+"/").Error; err != nil {
			return err
		}
		return tx.Select("id", "path").Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, to, to+"/").Find(&moved).Error
	})
	if err != nil {
		_ = d.Rename(to, from)
		return err
	}
	for _, m := range moved {
		a.relinkFolders(storageID, m.ID, m.Path)
	}
	a.storageChanged(storageID)
	return nil
}

// DeletePath elimina un file o una cartella con tutto il contenuto.
func (a *App) DeletePath(storageID uint, p string) error {
	p = storage.Clean(p)
	if p == "" {
		return errors.New("Percorso non valido")
	}
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	if err := d.Delete(p); err != nil {
		return err
	}
	var ids []uint
	a.DB.Model(&model.Media{}).Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, p, p+"/").Pluck("id", &ids)
	var freed int64
	a.DB.Model(&model.Media{}).Where("id IN ?", ids).Select("coalesce(sum(size),0)").Scan(&freed)
	for _, id := range ids {
		a.removeMedia(id)
	}
	a.DB.Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, p, p+"/").Delete(&model.UnprocessableMedia{})
	a.DB.Exec(`DELETE FROM playlist_folders f USING playlists p, stations s WHERE p.id = f.playlist_id AND s.id = p.station_id AND s.media_storage_id = ? AND (f.path = ? OR starts_with(f.path, ?))`, storageID, p, p+"/")
	a.DB.Exec(`UPDATE storage_locations SET used_bytes = GREATEST(used_bytes - ?, 0) WHERE id = ?`, freed, storageID)
	a.storageChanged(storageID)
	return nil
}

// FreeName restituisce un nome non ancora usato: "brano.mp3" → "brano (2).mp3".
func FreeName(d storage.Driver, p string) string {
	ext := path.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		if _, err := d.Stat(p); err != nil {
			return p
		}
		p = base + " (" + strconv.Itoa(i) + ")" + ext
	}
}

func (a *App) StorageStations(id uint) []uint { return a.storageStations(id) }
func (a *App) StorageChanged(id uint)         { a.storageChanged(id) }

// ResetPlaylist fa ripartire il giro di una playlist con un nuovo mescolamento.
func (a *App) ResetPlaylist(p *model.Playlist) {
	dbItems{a.DB}.Reset(p, time.Now())
	a.Engine(p.StationID).MarkDirty()
}
