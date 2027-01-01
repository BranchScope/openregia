package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// restart starts the new version in the same window.
func restart(me string) error {
	cmd := exec.Command(me, again()...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// atLogin puts the program among those that start with the computer, or takes it away.
func atLogin(yes bool) error {
	d, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	at := filepath.Join(d, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", itself+".cmd")
	if !yes {
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	me, err := settle()
	if err != nil {
		return err
	}
	return os.WriteFile(at, []byte("@start \"OpenRegia\" /min \""+me+"\" "+strings.Join(kind(), " ")+"\r\n"), 0o644)
}
