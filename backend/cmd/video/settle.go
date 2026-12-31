package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// settle puts a copy of the program where it can stay: people empty the folder of the downloads.
func settle() (string, error) {
	me, err := os.Executable()
	if err != nil {
		return "", err
	}
	to := filepath.Join(home, itself)
	if runtime.GOOS == "windows" {
		to += ".exe"
	}
	if me == to {
		return to, nil
	}
	in, err := os.Open(me)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	return to, errors.Join(err, out.Close())
}
