package core

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/gzip"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/vault"
)

type BackupFile struct {
	StorageID uint      `json:"storage_id"`
	Storage   string    `json:"storage"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	Encrypted bool      `json:"encrypted"`
}

var (
	backupMu      sync.Mutex
	errBackupBusy = i18n.Err("a_backup_is_already_running")
)

const (
	backupPrefix = "openregia-"
	backupEnd    = ".tar.gz"
	madeBy       = "OPENREGIA.version" // in the header of the database: the version that made the backup
	backupRoom   = 200 << 20           // free disk that stays free
)

// IsBackup recognizes a backup from its name, encrypted or not.
func IsBackup(name string) bool {
	return strings.HasSuffix(strings.TrimSuffix(name, ".age"), backupEnd)
}

// alwaysKept are the folders that every backup takes with it. The words of the recordings took hours of work to write.
var alwaysKept = []string{"art", "branding", "keys", "pieces", "reels", "transcripts"}

// keptSounds are the files that every backup takes from folders where the rest can be made again: the emergency tracks, the
// openings of the addresses and the news read by a person.
var keptSounds = []string{"newscasts/*.flac", "stations/*/courtesy-*", "stations/*/intro-*"}

// inEveryBackup tells whether a backup has a file also when it is without the music.
func inEveryBackup(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return slices.Contains(alwaysKept, first) || isKeptSound(name)
}

func isKeptSound(name string) bool {
	if base := path.Base(name); strings.HasSuffix(base, ".tmp") || strings.HasPrefix(name, "newscasts/") && strings.Contains(base, "-") { // not finished yet
		return false
	}
	return slices.ContainsFunc(keptSounds, func(p string) bool { ok, _ := path.Match(p, name); return ok })
}

// eachKept goes through the files of every backup, each with the name it has in there.
func (a *App) eachKept(add func(file, name string) error) error {
	for _, d := range alwaysKept {
		if err := eachFile(a.Path(d), d, add); err != nil {
			return err
		}
	}
	for _, p := range keptSounds {
		l, _ := filepath.Glob(a.Path(filepath.FromSlash(p)))
		for _, f := range l {
			rel, err := filepath.Rel(a.Cfg.DataDir, f)
			if fi, e := os.Lstat(f); err != nil || e != nil || !fi.Mode().IsRegular() || !isKeptSound(filepath.ToSlash(rel)) {
				continue
			}
			if err := add(f, filepath.ToSlash(rel)); err != nil {
				return err
			}
		}
	}
	return nil
}

func eachFile(root, prefix string, add func(file, name string) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		return add(p, prefix+"/"+filepath.ToSlash(rel))
	})
}

type keepOpen struct{ io.Writer }

func (keepOpen) Close() error { return nil }

// pgEnv passes the password to pg_dump through the environment: as an argument every process could see it.
func (a *App) pgEnv() ([]string, error) {
	u, err := url.Parse(a.Cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	pw, _ := u.User.Password()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	return append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+port, "PGUSER="+u.User.Username(), "PGPASSWORD="+pw, "PGDATABASE="+strings.Trim(u.Path, "/"), "PGSSLMODE="+cmp.Or(u.Query().Get("sslmode"), "prefer")), nil
}

// Backup creates an archive and puts it in the chosen storage (0: the first one of type backup).
func (a *App) Backup(storageID uint, withMedia bool) (string, error) {
	if !backupMu.TryLock() {
		return "", errBackupBusy
	}
	defer backupMu.Unlock()
	if storageID == 0 {
		var l model.StorageLocation
		if a.DB.Where("type = ?", model.StoreBackup).Order("id").First(&l).Error != nil {
			return "", i18n.Err("no_storage_for_backups")
		}
		storageID = l.ID
	}
	dst, err := a.Driver(storageID)
	if err != nil {
		return "", err
	}
	name, tmp, err := a.archive(withMedia, a.Settings().BackupEncrypt)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if l, ok := dst.(*storage.Local); ok && l.Take(name, tmp) == nil { // on the same disk: a copy would need as much room again
		return name, nil
	}
	return name, dst.Put(name, tmp)
}

// BackupLocal leaves the archive in the backup folder of this server, whatever storage is
// chosen in the settings: the installation script needs it, and then copies it out of the container.
func (a *App) BackupLocal(withMedia bool) (string, error) {
	name, tmp, err := a.archive(withMedia, a.Settings().BackupEncrypt)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(a.Path("backups"), 0o755); err != nil {
		return "", err
	}
	return name, os.Rename(tmp, a.Path("backups", name))
}

// roomFor refuses a backup that would not fit. It is made on this disk, and the database is there in plain text too, for a while: a
// disk that gets full stops the database, and the station with it.
func (a *App) roomFor(withMedia bool) error {
	if a.DB == nil { // a test
		return nil
	}
	var need uint64
	if err := a.DB.Raw(`SELECT coalesce(sum(pg_table_size(oid)), 0)::bigint FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace`).Row().Scan(&need); err != nil {
		return err
	}
	if withMedia {
		for _, l := range a.onThisDisk() {
			_ = filepath.WalkDir(l.Path, func(_ string, d os.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if fi, err := d.Info(); err == nil {
						need += uint64(fi.Size())
					}
				}
				return nil
			})
		}
	}
	if need, free := need+backupRoom, a.freeDisk(); free < need {
		return i18n.Err("making_a_backup_needs_n_gb", "need", gb(need), "free", gb(free))
	}
	return nil
}

// onThisDisk are the storages a whole backup takes with it.
func (a *App) onThisDisk() (out []model.StorageLocation) {
	var ls []model.StorageLocation
	a.DB.Where("adapter = 'local' AND type <> ?", model.StoreBackup).Find(&ls)
	for _, l := range ls {
		if rel, err := filepath.Rel(a.Cfg.DataDir, l.Path); err == nil && !strings.HasPrefix(rel, "..") {
			out = append(out, l)
		}
	}
	return out
}

// archive prepares a temporary .tar.gz with database, images and, on request, every audio file. The secrets in the database are
// always sealed; encrypt closes the whole file too, and then its name ends with .age.
func (a *App) archive(withMedia, encrypt bool) (name, tmp string, err error) {
	env, err := a.pgEnv()
	if err != nil {
		return "", "", err
	}
	if err := a.roomFor(withMedia); err != nil {
		return "", "", err
	}
	sql := a.Path("tmp", Token(8)+".sql")
	defer os.Remove(sql)
	ctx, cancel := context.WithTimeout(a.ctx, time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nice", "-n", "10", a.pgTool("pg_dump"), "--clean", "--if-exists", "--no-owner", "--no-privileges", "--exclude-table-data=public.openregia_undo", "--exclude-table-data=public.room_messages", "--exclude-table-data=public.listener_days", // the first two are deleted after a few hours, and a copy would keep them. The days are worked out again
		"-f", sql)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", "", i18n.Err("copying_the_database_failed_error", "error", strings.TrimSpace(string(out)))
	}
	tmp = a.Path("tmp", Token(8)+".tar.gz")
	f, err := os.Create(tmp)
	if err != nil {
		return "", "", err
	}
	var out io.WriteCloser = keepOpen{f}
	if encrypt {
		if out, err = a.Keys.Encrypt(f, a.ways()...); err != nil {
			return "", "", errors.Join(err, f.Close(), os.Remove(tmp))
		}
	}
	gz, err := gzip.NewWriterLevel(out, gzip.BestSpeed) // music and pictures do not get any smaller: the processor is for the station
	if err != nil {
		return "", "", errors.Join(err, f.Close())
	}
	tw := tar.NewWriter(gz)
	add := func(src, name string) error {
		in, err := os.Open(src)
		if errors.Is(err, fs.ErrNotExist) && name != "database.sql" {
			return nil // deleted in the meantime: with all the music this takes a while
		}
		if err != nil {
			return err
		}
		defer in.Close()
		fi, err := in.Stat()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: fi.Size(), ModTime: fi.ModTime(), PAXRecords: map[string]string{madeBy: Version}}); err != nil {
			return err
		}
		_, err = io.CopyN(tw, in, fi.Size())
		return err
	}
	if err = add(sql, "database.sql"); err == nil {
		err = a.eachKept(add)
	}
	if err == nil && withMedia {
		for _, l := range a.onThisDisk() {
			if rel, e := filepath.Rel(a.Cfg.DataDir, l.Path); e == nil && err == nil {
				err = eachFile(l.Path, filepath.ToSlash(rel), add)
			}
		}
	}
	for _, c := range []io.Closer{tw, gz, out, f} {
		if e := c.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		os.Remove(tmp)
		return "", "", err
	}
	kind := "data"
	if withMedia {
		kind = "full"
	}
	return backupPrefix + kind + "-" + time.Now().Format("2006-01-02_15-04-05") + backupEnd + map[bool]string{true: ".age"}[encrypt], tmp, nil
}

func (a *App) Backups() []BackupFile {
	out := []BackupFile{}
	var ls []model.StorageLocation
	a.DB.Where("type = ?", model.StoreBackup).Find(&ls)
	for _, l := range ls {
		some, _ := a.backupsIn(&l)
		out = append(out, some...)
	}
	sortBackups(out)
	return out
}

func (a *App) backupsIn(l *model.StorageLocation) (out []BackupFile, err error) {
	d, err := a.Store.For(l)
	if err != nil {
		return nil, err
	}
	err = d.Walk(a.ctx, func(i storage.Info) error {
		if !i.Dir && IsBackup(i.Path) && !storage.Under(i.Path, momentsDir) {
			out = append(out, BackupFile{l.ID, l.Name, i.Path, i.Size, time.Unix(i.Mtime, 0), strings.HasSuffix(i.Path, ".age")})
		}
		return nil
	})
	sortBackups(out)
	return out, err
}

func sortBackups(l []BackupFile) {
	slices.SortStableFunc(l, func(x, y BackupFile) int { return y.CreatedAt.Compare(x.CreatedAt) })
}

// backupDue tells whether the backup of today is still to be made. If the server was off at the planned time, it runs as soon as
// possible. If it failed it is tried again every hour, for a while: a storage that is down for ten minutes is not worth a day.
func backupDue(s *Settings, now time.Time) bool {
	due := time.Date(now.Year(), now.Month(), now.Day(), s.BackupTime/100, s.BackupTime%100, 0, 0, now.Location())
	if !s.BackupEnabled || now.Before(due) {
		return false
	}
	if last := s.BackupLast; last != nil && !last.Before(due) {
		return s.BackupLastError != "" && now.Sub(*last) >= time.Hour && now.Sub(due) < 5*time.Hour
	}
	return true
}

func (a *App) scheduledBackup() {
	s, now := a.Settings(), time.Now()
	if !backupDue(s, now) || now.Sub(a.Started) < 2*time.Minute {
		return
	}
	_, err := a.Backup(s.BackupStorageID, s.BackupMedia)
	if errors.Is(err, errBackupBusy) { // one made by hand, or the copy of the continuous backup, which begins at the same time: in a minute
		return
	}
	_ = a.UpdateSettings(func(s *Settings) error {
		s.BackupLast, s.BackupLastError = &now, ""
		if err != nil {
			s.BackupLastError = i18n.Pack(err)
		}
		return nil
	})
	if err != nil {
		slog.Error("backup failed", "err", err)
		return
	}
	if s.BackupKeep > 0 {
		n := map[uint]int{}
		for _, b := range a.Backups() {
			if !strings.HasPrefix(b.Path, backupPrefix) {
				continue
			}
			if n[b.StorageID]++; n[b.StorageID] > s.BackupKeep {
				if d, err := a.Driver(b.StorageID); err == nil {
					_ = d.Delete(b.Path)
				}
			}
		}
	}
}

// BackupTrouble is for who looks after the server, until a backup goes well.
func (a *App) BackupTrouble() *Warning {
	s := a.Settings()
	if s.BackupEnabled && s.BackupLastError != "" {
		return &Warning{"backup", i18n.Note("the_last_automatic_backup_failed_error", "error", s.BackupLastError), i18n.Note("check_the_storage_and_make_one_by_hand")}
	}
	if m := a.MomentsState(); s.BackupContinuous && m != nil && m.Error != "" && time.Since(m.failing) > momentsPatience {
		return &Warning{"moments", i18n.Note("the_continuous_backup_is_stuck", "error", m.Error), i18n.Note("check_the_storage_and_make_one_by_hand")}
	}
	return nil
}

// Asker gets from a person what opens a backup when the keys of this server do not: a recovery code, a password, the text of
// a key. An empty answer stops there. The right one is asked for only once.
type Asker struct {
	Ask   func() string
	Typed string
}

// OpenBackup reads a backup, encrypted or not.
func OpenBackup(cfg Config, file string, who *Asker) (io.ReadCloser, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	r, err := openBackup(cfg, f, who)
	if err != nil {
		f.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{r, f}, nil
}

func openBackup(cfg Config, f *os.File, who *Asker) (io.Reader, error) {
	start := make([]byte, 64)
	n, _ := io.ReadFull(f, start)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if !vault.Encrypted(start[:n]) {
		return f, nil
	}
	keys, err := openKeyring(cfg)
	if err != nil {
		return nil, err
	}
	typed := who.Typed
	for {
		r, err := vault.Decrypt(f, keys.Keys(), typed)
		if err == nil {
			who.Typed = typed
		}
		if err == nil || !errors.Is(err, vault.ErrWrong) {
			return r, err
		}
		if who.Ask != nil {
			typed = who.Ask()
		} else {
			typed = ""
		}
		if typed == "" {
			return nil, i18n.Err("this_backup_opens_with_another_key")
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
}

// checkBackup reads a backup up to its end: one that is damaged or cut is found before touching anything.
func checkBackup(cfg Config, file string, who *Asker) error {
	in, err := OpenBackup(cfg, file, who)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if errors.Is(err, gzip.ErrHeader) || errors.Is(err, io.EOF) {
		return i18n.Err("the_file_isnt_an_openregia_backup")
	}
	if err != nil { // the first piece of an encrypted one was changed
		return i18n.Err("this_backup_is_damaged", "error", err)
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return i18n.Err("this_backup_is_damaged", "error", err)
	}
	return nil
}

// dropAll takes away every table, except the ones an extension of the database brought.
const dropAll = `DO $$ DECLARE t text; BEGIN FOR t IN SELECT format('%I', relname) FROM pg_class c WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p') ` +
	`AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype = 'e') LOOP EXECUTE 'DROP TABLE IF EXISTS public.' || t || ' CASCADE'; END LOOP; END $$;`

// onlySQL copies the content of a database so that psql runs nothing but SQL: its own commands, which can start programs, stay
// closed behind a key that whoever wrote the file cannot know. Our backups have such a lock too, with another key: it goes.
// Each line is shown to look, if there is one.
func onlySQL(to io.Writer, from io.Reader, look func(line []byte)) error {
	w, r := bufio.NewWriter(to), bufio.NewReaderSize(from, 1<<16)
	fmt.Fprintf(w, "\\restrict %s\n", HashToken(Token(24)))
	fmt.Fprintln(w, "DROP FUNCTION IF EXISTS public.openregia_changed() CASCADE;")                                              // of the continuous backup: it would stay on the tables this backup does not know
	fmt.Fprintln(w, "DROP FUNCTION IF EXISTS public.openregia_remember() CASCADE; DROP TABLE IF EXISTS public.openregia_undo;") // how things were has nothing to do with what comes now
	fmt.Fprintln(w, dropAll)                                                                                                    // a table this backup does not know would hold on to the others, or keep the rows of today
	for begins := true; ; {
		b, err := r.ReadSlice('\n')
		if begins && look != nil {
			look(b)
		}
		if !(begins && (bytes.HasPrefix(b, []byte("\\restrict ")) || bytes.HasPrefix(b, []byte("\\unrestrict ")))) {
			if _, err := w.Write(b); err != nil {
				return err
			}
		}
		begins = err == nil // a longer line comes in pieces
		if err == io.EOF {
			return w.Flush()
		}
		if err != nil && err != bufio.ErrBufferFull {
			return err
		}
	}
}

// save writes what only the program may read.
func save(file string, from io.Reader) error {
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, from)
	return errors.Join(err, out.Close())
}

