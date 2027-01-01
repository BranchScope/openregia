package core

import (
	"encoding/json"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// The bin. What somebody deletes stays in a hidden folder of the same storage for a few days, so that the change can be put back:
// moving a file there is a matter of a moment, and the space is given back when the days are over, or when the disk is full.

const (
	binFile  = "@file"  // in a storage
	binLocal = "@local" // covers and the like, in the folder of the program
	binMove  = "@move"  // it changed name
)

// binned is a file that went to the bin, or that changed name.
type binned struct {
	Storage uint   `json:"storage,omitempty"`
	Path    string `json:"path"`
	Bin     string `json:"bin"`
	Size    int64  `json:"size"`
	Swap    bool   `json:"swap,omitempty"` // another file took its place
}

// place is a new one in the bin.
func (c *Change) place(p string) string {
	return path.Join(strconv.FormatInt(c.ID, 10), strconv.FormatInt(c.files.Add(1), 10), path.Base(p))
}

func (a *App) note(c *Change, kind string, b binned) {
	j, _ := json.Marshal(b)
	if err := a.DB.Exec(`INSERT INTO openregia_undo (change, tbl, old) VALUES (?, ?, ?::jsonb)`, c.ID, kind, string(j)).Error; err != nil {
		slog.Error("the bin lost track of a file", "path", b.Bin, "err", err)
	}
	c.wrote.Store(true)
}

// Discard deletes a file of a storage, or a folder. Inside a change it goes to the bin.
func (a *App) Discard(storageID uint, d storage.Driver, p string) error {
	_, err := a.discard(storageID, d, p, false)
	return err
}

// discard also tells where it went, when it is in the bin.
func (a *App) discard(storageID uint, d storage.Driver, p string, swap bool) (string, error) {
	c := a.change()
	if c == nil || a.Settings().BinDays <= 0 {
		return "", d.Delete(p)
	}
	i, err := d.Stat(p)
	if err != nil {
		return "", d.Delete(p)
	}
	b := binned{storageID, storage.Clean(p), storage.BinDir + "/" + c.place(p), i.Size, swap}
	if i.Dir {
		b.Size = weigh(d, p)
	}
	if err := d.Rename(p, b.Bin); err != nil {
		slog.Warn("a file cannot go to the bin: it is deleted", "err", err)
		return "", d.Delete(p)
	}
	a.note(c, binFile, b)
	return b.Bin, nil
}

// Overwrite puts another sound in the file of a track, which stays the same one wherever it is. The old file goes to the bin.
func (a *App) Overwrite(storageID uint, p, tmp string) error {
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	mv := movesIn(storageID) // a scan that looked between the two would take the track away
	mv.Lock()
	defer mv.Unlock()
	mv.n++
	next := path.Join(path.Dir(p), ".openregia-"+Token(6)+path.Ext(p))
	if err := d.Put(next, tmp); err != nil {
		_ = d.Delete(next)
		return err
	}
	grown, bin := fi.Size(), ""
	if was, err := d.Stat(p); err == nil {
		if bin, err = a.discard(storageID, d, p, true); err != nil {
			_ = d.Delete(next)
			return err
		}
		grown -= was.Size
	}
	if err := d.Rename(next, p); err != nil {
		if _ = d.Delete(next); bin != "" {
			_ = d.Rename(bin, p)
		}
		return err
	}
	a.DB.Exec(`UPDATE storage_locations SET used_bytes = GREATEST(used_bytes + ?, 0) WHERE id = ?`, grown, storageID)
	return nil
}

// dropFile discards a file that no row knows any more.
func (a *App) dropFile(storageID uint, p string) error {
	d, err := a.Driver(storageID)
	if err != nil {
		return err
	}
	return a.Discard(storageID, d, p)
}

func weigh(d storage.Driver, dir string) (n int64) {
	l, _ := d.List(dir)
	for _, i := range l {
		if i.Dir {
			n += weigh(d, i.Path)
		} else {
			n += i.Size
		}
	}
	return
}

// discardLocal does the same with what belongs to the program: covers, introductions, whole folders.
func (a *App) discardLocal(p string) {
	c := a.change()
	fi, err := os.Stat(p)
	if err != nil {
		return
	}
	if c != nil && a.Settings().BinDays > 0 {
		b := binned{Path: p, Bin: a.Path("bin", filepath.FromSlash(c.place(p))), Size: fi.Size()}
		if os.MkdirAll(filepath.Dir(b.Bin), 0o755) == nil && os.Rename(p, b.Bin) == nil {
			a.note(c, binLocal, b)
			return
		}
	}
	os.RemoveAll(p)
}

// DiscardLocal is discardLocal, for the pages.
func (a *App) DiscardLocal(p string) { a.discardLocal(p) }

// movedFile remembers that something changed name.
func (a *App) movedFile(storageID uint, from, to string) {
	if c := a.change(); c != nil {
		a.note(c, binMove, binned{Storage: storageID, Path: from, Bin: to})
	}
}

// files takes the files of a change back to their places. Those that were added since go to the bin in their turn.
func (u *undoing) files(rows []undoRow) error {
	for _, r := range rows {
		var b binned
		if r.Tbl[0] != '@' || json.Unmarshal(r.Old, &b) != nil {
			continue
		}
		if r.Tbl == binLocal {
			if _, err := os.Stat(b.Bin); err != nil {
				continue // a cover: the rest counts more
			}
			if _, err := os.Stat(b.Path); err == nil { // the one that took its place
				u.a.discardLocal(b.Path)
			}
			_ = os.MkdirAll(filepath.Dir(b.Path), 0o755)
			if err := os.Rename(b.Bin, b.Path); err != nil {
				return err
			}
			u.moved = append(u.moved, func() { _ = os.MkdirAll(filepath.Dir(b.Bin), 0o755); _ = os.Rename(b.Path, b.Bin) })
			continue
		}
		d, err := u.a.Driver(b.Storage)
		if err != nil {
			return err
		}
		if _, err := d.Stat(b.Bin); err != nil {
			return i18n.Err("name_is_no_longer_in_the_bin", "name", path.Base(b.Path))
		}
		if there, err := storage.Exists(d, b.Path); err != nil {
			return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
		} else if there && !b.Swap {
			return i18n.Err("name_has_taken_its_place", "name", path.Base(b.Path))
		} else if there {
			bin, err := u.a.discard(b.Storage, d, b.Path, true)
			if err != nil {
				return err
			}
			if bin != "" {
				u.moved = append(u.moved, func() { _ = d.Rename(bin, b.Path) })
			}
		}
		if err := d.Rename(b.Bin, b.Path); err != nil {
			return err
		}
		u.moved = append(u.moved, func() { _ = d.Rename(b.Path, b.Bin) })
		u.storages[b.Storage] = true
		if b.Swap { // it is not as long, or as loud, as the one that was there
			u.after = append(u.after, func() error { _, err := u.a.ImportFile(b.Storage, b.Path); return err })
		}
		if r.Tbl == binMove {
			u.a.movedFile(b.Storage, b.Bin, b.Path)
		}
	}
	return nil
}

// BinSize is how much the bin of every storage weighs. Storage 0 is the folder of the program.
func (a *App) BinSize() map[uint]int64 {
	var l []struct {
		ID   uint
		Size int64
	}
	a.DB.Raw(`SELECT coalesce((old->>'storage')::bigint, 0) id, sum((old->>'size')::bigint) size FROM openregia_undo WHERE tbl IN ('@file', '@local') GROUP BY 1`).Scan(&l)
	out := map[uint]int64{}
	for _, x := range l {
		out[x.ID] = x.Size
	}
	return out
}

// EmptyBin deletes for good what went to the bin before a moment: of one storage, or of all of them with 0.
func (a *App) EmptyBin(storageID uint, before time.Time) (n int) {
	var rows []undoRow
	a.DB.Raw(`SELECT id, tbl, old FROM openregia_undo WHERE tbl IN ('@file', '@local') AND change < ? AND (? = 0 OR (old->>'storage')::bigint = ?) ORDER BY id`, before.UnixMicro(), storageID, storageID).Scan(&rows)
	for _, r := range rows {
		var b binned
		if json.Unmarshal(r.Old, &b) != nil {
			continue
		}
		if r.Tbl == binLocal {
			_ = os.RemoveAll(filepath.Dir(b.Bin))
			_ = os.Remove(filepath.Dir(filepath.Dir(b.Bin))) // only when it is empty
		} else {
			d, err := a.Driver(b.Storage)
			if err == nil {
				err = d.Delete(path.Dir(b.Bin))
			}
			var there int64
			if a.DB.Model(&model.StorageLocation{}).Where("id = ?", b.Storage).Count(&there); err != nil && there > 0 { // it does not answer: another day
				continue
			}
		}
		// Without its files a change cannot be put back.
		a.DB.Exec(`DELETE FROM openregia_undo WHERE change = (SELECT change FROM openregia_undo WHERE id = ?) AND (tbl NOT LIKE '@%' OR id = ?)`, r.ID, r.ID)
		n++
	}
	return n
}

// tendBin empties it of what is old, and of everything when the disk is about to be full.
func (a *App) tendBin() {
	days := a.Settings().BinDays
	a.EmptyBin(0, time.Now().AddDate(0, 0, -days))
	if time.Now().Hour() == 4 { // what nobody remembers any more, after going back to a backup
		var ids []uint
		a.DB.Model(&model.StorageLocation{}).Where("type <> ?", model.StoreBackup).Pluck("id", &ids)
		for _, id := range ids {
			d, err := a.Driver(id)
			if err != nil {
				continue
			}
			l, _ := d.List(storage.BinDir)
			for _, i := range l {
				if n, err := strconv.ParseInt(path.Base(i.Path), 10, 64); err == nil && time.UnixMicro(n).Before(time.Now().AddDate(0, 0, -max(days, changesDays))) {
					_ = d.Delete(i.Path)
				}
			}
		}
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(a.Cfg.DataDir, &fs) != nil {
		return
	}
	if free, total := int64(fs.Bavail)*int64(fs.Bsize), int64(fs.Blocks)*int64(fs.Bsize); free < min(total/20, 5<<30) {
		if n := a.EmptyBin(0, time.Now()); n > 0 {
			slog.Warn("the disk is almost full: the bin was emptied", "files", n)
		}
	}
}
