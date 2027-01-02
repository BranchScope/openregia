package storage

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// ---------------------------------------------------------------- S3 and compatible

type s3driver struct {
	c      *minio.Client
	bucket string
	prefix string
	cache  *cache
}

func newS3(l *model.StorageLocation, c *cache) (Driver, error) {
	ep := strings.TrimRight(l.S3Endpoint, "/")
	secure := !strings.HasPrefix(ep, "http://")
	ep = strings.TrimPrefix(strings.TrimPrefix(ep, "https://"), "http://")
	if ep == "" {
		ep = "s3.amazonaws.com"
	}
	if l.S3Bucket == "" {
		return nil, i18n.Err("the_s3_bucket_name_is_missing")
	}
	look := minio.BucketLookupAuto
	if l.S3PathStyle {
		look = minio.BucketLookupPath
	}
	tr, err := minio.DefaultTransport(secure)
	if err != nil {
		return nil, err
	}
	tr.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.ResponseHeaderTimeout = 30 * time.Second
	cl, err := minio.New(ep, &minio.Options{Creds: credentials.NewStaticV4(l.S3AccessKey, l.S3SecretKey, ""), Secure: secure, Region: l.S3Region, BucketLookup: look, Transport: tr, MaxRetries: 3})
	if err != nil {
		return nil, err
	}
	return &s3driver{cl, l.S3Bucket, Clean(l.Path), c}, nil
}

func (s *s3driver) IsLocal() bool { return false }
func (s *s3driver) k(p string) string {
	return strings.TrimPrefix(path.Join(s.prefix, Clean(p)), "/")
}
func (s *s3driver) rel(k string) string {
	return strings.TrimPrefix(strings.TrimPrefix(k, s.prefix), "/")
}

func (s *s3driver) list(ctx context.Context, prefix string) <-chan minio.ObjectInfo {
	if prefix != "" {
		prefix += "/"
	}
	return s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true})
}

func (s *s3driver) Walk(ctx context.Context, fn func(Info) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dirs := map[string]bool{}
	for o := range s.list(ctx, s.prefix) {
		if o.Err != nil {
			return o.Err
		}
		rel := s.rel(strings.TrimSuffix(o.Key, "/"))
		if rel == "" || Under(rel, BinDir) {
			continue
		}
		isDir := strings.HasSuffix(o.Key, "/")
		d := path.Dir(rel)
		if isDir {
			d = rel
		}
		for ; d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
			if err := fn(Info{Path: d, Dir: true, Mtime: o.LastModified.Unix()}); err != nil {
				return err
			}
		}
		if !isDir {
			if err := fn(Info{rel, o.Size, o.LastModified.Unix(), false}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *s3driver) Stat(p string) (Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	o, err := s.c.StatObject(ctx, s.bucket, s.k(p), minio.StatObjectOptions{})
	if err == nil {
		return Info{Clean(p), o.Size, o.LastModified.Unix(), false}, nil
	}
	for x := range s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.k(p) + "/", MaxKeys: 1}) {
		if x.Err == nil {
			return Info{Path: Clean(p), Dir: true}, nil
		}
	}
	return Info{}, err
}

func (s *s3driver) Open(p string) (io.ReadSeekCloser, error) {
	ctx, cancel := context.WithCancel(context.Background())
	o, err := s.c.GetObject(ctx, s.bucket, s.k(p), minio.GetObjectOptions{})
	if err != nil {
		cancel()
		return nil, err
	}
	return &patient{o, cancel}, nil
}

var (
	patience   = 30 * time.Second // for the next bytes of a file
	patienceUp = 2 * time.Minute  // for the next bytes to leave
)

// patient gives up on a download that stops halfway with the connection still open: whoever asked for it would wait forever.
type patient struct {
	*minio.Object
	cancel context.CancelFunc
}

func (f *patient) Read(b []byte) (int, error) {
	defer time.AfterFunc(patience, f.cancel).Stop()
	return f.Object.Read(b)
}

func (f *patient) Close() error { f.cancel(); return f.Object.Close() }

// beat puts off a deadline every time something leaves.
type beat struct{ t *time.Timer }

func (b beat) Read(p []byte) (int, error) { b.t.Reset(patienceUp); return len(p), nil }

func (s *s3driver) Put(p, f string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t := time.AfterFunc(patienceUp, cancel)
	defer t.Stop()
	_, err := s.c.FPutObject(ctx, s.bucket, s.k(p), f, minio.PutObjectOptions{Progress: beat{t}})
	if err != nil && ctx.Err() != nil {
		return ErrDown
	}
	return err
}

