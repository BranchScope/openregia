package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"openregia/internal/video"
)

// The build of FFmpeg for Windows. The project publishes one a month that stays there for two years, and lists it on ffmpeg.org.
const (
	builds = "https://github.com/BtbN/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/"
	size   = "200 MB"
)

var build = map[string][2]string{
	"amd64": {"ffmpeg-n8.1.3-1018-g945159fc5b-win64-gpl-8.1.zip", "69f58130894c67902d03a475cc3faec8ed621118f803b32a954d430035762264"},
	"arm64": {"ffmpeg-n8.1.3-1018-g945159fc5b-winarm64-gpl-8.1.zip", "2c33782b84f6f6693a6a850a0905cfe570cc49016514c72c4c20b71ae52bfdd8"},
}

// localFFmpeg looks for it next to this program, among those of the system and in the places where people install it.
func localFFmpeg(ctx context.Context) string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	me, _ := os.Executable()
	for _, p := range []string{filepath.Join(filepath.Dir(me), name), filepath.Join(home, name), filepath.Join(filepath.Dir(home), "openregia-video", name), "ffmpeg", "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
		if q, err := exec.LookPath(p); err == nil && exec.CommandContext(ctx, q, "-version").Run() == nil {
			return q
		}
	}
	return ""
}

// findFFmpeg downloads it on Windows, when there is none.
func findFFmpeg(ctx context.Context) error {
	if video.FFmpeg = localFFmpeg(ctx); video.FFmpeg != "" {
		return nil
	}
	name := "ffmpeg.exe"
	mine := filepath.Join(home, name)
	b, ok := build[runtime.GOARCH]
	if runtime.GOOS != "windows" || !ok {
		how := map[string]string{"darwin": "brew install ffmpeg", "windows": "winget install Gyan.FFmpeg"}[runtime.GOOS]
		if how == "" {
			how = "sudo apt install ffmpeg"
		}
		return fmt.Errorf(words["pc_ffmpeg"], how)
	}
	say("pc_get", "FFmpeg ("+size+")", "github.com/BtbN/FFmpeg-Builds")
	all := filepath.Join(home, "ffmpeg.zip")
	defer os.Remove(all)
	r, err := http.NewRequestWithContext(ctx, "GET", builds+b[0], nil)
	if err == nil {
		err = fetch(r, all, 0o600)
	}
	if err == nil {
		err = unpack(all, b[1], name, mine)
	}
	if err != nil {
		return fmt.Errorf(words["pc_ffmpeg"]+"\n%w", "winget install Gyan.FFmpeg", err)
	}
	video.FFmpeg = mine
	return nil
}

// unpack takes one program out of an archive, if the archive is the one that was expected.
func unpack(all, sum, name, to string) error {
	f, err := os.Open(all)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("the file that arrived is not the right one")
	}
	i, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, i.Size())
	if err != nil {
		return err
	}
	for _, x := range z.File {
		if !strings.HasSuffix(x.Name, "/bin/"+name) {
			continue
		}
		in, err := x.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(to+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if err = errors.Join(err, out.Close()); err != nil {
			return err
		}
		return os.Rename(to+".part", to)
	}
	return errors.New(name + " is not in the archive")
}

var cards = map[string]string{"h264_nvenc": "NVIDIA", "h264_qsv": "Intel Quick Sync", "h264_amf": "AMD", "h264_videotoolbox": "Apple", "h264_vaapi": "VA-API"}

// choose tries the encoders, from the best one, until one works. It returns it with the name of the graphics card.
func choose(ctx context.Context, wanted string) (codec, card string) {
	for _, c := range video.Codecs {
		if wanted != "" && c != wanted {
			continue
		}
		if err := video.Try(ctx, c); err != nil {
			if wanted != "" {
				fmt.Println("         ", err)
			}
			continue
		}
		name := cards[c]
		if c == "h264_nvenc" {
			short, done := context.WithTimeout(ctx, 5*time.Second)
			if b, err := exec.CommandContext(short, "nvidia-smi", "--query-gpu=name", "--format=csv,noheader").Output(); err == nil {
				if first, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n"); first != "" {
					name = strings.TrimSpace(first)
				}
			}
			done()
		}
		if name == "" {
			name = "CPU"
		}
		return c, name
	}
	return "", ""
}

// named are the encoders that somebody chose, each for its codec.
func named(with string) map[string]string {
	out := map[string]string{}
	for _, c := range strings.Split(with, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out[video.FamilyOf(c)] = c
		}
	}
	return out
}

// newer tries the encoders of the newer codecs, and returns the first one that works for each.
func newer(ctx context.Context, wanted map[string]string) map[string]string {
	out := map[string]string{}
	var mu sync.Mutex
	var all sync.WaitGroup
	for codec, list := range video.Newer {
		one := wanted[codec]
		if one != "" {
			list = []string{one}
		}
		all.Go(func() {
			for _, c := range list {
				err := video.Try(ctx, c)
				if err == nil {
					mu.Lock()
					out[codec] = c
					mu.Unlock()
					return
				}
				if one != "" {
					fmt.Println("         ", err)
				}
			}
		})
	}
	all.Wait()
	return out
}

// able is what this computer can make. To try every encoder takes some seconds, and whoever watches a live is waiting: the program that
// takes the place of this one after an update gets to know it at once.
type able struct {
	With  string            `json:"with"`
	Codec string            `json:"codec"`
	Card  string            `json:"card"`
	Newer map[string]string `json:"newer"`
}

const ableIn = "OPENREGIA_VIDEO_CAN"

func (a able) pass() {
	if b, err := json.Marshal(a); err == nil && a.Codec != "" {
		_ = os.Setenv(ableIn, string(b))
	}
}

// asBefore is what the program before this one left.
func asBefore(with string) (a able, ok bool) {
	s := os.Getenv(ableIn)
	_ = os.Unsetenv(ableIn) // whoever starts from here has to try again
	return a, s != "" && json.Unmarshal([]byte(s), &a) == nil && a.With == with && a.Codec != ""
}
