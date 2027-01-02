package core

import (
	"bufio"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"openregia/internal/model"
)

// The disk is full only for the program it is full for, with everything that one starts.
func TestDrillFull(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "copy")
	cmd := exec.Command("sh", "-c", `trap "" XFSZ; while :; do sh -c 'echo x >> "$0"' "$0" 2>/dev/null; sleep .05; done`, in)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() }()
	size := func() int64 {
		fi, _ := os.Stat(in)
		return map[bool]func() int64{true: func() int64 { return 0 }, false: func() int64 { return fi.Size() }}[fi == nil]()
	}
	grows := func() bool { was := size(); time.Sleep(600 * time.Millisecond); return size() > was }
	r := &drillRun{cmd: cmd}
	if !grows() {
		t.Fatal("it does not write even before")
	}
	r.full(true)
	time.Sleep(200 * time.Millisecond)
	if grows() {
		t.Error("the copy still writes on a full disk")
	}
	if err := os.WriteFile(filepath.Join(dir, "ours"), make([]byte, 1<<20), 0o600); err != nil {
		t.Error("the disk is full for us too:", err)
	}
	r.full(false)
	if !grows() {
		t.Error("with room again the copy does not write")
	}
	if l := family(cmd.Process.Pid); slices.Contains(l, os.Getpid()) || slices.Contains(l, 1) || l[0] != cmd.Process.Pid {
		t.Errorf("who is not of the family is in it: %v", l)
	}
}

func TestDam(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				for s := bufio.NewScanner(c); s.Scan(); {
					c.Write(append(s.Bytes(), '\n'))
				}
			}()
		}
	}()
	d, err := newDam(func() (net.Conn, error) { return net.Dial("tcp", l.Addr().String()) })
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", d.l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	says := func(c net.Conn, wait time.Duration) error {
		_ = c.SetDeadline(time.Now().Add(wait))
		if _, err := c.Write([]byte("hi\n")); err != nil {
			return err
		}
		_, err := bufio.NewReader(c).ReadString('\n')
		return err
	}
	c := dial()
	if err := says(c, time.Second); err != nil {
		t.Fatal(err)
	}
	d.set(damMute)
	if err := says(c, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("a line that dropped should say nothing: %v", err)
	}
	d.set(damOpen)
	if _, err := bufio.NewReader(c).ReadString('\n'); err != nil {
		_ = c.SetDeadline(time.Now().Add(time.Second))
		if _, err = bufio.NewReader(c).ReadString('\n'); err != nil {
			t.Errorf("what was on its way is lost: %v", err)
		}
	}
	d.set(damShut)
	if says(c, time.Second) == nil || says(dial(), time.Second) == nil {
		t.Error("it goes through a door that is shut")
	}
}

// The copy does not know whose it is, nor where to send anything.
func TestDrillStation(t *testing.T) {
	st := model.Station{Name: "Mine", ShortName: "mine", Description: "d", URL: "https://example.com", ApiSecret: "s", HarborPass: "h", Broadcast: model.DefaultBroadcast()}
	st.Broadcast.CustomTop, st.Broadcast.StereoToolKey, st.Broadcast.Processing, st.Broadcast.SleepMinutes = "x = output.file(%mp3, \"/var/openregia/x\")", "key", "stereotool", 5
	st.Broadcast.CrossfadeSeconds = 7
	c := drillStation(&st)
	if c.Name == st.Name || c.URL != "" || c.ApiSecret != "" || c.HarborPass != "" || c.Broadcast != withoutCode(c.Broadcast) || c.Broadcast.StereoToolKey != "" || c.Broadcast.Processing != "none" || c.Broadcast.SleepMinutes != 0 || c.Broadcast.CrossfadeSeconds != 7 {
		t.Errorf("%+v", c)
	}
	m := drillMounts([]model.Mount{{ID: 4, Format: "mp3", Bitrate: 192, CustomURL: "https://example.com"}, {ID: 5, Format: "aac", Bitrate: 64, RelayURL: "http://example.com"}, {ID: 6, Format: "flac"}, {ID: 7, Format: "opus", Bitrate: 48}})
	if len(m) != 2 || m[0].Name != "m4" || m[0].CustomURL != "" || !m[0].IsDefault || m[1].Name != "m7" || m[1].IsDefault {
		t.Errorf("%+v", m)
	}
	for in, want := range map[string]string{
		"postgres://u:p@db:5432/x?sslmode=verify-full":           "postgres://u:p@127.0.0.1:99/x?sslmode=require",
		"postgres://u:p@/x?host=/run/postgresql&sslmode=disable": "postgres://u:p@127.0.0.1:99/x?sslmode=disable",
	} {
		if got, err := throughDam(in, 99); err != nil || got != want {
			t.Errorf("%q %v", got, err)
		}
	}
}

// Even if it learned where the real database is, its user could not read it or write in it.
func TestDrillDatabase(t *testing.T) {
	a, _ := trial(t)
	ctx := t.Context()
	address, err := a.makeThrowaway(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.dropThrowaway(ctx) }()
	var real string
	a.DB.Raw("SELECT current_database()").Scan(&real)
	u, _ := url.Parse(address)
	u.Path = "/" + real
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return // it cannot even come in
	}
	for _, q := range []string{"SELECT * FROM stations", "DELETE FROM stations", "UPDATE setting_rows SET value = '{}'", "CREATE TABLE drill (id int)", "DROP TABLE stations"} {
		if db.Exec(q).Error == nil {
			t.Errorf("the user of the copy can do this to the real database: %s", q)
		}
	}
	if d, err := db.DB(); err == nil {
		d.Close()
	}
}
