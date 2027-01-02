package storage

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"openregia/internal/model"
)

// shelf is an SFTP server that keeps everything in memory. refuse makes the renames go wrong.
type shelf struct {
	files  sftp.Handlers
	refuse func(r *sftp.Request) bool
	open   atomic.Int32 // connections
	deny   string       // a file that nobody may read
	cut    atomic.Bool  // the line drops when somebody looks into /b
	drop   atomic.Bool  // the line drops, once, while a file arrives
}

func (s *shelf) Filecmd(r *sftp.Request) error {
	if s.refuse != nil && s.refuse(r) {
		return errors.New("no")
	}
	return s.files.FileCmd.Filecmd(r)
}

// reading and looking are what two of its clerks do.
type reading struct{ *shelf }

func (s reading) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	if r.Filepath == s.deny {
		return nil, sftp.ErrSSHFxPermissionDenied
	}
	return s.files.FileGet.Fileread(r)
}

type looking struct {
	*shelf
	line net.Conn
}

func (s looking) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "List" && r.Filepath == "/b" && s.cut.Load() {
		s.line.Close()
	}
	return s.files.FileList.Filelist(r)
}

func (s looking) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	w, err := s.files.FilePut.Filewrite(r)
	return writing{s, w}, err
}

type writing struct {
	looking
	to io.WriterAt
}

func (w writing) WriteAt(b []byte, at int64) (int, error) {
	if at > 0 && w.drop.CompareAndSwap(true, false) {
		w.line.Close()
	}
	return w.to.WriteAt(b, at)
}

func (s *shelf) PosixRename(r *sftp.Request) error { return sftp.ErrSSHFxOpUnsupported }

func (s *shelf) serve(t *testing.T) model.StorageLocation {
	s.files = sftp.InMemHandler()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	sign, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(sign)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				s.open.Add(1)
				go func() { _ = sc.Wait(); s.open.Add(-1) }()
				go ssh.DiscardRequests(reqs)
				for n := range chans {
					ch, in, err := n.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range in {
							_ = r.Reply(r.Type == "subsystem", nil)
						}
					}()
					go func() {
						h := s.files
						h.FileCmd, h.FileGet, h.FileList, h.FilePut = s, reading{s}, looking{s, c}, looking{s, c}
						_ = sftp.NewRequestServer(ch, h).Serve()
					}()
				}
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	n, _ := strconv.Atoi(port)
	return model.StorageLocation{ID: 7, Adapter: "sftp", Path: "/", SftpHost: "127.0.0.1", SftpPort: n, SftpUser: "u", SftpPassword: "p", SftpHostKey: ssh.FingerprintSHA256(sign.PublicKey())}
}

