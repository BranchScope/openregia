package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/vault"
)

type relayStat struct {
	Total, Unique int
	Err           string
}

type relayStats struct {
	mu   sync.Mutex
	m    map[uint]relayStat
	pull map[string]pulling // mounts fed by an external stream
}

type pulling struct {
	url  string
	stop context.CancelFunc
}

func (r *relayStats) get(id uint) relayStat { r.mu.Lock(); defer r.mu.Unlock(); return r.m[id] }

func relayName(r model.Relay) string {
	if r.DisplayName != "" {
		return r.DisplayName
	}
	return r.URL
}

func relayListenURL(r model.Relay) string {
	u := strings.TrimRight(r.URL, "/")
	switch r.Type {
	case "shoutcast1":
		return u + "/;stream.nsv"
	case "shoutcast2":
		sid := strings.TrimPrefix(r.Mount, "/")
		if sid == "" {
			sid = "1"
		}
		return u + "/;stream/" + sid
	}
	return u + "/" + strings.TrimPrefix(r.Mount, "/")
}

// RelayStats lets the API read the listeners of the external servers.
func (a *App) RelayStats(id uint) (total, unique int, err string) {
	s := a.relays.get(id)
	return s.Total, s.Unique, s.Err
}

func (a *App) pollRelays() {
	var rs []model.Relay
	a.DB.Find(&rs)
	for _, r := range rs {
		go func() {
			defer caught("relays")
			s, err := a.fetchRelay(&r)
			if err != nil {
				s = relayStat{Err: Explain(err)}
			}
			a.relays.mu.Lock()
			a.relays.m[r.ID] = s
			a.relays.mu.Unlock()
		}()
	}
}

func (a *App) fetchRelay(r *model.Relay) (relayStat, error) {
	if vault.Locked(r.AdminPassword) {
		return relayStat{}, i18n.Err("a_key_is_locked")
	}
	base := strings.TrimRight(r.URL, "/")
	get := func(u string, auth bool) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, errors.New("invalid address")
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (OpenRegia)")
		if auth {
			user := r.AdminUser // not every server uses "admin"
			if user == "" {
				user = "admin"
			}
			req.SetBasicAuth(user, r.AdminPassword)
		}
		res, err := a.far.Do(req)
		if err != nil {
			return nil, i18n.Err("the_server_isnt_responding")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, i18n.Err("the_server_answered_with_status_code", "code", res.StatusCode)
		}
		return io.ReadAll(io.LimitReader(res.Body, 4<<20))
	}
	switch r.Type {
	case "shoutcast2":
		sid := strings.TrimPrefix(r.Mount, "/")
		if sid == "" {
			sid = "1"
		}
		b, err := get(base+"/stats?json=1&sid="+url.QueryEscape(sid), false)
		if err != nil {
			return relayStat{}, err
		}
		var s struct {
			C int `json:"currentlisteners"`
			U int `json:"uniquelisteners"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			return relayStat{}, i18n.Err("unrecognized_answer")
		}
		return relayStat{Total: s.C, Unique: s.U}, nil
	case "shoutcast1":
		b, err := get(base+"/7.html", false)
		if err != nil {
			return relayStat{}, err
		}
		s := string(b)
		if i := strings.Index(strings.ToLower(s), "<body>"); i >= 0 {
			s = s[i+6:]
		}
		var cur, stat, peak, maxL, uniq int
		if _, err := fmt.Sscanf(s, "%d,%d,%d,%d,%d", &cur, &stat, &peak, &maxL, &uniq); err != nil {
			return relayStat{}, i18n.Err("unrecognized_answer")
		}
		return relayStat{Total: cur, Unique: uniq}, nil
	}
	b, err := get(base+"/status-json.xsl", false)
	if err != nil {
		return relayStat{}, err
	}
	var s struct {
		I struct {
			Source json.RawMessage `json:"source"`
		} `json:"icestats"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return relayStat{}, i18n.Err("unrecognized_answer")
	}
	type src struct {
		URL string `json:"listenurl"`
		N   int    `json:"listeners"`
	}
	var list []src
	if json.Unmarshal(s.I.Source, &list) != nil { // with a single source Icecast sends an object
		var one src
		if json.Unmarshal(s.I.Source, &one) == nil {
			list = []src{one}
		}
	}
	want := "/" + strings.TrimPrefix(r.Mount, "/")
	for _, x := range list {
		if u, err := url.Parse(x.URL); err == nil && u.Path == want {
			st := relayStat{Total: x.N, Unique: x.N}
			if r.AdminPassword != "" {
				if b, err := get(base+"/admin/listclients?mount="+url.QueryEscape(want), true); err == nil {
					ips := map[string]bool{}
					for _, p := range strings.Split(string(b), "<IP>")[1:] {
						ip, _, _ := strings.Cut(p, "<")
						ips[ip] = true
					}
					if len(ips) > 0 {
						st.Unique = len(ips)
					}
				}
			}
			return st, nil
		}
	}
	return relayStat{}, i18n.Err("mount_name_not_found", "name", want)
}

