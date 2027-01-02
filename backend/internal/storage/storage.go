// Package storage hides the differences between local disk, S3 and SFTP.
package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

type Info struct {
	Path  string
	Size  int64
	Mtime int64
	Dir   bool
}

// Driver always works with relative paths, separated by "/".
type Driver interface {
	Walk(ctx context.Context, fn func(Info) error) error
	List(p string) ([]Info, error) // direct content of a folder
	Stat(p string) (Info, error)
	Open(p string) (io.ReadSeekCloser, error)
	Put(p, localFile string) error
	Delete(p string) error // file, or folder with everything in it
	Rename(from, to string) error
	Mkdir(p string) error
	// Local returns a path that ffmpeg and Liquidsoap can read, downloading a copy to the
	// cache if the storage is remote.
	Local(p string) (string, error)
	IsLocal() bool
}

// BinDir is where what was deleted waits. Nobody finds it by looking through a storage: only who knows the path.
const BinDir = ".openregia-bin"

var ErrPath = i18n.Err("invalid_path")

// Clean normalizes a path received from outside: it can never leave the root.
func Clean(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.ReplaceAll(p, "\x00", "")
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

// Exists tells whether something is there. An error means that the storage did not say: it is not the same as no.
func Exists(d Driver, p string) (bool, error) {
	_, err := d.Stat(p)
	if err != nil && Missing(err) {
		return false, nil
	}
	return err == nil, err
}

// Under tells whether p is inside the folder dir (compared segment by segment:
// "Rock" does not contain "Rock Classics/x.mp3").
func Under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

type Manager struct {
	CacheDir string
	mu       sync.Mutex
	drivers  map[uint]entry
	mirrors  map[uint]*mirrored
}

type entry struct {
	key string
	d   Driver
}

func NewManager(cacheDir string) *Manager {
	return &Manager{CacheDir: cacheDir, drivers: map[uint]entry{}, mirrors: map[uint]*mirrored{}}
}

func key(l *model.StorageLocation) string {
	return strings.Join([]string{l.Adapter, l.Path, l.S3Endpoint, l.S3Region, l.S3Bucket, l.S3AccessKey, l.S3SecretKey, strconv.FormatBool(l.S3PathStyle),
		l.SftpHost, strconv.Itoa(l.SftpPort), l.SftpUser, l.SftpPassword, l.SftpKey, l.SftpHostKey}, "\x1f")
}

// For returns the driver of the storage, creating it again if the configuration changed.
func (m *Manager) For(l *model.StorageLocation) (Driver, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(l)
	if e, ok := m.drivers[l.ID]; ok && e.key == k {
		return e.d, nil
	}
	d, err := m.Build(l)
	if err != nil {
		return nil, err
	}
	if e, ok := m.drivers[l.ID]; ok {
		time.AfterFunc(retire, func() { Close(e.d) })
	}
	m.drivers[l.ID] = entry{k, d}
	return d, nil
}

// Forget is for a storage that is not there any more.
func (m *Manager) Forget(id uint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.drivers[id]; ok {
		go Close(e.d)
	}
	delete(m.drivers, id)
	delete(m.mirrors, id)
}

// Close ends the connection of a driver, if it keeps one open.
func Close(d Driver) {
	if c, ok := d.(io.Closer); ok {
		_ = c.Close()
	}
}

// Mirrored returns d with its second copy, always the same object as long as neither changes.
func (m *Manager) Mirrored(id uint, d, second Driver) Driver {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x := m.mirrors[id]; x != nil && x.Driver == d && x.copy == second {
		return x
	}
	x := &mirrored{Driver: d, copy: second}
	m.mirrors[id] = x
	return x
}

func (m *Manager) Build(l *model.StorageLocation) (Driver, error) {
	c := &cache{dir: filepath.Join(m.CacheDir, strconv.FormatUint(uint64(l.ID), 10))}
	if vault.Locked(l.S3SecretKey) || vault.Locked(l.SftpPassword) || vault.Locked(l.SftpKey) {
		return nil, i18n.Err("a_key_is_locked")
	}
	switch l.Adapter {
	case "", "local":
		if l.Path == "" {
			return nil, i18n.Err("the_storage_path_is_missing")
		}
		if err := os.MkdirAll(l.Path, 0o755); err != nil {
			return nil, err
		}
		return &Local{Root: l.Path}, nil
	case "s3":
		return newS3(l, c)
	case "sftp":
		return newSFTP(l, c)
	}
	return nil, i18n.Err("unknown_storage_type_type", "type", l.Adapter)
}

// ---------------------------------------------------------------- local disk

type Local struct{ Root string }

func (l *Local) abs(p string) string { return filepath.Join(l.Root, filepath.FromSlash(Clean(p))) }
func (l *Local) IsLocal() bool       { return true }

func (l *Local) Walk(ctx context.Context, fn func(Info) error) error {
	return filepath.WalkDir(l.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == l.Root {
				return err
			}
			return nil // a file that vanishes halfway through the scan must not stop everything
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(l.Root, p)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			if fi, err := d.Info(); err == nil && leftover(fi) {
				_ = os.Remove(p)
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil || (!fi.Mode().IsRegular() && !fi.IsDir()) {
			return nil
		}
		return fn(Info{filepath.ToSlash(rel), fi.Size(), fi.ModTime().Unix(), fi.IsDir()})
	})
}

func (l *Local) Stat(p string) (Info, error) {
	fi, err := os.Stat(l.abs(p))
	if err != nil {
		return Info{}, err
	}
	return Info{Clean(p), fi.Size(), fi.ModTime().Unix(), fi.IsDir()}, nil
}

func (l *Local) Open(p string) (io.ReadSeekCloser, error) { return os.Open(l.abs(p)) }

// unfinished is the name of a file while it arrives. What steps aside for another one, or has an extension, is not among these.
var unfinished = regexp.MustCompile(`^\.openregia-[0-9a-z]+$`)

// leftover recognizes what is left of a file that stopped arriving, because the line dropped or the server was turned off: nobody sees it, and
// a few backups cut halfway fill a storage.
func leftover(fi fs.FileInfo) bool {
	return fi.Mode().IsRegular() && unfinished.MatchString(fi.Name()) && time.Since(fi.ModTime()) > 24*time.Hour
}

// Put writes to a hidden temporary file in the same folder and then renames it: readers see
// either the old file or the complete new one, never half of it.
func (l *Local) Put(p, localFile string) error {
	dst := l.abs(p)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(localFile)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".openregia-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		_ = os.Chmod(tmp.Name(), 0o644)
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// Take moves here a file of the same disk, without copying it.
func (l *Local) Take(p, file string) error {
	dst := l.abs(p)
	return errors.Join(os.MkdirAll(filepath.Dir(dst), 0o755), os.Chmod(file, 0o644), os.Rename(file, dst))
}

func (l *Local) Delete(p string) error {
	if Clean(p) == "" {
		return ErrPath
	}
	return os.RemoveAll(l.abs(p))
}

func (l *Local) Rename(a, b string) error {
	if Clean(a) == "" || Clean(b) == "" {
		return ErrPath
	}
	if _, err := os.Stat(l.abs(b)); err == nil {
		return i18n.Err("an_item_called_name_already_exists", "name", path.Base(b))
	}
	if err := os.MkdirAll(filepath.Dir(l.abs(b)), 0o755); err != nil {
		return err
	}
	return os.Rename(l.abs(a), l.abs(b))
}

func (l *Local) Mkdir(p string) error           { return os.MkdirAll(l.abs(p), 0o755) }
func (l *Local) Local(p string) (string, error) { _, err := os.Stat(l.abs(p)); return l.abs(p), err }

// List lists the direct content of a folder, without going into subfolders.
func (l *Local) List(p string) ([]Info, error) {
	es, err := os.ReadDir(l.abs(p))
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range es {
		fi, err := e.Info()
		if err != nil || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, Info{Clean(p + "/" + e.Name()), fi.Size(), fi.ModTime().Unix(), fi.IsDir()})
	}
	return out, nil
}
