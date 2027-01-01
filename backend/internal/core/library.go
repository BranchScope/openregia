package core

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// MovePath renames or moves a file or folder and updates in one go the track details and
// the folders linked to playlists.
func (a *App) MovePath(storageID uint, from, to string) error {
	from, to = storage.Clean(from), storage.Clean(to)
	if from == "" || to == "" {
		return i18n.Err("invalid_path")
	}
	if from == to {
		return nil
	}
	if storage.Under(to, from) {
		return i18n.Err("you_cant_move_a_folder_into")
	}
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	if there, err := storage.Exists(d, from); err != nil {
		return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
	} else if !there {
		return i18n.Err("the_file_or_folder_no_longer")
	}
	if there, err := storage.Exists(d, to); err != nil {
		return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
	} else if there && !strings.EqualFold(from, to) {
		return i18n.Err("an_item_called_name_already_exists", "name", path.Base(to))
	}
	mv := movesIn(storageID)
	mv.Lock()
	defer mv.Unlock()
	mv.n++
	if err := d.Rename(from, to); err != nil {
		return err
	}
	n := len([]rune(from)) + 1
	var moved []model.Media
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE media SET path = ? || substr(path, ?), mtime = CASE WHEN ? THEN mtime ELSE ? END WHERE storage_id = ? AND (path = ? OR starts_with(path, ?))`,
			to, n, d.IsLocal(), undated, storageID, from, from+"/").Error; err != nil {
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
	a.movedFile(storageID, from, to)
	a.relinkFolders(storageID, moved)
	a.storageChanged(storageID)
	return nil
}

// DeletePath deletes a file, or a folder with everything in it.
func (a *App) DeletePath(storageID uint, p string) error {
	p = storage.Clean(p)
	if p == "" {
		return i18n.Err("invalid_path")
	}
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	if err := a.Discard(storageID, d, p); err != nil {
		return err
	}
	var gone []model.Media
	a.DB.Select("id", "size").Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, p, p+"/").Find(&gone)
	ids, freed := make([]uint, len(gone)), int64(0)
	for i, m := range gone {
		ids[i], freed = m.ID, freed+m.Size
	}
	a.removeMedia(ids)
	a.DB.Where("storage_id = ? AND (path = ? OR starts_with(path, ?))", storageID, p, p+"/").Delete(&model.UnprocessableMedia{})
	a.DB.Exec(`DELETE FROM playlist_folders f USING playlists p, stations s WHERE p.id = f.playlist_id AND s.id = p.station_id AND s.media_storage_id = ? AND (f.path = ? OR starts_with(f.path, ?))`, storageID, p, p+"/")
	a.DB.Exec(`UPDATE storage_locations SET used_bytes = GREATEST(used_bytes - ?, 0) WHERE id = ?`, freed, storageID)
	a.storageChanged(storageID)
	return nil
}

// Each runs a change on a long list of rows, some at a time: the database takes at most 65,535 values at once.
func Each(ids []uint, change func(part []uint) *gorm.DB) (n int64) {
	for part := range slices.Chunk(ids, 10_000) {
		n += change(part).RowsAffected
	}
	return n
}

// FreeName returns a name not used yet: "track.mp3" → "track (2).mp3". When the storage does not say whether a name is free, it is an
// error: writing there could take away a file that nobody meant to touch.
func FreeName(d storage.Driver, p string) (string, error) {
	ext := path.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		if there, err := storage.Exists(d, p); err != nil {
			return "", i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
		} else if !there {
			return p, nil
		}
		p = base + " (" + strconv.Itoa(i) + ")" + ext
	}
}

func (a *App) StorageStations(id uint) []uint { return a.storageStations(id) }
func (a *App) StorageChanged(id uint)         { a.storageChanged(id) }

// ResetPlaylist starts the round of a playlist again with a new shuffle.
func (a *App) ResetPlaylist(p *model.Playlist) {
	dbItems{db: a.DB}.Reset(p, time.Now())
	a.Engine(p.StationID).MarkDirty()
}
