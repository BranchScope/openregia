//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// restart puts the new version in the place of this one.
func restart(me string) error {
	return syscall.Exec(me, append([]string{me}, again()...), os.Environ())
}

// atLogin puts the program among those that start with the computer, or takes it away.
func atLogin(yes bool) error {
	d, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	at := filepath.Join(d, ".config", "systemd", "user", itself+".service")
	text := "[Unit]\nDescription=OpenRegia (" + itself + ")\n\n[Service]\nExecStart=\"PROGRAM\" " + strings.Join(kind(), " ") + "\nRestart=always\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n"
	if runtime.GOOS == "darwin" {
		label := "org." + strings.Replace(itself, "-", ".", 1)
		at = filepath.Join(d, "Library", "LaunchAgents", label+".plist")
		text = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>LABEL</string><key>ProgramArguments</key><array><string>PROGRAM</string>KIND</array><key>RunAtLoad</key><true/></dict></plist>
`
		args := ""
		for _, x := range kind() {
			args += "<string>" + x + "</string>"
		}
		text = strings.NewReplacer("LABEL", label, "KIND", args).Replace(text)
	}
	if !yes {
		if runtime.GOOS == "linux" {
			_ = exec.Command("systemctl", "--user", "disable", itself).Run()
		}
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	me, err := settle()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(at, []byte(strings.ReplaceAll(text, "PROGRAM", me)), 0o644); err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		return exec.Command("systemctl", "--user", "enable", itself).Run()
	}
	return nil
}
