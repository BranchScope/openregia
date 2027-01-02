package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// Music that lasts as long as who talks. The track is only marked: the page of the Studio gets a small file with what it needs of it.

const BedLoop = 120.0 // seconds from the beginning to the end of the loop, at most

// PointsOf are its points, as the sound of it is made with them.
func PointsOf(b *model.Bed) audio.BedMarks {
	return audio.BedMarks{Start: b.Start, LoopFrom: b.LoopFrom, LoopTo: b.LoopTo, Hit: b.Hit, Bar: b.Bar}
}

// FindBed listens to a track and proposes where a bed made of it begins, goes round and ends.
func (a *App) FindBed(m *model.Media) (*audio.BedMarks, error) {
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return nil, err
	}
	p, err := fetch(d, m.Path, time.Minute)
	if err != nil {
		return nil, err
	}
	return audio.FindBed(p)
}

var bedding sync.Mutex // one at a time: they are made once, when somebody changes them

// BedFile is the sound of a bed on this disk, made now if nobody has asked for it yet.
func (a *App) BedFile(ctx context.Context, b *model.Bed, m *model.Media) (string, error) {
	_, _, db := a.Engine(b.StationID).Heard(m)
	h := sha256.Sum256(fmt.Appendf(nil, "%d %s %d %d %.2f %+v", m.StorageID, m.Path, m.Size, m.Mtime, db, PointsOf(b)))
	to := a.Path("cache", "beds", hex.EncodeToString(h[:16])+".flac")
	ready := func() bool {
		now := time.Now()
		return os.Chtimes(to, now, now) == nil // the cleanup takes away those that nobody asks for
	}
	if ready() {
		return to, nil
	}
	bedding.Lock()
	defer bedding.Unlock()
	if ready() {
		return to, nil
	}
	tmp := to + ".new.flac"
	defer os.Remove(tmp)
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), a.drawBed(ctx, b, m, tmp, db)); err != nil {
		return "", err
	}
	return to, os.Rename(tmp, to)
}

func (a *App) drawBed(ctx context.Context, b *model.Bed, m *model.Media, to string, db float64) error {
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return err
	}
	src, err := fetch(d, m.Path, time.Minute)
	if err != nil {
		return err
	}
	return PointsOf(b).Render(ctx, src, to, m.Length, db)
}

// HearBed makes one that nobody has saved yet, for who is moving its points. The file is theirs to delete.
func (a *App) HearBed(ctx context.Context, b *model.Bed, m *model.Media) (string, error) {
	_, _, db := a.Engine(b.StationID).Heard(m)
	bedding.Lock()
	defer bedding.Unlock()
	tmp := a.Path("tmp", Token(8)+".flac")
	if err := a.drawBed(ctx, b, m, tmp, db); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// tendBeds forgets the sounds that nobody has asked for in a month. They are made again in a moment.
func (a *App) tendBeds() {
	l, _ := filepath.Glob(a.Path("cache", "beds", "*"))
	box, _ := filepath.Glob(a.Path("cache", "box", "*"))
	for _, p := range append(l, box...) {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > 30*24*time.Hour {
			_ = os.Remove(p)
		}
	}
}
