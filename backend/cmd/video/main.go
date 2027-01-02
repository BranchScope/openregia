// openregia-video runs on the computer of whoever makes a radio, and makes its live videos there: the graphics card encodes them,
// and the server is left with the sound. See internal/video/far.go.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/term"

	"openregia/internal/eye"
	"openregia/internal/farpc"
	"openregia/internal/flv"
	"openregia/internal/video"
)

// Version is the one of the server this program comes from: the two draw the same pictures.
var Version = "dev"

// settings stay on this computer.
type settings struct {
	farpc.Card
	With  string `json:"with"`  // the encoders, when somebody chose them
	Asked bool   `json:"asked"` // whether to start by itself was asked already
}

// words are the texts until the server sends them in its own language.
var words = map[string]string{
	"pc_lost":      "The server does not answer. I try again by myself.",
	"pc_get":       "I download %s from %s",
	"pc_ffmpeg":    "FFmpeg is missing: it is the program that encodes videos. Install it (%s), then start this one again.",
	"pc_which":     "Encoder: %s",
	"pc_no_codec":  "This encoder does not work here: %s",
	"pc_who":       "Which station? Download this program again from the page Live video of your station, or write: openregia-video ADDRESS KEY",
	"pc_unknown":   "The server does not know this computer any more. Download this program again from the page Live video of your station.",
	"pc_already":   "It is already running.",
	"pc_update":    "The server has version %s of this program. I get it and start again.",
	"pc_no_update": "This program could not be updated: %s",
}

func say(id string, args ...any) {
	s := words[id]
	if s == "" {
		s = id
	}
	for i := 0; i+1 < len(args); i += 2 { // the texts of the server have names in them
		if k, ok := args[i].(string); ok {
			s = strings.ReplaceAll(s, "{"+k+"}", fmt.Sprint(args[i+1]))
		}
	}
	if strings.Contains(s, "%s") {
		s = fmt.Sprintf(s, args...)
	}
	fmt.Println(time.Now().Format("15:04:05"), "", s)
}

var home = func() string { // where the program keeps its things
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "openregia-video")
}()

