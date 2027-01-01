package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openregia/internal/eye"
)

// The same program can listen to the station from outside instead of making its videos: see internal/eye. It goes on, and writes to
// people, when the server is off: that is what it is for.

const eyeName = "openregia-eye"

// becomeEye gives it a name and a place of its own: a computer can do both things.
func becomeEye() {
	home = filepath.Join(filepath.Dir(home), eyeName)
	itself = eyeName
	maps.Copy(words, map[string]string{
		"pc_who":         "Which station? Download this program again from the page Integrations of your station, or write: openregia-eye -eye ADDRESS KEY",
		"pc_unknown":     "The server does not know this computer any more, so I forget how to write to you. To start again, download this program from the page Integrations of your station.",
		"eye_ready":      "I listen to {station}.",
		"eye_keep_open":  "Leave this window open. It can be made small.",
		"eye_on_another": "This key is already used on another computer.",
		"eye_not_sent":   "The message did not leave. I try again by myself.",
		"eye_no_means":   "I have nobody to write to.",
	})
}

// kind is what this program has to be told to be what it is.
func kind() []string {
	if itself == eyeName {
		return []string{"-eye"}
	}
	return nil
}

// again is how the next version has to be started.
func again() []string {
	if k := kind(); !slices.Contains(os.Args[1:], "-eye") {
		return append(k, os.Args[1:]...)
	}
	return os.Args[1:]
}

// kept is what stays on this computer: with it, it can do without the server.
type kept struct {
	Key   string    `json:"key"`
	Own   string    `json:"own"`
	Began bool      `json:"began"`
	Order eye.Order `json:"order"`
	State eye.State `json:"state"`
}

type watcher struct {
	cfg  *settings
	door *door
	kept
	said    string
	written string // what is in the file
	report  eye.Report
	heard   time.Time // the last time the server answered
	refused int
}

func (w *watcher) file() string { return filepath.Join(home, "eye.dat") }

func (w *watcher) load() {
	if b, err := os.ReadFile(w.file()); err == nil {
		if b, err = unseal(b); err == nil {
			_ = json.Unmarshal(b, &w.kept)
		}
	}
	if w.Key != w.cfg.Key { // another station, or a new key
		w.kept = kept{Key: w.cfg.Key, Own: rand.Text()}
	}
	if w.State.Told == "" { // what it saw the last time does not count
		w.State.Forget()
	}
}

// save writes only when there is something new: a disk does not like to be written every minute.
func (w *watcher) save() {
	k := w.kept
	k.State.Last, k.State.Bad, k.State.Good, k.Order.Try = time.Time{}, 0, 0, false
	b, err := json.Marshal(k)
	if err != nil || string(b) == w.written {
		return
	}
	locked, err := seal(b)
	if err == nil {
		tmp := w.file() + ".new"
		if err = os.WriteFile(tmp, locked, 0o600); err == nil {
			err = os.Rename(tmp, w.file())
		}
	}
	if err != nil {
		fmt.Println("         ", err)
		return
	}
	w.written = string(b)
}

func (w *watcher) tell(id string, args ...any) {
	if w.said != id {
		w.said = id
		say(id, args...)
	}
}

// ask tells the server what this eye sees, and hears what it has to do. It returns the status of the answer, 0 when there is none.
func (w *watcher) ask(ctx context.Context) int {
	ctx, done := context.WithTimeout(ctx, 20*time.Second)
	defer done()
	w.report.Mark = w.Order.Mark
	b, _ := json.Marshal(w.report)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, w.door.server.JoinPath(eye.Path).String(), bytes.NewReader(b))
	if err != nil {
		return 0
	}
	r.Header.Set(eye.Header, w.Key)
	r.Header.Set("Content-Type", "application/json")
	a, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0
	}
	defer a.Body.Close()
	var o eye.Order
	if a.StatusCode == http.StatusOK {
		if json.NewDecoder(io.LimitReader(a.Body, 1<<20)).Decode(&o) != nil || o.Stream == "" {
			return 0
		}
		if o.Means == nil {
			o.Mark, o.Means, o.Words = w.Order.Mark, w.Order.Means, w.Order.Words
		}
		w.Order, w.heard = o, time.Now()
		if o.Means != nil {
			maps.Copy(words, o.Words[o.Means.Lang])
		}
	}
	return a.StatusCode
}

