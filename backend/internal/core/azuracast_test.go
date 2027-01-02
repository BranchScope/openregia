package core

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadDump(t *testing.T) {
	f := filepath.Join(t.TempDir(), "db.sql")
	sql := "-- dump\nDROP TABLE IF EXISTS `listener`;\nCREATE TABLE `listener` (\n  `id` int(11) NOT NULL,\n  `ip` text\n) ENGINE=InnoDB;\nINSERT INTO `listener` VALUES " + strings.Repeat("(1,'INSERT INTO `station` VALUES (9)'),", 90000) + "(2,'x');\n" +
		"CREATE TABLE `station` (\n  `id` int(11) NOT NULL,\n  `name` varchar(100),\n  `url` varchar(9),\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\nINSERT INTO `station` VALUES\n(1,'It\\'s; \"my\" (radio)\\n☕',NULL),\n(2,'a''b\\\\','NULL');\nUNLOCK TABLES;\n" +
		"CREATE TABLE `station_mounts` (\n  `id` int(11),\n  `name` text\n);\nINSERT INTO `station_mounts` (`name`, `id`) VALUES ('/x.mp3',7);\nINSERT INTO `station_mounts` VALUES (8,'');\n"
	if err := os.WriteFile(f, []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := readDump(f)
	if err != nil {
		t.Fatal(err)
	}
	s := d["station"]
	if len(s) != 2 || s[0]["name"] != "It's; \"my\" (radio)\n☕" || s[1]["name"] != `a'b\` || s[1]["url"] != "NULL" || d["listener"] != nil {
		t.Errorf("%q", s)
	}
	if _, ok := s[0]["url"]; ok {
		t.Error("NULL is not a text")
	}
	if m := d["station_mounts"]; len(m) != 2 || m[0]["name"] != "/x.mp3" || m[0].num("id") != 7 || m[1].num("id") != 8 {
		t.Errorf("%q", m)
	}
	for _, bad := range []string{"", "hello", "CREATE TABLE `station` (\n  `id` int\n);\nINSERT INTO `station` VALUES (1,'cut"} {
		_ = os.WriteFile(f, []byte(bad), 0o600)
		if _, err := readDump(f); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestForeignHash(t *testing.T) {
	ours := strings.Split(HashPassword("secret-dj"), "$")
	php := "$argon2id$v=19$m=" + ours[2] + ",t=" + ours[1] + ",p=" + ours[3] + "$" + ours[4] + "$" + ours[5]
	if h := foreignHash(php); !CheckPassword(h, "secret-dj") || CheckPassword(h, "other") {
		t.Error("the password of the DJ got lost")
	}
	for _, h := range []string{"", "$2y$10$abcdefghijklmnopqrstuv", "$argon2id$v=19$m=99999999,t=4,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA"} {
		if foreignHash(h) != "" {
			t.Error(h)
		}
	}
}

func TestKeepStaysInside(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"../../evil.mp3", "/var/azuracast/stations/a/media/../../../../../../etc/x.mp3", `..\..\evil.mp3`, "var/azuracast/stations/a/media/ok.mp3", "var/azuracast/stations/a/recordings/no.mp3", "tmp/x/db.sql"} {
		if err := keep(dir, n, time.Now(), strings.NewReader("x")); err != nil {
			t.Fatal(n, err)
		}
	}
	var got []string
	_ = filepath.WalkDir(filepath.Dir(dir), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			r, _ := filepath.Rel(dir, p)
			got = append(got, filepath.ToSlash(r))
		}
		return nil
	})
	for _, g := range got {
		if strings.HasPrefix(g, "..") || strings.Contains(g, "recordings") {
			t.Error("written outside, or useless:", g)
		}
	}
	if len(got) != 4 {
		t.Error(got)
	}
}

func TestNumbersOfAzuraCast(t *testing.T) {
	for _, x := range []struct {
		v    any
		want float64
		ok   bool
	}{{2.5, 2.5, true}, {"-3.20 dB", -3.2, true}, {"NaN", 0, false}, {"Inf", 0, false}, {"", 0, false}, {nil, 0, false}} {
		if got, ok := number(x.v); ok != x.ok || ok && got != x.want {
			t.Errorf("%v: %v %v", x.v, got, ok)
		}
	}
}

// The music of a station that kept it in an S3 is not in the backup: that of the other stations is not its own.
func TestMusicOf(t *testing.T) {
	for _, x := range []struct {
		place row
		want  string
	}{
		{row{"adapter": "local", "path": "/var/azuracast/stations/a/media"}, "d/files/var/azuracast/stations/a/media"},
		{row{"path": "/var/azuracast/stations/a/media"}, "d/files/var/azuracast/stations/a/media"},
		{row{"adapter": "s3", "path": ""}, ""},
		{row{"adapter": "s3"}, ""},
		{row{"adapter": "sftp", "path": "/var/azuracast/stations/a/media"}, ""},
		{row{"adapter": "local", "path": "/"}, ""},
		{nil, ""},
	} {
		if got := filepath.ToSlash(musicOf(x.place, "d")); got != x.want {
			t.Errorf("%v: %q", x.place, got)
		}
	}
}

// A backup larger than the disk stops before it is full.
func TestCareful(t *testing.T) {
	free := uint64(backupRoom + 120<<20)
	got, err := io.Copy(io.Discard, &careful{Reader: io.LimitReader(endless{}, 1<<30), free: func() uint64 { free -= 50 << 20; return free }})
	if err == nil || brokenBackup(err) != err || got == 0 || got > 120<<20 {
		t.Errorf("%d bytes, %v", got, err)
	}
	if got, err := io.Copy(io.Discard, &careful{Reader: io.LimitReader(endless{}, 1<<28), free: func() uint64 { return 1 << 40 }}); err != nil || got != 1<<28 {
		t.Errorf("with room: %d bytes, %v", got, err)
	}
}

type endless struct{}

func (endless) Read(b []byte) (int, error) { return len(b), nil }
