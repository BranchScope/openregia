// Package storage nasconde le differenze tra disco locale, S3 e SFTP.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"openregia/internal/model"
)

type Info struct {
	Path  string
	Size  int64
	Mtime int64
	Dir   bool
}

// Driver lavora sempre con percorsi relativi, separati da "/".
type Driver interface {
	Walk(ctx context.Context, fn func(Info) error) error
	List(p string) ([]Info, error) // contenuto diretto di una cartella
	Stat(p string) (Info, error)
	Open(p string) (io.ReadSeekCloser, error)
	Put(p, localFile string) error
	Delete(p string) error // file oppure cartella con tutto il contenuto
	Rename(from, to string) error
	Mkdir(p string) error
	// Local restituisce un percorso leggibile da ffmpeg e Liquidsoap,
	// scaricando una copia in cache se l'archivio è remoto.
	Local(p string) (string, error)
	IsLocal() bool
}

var ErrPath = errors.New("percorso non valido")

// Clean normalizza un percorso ricevuto dall'esterno: non può mai uscire dalla radice.
func Clean(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.ReplaceAll(p, "\x00", "")
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

// Under dice se p si trova dentro la cartella dir (confronto per segmenti:
// "Rock" non contiene "Rock Italiano/x.mp3").
func Under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

type Manager struct {
	CacheDir string
	mu       sync.Mutex
	drivers  map[uint]entry
}

type entry struct {
	key string
	d   Driver
}

func NewManager(cacheDir string) *Manager {
	return &Manager{CacheDir: cacheDir, drivers: map[uint]entry{}}
}

func key(l *model.StorageLocation) string {
	return strings.Join([]string{l.Adapter, l.Path, l.S3Endpoint, l.S3Region, l.S3Bucket, l.S3AccessKey, l.S3SecretKey, fmt.Sprint(l.S3PathStyle),
		l.SftpHost, fmt.Sprint(l.SftpPort), l.SftpUser, l.SftpPassword, l.SftpKey, l.SftpHostKey}, "\x1f")
}

// For restituisce il driver dell'archivio, ricreandolo se la configurazione è cambiata.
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
	m.drivers[l.ID] = entry{k, d}
	return d, nil
}

func (m *Manager) Build(l *model.StorageLocation) (Driver, error) {
	c := &cache{dir: filepath.Join(m.CacheDir, fmt.Sprint(l.ID))}
	switch l.Adapter {
	case "", "local":
		if l.Path == "" {
			return nil, errors.New("manca il percorso dell'archivio")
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
	return nil, fmt.Errorf("tipo di archivio sconosciuto: %s", l.Adapter)
}

// ---------------------------------------------------------------- disco locale

type Local struct{ Root string }

func (l *Local) abs(p string) string { return filepath.Join(l.Root, filepath.FromSlash(Clean(p))) }
func (l *Local) IsLocal() bool       { return true }

func (l *Local) Walk(ctx context.Context, fn func(Info) error) error {
	return filepath.WalkDir(l.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == l.Root {
				return err
			}
			return nil // un file sparito a metà scansione non deve fermare tutto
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

// Put scrive in un file temporaneo nascosto nella stessa cartella e poi rinomina:
// chi legge vede o il vecchio file o quello nuovo completo, mai uno a metà.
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
		return fmt.Errorf("esiste già un elemento chiamato %q", path.Base(b))
	}
	if err := os.MkdirAll(filepath.Dir(l.abs(b)), 0o755); err != nil {
		return err
	}
	return os.Rename(l.abs(a), l.abs(b))
}

func (l *Local) Mkdir(p string) error           { return os.MkdirAll(l.abs(p), 0o755) }
func (l *Local) Local(p string) (string, error) { _, err := os.Stat(l.abs(p)); return l.abs(p), err }

// List elenca il contenuto diretto di una cartella, senza scendere nelle sottocartelle.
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