// ---------------------------------------------------------------- mounts fed by an external stream

func (a *App) syncRelayMounts(st *model.Station, mounts []model.Mount) {
	a.relays.mu.Lock()
	defer a.relays.mu.Unlock()
	if a.relays.pull == nil {
		a.relays.pull = map[string]pulling{}
	}
	want := map[string]string{}
	if st.IsEnabled {
		for _, m := range mounts {
			if m.RelayURL != "" {
				want[fmt.Sprintf("%d|%s/%s", st.ID, st.ShortName, m.Name)] = m.RelayURL
			}
		}
	}
	for k, p := range a.relays.pull {
		if strings.HasPrefix(k, fmt.Sprintf("%d|", st.ID)) && want[k] != p.url {
			p.stop()
			delete(a.relays.pull, k)
		}
	}
	for k, u := range want {
		if _, ok := a.relays.pull[k]; !ok {
			ctx, cancel := context.WithCancel(a.ctx)
			a.relays.pull[k] = pulling{u, cancel}
			_, key, _ := strings.Cut(k, "|")
			go a.pullMount(ctx, key, u)
		}
	}
}

func (a *App) pullMount(ctx context.Context, key, u string) {
	for ctx.Err() == nil {
		if err := a.pullOnce(ctx, key, u); err != nil && ctx.Err() == nil {
			slog.Warn("relay interrupted", "mount", key, "err", err)
		}
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
		}
	}
}

// relayMute is how long a stream can say nothing: some servers keep the connection open when their source is gone.
var relayMute = 20 * time.Second

// heard puts off an alarm every time something arrives.
type heard struct {
	r     io.Reader
	alarm *time.Timer
}

func (h heard) Read(p []byte) (int, error) {
	n, err := h.r.Read(p)
	if n > 0 {
		h.alarm.Reset(relayMute)
	}
	return n, err
}

func (a *App) pullOnce(ctx context.Context, key, u string) error {
	ctx, leave := context.WithCancelCause(ctx)
	cancel := func() { leave(nil) }
	defer cancel()
	alarm := time.AfterFunc(relayMute, func() { leave(errors.New("no sound from there")) })
	defer alarm.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Icy-MetaData", "1")
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	res, err := a.farOff.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	m := a.Hub.Mount(key)
	if m == nil {
		return errors.New("mount not active")
	}
	var r io.Reader = heard{res.Body, alarm}
	var n int
	if fmt.Sscan(res.Header.Get("icy-metaint"), &n); n > 0 {
		r = &deICY{r: r, every: n, left: n, m: m}
	}
	return a.Hub.Publish(m, res.Header.Get("Content-Type"), r, cancel)
}

// deICY separates the audio from the titles inserted in the stream.
type deICY struct {
	r           io.Reader
	every, left int
	m           *stream.Mount
}

func (d *deICY) Read(p []byte) (int, error) {
	if d.left == 0 {
		var l uint8
		if err := binary.Read(d.r, binary.BigEndian, &l); err != nil {
			return 0, err
		}
		if l > 0 {
			b := make([]byte, int(l)*16)
			if _, err := io.ReadFull(d.r, b); err != nil {
				return 0, err
			}
			if _, t, ok := strings.Cut(string(b), "StreamTitle='"); ok {
				t, _, _ = strings.Cut(t, "';")
				d.m.SetTitle(OneLine(t))
			}
		}
		d.left = d.every
	}
	if len(p) > d.left {
		p = p[:d.left]
	}
	n, err := d.r.Read(p)
	d.left -= n
	return n, err
}

// pickRemote picks a random entry from a remote M3U or PLS list.
func (a *App) pickRemote(pl *model.Playlist) (string, error) {
	res, err := a.far.Get(pl.RemoteURL)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return "", err
	}
	l := parseRemoteList(string(b))
	if len(l) == 0 {
		return "", errors.New("the list has no valid addresses")
	}
	u := l[newRand().Intn(len(l))]
	return u, a.CheckAddress(u)
}

func parseRemoteList(body string) []string {
	var out []string
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if k, v, ok := strings.Cut(l, "="); ok && strings.HasPrefix(strings.ToLower(k), "file") {
			l = strings.TrimSpace(v)
		}
		if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
			out = append(out, l)
		}
	}
	return out
}
