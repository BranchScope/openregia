package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Transfer is the progress of a move or of a second copy.
type Transfer struct {
	Files int    `json:"files"`
	Total int    `json:"total"`
	Bytes int64  `json:"bytes"`
	Size  int64  `json:"size"`
	Error string `json:"error"`
}

type transfers struct {
	mu   sync.Mutex
	now  map[uint]*Transfer
	stop map[uint]context.CancelFunc
}

var moving = transfers{now: map[uint]*Transfer{}, stop: map[uint]context.CancelFunc{}}

// Transfer returns the progress of the work under way on a storage, or nil.
func (a *App) Transfer(id uint) *Transfer {
	moving.mu.Lock()
	defer moving.mu.Unlock()
	if t := moving.now[id]; t != nil {
		x := *t
		return &x
	}
	return nil
}

func (t *transfers) begin(ctx context.Context, id uint) (context.Context, *Transfer, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop[id] != nil {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(ctx)
	p := &Transfer{}
	t.now[id], t.stop[id] = p, cancel
	return ctx, p, true
}

// end frees the storage. The progress stays only to show an error.
func (t *transfers) end(id uint, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.stop[id]; c != nil {
		c()
	}
	delete(t.stop, id)
	if err == nil {
		delete(t.now, id)
	} else if p := t.now[id]; p != nil {
		p.Error = i18n.Pack(err)
	}
}

func (t *transfers) update(fn func()) { t.mu.Lock(); fn(); t.mu.Unlock() }

func walk(ctx context.Context, d storage.Driver) (map[string]storage.Info, error) {
	m := map[string]storage.Info{}
	err := d.Walk(ctx, func(i storage.Info) error { m[i.Path] = i; return nil })
	return m, err
}

func total(files map[string]storage.Info) (n int64) {
	for _, f := range files {
		if !f.Dir {
			n += f.Size
		}
	}
	return
}

// stale tells whether a file must be copied: it is missing, different or older than the original.
func stale(from storage.Info, to storage.Info, found bool) bool {
	return !found || to.Size != from.Size || from.Mtime > to.Mtime
}

// copyAll copies what is missing or changed from one storage to the other, and returns how many
// files it copied and what the two storages contain.
func (a *App) copyAll(ctx context.Context, src, dst storage.Driver, p *Transfer) (int, map[string]storage.Info, map[string]storage.Info, error) {
	from, err := walk(ctx, src)
	if err != nil {
		return 0, nil, nil, i18n.Err("the_storage_cant_be_read_nothing", "error", Explain(err))
	}
	to, err := walk(ctx, dst)
	if err != nil {
		return 0, nil, nil, i18n.Err("the_other_storage_cant_be_read", "error", Explain(err))
	}
	var todo []storage.Info
	var size int64
	for _, i := range from {
		o, ok := to[i.Path]
		if i.Dir {
			if !ok {
				if err := dst.Mkdir(i.Path); err != nil {
					return 0, nil, nil, err
				}
			}
			continue
		}
		if stale(i, o, ok) {
			todo = append(todo, i)
			size += i.Size
		}
	}
	slices.SortFunc(todo, func(a, b storage.Info) int { return strings.Compare(a.Path, b.Path) })
	moving.update(func() { p.Total, p.Size = p.Files+len(todo), p.Bytes+size })

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan storage.Info)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed error
	for range 4 {
		wg.Add(1)
		go func() {
			defer caught("transfer")
			defer wg.Done()
			for i := range jobs {
				var err error
				for try := range 3 { // a remote storage can lose the connection for a moment
					if err = a.copyFile(src, dst, i); err == nil || ctx.Err() != nil {
						break
					}
					if there, e := storage.Exists(src, i.Path); e == nil && !there { // deleted or renamed in the meantime: a large copy takes hours
						err = nil
						break
					}
					sleep(ctx, time.Duration(try+1)*3*time.Second)
				}
				if err != nil {
					mu.Lock()
					if failed == nil {
						failed = i18n.Err("name_cant_be_copied_error", "name", i.Path, "error", Explain(err))
					}
					mu.Unlock()
					cancel()
					continue
				}
				moving.update(func() { p.Files++; p.Bytes += i.Size })
			}
		}()
	}
	for _, i := range todo {
		select {
		case jobs <- i:
			continue
		case <-ctx.Done():
		}
		break
	}
	close(jobs)
	wg.Wait()
	if failed == nil {
		failed = ctx.Err()
	}
	return len(todo), from, to, failed
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// copyFile copies a file and checks its size at the destination.
func (a *App) copyFile(src, dst storage.Driver, i storage.Info) error {
	var file string
	if src.IsLocal() {
		p, err := src.Local(i.Path)
		if err != nil {
			return err
		}
		file = p
	} else {
		in, err := src.Open(i.Path)
		if err != nil {
			return err
		}
		defer in.Close()
		tmp, err := os.CreateTemp(a.Path("tmp"), "copy-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		_, err = io.Copy(tmp, in)
		if e := tmp.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		file = tmp.Name()
	}
	if err := dst.Put(i.Path, file); err != nil {
		return err
	}
	o, err := dst.Stat(i.Path)
	if err == nil && o.Size != i.Size {
		err = io.ErrUnexpectedEOF
	}
	return err
}

func (a *App) plainDriver(id uint) (storage.Driver, error) {
	var l model.StorageLocation
	if err := a.DB.First(&l, id).Error; err != nil {
		return nil, i18n.Err("storage_not_found")
	}
	return a.Store.For(&l)
}

// ---------------------------------------------------------------- moving to another storage

// MoveStorage copies everything to another storage while the station keeps playing, then
// switches to it. The originals stay where they are.
func (a *App) MoveStorage(id, to uint) error {
	ctx, p, ok := moving.begin(a.ctx, id)
	if !ok {
		return i18n.Err("a_copy_is_already_under_way")
	}
	a.DB.Model(&model.StorageLocation{}).Where("id = ?", id).Update("move_to", to)
	go func() {
		defer caught("transfer")
		err := a.move(ctx, id, to, p)
		if a.ctx.Err() != nil {
			return // shutting down: it goes on at the next start
		}
		a.DB.Model(&model.StorageLocation{}).Where("id = ?", id).Update("move_to", 0)
		if ctx.Err() != nil {
			err = nil // canceled by a person
		}
		moving.end(id, err)
		if err != nil {
			slog.Warn("move failed", "storage", id, "to", to, "err", err)
		}
	}()
	return nil
}

// CancelMove stops a move. What was already copied stays and is not copied again.
func (a *App) CancelMove(id uint) {
	moving.mu.Lock()
	defer moving.mu.Unlock()
	if c := moving.stop[id]; c != nil {
		c()
	}
	delete(moving.now, id)
}

func (a *App) resumeMoves() {
	var ls []model.StorageLocation
	a.DB.Where("move_to > 0").Find(&ls)
	for _, l := range ls {
		_ = a.MoveStorage(l.ID, l.MoveTo)
	}
}

func (a *App) move(ctx context.Context, id, to uint, p *Transfer) error {
	src, err := a.plainDriver(id)
	if err != nil {
		return err
	}
	dst, err := a.plainDriver(to)
	if err != nil {
		return err
	}
	n := 1
	for round := 0; round < 5 && n > 0; round++ { // meanwhile people keep uploading
		if n, _, _, err = a.copyAll(ctx, src, dst, p); err != nil {
			return err
		}
	}
	for !syncing.lock(id) {
		if sleep(ctx, time.Second); ctx.Err() != nil {
			return ctx.Err()
		}
	}
	defer syncing.unlock(id)
	for !syncing.lock(to) {
		if sleep(ctx, time.Second); ctx.Err() != nil {
			return ctx.Err()
		}
	}
	defer syncing.unlock(to)
	if _, _, _, err = a.copyAll(ctx, src, dst, p); err != nil {
		return err
	}
	if err := a.switchStorage(ctx, id, to, src, dst); err != nil {
		return err
	}
	// A file uploaded in the instant of the switch is still in the old place.
	_, _, _, err = a.copyAll(ctx, src, dst, p)
	a.storageChanged(to)
	for _, s := range a.storageStations(to) {
		a.Engine(s).Reload()
	}
	return err
}

// leftBehind brings the tracks that the scan of the old place did not see: uploaded a moment ago, or in a folder that could not be read and was
// passed over. Without their files, after the move they would leave the library, with their places in the playlists.
func leftBehind(src storage.Driver, arrived map[string]storage.Info, tracks []string, bring func(storage.Info) error) error {
	for _, p := range tracks {
		if _, ok := arrived[p]; ok {
			continue
		}
		i, err := src.Stat(p)
		if err == nil {
			err = bring(i)
		} else if storage.Missing(err) {
			continue
		}
		if err != nil {
			return i18n.Err("name_cant_be_copied_error", "name", p, "error", Explain(err))
		}
	}
	return nil
}

// switchStorage makes stations, tracks and podcasts point to the new storage. Tracks keep
// playlists, history and cue points, and are not analyzed again.
func (a *App) switchStorage(ctx context.Context, id, to uint, src, dst storage.Driver) error {
	files, err := walk(ctx, dst)
	if err != nil {
		return err
	}
	var tracks []string
	if err := a.DB.Model(&model.Media{}).Where("storage_id = ?", id).Pluck("path", &tracks).Error; err != nil {
		return err
	}
	if err := leftBehind(src, files, tracks, func(i storage.Info) error {
		if err := a.copyFile(src, dst, i); err != nil {
			return err
		}
		o, err := dst.Stat(i.Path)
		files[i.Path] = o
		return err
	}); err != nil {
		return err
	}
	used := total(files)
	return a.DB.Transaction(func(tx *gorm.DB) error {
		for _, t := range []string{"media", "unprocessable_media"} {
			var rows []struct {
				ID   uint
				Path string
			}
			if err := tx.Exec("DELETE FROM "+t+" WHERE storage_id = ?", to).Error; err != nil {
				return err
			}
			if err := tx.Raw("SELECT id, path FROM "+t+" WHERE storage_id = ?", id).Scan(&rows).Error; err != nil {
				return err
			}
			for part := range slices.Chunk(rows, 1000) {
				q := &strings.Builder{}
				var args []any
				for _, r := range part {
					f, ok := files[r.Path]
					if !ok {
						continue
					}
					if len(args) > 0 {
						q.WriteString(",")
					}
					q.WriteString("(?::bigint, ?::bigint)")
					args = append(args, r.ID, f.Mtime)
				}
				if len(args) == 0 {
					continue
				}
				if err := tx.Exec("UPDATE "+t+" x SET mtime = v.m FROM (VALUES "+q.String()+") v(id, m) WHERE x.id = v.id", args...).Error; err != nil {
					return err
				}
			}
			if err := tx.Exec("UPDATE "+t+" SET storage_id = ? WHERE storage_id = ?", to, id).Error; err != nil {
				return err
			}
		}
		for _, q := range []string{
			"UPDATE podcasts SET storage_id = ? WHERE storage_id = ?",
			"UPDATE air_parts SET storage_id = ? WHERE storage_id = ?",
			"UPDATE stations SET air_log = jsonb_set(air_log, '{storage_id}', to_jsonb(?::bigint)) WHERE (air_log->>'storage_id')::bigint = ?",
			"UPDATE stations SET media_storage_id = ? WHERE media_storage_id = ?",
			"UPDATE stations SET recordings_storage_id = ? WHERE recordings_storage_id = ?",
			"UPDATE stations SET podcasts_storage_id = ? WHERE podcasts_storage_id = ?",
		} {
			if err := tx.Exec(q, to, id).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.StorageLocation{}).Where("id = ?", to).Update("used_bytes", used).Error
	})
}

// ---------------------------------------------------------------- second copy

// MirrorAll brings every second copy up to date.
func (a *App) MirrorAll() {
	var ls []model.StorageLocation
	a.DB.Where("mirror_id > 0 AND move_to = 0").Order("id").Find(&ls)
	for _, l := range ls {
		a.Mirror(l.ID)
	}
}

// Mirror brings the second copy of a storage up to date.
func (a *App) Mirror(id uint) {
	defer caught("transfer")
	var l model.StorageLocation
	if a.DB.First(&l, id).Error != nil || l.MirrorID == 0 {
		return
	}
	ctx, p, ok := moving.begin(a.ctx, id)
	if !ok {
		return
	}
	err := a.mirror(ctx, l, p)
	moving.end(id, nil) // the error stays in the database
	if ctx.Err() != nil && a.ctx.Err() != nil {
		return
	}
	set := map[string]any{"mirror_error": ""}
	if err != nil {
		set["mirror_error"] = i18n.Pack(err)
		slog.Warn("second copy failed", "storage", id, "err", err)
	} else {
		set["mirror_at"] = time.Now()
	}
	a.DB.Model(&model.StorageLocation{}).Where("id = ? AND mirror_id = ?", id, l.MirrorID).Updates(set)
}

func (a *App) mirror(ctx context.Context, l model.StorageLocation, p *Transfer) error {
	src, err := a.plainDriver(l.ID)
	if err != nil {
		return err
	}
	dst, err := a.plainDriver(l.MirrorID)
	if err != nil {
		return err
	}
	_, from, to, err := a.copyAll(ctx, src, dst, p)
	if err != nil {
		return err
	}
	a.DB.Model(&model.StorageLocation{}).Where("id = ?", l.MirrorID).Update("used_bytes", total(from))
	return tidyCopy(src, dst, from, to, a.Path("mirrors", utoa(l.ID)+"-"+utoa(l.MirrorID)+".json"))
}

// tidyCopy deletes from a second copy what was deleted from the original. Only what this program put there, which is written in a list:
// the place may hold other things, as the backups. And only what the original says is gone: a folder that cannot be read for a moment, on
// a disk that is about to break, is exactly what the copy is for.
func tidyCopy(src, dst storage.Driver, from, to map[string]storage.Info, list string) error {
	var ours []string
	if b, err := os.ReadFile(list); err == nil {
		_ = json.Unmarshal(b, &ours)
	}
	put := make(map[string]bool, len(from))
	for p, i := range from {
		if !i.Dir {
			put[p] = true
		}
	}
	for _, p := range ours {
		if _, ok := to[p]; ok {
			put[p] = true
		}
	}
	for _, p := range gone(from, to) {
		if !put[p] {
			continue
		}
		there, err := storage.Exists(src, p)
		if err == nil && !there {
			if err = dst.Delete(p); err == nil {
				delete(put, p)
			}
		}
		if err != nil && !errors.Is(err, fs.ErrPermission) { // another time
			return err
		}
	}
	now := slices.Sorted(maps.Keys(put))
	if slices.Equal(now, ours) {
		return nil
	}
	b, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return errors.Join(os.MkdirAll(filepath.Dir(list), 0o755), os.WriteFile(list, b, 0o600))
}

// gone lists the files of the copy that were deleted from the original. If they are many it
// returns nothing: a disk that was not mounted, or a deletion by mistake, must not empty the copy.
func gone(from, to map[string]storage.Info) []string {
	var out []string
	n := 0
	for p, i := range to {
		if i.Dir {
			continue
		}
		n++
		if _, ok := from[p]; !ok {
			out = append(out, p)
		}
	}
	if len(out) > 20 && len(out)*10 > n || len(from) == 0 {
		return nil
	}
	slices.Sort(out)
	return out
}
