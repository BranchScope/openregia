package core

import (
	"context"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// errAltered: what arrived is not what was expected, or not all of it.
var errAltered = errors.New("wrong checksum")

// download saves a public file, only if it is exactly the expected one. progress may be nil: it says how much has arrived.
func download(ctx context.Context, from, to string, h hash.Hash, sum string, largest int64, progress func(got int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(to), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	in := io.LimitReader(res.Body, largest)
	if progress != nil {
		in = io.TeeReader(in, &meter{told: progress})
	}
	_, err = io.Copy(io.MultiWriter(f, h), in)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errAltered
	}
	return os.Rename(f.Name(), to)
}

// meter tells how many bytes went through.
type meter struct {
	n    int64
	told func(int64)
}

func (m *meter) Write(b []byte) (int, error) {
	m.n += int64(len(b))
	m.told(m.n)
	return len(b), nil
}
