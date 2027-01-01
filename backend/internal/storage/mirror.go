package storage

import (
	"io"
	"sync"
)

// mirrored reads from a second storage when the first one fails. Everything else, writing
// included, always happens on the first one: the copy is kept up to date by the background task.
type mirrored struct {
	Driver
	copy Driver

	mu     sync.Mutex
	inUse  bool
	failed bool
}

func (m *mirrored) Local(p string) (string, error) {
	f, err := m.Driver.Local(p)
	if err == nil {
		// Down is still true when an old copy from the cache was served.
		m.set(false, Down(m.Driver))
		return f, nil
	}
	c, err2 := m.copy.Local(p)
	if err2 != nil {
		m.set(false, true)
		return "", err
	}
	m.set(true, !Missing(err))
	return c, nil
}

func (m *mirrored) set(inUse, failed bool) {
	m.mu.Lock()
	m.inUse, m.failed = inUse, failed
	m.mu.Unlock()
}

// OnMirror tells whether the second storage is standing in for the first one.
func OnMirror(d Driver) bool {
	m, ok := d.(*mirrored)
	if !ok {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inUse && m.failed || Down(m.Driver) && !Down(m.copy)
}

func (m *mirrored) Stat(p string) (Info, error) {
	err := error(ErrDown)
	if !Down(m.Driver) {
		var i Info
		if i, err = m.Driver.Stat(p); err == nil || Missing(err) {
			return i, err
		}
	}
	if i, e := m.copy.Stat(p); e == nil {
		return i, nil
	}
	return Info{}, err // not what the copy says: it may not have the file yet
}

func (m *mirrored) Open(p string) (io.ReadSeekCloser, error) {
	if !Down(m.Driver) {
		if _, err := m.Driver.Stat(p); err == nil { // S3 reports errors only while reading
			return m.Driver.Open(p)
		}
	}
	return m.copy.Open(p)
}
