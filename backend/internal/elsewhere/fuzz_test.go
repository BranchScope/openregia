package elsewhere

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The files of other programs: some are old, some are broken, some were made by hand.
func FuzzFiles(f *testing.F) {
	f.Add([]byte("#EXTM3U\n#EXTINF:210,Somebody - Something\nC:\\music\\a.mp3\n"))
	f.Add([]byte("INSERT INTO `songlist` (`ID`,`title`) VALUES (1,'it''s'),(2,NULL);\n"))
	f.Add([]byte("CREATE TABLE a (b int);\nCOPY a (b) FROM stdin;\n1\n\\.\n"))
	f.Add([]byte("<DATAPACKET><ROWDATA><ROW ID=\"1\" title=\"x\"/></ROWDATA></DATAPACKET>"))
	f.Add([]byte("ID;title;artist\n1;\"a;b\";c\n"))
	f.Add(append([]byte("SQLite format 3\x00\x10\x00\x01\x01\x00\x40\x20\x20"), make([]byte, 4096)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		readList(string(b))
		readEvents(string(b))
		_ = readCSV(bytes.NewReader(b), "songlist.csv", tables{})
		_ = readXML(bytes.NewReader(b), tables{})
		_ = readSQL(bufio.NewReader(bytes.NewReader(b)), tables{})
		p := filepath.Join(t.TempDir(), "x")
		if os.WriteFile(p, b, 0o600) != nil {
			return
		}
		for _, n := range []string{"mixxxdb.sqlite", "songlist.csv", "samdb.sql", "a.m3u8", "events.xml", "x.zip"} {
			_, _ = Read([]File{{Path: p, Name: n}}, "2027-01-01 00:00:00")
		}
	})
}
