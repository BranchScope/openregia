package elsewhere

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, name string, b []byte) File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return File{p, name}
}

func read(t *testing.T, files ...File) *Found {
	t.Helper()
	f, err := Read(files, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// library is a file made by SQLite, with the tables of Mixxx.
func library(t *testing.T) []byte {
	t.Helper()
	f, err := os.Open("testdata/mixxx.sqlite.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func value(v *float64) float64 {
	if v == nil {
		return -1
	}
	return *v
}

func TestMixxx(t *testing.T) {
	f := read(t, write(t, "mixxxdb.sqlite", library(t)))
	if f.Program != "Mixxx" || len(f.Tracks) != 300 || len(f.Lists) != 3 {
		t.Fatal(f.Program, len(f.Tracks), len(f.Lists))
	}
	if x := f.Tracks[149]; x.Path != "D:/Music/Café 3/Track 150.mp3" || x.Title != "Track 150" || x.Artist != "Artist 10" || x.Length != 195 {
		t.Errorf("%+v", x)
	}
	if l := f.Lists[0]; l.Name != "Sunday evening" || !slices.Equal(l.Tracks, []int{29, 6, 298, 6}) || l.On || !l.Ordered {
		t.Errorf("%+v", l)
	}
	if l := f.Lists[1]; l.Name != "Rotation" || len(l.Tracks) != 200 || !l.On || l.Kind != "autodj" {
		t.Errorf("%s %d %v", l.Name, len(l.Tracks), l.On)
	}
	for i, want := range map[int][4]float64{6: {1.5, 178, 170, -1}, 29: {0.25, 179, -1, -1}, 4: {2.5, -1, -1, -1}, 0: {-1, -1, -1, -1}} {
		x := f.Tracks[i]
		if got := [4]float64{value(x.CueIn), value(x.CueOut), value(x.StartNext), value(x.Vocals)}; got != want {
			t.Errorf("track %d: %v, not %v", i, got, want)
		}
	}
}

// Whatever happens to the file, it ends, and nothing breaks.
func TestDamagedSQLite(t *testing.T) {
	b := library(t)
	for i := 0; i < len(b); i += 37 {
		c := bytes.Clone(b)
		for k := range 8 {
			c[(i+k*101)%len(c)] ^= byte(0x55 + k*31)
		}
		_, _ = Read([]File{write(t, "x", c)}, "2027-01-01")
	}
	for _, n := range []int{16, 99, 100, 512, 5000, len(b) / 2} {
		if f, err := Read([]File{write(t, "x", b[:n])}, "2027-01-01"); err == nil && len(f.Tracks) == 300 {
			t.Error(n, "bytes were enough")
		}
	}
}

func TestRadioBOSS(t *testing.T) {
	list := "\xef\xbb\xbf#EXTM3U\r\n#EXTINF:201,Ann - First\r\nD:\\Music\\Ann\\First.mp3\r\n#EXTINF:-1,Radio\r\nhttp://203.0.113.9/live\r\n..\\b\\Second.mp3\r\n"
	event := func(l ...string) string { return "[Event]\r\n" + strings.Join(l, "\r\n") + "\r\n" }
	times := "[Settings]\r\nFileName=no\r\n" +
		event("TaskName=Evening", `FileName=C:\Lists\Evening.m3u8`, "EnabledEvent=1", "DateTime=2026-05-01 20:30:00", "UseDaysOfWeek=1", "Days=0111110", "TimeType=0", "Immediately=1") +
		event("TaskName=Evening, Sunday", `FileName=C:\Lists\Evening.m3u8`, "EnabledEvent=1", "DateTime=2026-05-01 9:05:00", "UseDaysOfWeek=1", "Days=1000000", "TimeType=0", "Immediately=1") +
		event("TaskName=News", `FileName=C:\News\news.mp3`, "EnabledEvent=1", "UseDaysOfWeek=1", "Days=1111111", "TimeType=1", "Hours=000000111111000000000011", "Minutes=0,30") +
		event("TaskName=Station name", `FileName=C:\j\id.wav`, "EnabledEvent=0", "UseDaysOfWeek=1", "Days=1111111", "TimeType=1", "Hours=111111111111111111111111", "Minutes=15") +
		event("TaskName=Party", `FileName=C:\Lists\Party.m3u8`, "EnabledEvent=1", "DateTime=2027-02-03 21:00:00", "UseDate=1") +
		event("TaskName=Old", `FileName=C:\Lists\Evening.m3u8`, "EnabledEvent=1", "DateTime=2026-02-03 21:00:00", "UseDate=1") +
		event("TaskName=Christmas", `FileName=C:\Lists\Evening.m3u8`, "EnabledEvent=1", "DateTime=2026-12-25 21:00:00", "UseDate=1", "EveryYear=1") +
		event("TaskName=Volume", "FileName=setvol 50", "EnabledEvent=1", "DateTime=2026-05-01 20:30:00", "UseDaysOfWeek=1", "Days=1111111")
	f := read(t, write(t, "Main.sdl", []byte(times)), write(t, "Evening.m3u8", []byte(list)), write(t, "Caf\xc3\xa9.m3u", []byte("D:\\Caf\xe9.mp3\n")))
	if f.Program != "RadioBOSS" || len(f.Lists) != 5 || len(f.Notes) != 4 {
		t.Fatalf("%s %+v %q", f.Program, f.Lists, f.Notes)
	}
	l := f.Lists[0]
	if l.Name != "Evening" || !l.On || !l.Cuts || l.Hourly || len(l.Tracks) != 2 || len(l.Slots) != 2 || l.Slots[0].Start != 2030 || !slices.Equal(l.Slots[0].Days, []int{1, 2, 3, 4, 5}) || l.Slots[1].Start != 905 || !slices.Equal(l.Slots[1].Days, []int{7}) {
		t.Errorf("%+v", l)
	}
	if x := f.Tracks[l.Tracks[0]]; x.Path != "D:/Music/Ann/First.mp3" || x.Artist != "Ann" || x.Title != "First" || x.Length != 201 {
		t.Errorf("%+v", x)
	}
	if x := f.Tracks[f.Lists[1].Tracks[0]].Path; x != "D:/Café.mp3" {
		t.Errorf("the letters of Windows: %q", x)
	}
	if a, b := f.Lists[2], f.Lists[3]; a.Name != "News :00" || b.Name != "News :30" || b.Minute != 30 || !b.Hourly || len(a.Slots) != 2 || a.Slots[0].Start != 600 || a.Slots[0].End != 1200 || a.Slots[1].Start != 2200 || a.Slots[1].End != 0 {
		t.Errorf("%+v %+v", a, b)
	}
	if x := f.Lists[4]; x.On || x.Name != "Station name" || x.Slots[0].End != 2359 {
		t.Errorf("%+v", x)
	}
	notes := strings.Join(f.Notes, "\n")
	for _, w := range []string{"Party.m3u8", "Volume", "Christmas"} {
		if !strings.Contains(notes, w) {
			t.Errorf("%s is not in the notes: %q", w, notes)
		}
	}
}

func sam(t *testing.T, f *Found) {
	t.Helper()
	if f.Program != "SAM Broadcaster" || len(f.Tracks) != 4 || len(f.Lists) != 3 {
		t.Fatalf("%s %d %+v", f.Program, len(f.Tracks), f.Lists)
	}
	if x := f.Tracks[0]; x.Path != "C:/Music/Ann's/It; (one).mp3" || x.Title != "It; (one)" || x.Length != 215.5 || value(x.Vocals) != 11 || value(x.StartNext) != -1 {
		t.Errorf("%+v", x)
	}
	if x := f.Tracks[2]; value(x.StartNext) != 16 {
		t.Errorf("%+v", x)
	}
	if l := f.Lists[0]; l.Name != "Music › Night" || !slices.Equal(l.Tracks, []int{1, 0}) || l.Jingles {
		t.Errorf("%+v", l)
	}
	if l := f.Lists[1]; l.Name != "Idents" || !l.Jingles || !slices.Equal(l.Tracks, []int{2}) {
		t.Errorf("%+v", l)
	}
	if l := f.Lists[2]; !l.Jingles || !slices.Equal(l.Tracks, []int{3}) {
		t.Errorf("%+v", l)
	}
}

func TestSAM(t *testing.T) {
	mysql := "-- MySQL dump\n/*!40101 SET NAMES utf8 */;\nDROP TABLE IF EXISTS `songlist`;\nCREATE TABLE `songlist` (\n  `ID` mediumint(9) NOT NULL AUTO_INCREMENT,\n  `filename` varchar(255) NOT NULL,\n  `songtype` char(1) DEFAULT 'S',\n  `duration` int(11),\n  `artist` varchar(255),\n  `title` varchar(255),\n  `xfade` varchar(50),\n  PRIMARY KEY (`ID`),\n  KEY `t` (`title`)\n);\n" +
		"INSERT INTO `songlist` VALUES (1,'C:\\\\Music\\\\Ann\\'s\\\\It; (one).mp3','S',215500,'Ann','It; (one)','&i=11000&o=206000&ct1=88000'),(2,'C:\\\\Music\\\\Two.mp3','S',100000,NULL,'Two','');\nINSERT INTO `songlist` VALUES (3,'C:\\\\j\\\\id.mp3','I',16000,'','id','&x=16000&xf=1&ge=0'),(4,'C:\\\\j\\\\j.mp3','J',3000,'','j','');\n" +
		"INSERT INTO `historylist` VALUES (1,'it\\'s; not \\\\'),(2,'x');\nCREATE TABLE `category` (`ID` int, `name` varchar(50), `parentID` int, `levelindex` int, `itemindex` int);\nINSERT INTO `category` (`ID`,`name`,`parentID`,`itemindex`) VALUES (1,'Music',0,1),(2,'Night',1,2),(3,'Idents',0,3),(4,'Empty',0,4);\n" +
		"INSERT INTO `SAMDB`.`categorylist` (`ID`,`songID`,`categoryID`,`sortID`) VALUES (1,1,2,2),(2,2,2,1),(3,3,3,1),(4,99,3,2);\n"
	firebird := "SET SQL DIALECT 3;\nINSERT INTO HISTORYLIST VALUES ('C:\\a\\', 'x;');\n" +
		"INSERT INTO SONGLIST (ID, FILENAME, SONGTYPE, DURATION, ARTIST, TITLE, XFADE) VALUES (1, 'C:\\Music\\Ann''s\\It; (one).mp3', 'S', 215500, 'Ann', 'It; (one)', '&i=11000&o=206000&ct1=88000');\nINSERT INTO SONGLIST (ID, FILENAME, SONGTYPE, DURATION, ARTIST, TITLE, XFADE) VALUES (2, 'C:\\Music\\Two.mp3', 'S', 100000, NULL, 'Two', NULL);\n" +
		"INSERT INTO \"SONGLIST\" (\"ID\",\"FILENAME\",\"SONGTYPE\",\"DURATION\",\"TITLE\",\"XFADE\") VALUES (3, 'C:\\j\\id.mp3', 'I', 16000, 'id', '&x=16000&xf=1&ge=0');\nINSERT INTO SONGLIST (ID, FILENAME, SONGTYPE, DURATION) VALUES (4,'C:\\j\\j.mp3','J',3000);\n" +
		"INSERT INTO CATEGORY (ID, NAME, PARENTID, ITEMINDEX) VALUES (1,'Music',0,1);INSERT INTO CATEGORY (ID, NAME, PARENTID, ITEMINDEX) VALUES (2,'Night',1,2);INSERT INTO CATEGORY (ID, NAME, PARENTID, ITEMINDEX) VALUES (3,'Idents',0,3);\n" +
		"INSERT INTO CATEGORYLIST (ID, SONGID, CATEGORYID, SORTID) VALUES (1,1,2,2);\nINSERT INTO CATEGORYLIST (ID, SONGID, CATEGORYID, SORTID) VALUES (2,2,2,1);\nINSERT INTO CATEGORYLIST (ID, SONGID, CATEGORYID, SORTID) VALUES (3,3,3,1);\n"
	field := func(tag, k, v string) string {
		return "<" + tag + ` name="` + k + `">` + strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(v) + "</" + tag + ">"
	}
	xml := "<?xml version=\"1.0\"?>\n<!DOCTYPE x [<!ENTITY e SYSTEM \"file:///etc/passwd\">]>\n<mysqldump><database name=\"SAMDB\"><table_data name=\"songlist\">"
	csv := "ID,filename,diskID,songtype,duration,artist,title,xfade\r\n"
	for _, r := range [][]string{{"1", `C:\Music\Ann's\It; (one).mp3`, "S", "215500", "Ann", "It; (one)", "&i=11000&o=206000&ct1=88000"}, {"2", `C:\Music\Two.mp3`, "S", "100000", "", "Two", ""}, {"3", `C:\j\id.mp3`, "I", "16000", "", "id", "&x=16000&xf=1&ge=0"}, {"4", `C:\j\j.mp3`, "J", "3000", "", "j", ""}} {
		xml += "<row>"
		for i, k := range []string{"ID", "filename", "songtype", "duration", "artist", "title", "xfade"} {
			xml += field("field", k, r[i])
		}
		xml += "</row>\n"
		csv += `"` + strings.Join([]string{r[0], r[1], "0", r[2], r[3], r[4], r[5], r[6]}, `","`) + "\"\r\n"
	}
	xml += "</table_data><table_data name=\"category\">"
	for _, r := range [][]string{{"1", "Music", "0", "1"}, {"2", "Night", "1", "2"}, {"3", "Idents", "0", "3"}} {
		xml += "<row>" + field("field", "ID", r[0]) + field("field", "name", r[1]) + field("field", "parentID", r[2]) + field("field", "itemindex", r[3]) + "</row>"
	}
	xml += "</table_data></database></mysqldump>"
	links := "<pma><table name=\"categorylist\">" + field("column", "songID", "1") + field("column", "categoryID", "2") + field("column", "sortID", "2") + "</table><table name=\"categorylist\">" +
		field("column", "songID", "2") + field("column", "categoryID", "2") + field("column", "sortID", "1") + "</table></pma><categorylist><songID>3</songID><categoryID>3</categoryID></categorylist>"
	t.Run("MySQL", func(t *testing.T) { sam(t, read(t, write(t, "samdb.sql", []byte(mysql)))) })
	t.Run("Firebird", func(t *testing.T) { sam(t, read(t, write(t, "samdb.txt", []byte(firebird)))) })
	t.Run("XML", func(t *testing.T) {
		sam(t, read(t, write(t, "samdb.xml", []byte(xml)), write(t, "links.xml", []byte(links))))
	})
	t.Run("CSV", func(t *testing.T) {
		sam(t, read(t, write(t, "songlist.csv", []byte(csv)), write(t, "category.csv", []byte("ID;name;parentID;itemindex\n1;Music;0;1\n2;Night;1;2\n3;Idents;0;3\n")), write(t, "categorylist.csv", []byte("ID,songID,categoryID,sortID\n1,1,2,2\n2,2,2,1\n3,3,3,1\n"))))
	})
}

func TestUnknownFiles(t *testing.T) {
	for name, b := range map[string]string{"SAMDB.fdb": "\x01\x00\x30\x39\x00\x00", "a.txt": "hello", "empty.m3u": "", "x.csv": "a,b\n1,2\n", "x.sql": "INSERT INTO `songlist` VALUES (1,'never ends", "x.xml": "<a><b>", "no.sqlite": sqliteMagic} {
		if f, err := Read([]File{write(t, name, []byte(b))}, "2027-01-01"); err == nil && len(f.Tracks) > 0 {
			t.Errorf("%s: %+v", name, f)
		}
	}
}
