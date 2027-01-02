package api

import (
	"bytes"
	"hash/crc32"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

var uploading sync.Map

var uploadID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

const maxUpload = 4 << 30

var saving [64]sync.Mutex // by name

// receiveChunk appends a part of a file. Files arrive in parts so that a large upload is
// not lost when the connection drops: it resumes from where it was.
// It returns the path only when the file is complete.
func receiveChunk(c *Ctx) (string, error) { return receivePart(c, itoa(c.User.ID)) }

// receivePart is receiveChunk for who has no account too: nobody continues the file of somebody else.
func receivePart(c *Ctx, who string) (string, error) { return receiveUpTo(c, who, maxUpload) }

func receiveUpTo(c *Ctx, who string, most int64) (string, error) {
	id := c.Q("id")
	if !uploadID.MatchString(id) {
		return "", bad("invalid_upload")
	}
	offset, _ := strconv.ParseInt(c.Q("offset"), 10, 64)
	total, err := strconv.ParseInt(c.Q("total"), 10, 64)
	if err != nil || total <= 0 || total > most {
		if most != maxUpload {
			return "", bad("the_file_is_empty_or_larger_than_n_gb", "n", most>>30)
		}
		return "", bad("the_file_is_empty_or_larger")
	}
	p := c.App.Path("uploads", who+"-"+id)
	if _, busy := uploading.LoadOrStore(p, true); busy {
		return "", &Error{409, i18n.Err("this_part_is_already_arriving"), ""}
	}
	defer uploading.Delete(p)
	have := int64(0)
	if fi, err := os.Stat(p); err == nil {
		have = fi.Size()
	}
	if offset != have {
		if offset == 0 {
			os.Remove(p)
		} else { // the browser restarts from the right point
			c.W.Header().Set("X-Upload-Offset", strconv.FormatInt(have, 10))
			return "", &Error{409, i18n.Err("resuming_the_upload"), "resume"}
		}
	}
	if !c.App.HasRoom(total - offset) { // found at once, not after an hour of upload, and the database needs room to write too
		os.Remove(p)
		_, _ = io.Copy(io.Discard, io.LimitReader(c.R.Body, 64<<20)) // otherwise the browser sees a connection that drops, and tries again
		return "", bad("the_disk_is_full")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(c.R.Body, total-offset+1))
	f.Close()
	if err != nil {
		return "", bad("the_connection_dropped_during_the_upload")
	}
	if offset+n > total {
		os.Remove(p)
		return "", bad("the_file_received_is_larger")
	}
	if offset+n < total {
		c.W.Header().Set("X-Upload-Offset", strconv.FormatInt(offset+n, 10))
		return "", nil
	}
	return p, nil
}

func uploadMedia(c *Ctx) error {
	name := core.SafeName(path.Base(strings.ReplaceAll(c.Q("name"), "\\", "/")))
	if !audio.IsAudio(name) {
		return bad("name_isnt_a_supported_audio_file", "name", name)
	}
	tmp, err := receiveChunk(c)
	if err != nil {
		return err
	}
	if tmp == "" {
		return c.JSON(map[string]any{"done": false})
	}
	defer os.Remove(tmp)
	d, err := c.store()
	if err != nil {
		return err
	}
	dst := storage.Clean(c.Q("dir") + "/" + name)
	// Two files with the same name that arrive together: the second looks for a free one when the first is in its place.
	lock := &saving[crc32.ChecksumIEEE([]byte(itoa(c.Station.MediaStorageID)+"/"+strings.ToLower(dst)))%uint32(len(saving))]
	lock.Lock()
	defer lock.Unlock()
	// Same name but a different file: both are kept, nothing is silently overwritten.
	if c.Q("overwrite") != "1" && !sameFile(d, dst, tmp) {
		if dst, err = core.FreeName(d, dst); err != nil {
			return err
		}
	}
	m, err := c.App.StoreUpload(c.Station.MediaStorageID, dst, tmp)
	if err != nil {
		return err
	}
	if id := c.QInt("playlist", 0, 1<<30); id > 0 {
		if p, err := c.playlist(uint(id)); err == nil && p.Source == model.SourceSongs {
			c.App.AddToPlaylist(p.ID, []uint{m.ID}, false)
			c.App.Engine(c.Station.ID).MarkDirty()
		}
	}
	c.Audit("create", "track", m.ID, m.Path, nil)
	return c.JSON(map[string]any{"done": true, "media": m})
}

// sameFile tells whether a storage already has this very file under that name. The same length is not enough: a spot made again in the
// same program often has exactly that of the one before.
func sameFile(d storage.Driver, p, file string) bool {
	old, err := d.Stat(p)
	if err != nil || old.Dir {
		return false
	}
	if fi, err := os.Stat(file); err != nil || fi.Size() != old.Size {
		return false
	}
	there, err := d.Local(p)
	if err != nil {
		return false
	}
	x, err := os.Open(there)
	if err != nil {
		return false
	}
	defer x.Close()
	y, err := os.Open(file)
	if err != nil {
		return false
	}
	defer y.Close()
	a, b := make([]byte, 1<<16), make([]byte, 1<<16)
	for {
		n, e := io.ReadFull(x, a)
		m, _ := io.ReadFull(y, b)
		if !bytes.Equal(a[:n], b[:m]) {
			return false
		}
		if e != nil {
			return e == io.EOF || e == io.ErrUnexpectedEOF
		}
	}
}
