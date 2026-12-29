package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"openregia/internal/model"
)

// ServeSFTP permette di caricare musica con un programma SFTP. Ogni utente vede solo la
// cartella della propria stazione.
func (a *App) ServeSFTP(l net.Listener) error {
	key, err := a.hostKey()
	if err != nil {
		return err
	}
	var lim Limiter
	auth := func(c ssh.ConnMetadata, check func(*model.SftpUser) bool) (*ssh.Permissions, error) {
		var u model.SftpUser
		if a.DB.Where("username = ?", c.User()).First(&u).Error == nil && check(&u) {
			return &ssh.Permissions{Extensions: map[string]string{"station": strconv.Itoa(int(u.StationID))}}, nil
		}
		return nil, errors.New("accesso negato")
	}
	cfg := &ssh.ServerConfig{
		MaxAuthTries: 6,
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
			if !lim.Allow(ip, 15, time.Minute) {
				return nil, errors.New("troppi tentativi")
			}
			return auth(c, func(u *model.SftpUser) bool { return u.PasswordHash != "" && CheckPassword(u.PasswordHash, string(p)) })
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			return auth(c, func(u *model.SftpUser) bool {
				rest := []byte(u.PublicKeys)
				for len(rest) > 0 {
					pk, _, _, r, err := ssh.ParseAuthorizedKey(rest)
					if err != nil {
						return false
					}
					if string(pk.Marshal()) == string(k.Marshal()) {
						return true
					}
					rest = r
				}
				return false
			})
		},
	}
	cfg.AddHostKey(key)
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go a.sftpConn(c, cfg)
	}
}

func (a *App) hostKey() (ssh.Signer, error) {
	p := a.Path("keys", "ssh_host_ed25519")
	if b, err := os.ReadFile(p); err == nil {
		return ssh.ParsePrivateKey(b)
	}
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	blk, err := ssh.MarshalPrivateKey(k, "openregia")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, pem.EncodeToMemory(blk), 0o600); err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(k)
}

func (a *App) sftpConn(c net.Conn, cfg *ssh.ServerConfig) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	_ = c.SetDeadline(time.Time{})
	go ssh.DiscardRequests(reqs)
	id, _ := strconv.Atoi(sc.Permissions.Extensions["station"])
	st := a.Engine(uint(id)).Station()
	var l model.StorageLocation
	if a.DB.First(&l, st.MediaStorageID).Error != nil || l.Adapter != "local" {
		slog.Warn("SFTP: l'archivio della stazione non è locale", "stazione", st.ShortName)
		return
	}
	if err := os.MkdirAll(l.Path, 0o755); err != nil {
		return
	}
	root, err := os.OpenRoot(l.Path)
	if err != nil {
		return
	}
	defer root.Close()
	var changed *debounce
	changed = newDebounce(4*time.Second, func() {
		// I file ancora freschi si riprendono al giro dopo, altrimenti resterebbero fuori fino alla scansione periodica.
		if r, err := a.SyncStorage(l.ID); errors.Is(err, errBusy) || err == nil && r.Fresh > 0 {
			changed.Touch()
		}
	})
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "solo sftp")
			continue
		}
		ch, rq, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range rq {
				_ = r.Reply(r.Type == "subsystem" && len(r.Payload) > 4 && string(r.Payload[4:]) == "sftp", nil)
			}
		}()
		go func() {
			defer ch.Close()
			h := &jail{root: root, changed: changed.Touch}
			srv := sftp.NewRequestServer(ch, sftp.Handlers{FileGet: h, FilePut: h, FileCmd: h, FileList: h})
			if err := srv.Serve(); err != nil && !errors.Is(err, io.EOF) {
				slog.Info("SFTP chiuso", "err", err)
			}
			srv.Close()
		}()
	}
}

// jail limita ogni operazione alla cartella della stazione (os.Root blocca anche i collegamenti simbolici).
type jail struct {
	root    *os.Root
	changed func()
}

func rel(p string) string {
	p = strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+p)), "/")
	if p == "" {
		return "."
	}
	return p
}

func (j *jail) Fileread(r *sftp.Request) (io.ReaderAt, error) { return j.root.Open(rel(r.Filepath)) }
func (j *jail) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	f, err := j.root.OpenFile(rel(r.Filepath), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	return &watched{f, j.changed}, nil
}

type watched struct {
	*os.File
	done func()
}

func (w *watched) Close() error { err := w.File.Close(); w.done(); return err }

func (j *jail) Filecmd(r *sftp.Request) error {
	defer j.changed()
	p := rel(r.Filepath)
	switch r.Method {
	case "Setstat":
		if a := r.Attributes(); r.AttrFlags().Acmodtime {
			return j.root.Chtimes(p, time.Unix(int64(a.Atime), 0), time.Unix(int64(a.Mtime), 0))
		}
		return nil
	case "Rename":
		return j.root.Rename(p, rel(r.Target))
	case "Rmdir", "Remove":
		if p == "." {
			return os.ErrPermission
		}
		return j.root.Remove(p)
	case "Mkdir":
		return j.root.Mkdir(p, 0o755)
	}
	return sftp.ErrSSHFxOpUnsupported
}

type lister []os.FileInfo

func (l lister) ListAt(f []os.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(f, l[off:])
	if n < len(f) {
		return n, io.EOF
	}
	return n, nil
}

func (j *jail) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	p := rel(r.Filepath)
	if r.Method == "List" {
		d, err := j.root.Open(p)
		if err != nil {
			return nil, err
		}
		defer d.Close()
		fs, err := d.Readdir(-1)
		return lister(fs), err
	}
	fi, err := j.root.Stat(p)
	if err != nil {
		return nil, err
	}
	return lister{fi}, nil
}

// debounce raggruppa molte modifiche ravvicinate in una sola scansione.
type debounce struct {
	mu sync.Mutex
	d  time.Duration
	t  *time.Timer
	fn func()
}

func newDebounce(d time.Duration, fn func()) *debounce { return &debounce{d: d, fn: fn} }
func (d *debounce) Touch() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.t != nil {
		d.t.Stop()
	}
	d.t = time.AfterFunc(d.d, d.fn)
}