func main() {
	with := flag.String("with", "", "the encoder: "+strings.Join(video.Codecs, ", ")+". More of them, with a comma in between, for the newer codecs: libx265, libsvtav1...")
	login := flag.String("at-login", "", "start by itself when you turn on the computer: yes or no")
	version := flag.Bool("version", false, "say the version")
	listens := flag.Bool("eye", false, "listen to the station from outside, and tell when it is gone: no videos")
	at := flag.String("home", "", "where to keep the settings")
	flag.Parse()
	if *version {
		fmt.Println(Version)
		return
	}
	slog.SetDefault(slog.New(slog.DiscardHandler))
	if c, ok := carried(); *listens || ok && c.Eye {
		becomeEye()
	}
	if *at != "" {
		home = *at
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		stop(err.Error())
	}
	cfg := load()
	if *with != "" {
		cfg.With = strings.TrimPrefix(*with, "auto")
	}
	if cfg.Key == "" || cfg.Address == "" {
		stop(words["pc_who"])
	}
	u, err := url.Parse(cfg.Address)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		stop(words["pc_who"])
	}
	cfg.save()
	cleanUp()
	spare()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	d := &door{server: u, key: cfg.Key, path: farpc.Path, header: farpc.Header}
	if cfg.Eye {
		d.path, d.header = eye.Path, eye.Header
	}
	if !d.open() {
		stop(words["pc_already"])
	}
	if *login != "" {
		cfg.Asked = true
		if err := atLogin(*login == "yes"); err != nil {
			stop(err.Error())
		}
		cfg.save()
	}
	if cfg.Eye {
		watch(ctx, &cfg, d)
		return
	}
	if err := findFFmpeg(ctx); err != nil {
		stop(err.Error())
	}
	video.FilmsFrom(d.film)
	video.FontDir = filepath.Join(home, "fonts")
	can, ok := asBefore(cfg.With)
	if !ok {
		h := video.Find(ctx, named(cfg.With), func(err error) { fmt.Println("         ", err) })
		can.Codec, can.Card, can.Newer = h.Codec, h.Card, h.Newer
		if can.Codec == "" {
			stop(fmt.Sprintf(words["pc_no_codec"], cfg.With))
		}
	}
	can.With = cfg.With
	d.can = can
	what := can.Card + ", H.264"
	for _, c := range slices.Sorted(maps.Keys(can.Newer)) {
		what += ", " + flv.Names[c]
	}
	say("pc_which", what)
	p := &program{cfg: &cfg, door: d, hello: video.FarHello{Protocol: video.FarProtocol, Version: Version, System: system(), Codec: can.Codec, Card: can.Card, Newer: can.Newer}}
	lost := time.Time{}
	for wait := time.Duration(0); ctx.Err() == nil; {
		again, err := p.work(ctx)
		if ctx.Err() != nil {
			break
		}
		if again > 0 {
			wait = again
		} else {
			// Not longer: a live in HEVC or AV1 waits for it. And after an update the server is back in a few seconds.
			if wait = min(max(2*wait, 2*time.Second), 10*time.Second); p.served {
				wait, lost = 300*time.Millisecond, time.Now()
			} else if time.Since(lost) < time.Minute {
				wait = time.Second
			}
			if err != nil && !p.served && p.said != "pc_lost" {
				p.tell("pc_lost")
				fmt.Println("         ", err)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// program is what stays from one connection to the next.
type program struct {
	cfg    *settings
	door   *door
	hello  video.FarHello
	said   string
	served bool // the last connection was a good one
}

// tell says something once.
func (p *program) tell(id string, args ...any) {
	if p.said != id {
		p.said = id
		say(id, args...)
	}
}

// work serves the station until the connection ends. It tells how long to wait before the next one, when it is not a failure.
func (p *program) work(ctx context.Context) (again time.Duration, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.served = false
	at := *p.door.server
	at.Scheme = map[string]string{"http": "ws", "https": "wss"}[at.Scheme]
	at.Path = strings.TrimSuffix(at.Path, "/") + farpc.Path
	dial, done := context.WithTimeout(ctx, 20*time.Second)
	ws, answer, err := websocket.Dial(dial, at.String(), &websocket.DialOptions{HTTPHeader: http.Header{farpc.Header: {p.cfg.Key}}, CompressionMode: websocket.CompressionDisabled})
	done()
	if err != nil {
		if answer != nil && answer.StatusCode == http.StatusUnauthorized {
			p.tell("pc_unknown")
			return time.Minute, nil
		}
		return 0, err
	}
	defer ws.CloseNow()
	pipe := farpc.Over(ctx, cancel, ws, 48<<20)
	b, _ := json.Marshal(p.hello)
	if err := pipe.Send(ctx, append([]byte{video.MsgHello}, b...)); err != nil {
		return 0, err
	}
	first, done := context.WithTimeout(ctx, 20*time.Second)
	b, err = pipe.Receive(first)
	done()
	var w video.FarWelcome
	if err != nil || len(b) < 2 || b[0] != video.MsgWelcome || json.Unmarshal(b[1:], &w) != nil {
		return 0, errors.Join(errors.New("no welcome"), err)
	}
	for k, v := range w.Texts {
		words[k] = v
	}
	switch {
	case w.Update:
		if err := update(ctx, p.door); err != nil {
			p.tell("pc_no_update", err)
			return time.Minute, nil
		}
		return time.Second, nil // not reached: the new one is running
	case w.Wait == "off":
		p.tell("pc_off", "station", w.Station)
		return 15 * time.Second, nil
	case w.Wait != "":
		p.tell("pc_another_one", "station", w.Station)
		return 15 * time.Second, nil
	}
	p.fonts(ctx, w.Fonts)
	p.said, p.served = "", true
	say("pc_ready", "station", w.Station)
	if !p.cfg.Asked && somebody() {
		p.cfg.Asked = true
		go ask(p.cfg)
	} else {
		say("pc_keep_open")
	}
	h := &video.There{Pipe: pipe, Codec: p.hello.Codec, Newer: p.hello.Newer, Clip: p.door.address, Say: func(what string, args ...any) {
		switch what {
		case "start":
			say("pc_makes", args...)
		case "stop":
			say("pc_stops", args...)
		case "failed":
			say("pc_failed")
			fmt.Println("         ", args[len(args)-1])
		}
	}}
	err = h.Run(ctx)
	var end websocket.CloseError
	if errors.As(err, &end) && end.Reason == "busy" {
		p.tell("pc_another_one", "station", w.Station)
		return 15 * time.Second, nil
	}
	return 0, err
}

// fonts gets the ones for the alphabets that the program does not have inside.
func (p *program) fonts(ctx context.Context, list []string) {
	for i, name := range list {
		to := filepath.Join(video.FontDir, filepath.FromSlash(name))
		if _, err := os.Stat(to); err == nil || !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(to), 0o755)
		if err := p.door.get(ctx, "/font/"+strconv.Itoa(i), to, 0o644); err != nil {
			fmt.Println("         ", name, err)
		}
	}
}

// load reads the settings. What is written on the command line comes first, then what came with the program.
func load() (s settings) {
	if b, err := os.ReadFile(filepath.Join(home, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if a := flag.Args(); len(a) == 2 {
		s.Card = farpc.Card{Address: strings.TrimSuffix(a[0], "/"), Key: a[1]}
	} else if c, ok := carried(); ok {
		s.Card = c
	}
	s.Eye = itself == eyeName
	return s
}

func (s settings) save() {
	b, _ := json.MarshalIndent(s, "", "  ")
	_ = os.WriteFile(filepath.Join(home, "settings.json"), b, 0o600)
}

// carried is the card at the end of this very program.
func carried() (c farpc.Card, ok bool) {
	p, err := os.Executable()
	if err != nil {
		return c, false
	}
	f, err := os.Open(p)
	if err != nil {
		return c, false
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return c, false
	}
	end := make([]byte, min(i.Size(), 4096))
	if _, err := f.ReadAt(end, i.Size()-int64(len(end))); err != nil && err != io.EOF {
		return c, false
	}
	return farpc.Unpack(end)
}

func system() string {
	return map[string]string{"windows": "Windows", "darwin": "macOS", "linux": "Linux"}[runtime.GOOS]
}

// somebody tells whether there is a person in front of the program.
func somebody() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// ask offers to start by itself from now on.
func ask(s *settings) {
	say("pc_at_login")
	var answer string
	_, _ = fmt.Scanln(&answer)
	yes := strings.TrimSpace(answer) == "1"
	if err := atLogin(yes); err != nil {
		fmt.Println("         ", err)
	} else if yes {
		say("pc_at_login_yes")
	} else {
		say("pc_at_login_no")
	}
	s.save()
	if s.Eye {
		say("eye_keep_open")
	} else {
		say("pc_keep_open")
	}
}

// stop ends with a message. On Windows the window would close before anybody could read it.
func stop(why string) {
	fmt.Println(why)
	if runtime.GOOS == "windows" && somebody() {
		_, _ = fmt.Scanln()
	}
	os.Exit(1)
}
