package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/farpc"
)

// door is how the programs of this computer reach the server: it adds the key, which stays out of their command lines.
type door struct {
	server *url.URL
	key    string
	path   string // of this kind of program
	header string
	here   net.Listener
	at     string // http://127.0.0.1:port/secret
	can    able
}

var itself = "openregia-video"

// open starts the door. It says no when this program is already running for the same station.
func (d *door) open() bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(d.key))
	port := 41000 + h.Sum32()%2000
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		c := http.Client{Timeout: 2 * time.Second}
		if r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", port)); err == nil {
			who, _ := io.ReadAll(io.LimitReader(r.Body, 100))
			r.Body.Close()
			if string(who) == itself {
				return false
			}
		}
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return true // no films, then
		}
	}
	d.here = l
	secret := "/" + rand.Text() + "/"
	d.at = "http://" + l.Addr().String() + secret
	pass := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		name := strings.TrimPrefix(r.In.URL.Path, secret)
		r.Out.URL = d.server.JoinPath(farpc.Path, "clip", name)
		r.Out.URL.Path = "/" + strings.TrimPrefix(r.Out.URL.Path, "/") // JoinPath leaves it out when the server has no path
		r.Out.Host = ""
		r.Out.Header = http.Header{farpc.Header: {d.key}}
		if s := r.In.Header.Get("Range"); s != "" {
			r.Out.Header.Set("Range", s)
		}
	}}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, secret) && !strings.Contains(r.URL.Path[len(secret):], "/") {
				pass.ServeHTTP(w, r)
				return
			}
			_, _ = io.WriteString(w, itself)
		}))
	}()
	return true
}

func (d *door) address(clip string) string   { return d.at + clip }
func (d *door) film(address string) []string { return audio.InFrom(address) }

// get saves something of the server.
func (d *door) get(ctx context.Context, what, to string, mode os.FileMode) error {
	r, err := http.NewRequestWithContext(ctx, "GET", d.server.JoinPath(d.path, what).String(), nil)
	if err != nil {
		return err
	}
	r.Header.Set(d.header, d.key)
	return fetch(r, to, mode)
}

var stuck = time.Minute

// awake puts the alarm off every time something arrives.
type awake struct {
	io.Reader
	late *time.Timer
}

func (a awake) Read(b []byte) (int, error) {
	n, err := a.Reader.Read(b)
	if n > 0 {
		a.late.Reset(stuck)
	}
	return n, err
}

func fetch(r *http.Request, to string, mode os.FileMode) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	late := time.AfterFunc(stuck, cancel) // a line that dies without a word would keep it waiting forever
	defer late.Stop()
	a, err := http.DefaultClient.Do(r.WithContext(ctx))
	if err != nil {
		return err
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return errors.New(a.Status)
	}
	f, err := os.OpenFile(to+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, awake{a.Body, late})
	if err = errors.Join(err, f.Close()); err == nil && a.ContentLength >= 0 && n != a.ContentLength {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		_ = os.Remove(to + ".part")
		return err
	}
	return os.Rename(to+".part", to)
}

// update puts the version of the server in place of this program, and starts it.
func update(ctx context.Context, d *door) error {
	me, err := os.Executable()
	if err == nil {
		me, err = filepath.EvalSymlinks(me)
	}
	if err != nil {
		return err
	}
	fresh := me + ".new"
	if err := d.get(ctx, "/program/"+runtime.GOOS+"-"+runtime.GOARCH, fresh, 0o755); err != nil {
		return err
	}
	b, err := exec.CommandContext(ctx, fresh, "-version").Output() // it has to run, and to be another one
	v := strings.TrimSpace(string(b))
	if err != nil || v == Version {
		_ = os.Remove(fresh)
		return errors.Join(err, fmt.Errorf("version %q", v))
	}
	say("pc_update", v)
	old := me + ".old"
	_ = os.Remove(old)
	if err := os.Rename(me, old); err != nil { // Windows does not overwrite a program that runs, but lets it change name
		return err
	}
	if err := os.Rename(fresh, me); err != nil {
		return errors.Join(err, os.Rename(old, me))
	}
	if d.here != nil {
		d.here.Close() // the new one looks here to know whether it is alone
	}
	d.can.pass()
	return restart(me)
}

// cleanUp removes what an update left.
func cleanUp() {
	if me, err := os.Executable(); err == nil {
		_ = os.Remove(me + ".old")
	}
}