func (s *s3driver) Delete(p string) error {
	if Clean(p) == "" {
		return ErrPath
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for o := range s.list(ctx, s.k(p)) {
		if o.Err != nil {
			return o.Err
		}
		if err := s.c.RemoveObject(ctx, s.bucket, o.Key, minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	return s.c.RemoveObject(ctx, s.bucket, s.k(p), minio.RemoveObjectOptions{})
}

// Rename copies everything and only then deletes the originals: S3 cannot move, and half a folder in the new place would be
// lost to the library.
func (s *s3driver) Rename(a, b string) error {
	info, err := s.Stat(a)
	if err != nil {
		return err
	}
	if there, err := Exists(s, b); err != nil {
		return err
	} else if there {
		return i18n.Err("an_item_called_name_already_exists", "name", path.Base(b))
	}
	ctx, from, to, files := context.Background(), s.k(a), s.k(b), []minio.ObjectInfo{{Key: s.k(a), Size: info.Size}}
	if info.Dir {
		files = nil
		for o := range s.list(ctx, from) {
			if o.Err != nil {
				return o.Err
			}
			files = append(files, o)
		}
	}
	for i, f := range files {
		dst, src := minio.CopyDestOptions{Bucket: s.bucket, Object: to + strings.TrimPrefix(f.Key, from)}, minio.CopySrcOptions{Bucket: s.bucket, Object: f.Key}
		if f.Size <= 5<<30 { // in one request, up to where S3 can
			_, err = s.c.CopyObject(ctx, dst, src)
		} else {
			_, err = s.c.ComposeObject(ctx, dst, src)
		}
		if err != nil {
			for _, f := range files[:i] {
				_ = s.c.RemoveObject(ctx, s.bucket, to+strings.TrimPrefix(f.Key, from), minio.RemoveObjectOptions{})
			}
			return err
		}
	}
	for _, f := range files {
		if err := s.c.RemoveObject(ctx, s.bucket, f.Key, minio.RemoveObjectOptions{}); err != nil {
			slog.Warn("a file stays in the old folder too", "file", f.Key, "err", err)
		}
	}
	return nil
}

func (s *s3driver) Mkdir(p string) error {
	_, err := s.c.PutObject(context.Background(), s.bucket, s.k(p)+"/", bytes.NewReader(nil), 0, minio.PutObjectOptions{})
	return err
}
func (s *s3driver) Local(p string) (string, error) { return s.cache.get(s, p) }

// ---------------------------------------------------------------- SFTP

// HostKeyError asks to confirm the identity of the SFTP server: without it, someone in the middle could steal the password.
type HostKeyError struct {
	Fingerprint string
	Changed     bool
}

func (e *HostKeyError) Error() string { return e.In("en") }

func (e *HostKeyError) In(lang string) string {
	if e.Changed {
		return i18n.T(lang, "the_sftp_servers_fingerprint_has_changed", "fingerprint", e.Fingerprint)
	}
	return i18n.T(lang, "confirm_the_sftp_servers_fingerprint_fingerprint", "fingerprint", e.Fingerprint)
}

type sftpDriver struct {
	l     model.StorageLocation
	cache *cache
	mu    sync.Mutex
	c     *sftp.Client
	sc    *ssh.Client
}

var (
	greeting = 20 * time.Second // for a server to say who it is, and let us in
	retire   = time.Hour        // for what is still being copied over a connection that nobody will use again
)

func newSFTP(l *model.StorageLocation, c *cache) (Driver, error) {
	return &sftpDriver{l: *l, cache: c}, nil // connects on first use: a server that is off must not block whoever lists the storage locations
}

func (d *sftpDriver) client() (*sftp.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.c != nil {
		if _, err := d.c.Getwd(); err == nil {
			return d.c, nil
		}
		d.c.Close()
		d.sc.Close()
		d.c = nil
	}
	var auth []ssh.AuthMethod
	if d.l.SftpKey != "" {
		k, err := ssh.ParsePrivateKey([]byte(d.l.SftpKey))
		if err != nil {
			return nil, i18n.Err("invalid_ssh_key_error", "error", err)
		}
		auth = append(auth, ssh.PublicKeys(k))
	}
	if d.l.SftpPassword != "" {
		auth = append(auth, ssh.Password(d.l.SftpPassword))
	}
	port := d.l.SftpPort
	if port == 0 {
		port = 22
	}
	hostKey := func(_ string, _ net.Addr, k ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(k)
		if d.l.SftpHostKey == "" {
			return &HostKeyError{Fingerprint: fp}
		}
		if d.l.SftpHostKey != fp {
			return &HostKeyError{Fingerprint: fp, Changed: true}
		}
		return nil
	}
	address := net.JoinHostPort(d.l.SftpHost, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", address, 15*time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(greeting)) // everybody else is waiting for this one
	way, chans, reqs, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{User: d.l.SftpUser, Auth: auth, HostKeyCallback: hostKey})
	if err != nil {
		conn.Close()
		return nil, err
	}
	sc := ssh.NewClient(way, chans, reqs)
	c, err := sftp.NewClient(sc)
	if err != nil {
		sc.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	d.sc, d.c = sc, c
	go keepalive(sc)
	return c, nil
}

// Close ends the connection. Whoever still asks for something opens another one.
func (d *sftpDriver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.c == nil {
		return nil
	}
	err := d.sc.Close() // first the connection: closing the rest waits for an answer, which may never come
	d.c.Close()
	d.c = nil
	return err
}

// keepalive closes a silent connection: otherwise every operation would wait forever.
func keepalive(sc *ssh.Client) {
	for {
		time.Sleep(20 * time.Second)
		ok := make(chan error, 1)
		go func() { _, _, err := sc.SendRequest("keepalive@openssh.com", true, nil); ok <- err }()
		select {
		case err := <-ok:
			if err != nil {
				return
			}
		case <-time.After(15 * time.Second):
			sc.Close()
			return
		}
	}
}

func (d *sftpDriver) IsLocal() bool { return false }
func (d *sftpDriver) abs(p string) string {
	root := d.l.Path
	if root == "" {
		root = "."
	}
	return path.Join(root, Clean(p))
}

func (d *sftpDriver) Walk(ctx context.Context, fn func(Info) error) error {
	c, err := d.client()
	if err != nil {
		return err
	}
	root := d.abs("")
	w := c.Walk(root)
	for w.Step() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w.Err() != nil {
			if w.Path() == root {
				return w.Err()
			}
			if _, err := c.Getwd(); err != nil { // the line dropped: what was seen so far is not everything there is
				return w.Err()
			}
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(w.Path(), root), "/")
		if rel == "" {
			continue
		}
		fi := w.Stat()
		if strings.HasPrefix(fi.Name(), ".") {
			if fi.IsDir() {
				w.SkipDir()
			} else if leftover(fi) {
				_ = c.Remove(w.Path())
			}
			continue
		}
		if err := fn(Info{rel, fi.Size(), fi.ModTime().Unix(), fi.IsDir()}); err != nil {
			return err
		}
	}
	return nil
}

func (d *sftpDriver) Stat(p string) (Info, error) {
	c, err := d.client()
	if err != nil {
		return Info{}, err
	}
	fi, err := c.Stat(d.abs(p))
	if err != nil {
		return Info{}, err
	}
	return Info{Clean(p), fi.Size(), fi.ModTime().Unix(), fi.IsDir()}, nil
}

func (d *sftpDriver) Open(p string) (io.ReadSeekCloser, error) {
	c, err := d.client()
	if err != nil {
		return nil, err
	}
	return c.Open(d.abs(p))
}

func (d *sftpDriver) Put(p, f string) error {
	c, err := d.client()
	if err != nil {
		return err
	}
	in, err := os.Open(f)
	if err != nil {
		return err
	}
	defer in.Close()
	dst := d.abs(p)
	if err := c.MkdirAll(path.Dir(dst)); err != nil {
		return err
	}
	tmp := path.Join(path.Dir(dst), ".openregia-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	out, err := c.Create(tmp)
	if err != nil {
		return err
	}
	_, err = out.ReadFrom(in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		if err = c.PosixRename(tmp, dst); err != nil { // not every server can put a file in the place of another: the old one steps aside
			was := tmp + "-was"
			aside := c.Rename(dst, was) == nil
			if err = c.Rename(tmp, dst); err == nil {
				_ = c.Remove(was)
			} else if aside {
				_ = c.Rename(was, dst)
			}
		}
	}
	if err != nil {
		if c, e := d.client(); e == nil { // another one, if the line dropped: half a backup that nobody sees takes the room of the next ones
			_ = c.Remove(tmp)
		}
	}
	return err
}

func (d *sftpDriver) Delete(p string) error {
	if Clean(p) == "" {
		return ErrPath
	}
	c, err := d.client()
	if err != nil {
		return err
	}
	fi, err := c.Stat(d.abs(p))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.IsDir() {
		return c.RemoveAll(d.abs(p))
	}
	return c.Remove(d.abs(p))
}

func (d *sftpDriver) Rename(a, b string) error {
	c, err := d.client()
	if err != nil {
		return err
	}
	if there, err := Exists(d, b); err != nil {
		return err
	} else if there {
		return i18n.Err("an_item_called_name_already_exists", "name", path.Base(b))
	}
	_ = c.MkdirAll(path.Dir(d.abs(b)))
	return c.Rename(d.abs(a), d.abs(b))
}

func (d *sftpDriver) Mkdir(p string) error {
	c, err := d.client()
	if err != nil {
		return err
	}
	return c.MkdirAll(d.abs(p))
}
func (d *sftpDriver) Local(p string) (string, error) { return d.cache.get(d, p) }

func (s *s3driver) List(p string) ([]Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := s.k(p)
	if prefix != "" {
		prefix += "/"
	}
	var out []Info
	for o := range s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix}) {
		if o.Err != nil {
			return nil, o.Err
		}
		if o.Key == prefix {
			continue
		}
		out = append(out, Info{s.rel(strings.TrimSuffix(o.Key, "/")), o.Size, o.LastModified.Unix(), strings.HasSuffix(o.Key, "/")})
	}
	return out, nil
}

func (d *sftpDriver) List(p string) ([]Info, error) {
	c, err := d.client()
	if err != nil {
		return nil, err
	}
	fs, err := c.ReadDir(d.abs(p))
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, f := range fs {
		if !strings.HasPrefix(f.Name(), ".") {
			out = append(out, Info{Clean(p + "/" + f.Name()), f.Size(), f.ModTime().Unix(), f.IsDir()})
		}
	}
	return out, nil
}
