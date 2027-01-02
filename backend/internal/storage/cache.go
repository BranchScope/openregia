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
	"sync/atomic"
	"time"

	"github.com/minio/minio-go/v7"

	"openregia/internal/i18n"
)

const downFor = 20 * time.Second

var cacheMax atomic.Int64

func init() { cacheMax.Store(5 << 30) }

// SetCacheLimit sets how much space the local copies of each remote storage can take.
func SetCacheLimit(bytes int64) { cacheMax.Store(max(bytes, 100<<20)) }

// ErrDown reports a remote storage that does not respond.
var ErrDown = i18n.Err("the_remote_storage_isnt_responding")

// cache keeps a local copy of remote files. Each file is downloaded only once, even when
// requested from several places, and downloading one does not make the others wait.
// If the storage does not respond the last copy is used, so the radio keeps playing.
type cache struct {
	dir  string
	mu   sync.Mutex
	busy map[string]*download
	tidy sync.Mutex // one at a time: two would throw away twice as much
	down time.Time  // how long to consider the storage unreachable
	bad  bool       // the last attempt failed
}

type download struct {
	done chan struct{}
	path string
	err  error
}

func hash(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

// Missing tells whether a storage said that a file is not there, and not that it could not be asked.
func Missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || minio.ToErrorResponse(err).StatusCode == http.StatusNotFound
}

// errChanging: somebody is still writing it.
var errChanging = errors.New("the file is not as long as it was a moment ago")

// onlyThis tells whether the trouble is with one file, and not with the storage: it may not be read, somebody is writing it, or it is in the
// part of an S3 where files have to be asked for hours before.
func onlyThis(err error) bool {
	return errors.Is(err, errChanging) || errors.Is(err, fs.ErrPermission) || minio.ToErrorResponse(err).Code == "InvalidObjectState"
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
	if b.err != nil && onlyThis(b.err) { // the storage answers: the others can be had
		b.path, b.err = c.last(p, b.err)
	} else if b.err != nil && !Missing(b.err) {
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

// last finds the most recent copy already downloaded, or returns err.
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
		err = errChanging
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

// trim deletes the least recently used copies when the cache goes over its limit.
func (c *cache) trim(keep string) {
	c.tidy.Lock()
	defer c.tidy.Unlock()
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
			if time.Since(fi.ModTime()) > 6*time.Hour { // download interrupted by a shutdown
				os.Remove(p)
			}
			continue
		}
		fs = append(fs, f{p, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.Before(fs[j].t) })
	for _, x := range fs {
		if total <= cacheMax.Load() {
			return
		}
		if x.p != keep && os.Remove(x.p) == nil {
			total -= x.s
		}
	}
}

func cacheOf(d Driver) *cache {
	switch x := d.(type) {
	case *mirrored:
		return cacheOf(x.Driver)
	case *s3driver:
		return x.cache
	case *sftpDriver:
		return x.cache
	}
	return nil
}

// Ready returns the file only if it is already on this server, without downloading anything.
func Ready(d Driver, p string) (string, bool) {
	c := cacheOf(d)
	if c == nil {
		f, err := d.Local(p)
		return f, err == nil
	}
	f, err := c.last(Clean(p), ErrDown)
	return f, err == nil
}

// Down tells whether a remote storage is not responding.
func Down(d Driver) bool {
	c := cacheOf(d)
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bad
}