func write(t *testing.T, text string) string {
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func read(t *testing.T, d Driver, p string) string {
	f, err := d.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// soon waits for something that happens by itself.
func soon(f func() bool) bool {
	for range 100 {
		if f() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// A server that cannot put a file in the place of another: the new one goes in, and if it doesn't the old one is still there.
func TestSFTPReplace(t *testing.T) {
	s := &shelf{}
	l := s.serve(t)
	d, _ := newSFTP(&l, &cache{dir: t.TempDir()})
	for _, v := range []string{"one", "two"} {
		if err := d.Put("song.mp3", write(t, v)); err != nil || read(t, d, "song.mp3") != v {
			t.Fatalf("%s: %v", v, err)
		}
	}
	s.refuse = func(r *sftp.Request) bool {
		return r.Method == "Rename" && r.Target == "/song.mp3" && !strings.HasSuffix(r.Filepath, "-was")
	}
	if err := d.Put("song.mp3", write(t, "three")); err == nil {
		t.Error("it did not say so")
	}
	s.refuse = nil
	if got := read(t, d, "song.mp3"); got != "two" {
		t.Errorf("the file that was there is now %q", got)
	}
	if fs, _ := d.(*sftpDriver).c.ReadDir("/"); len(fs) != 1 {
		t.Errorf("something was left: %v", fs)
	}
}

// Changed settings, a deleted storage and a trial leave no connection open behind them.
func TestSFTPCloses(t *testing.T) {
	defer func(was time.Duration) { retire = was }(retire)
	retire = 50 * time.Millisecond
	s := &shelf{}
	l := s.serve(t)
	m := NewManager(t.TempDir())
	use := func(d Driver, err error) Driver {
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Mkdir("x"); err != nil {
			t.Fatal(err)
		}
		return d
	}
	use(m.For(&l))
	l.SftpUser = "another"
	use(m.For(&l))
	if !soon(func() bool { return s.open.Load() == 1 }) {
		t.Errorf("%d connections after the settings changed", s.open.Load())
	}
	m.Forget(l.ID)
	if !soon(func() bool { return s.open.Load() == 0 }) {
		t.Errorf("%d connections after the storage was deleted", s.open.Load())
	}
	Close(use(m.Build(&l)))
	if !soon(func() bool { return s.open.Load() == 0 }) {
		t.Errorf("%d connections after a trial", s.open.Load())
	}
}

// A server that takes the call and then says nothing.
func TestSFTPSilent(t *testing.T) {
	defer func(was time.Duration) { greeting = was }(greeting)
	greeting = 200 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d, _ := newSFTP(&model.StorageLocation{SftpHost: "127.0.0.1", SftpPort: l.Addr().(*net.TCPAddr).Port, SftpUser: "u", SftpPassword: "p"}, &cache{dir: t.TempDir()})
	done := make(chan error, 1)
	go func() { _, err := d.Stat("a"); done <- err }()
	select {
	case err := <-done:
		if err == nil || Missing(err) {
			t.Errorf("it passed for an answer: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("it is still waiting")
	}
}

// Two downloads that end together do not throw away twice as much as they have to.
func TestTrimTogether(t *testing.T) {
	defer cacheMax.Store(cacheMax.Load())
	cacheMax.Store(150 * 1000)
	for range 20 {
		c := &cache{dir: t.TempDir()}
		for i := range 200 {
			if err := os.WriteFile(filepath.Join(c.dir, strconv.Itoa(i)), bytes.Repeat([]byte("x"), 1000), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan bool)
		for range 8 {
			go func() { c.trim(""); done <- true }()
		}
		for range 8 {
			<-done
		}
		if l, _ := os.ReadDir(c.dir); len(l) != 150 {
			t.Fatalf("%d copies are left out of the 150 that fit", len(l))
		}
	}
}

// One file that cannot be read, or that somebody is still sending, does not take the others away: the storage is there.
func TestOneBadFile(t *testing.T) {
	s := &shelf{deny: "/closed.mp3"}
	l := s.serve(t)
	d, _ := newSFTP(&l, &cache{dir: t.TempDir()})
	for _, n := range []string{"closed.mp3", "song.mp3"} {
		if err := d.Put(n, write(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Local("closed.mp3"); !errors.Is(err, fs.ErrPermission) {
		t.Error("closed:", err)
	}
	if f, err := d.Local("song.mp3"); err != nil || Down(d) {
		t.Errorf("the others went with it: %q, %v", f, err)
	}
	if _, err := (&cache{dir: t.TempDir()}).fetch(growing{d}, "song.mp3"); !onlyThis(err) {
		t.Error("still arriving:", err)
	}
}

// growing is a storage where a file gets longer after one has looked.
type growing struct{ Driver }

func (g growing) Stat(p string) (Info, error) {
	i, err := g.Driver.Stat(p)
	i.Size--
	return i, err
}

// A line that drops during a scan does not pass for a storage with fewer files.
func TestSFTPWalkCut(t *testing.T) {
	s := &shelf{}
	l := s.serve(t)
	d, _ := newSFTP(&l, &cache{dir: t.TempDir()})
	for _, n := range []string{"a/1", "b/2", "c/3"} {
		if err := d.Put(n, write(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	count := func(i Info) error {
		if !i.Dir {
			n++
		}
		return nil
	}
	s.cut.Store(true)
	if err := d.Walk(t.Context(), count); err == nil {
		t.Errorf("it did not say so: %d files", n)
	}
	s.cut.Store(false)
	n = 0
	if err := d.Walk(t.Context(), count); err != nil || n != 3 {
		t.Errorf("afterwards: %d files, %v", n, err)
	}
}

// What is left of a file that stopped arriving goes away after a day. Everything else stays.
func TestLeftovers(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-25 * time.Hour)
	for n, at := range map[string]time.Time{".openregia-123": old, ".openregia-dk3f9a": old, ".openregia-9": time.Now(), ".openregia-5-was": old, ".openregia-AbC.mp3": old, ".hidden": old, "song.mp3": old} {
		f := filepath.Join(dir, n)
		if err := errors.Join(os.WriteFile(f, nil, 0o600), os.Chtimes(f, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&Local{Root: dir}).Walk(t.Context(), func(Info) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var left []string
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		left = append(left, e.Name())
	}
	if want := []string{".hidden", ".openregia-5-was", ".openregia-9", ".openregia-AbC.mp3", "song.mp3"}; !slices.Equal(left, want) {
		t.Errorf("%v", left)
	}
}

// An upload that the line cuts halfway leaves nothing behind.
func TestSFTPPutCut(t *testing.T) {
	s := &shelf{}
	l := s.serve(t)
	d, _ := newSFTP(&l, &cache{dir: t.TempDir()})
	s.drop.Store(true)
	if err := d.Put("backup.tar.gz", write(t, strings.Repeat("x", 1<<20))); err == nil {
		t.Fatal("the line dropped, and it did not say so")
	}
	c, err := d.(*sftpDriver).client()
	if err != nil {
		t.Fatal(err)
	}
	if left, err := c.ReadDir("/"); err != nil || len(left) != 0 {
		t.Errorf("%v, %v", left, err)
	}
}