// whole completes an address the server gave without its own name, when nobody wrote there which one it is.
func (w *watcher) whole(address string) string {
	if !strings.HasPrefix(address, "/") {
		return address
	}
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return w.door.server.ResolveReference(u).String()
}

func (w *watcher) text(n eye.News, lang string) string {
	return n.Text(w.Order.Say, lang, w.Order.Station, w.Order.Minutes, time.Local)
}

// watch listens until somebody closes the window.
func watch(ctx context.Context, cfg *settings, d *door) {
	w := &watcher{cfg: cfg, door: d}
	w.load()
	w.report = eye.Report{Version: Version, System: system(), Own: w.Own}
	l := &eye.Lookout{Client: &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}, Agent: eye.Agent + Version, FFmpeg: localFFmpeg(ctx)}
	if w.Order.Means != nil {
		maps.Copy(words, w.Order.Words[w.Order.Means.Lang])
	}
	for ctx.Err() == nil {
		wait := w.turn(ctx, l)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// turn is one look, with what comes before and after it. It tells how long to wait for the next one.
func (w *watcher) turn(ctx context.Context, l *eye.Lookout) time.Duration {
	switch code := w.ask(ctx); code {
	case http.StatusOK:
		if w.refused = 0; w.Order.Update {
			w.save()
			if err := update(ctx, w.door); err != nil {
				w.tell("pc_no_update", err)
			}
		}
	case http.StatusUnauthorized:
		if w.refused++; w.refused >= 3 { // one could be a server that is starting again
			w.forget(ctx)
			return 0
		}
	case http.StatusConflict:
		w.tell("eye_on_another")
		return time.Minute
	default:
		if ctx.Err() == nil {
			w.tell("pc_lost")
		}
	}
	o := &w.Order
	switch {
	case o.Means == nil: // the server never answered
		return 15 * time.Second
	case o.Off:
		w.tell("pc_off", "station", o.Station)
	}
	// A station that its people turned off is not gone. But if the server does not answer any more, what it said then is old.
	if o.Off || o.Rest && time.Since(w.heard) < 10*time.Minute {
		w.State.Forget()
		w.report.Looked, w.report.What, w.report.Told = false, "", ""
		w.save()
		return time.Minute
	}
	l.Here = o.Means.Here
	s := l.Look(ctx, eye.Target{Page: w.whole(o.Page), Stream: w.whole(o.Stream)})
	if ctx.Err() != nil {
		return 0
	}
	for _, n := range w.State.Add(s, time.Duration(o.Minutes)*time.Minute) {
		fmt.Println(time.Now().Format("15:04:05"), "", w.text(n, o.Means.Lang))
		w.State.Write(n)
	}
	if !w.Began {
		w.Began = true
		w.State.Write(eye.News{What: eye.Began})
	}
	if o.Try {
		o.Try = false
		w.State.Write(eye.News{What: eye.Try})
	}
	if len(o.Means.Chats) == 0 && o.Means.Mail == nil {
		w.tell("eye_no_means")
	} else if !w.heard.IsZero() && w.said != "pc_lost" || w.said == "" {
		w.ready()
	}
	if tried, err := w.State.Send(ctx, o.Means, http.DefaultClient, w.text); err != nil {
		w.report.Error = eye.Why(err)
		say("eye_not_sent")
		fmt.Println("         ", err)
	} else if tried {
		w.report.Error = ""
	}
	r := &w.report
	r.Looked, r.What, r.Code, r.From, r.Told, r.Until, r.Deaf = s.What != eye.Line, w.State.What, w.State.Code, w.State.From, w.State.Told, s.Until, s.Deaf
	w.save()
	return w.State.Wait()
}

// ready says that all is well, once.
func (w *watcher) ready() {
	if w.said == "eye_ready" {
		return
	}
	w.tell("eye_ready", "station", w.Order.Station)
	if !w.cfg.Asked && somebody() {
		w.cfg.Asked = true
		go ask(w.cfg)
	} else {
		say("eye_keep_open")
	}
}

// forget throws away what this computer knew, when the server does not want it any more.
func (w *watcher) forget(ctx context.Context) {
	_ = os.Remove(w.file())
	_ = os.Remove(filepath.Join(home, "settings.json"))
	_ = atLogin(false)
	w.tell("pc_unknown")
	<-ctx.Done() // whoever starts it again and again would only make noise
}