// Restore brings database and files back to the state of the backup. The server must be restarted right after.
func Restore(cfg Config, file string, who *Asker) error {
	if fi, err := os.Stat(file); err == nil && fi.Size() < 4<<30 { // with all the music it would take too long
		if err := checkBackup(cfg, file, who); err != nil {
			return err
		}
	}
	a := &App{appState: &appState{Cfg: cfg}}
	f, err := OpenBackup(cfg, file, who)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return i18n.Err("the_file_isnt_an_openregia_backup")
	}
	root, err := os.OpenRoot(cfg.DataDir) // no file in the archive may leave the data folder
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("tmp", 0o755); err != nil { // emptied at every start: a restore that is stopped halfway leaves nothing behind
		return err
	}
	tr := tar.NewReader(gz)
	done, changes := false, ""
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.ToSlash(filepath.Clean(h.Name))
		if name == "changes.jsonl" { // what came after the copy: see moments.go
			changes = filepath.Join(cfg.DataDir, "tmp", "restore.jsonl")
			_ = os.Remove(changes)
			defer os.Remove(changes)
			if err := save(changes, tr); err != nil {
				return err
			}
			continue
		}
		if name == "database.sql" {
			if v := h.PAXRecords[madeBy]; Newer(v, Version) { // nothing has been touched yet: the database comes first
				return i18n.Err("this_backup_is_of_a_newer_version", "version", v, "here", Version)
			}
			tmp := filepath.Join(cfg.DataDir, "tmp", "restore.sql")
			_ = os.Remove(tmp)
			out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // every secret is in there
			if err != nil {
				return err
			}
			err = onlySQL(out, tr, nil)
			out.Close()
			defer os.Remove(tmp)
			if err != nil {
				return err
			}
			env, err := a.pgEnv()
			if err != nil {
				return err
			}
			cmd := exec.Command("psql", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-q", "-c", keepCare, "-f", tmp, "-c", putCare)
			cmd.Env = append(env, "PGOPTIONS=-c client_min_messages=warning") // otherwise an error is under a hundred lines about what goes
			if b, err := cmd.CombinedOutput(); err != nil {
				return i18n.Err("restoring_the_database_failed_error", "error", strings.TrimSpace(string(b)))
			}
			done = true
			continue
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		out, err := root.Create(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		out.Close()
		if err != nil {
			return err
		}
		_ = os.Chtimes(filepath.Join(cfg.DataDir, name), h.ModTime, h.ModTime)
	}
	if !done {
		return i18n.Err("the_database_is_missing")
	}
	if err := applyChanges(cfg, changes); err != nil {
		return i18n.Err("restoring_the_database_failed_error", "error", err)
	}
	return os.RemoveAll(filepath.Join(cfg.DataDir, momentsDir)) // the continuous backup starts again from a new copy
}
