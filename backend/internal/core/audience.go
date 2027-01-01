package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The other side of crowd.go: the program that pretends to be the listeners. It reads the sound as it comes and throws it away.

const (
	crowdPace = 400                     // who comes in, each second
	crowdLate = 1500 * time.Millisecond // without anything new: a player with little set aside begins to be in trouble
)

// Crowd pretends to be as many listeners as it is told, until nobody tells it anything anymore.
func Crowd(ctx context.Context, in io.Reader, out io.Writer) error {
	o, goals, err := readGoals(in)
	if err != nil {
		return err
	}
	debug.SetGCPercent(40) // little memory matters more than speed here
	began := time.Now()
	said := json.NewEncoder(out)
	now := &audience{stop: func() {}}
	defer func() { now.stop() }()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case g, ok := <-goals:
			if !ok {
				return nil
			}
			if g.Way != now.way || g.To == 0 {
				now.stop()
				now = &audience{way: g.Way, orders: &o}
				now.ctx, now.stop = context.WithCancel(ctx)
			}
			go now.grow(g.To - now.asked)
			now.asked = g.To
		case <-t.C:
			n := now.news()
			n.At = time.Since(began).Seconds()
			if err := said.Encode(n); err != nil {
				return err
			}
		}
	}
}

func readGoals(in io.Reader) (o crowdOrders, goals <-chan crowdGoal, err error) {
	d := json.NewDecoder(in)
	if err := d.Decode(&o); err != nil || o.Address == "" {
		return o, nil, errors.New("this command is for OpenRegia itself: the button is in System > Server status")
	}
	ch := make(chan crowdGoal)
	go func() {
		defer close(ch)
		for {
			var g crowdGoal
			if d.Decode(&g) != nil {
				return
			}
			ch <- g
		}
	}()
	return o, ch, nil
}

// audience are the ones who listen in the same way.
type audience struct {
	way    string
	orders *crowdOrders
	ctx    context.Context
	stop   context.CancelFunc
	asked  int

	in, out, late, bytes atomic.Int64
	mu                   sync.Mutex
	firsts               []int // ms each of them waited for the first sound
}

func (a *audience) news() crowdNews {
	n := crowdNews{Way: a.way, In: int(a.in.Load()), Out: int(a.out.Load()), Late: int(a.late.Load()), Bytes: a.bytes.Load()}
	a.mu.Lock()
	if l := slices.Sorted(slices.Values(a.firsts)); len(l) > 0 {
		n.First = l[len(l)*19/20]
	}
	a.mu.Unlock()
	n.CPU, n.System = ownTime()
	n.Memory = residentMemory()
	return n
}

// ownTime is how many seconds of processor this program has used, and how many of them in the system. residentMemory is how many
// bytes of memory it has.
func ownTime() (all, system float64) {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0, 0
	}
	system = time.Duration(u.Stime.Nano()).Seconds()
	return system + time.Duration(u.Utime.Nano()).Seconds(), system
}

func residentMemory() uint64 {
	b, _ := os.ReadFile("/proc/self/statm")
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	pages, _ := strconv.ParseUint(f[1], 10, 64)
	return pages * uint64(os.Getpagesize())
}

// grow lets some more in, a few at a time.
func (a *audience) grow(n int) {
	t := time.NewTicker(time.Second / crowdPace)
	defer t.Stop()
	for range n {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		go func() {
			listen := a.direct
			if a.way == "auto" {
				listen = a.auto
			}
			if listen() != nil && a.ctx.Err() == nil {
				a.out.Add(1)
			}
		}()
	}
}

func (a *audience) dial() (net.Conn, func(), error) {
	k, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(a.ctx, "tcp", a.orders.Address)
	if err != nil {
		return nil, nil, err
	}
	if a.orders.Secure {
		k = tls.Client(k, crowdTLS(a.orders.Host))
	}
	forget := context.AfterFunc(a.ctx, func() { k.Close() })
	return k, func() { forget(); k.Close() }, nil
}

