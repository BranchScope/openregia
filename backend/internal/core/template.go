package core

import (
	"path/filepath"

	"gorm.io/gorm"
)

// TemplatePath is where a picture that belongs to a template is.
func (a *App) TemplatePath(id uint, name string) string {
	return a.Path("branding", "templates", utoa(id), name)
}

// CopyPicture copies a picture of the program. false: it is not there.
func (a *App) CopyPicture(from, to string) bool { return copyFile(from, to) }

// DropTemplate takes away the pictures of a template that was deleted.
func (a *App) DropTemplate(id uint) { a.discardLocal(filepath.Clean(a.TemplatePath(id, ""))) }

// SameTracks finds tracks in another storage: the same file, or the same song. They come in the same order.
func (a *App) SameTracks(db *gorm.DB, ids []uint, storage uint) ([]uint, error) {
	var out []uint
	for i := 0; i < len(ids); i += 1000 {
		part := ids[i:min(len(ids), i+1000)]
		var found []struct{ Was, ID uint }
		if err := db.Raw(`SELECT DISTINCT ON (m.id) m.id AS was, n.id FROM media m JOIN media n ON n.storage_id = @storage AND (n.path = m.path OR n.song_id = m.song_id AND m.song_id <> '')
			WHERE m.id IN @ids ORDER BY m.id, n.path = m.path DESC, n.id`, map[string]any{"ids": part, "storage": storage}).Scan(&found).Error; err != nil {
			return nil, err
		}
		at := make(map[uint]uint, len(found))
		for _, f := range found {
			at[f.Was] = f.ID
		}
		for _, id := range part {
			if n := at[id]; n > 0 {
				out = append(out, n)
			}
		}
	}
	return out, nil
}
