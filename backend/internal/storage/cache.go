package storage

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
)

const (
	cacheMax = 5 << 30
	downFor  = 20 * time.Second
)

// ErrDown segnala un archivio remoto che non risponde.
var ErrDown = errors.New("l'archivio remoto non risponde")

// cache conserva una copia locale dei file remoti. Ogni file si scarica una volta sola
// anche se richiesto da più parti, e lo scaricamento di uno non fa aspettare gli altri.
// Se l'archivio non risponde si usa l'ultima copia, così la radio continua a suonare.
type cache struct {
	dir  string
	mu   sync.Mutex
	busy map[string]*download
	down time.Time // fino a quando considerare l'archivio irraggiungibile
	bad  bool      // l'ultimo tentativo è fallito
}

type download struct {
	done chan struct{}
	path string
	err  error
}

func hash(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || minio.ToErrorResponse(err).StatusCode == http.StatusNotFound
}

func (c *cache) get(d Driver, p string) (string, error) {
	p = Clean(p)
	c.mu.Lock()
	if time.Now().Before(c.down) {
		c.mu.Unlock()
		return c.last(p, ErrDown)
	}
	if b := c.busy[p]; b != nil {
		c.mu.Unlock()
		<-b.done
		return b.path, b.err
	}
	if c.busy == nil {
		c.busy = map[string]*download{}
	}
	b := &download{done: make(chan struct{})}
	c.busy[p] = b
	c.mu.Unlock()

	b.path, b.err = c.fetch(d, p)
	if b.err != nil && !missing(b.err) {
		c.mu.Lock()
		c.down = time.Now().Add(downFor)
		c.bad = true
		c.mu.Unlock()
		b.path, b.err = c.last(p, fmt.Errorf("%w (%v)", ErrDown, b.err))
	} else {
		c.mu.Lock()
		c.bad = false
		c.mu.Unlock()
	}
	c.mu.Lock()
	delete(c.busy, p)
	c.mu.Unlock()
	close(b.done)
	return b.path, b.err
}

// last trova la copia più recente già scaricata, oppure restituisce err.
func (c *cache) last(p string, err error) (string, error) {
	var best string
	var at time.Time
	l, _ := filepath.Glob(filepath.Join(c.dir, hash(p)+"-*"))
	for _, f := range l {
		if fi, e := os.Stat(f); e == nil && fi.ModTime().After(at) {
			best, at = f, fi.ModTime()
		}
	}
	if best == "" {
		return "", err
	}
	return best, nil
}

func (c *cache) fetch(d Driver, p string) (string, error) {
	info, err := d.Stat(p)
	if err != nil {
		return "", err
	}
	if info.Dir {
		return "", fs.ErrNotExist
	}
	base := hash(p) + "-"
	dst := filepath.Join(c.dir, base+hash(fmt.Sprint(info.Size, "|", info.Mtime))[:12]+path.Ext(p))
	if fi, err := os.Stat(dst); err == nil && fi.Size() == info.Size {
		now := time.Now()
		_ = os.Chtimes(dst, now, now)
		return dst, nil
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return "", err
	}
	in, err := d.Open(p)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(c.dir, ".dl-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(tmp, in)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil && n != info.Size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		_ = os.Chmod(tmp.Name(), 0o644)
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	c.trim(dst)
	return dst, nil
}

// trim elimina le copie usate meno di recente quando la cache supera il limite.
func (c *cache) trim(keep string) {
	entries, _ := os.ReadDir(c.dir)
	type f struct {
		p string
		s int64
		t time.Time
	}
	var fs []f
	var total int64
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		p := filepath.Join(c.dir, e.Name())
		if strings.HasPrefix(e.Name(), ".dl-") {
			if time.Since(fi.ModTime()) > 6*time.Hour { // scaricamento interrotto da uno spegnimento
				os.Remove(p)
			}
			continue
		}
		fs = append(fs, f{p, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.Before(fs[j].t) })
	for _, x := range fs {
		if total <= cacheMax {
			return
		}
		if x.p != keep && os.Remove(x.p) == nil {
			total -= x.s
		}
	}
}

// Down dice se un archivio remoto non risponde.
func Down(d Driver) bool {
	var c *cache
	switch x := d.(type) {
	case *s3driver:
		c = x.cache
	case *sftpDriver:
		c = x.cache
	}
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bad
}