func (a *audience) ask(k net.Conn, path string) error {
	_ = k.SetDeadline(time.Now().Add(30 * time.Second))
	_, err := fmt.Fprintf(k, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: OpenRegia crowd\r\n%s: %s\r\n\r\n", path, a.orders.Host, crowdHeader, a.orders.Key)
	return err
}

func (a *audience) heard(since time.Time) {
	a.mu.Lock()
	a.firsts = append(a.firsts, int(time.Since(since).Milliseconds()))
	a.mu.Unlock()
	a.in.Add(1)
}

// direct is one connection that never ends.
func (a *audience) direct() error {
	began := time.Now()
	k, leave, err := a.dial()
	if err != nil {
		return err
	}
	defer leave()
	if err := a.ask(k, a.orders.Direct); err != nil {
		return err
	}
	b := make([]byte, 4096)
	var head []byte
	for !bytes.Contains(head, []byte("\r\n\r\n")) {
		n, err := k.Read(b)
		if err != nil || len(head) > 16<<10 {
			return errors.Join(err, io.ErrUnexpectedEOF)
		}
		head = append(head, b[:n]...)
	}
	if f := strings.Fields(string(head[:min(len(head), 40)])); len(f) < 2 || f[1] != "200" {
		return errors.New("refused")
	}
	head = nil
	here := false
	last := time.Now()
	for long := last; ; {
		n, err := k.Read(b)
		if err != nil {
			if here {
				a.in.Add(-1)
			}
			return err
		}
		now := time.Now()
		if !here {
			here = true
			a.heard(began)
		} else if now.Sub(last) > crowdLate {
			a.late.Add(1)
		}
		last = now
		a.bytes.Add(int64(n))
		if now.Sub(long) > 5*time.Second {
			long = now
			_ = k.SetDeadline(now.Add(30 * time.Second))
		}
	}
}

// auto takes the sound in pieces, as a player does: the list, and then what is new in it, always at the best quality.
func (a *audience) auto() error {
	began := time.Now()
	k, leave, err := a.dial()
	if err != nil {
		return err
	}
	defer leave()
	r := bufio.NewReaderSize(k, 4096)
	get := func(name string) (string, error) { // what is in a list, and nothing of a piece: the sound is thrown away as it comes
		if err := a.ask(k, a.orders.Auto+name); err != nil {
			return "", err
		}
		res, err := http.ReadResponse(r, nil)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return "", errors.New(res.Status)
		}
		var list strings.Builder
		to := io.Discard
		if strings.Contains(name, ".m3u8") {
			to = &list
		}
		n, err := io.Copy(to, io.LimitReader(res.Body, 8<<20))
		a.bytes.Add(n)
		return list.String(), err
	}
	all, err := get("live.m3u8")
	if err != nil {
		return err
	}
	list, ask, last, here := bestQuality(all), "", "", false
	defer func() {
		if here {
			a.in.Add(-1)
		}
	}()
	for fresh := time.Now(); ; {
		at := time.Now()
		text, err := get(list + ask)
		if err != nil {
			return err
		}
		l := readList(text)
		todo := l.pieces[max(0, len(l.pieces)-3):]
		if i := slices.Index(l.pieces, last); i >= 0 {
			todo = l.pieces[i+1:]
		}
		for _, p := range todo {
			t := time.Now()
			if _, err := get(p); err != nil {
				return err
			}
			if now := time.Now(); now.Sub(t) > crowdLate || now.Sub(fresh) > 2*l.long+crowdLate {
				a.late.Add(1)
			}
			last, fresh = p, time.Now()
			if !here {
				here = true
				a.heard(began)
			}
		}
		if ask = l.next; ask != "" { // the server answers when there is something new
			continue
		}
		select {
		case <-a.ctx.Done():
			return nil
		case <-time.After(time.Until(at.Add(l.long))):
		}
	}
}

func bestQuality(list string) (name string) {
	most, take := -1, false
	for line := range strings.Lines(list) {
		line = strings.TrimSpace(line)
		if _, rest, ok := strings.Cut(line, "BANDWIDTH="); ok && strings.HasPrefix(line, "#EXT-X-STREAM-INF") {
			n, _, _ := strings.Cut(rest, ",")
			k, _ := strconv.Atoi(n)
			take = k > most
			most = max(most, k)
		} else if line != "" && line[0] != '#' && take {
			name, take = line, false
		}
	}
	return name
}

// pieceList is what a player understands of a list.
type pieceList struct {
	pieces []string
	long   time.Duration // of a piece
	next   string        // how to ask for the list that has the next one, when the server can wait for it
}

func readList(text string) (l pieceList) {
	low := strings.Contains(text, "CAN-BLOCK-RELOAD=YES")
	seconds := func(s string) time.Duration {
		s, _, _ = strings.Cut(s, ",")
		f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return time.Duration(f * float64(time.Second))
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		_, uri, _ := strings.Cut(line, `URI="`)
		uri = strings.TrimSuffix(uri, `"`)
		switch {
		case low && strings.HasPrefix(line, "#EXT-X-PART:DURATION="):
			l.pieces = append(l.pieces, uri)
			l.long = seconds(line[len("#EXT-X-PART:DURATION="):])
		case low && strings.HasPrefix(line, "#EXT-X-PRELOAD-HINT:"): // quality_120.3.m4s
			base := strings.TrimSuffix(uri[strings.LastIndex(uri, "_")+1:], ".m4s")
			n, part, _ := strings.Cut(base, ".")
			l.next = "?_HLS_msn=" + n + "&_HLS_part=" + part
		case !low && strings.HasPrefix(line, "#EXTINF:"):
			l.long = seconds(line[len("#EXTINF:"):])
		case !low && line != "" && line[0] != '#':
			l.pieces = append(l.pieces, line)
		}
	}
	return l
}
