package find

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Program takes the sound of a song of YouTube Music with yt-dlp, a free program that OpenRegia does not contain: it is
// downloaded from its own page when somebody turns this source on, and kept up to date, since it stops working when it is old.
type Program struct {
	Dir string // where the program stays
	mu  sync.Mutex
}

var (
	programAt = cmp.Or(os.Getenv("FIND_PROGRAM_URL"), "https://github.com/yt-dlp/yt-dlp/releases/latest/download/")
	scriptsAt = cmp.Or(os.Getenv("FIND_SCRIPTS"), "/usr/bin/qjs") // what reads the scripts of the page
	songID    = regexp.MustCompile(`^[\w-]{11}$`)
)

const (
	programMax = 120 << 20
	goodFor    = 3 * 24 * time.Hour
)

func (p *Program) path() string { return filepath.Join(p.Dir, "yt-dlp") }

func programName() string {
	if runtime.GOARCH == "arm64" {
		return "yt-dlp_linux_aarch64"
	}
	return "yt-dlp_linux"
}

// Ready says whether the program is there.
func (p *Program) Ready() bool { _, err := os.Stat(p.path()); return err == nil }

// Ensure downloads the program, or a newer one when a few days have gone by.
func (p *Program) Ensure(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	fi, err := os.Stat(p.path())
	if err == nil && time.Since(fi.ModTime()) < goodFor {
		return nil
	}
	have := err == nil
	if err = p.update(ctx, have); err != nil && have {
		return nil // the old one may still do
	}
	return err
}

func (p *Program) update(ctx context.Context, have bool) error {
	b, err := read(ctx, client, "GET", programAt+"SHA2-256SUMS", nil, nil)
	if err != nil {
		return err
	}
	want := ""
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) == 2 && f[1] == programName() {
			want = f[0]
		}
	}
	if want == "" {
		return ErrChanged
	}
	now := time.Now()
	if have && sumOf(p.path()) == want {
		return os.Chtimes(p.path(), now, now)
	}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, "GET", programAt+programName(), nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 10 * time.Minute}).Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	f, err := os.CreateTemp(p.Dir, ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, programMax))
	if err = errors.Join(err, f.Chmod(0o755), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return ErrChanged
	}
	return os.Rename(f.Name(), p.path())
}

func sumOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	_, _ = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

// YouTubeMusic is the source: the search is ours, the file comes with the program.
type YouTubeMusic struct{ Program *Program }

func (y YouTubeMusic) Search(ctx context.Context, query, page string) ([]Song, string, error) {
	return YouTube(ctx, query, page)
}

func (y YouTubeMusic) Fetch(ctx context.Context, id, dir string) (string, error) {
	if !songID.MatchString(id) {
		return "", ErrGone
	}
	if err := y.Program.Ensure(ctx); err != nil {
		return "", err
	}
	// The sound as YouTube Music keeps it: Opus at about 130-160 kbit/s. Compressing it again would only make it worse.
	cmd := exec.CommandContext(ctx, y.Program.path(), "--ignore-config", "--no-playlist", "--no-progress", "--no-mtime", "--no-cache-dir", "--js-runtimes", "quickjs:"+scriptsAt, "--max-filesize", "300M",
		"--socket-timeout", "20", "--retries", "2", "-f", "bestaudio[acodec=opus]/bestaudio", "-o", filepath.Join(dir, "song.%(ext)s"), "--", "https://music.youtube.com/watch?v="+id)
	cmd.Env = []string{"TMPDIR=" + dir, "HOME=" + dir} // not ours: the password of the database is none of its business
	for _, k := range []string{"PATH", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.Discard, &said
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return "", complaint(said.Bytes(), err)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "song.*"))
	if len(l) == 0 {
		return "", ErrGone
	}
	return l[0], nil
}

// complaint turns what the program wrote into something that can be told to people.
func complaint(said []byte, err error) error {
	last := ""
	for s := bufio.NewScanner(bytes.NewReader(said)); s.Scan(); {
		if x, ok := strings.CutPrefix(s.Text(), "ERROR: "); ok {
			last = x
		}
	}
	switch low := strings.ToLower(last); {
	case last == "":
		return err
	case strings.Contains(low, "not a bot") || strings.Contains(low, "http error 429") || strings.Contains(low, "http error 403"):
		return ErrRefused
	case strings.Contains(low, "not available") || strings.Contains(low, "unavailable") || strings.Contains(low, "private video") || strings.Contains(low, "removed"):
		return ErrGone
	case strings.Contains(low, "larger than max-filesize"):
		return ErrLarge
	}
	return errors.New(last[:min(len(last), 200)])
}
