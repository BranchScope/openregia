package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// CheckGroup is a part of the check-up: the sound, the way in from outside, the platforms, the server.
type CheckGroup struct {
	Name   string  `json:"name"`
	Checks []Check `json:"checks"`
}

// Who tells apart this server from another OpenRegia that answers at the same address.
func (a *App) Who() string { return a.https.probe[:8] }

// CheckUp tries everything for real, as a listener, a DJ or a platform would. It takes a few seconds. What concerns the
// whole server is shown only to who looks after it.
func (e *Engine) CheckUp(ctx context.Context, server bool) []CheckGroup {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	out := []CheckGroup{{Name: i18n.Note("programming"), Checks: e.Health()}, {Name: i18n.Note("sound")}, {Name: i18n.Note("from_the_outside")}, {Name: i18n.Note("live_on_the_platforms")}}
	jobs := []func(context.Context) []Check{nil, e.checkSound, e.checkOutside, e.checkPlatforms}
	if server {
		out, jobs = append(out, CheckGroup{Name: i18n.Note("server")}), append(jobs, e.app.checkServer)
	}
	if len(out[0].Checks) == 0 {
		out[0].Checks = []Check{{Level: "ok", Title: i18n.Note("music_programming_and_broadcasting_have_no")}}
	}
	var wg sync.WaitGroup
	for i, f := range jobs {
		if f != nil {
			wg.Go(func() { out[i].Checks = f(ctx) })
		}
	}
	wg.Wait()
	full := out[:0]
	for _, g := range out {
		if len(g.Checks) > 0 {
			full = append(full, g)
		}
	}
	return full
}

// together runs the checks at the same time and keeps their order.
func together(list ...func() []Check) (out []Check) {
	res := make([][]Check, len(list))
	var wg sync.WaitGroup
	for i, f := range list {
		wg.Go(func() { res[i] = f() })
	}
	wg.Wait()
	for _, r := range res {
		out = append(out, r...)
	}
	return out
}

// checkSound listens to every quality for a few seconds.
func (e *Engine) checkSound(ctx context.Context) []Check {
	st := e.Station()
	if !e.Status().Running {
		return nil // already said among the checks of the programming
	}
	var mounts []model.Mount
	e.app.DB.Where("station_id = ?", st.ID).Order("id").Find(&mounts)
	_, port, _ := net.SplitHostPort(e.app.Cfg.StreamAddr)
	var jobs []func() []Check
	for _, m := range mounts {
		name := cmp.Or(m.DisplayName, m.Name)
		jobs = append(jobs, func() []Check {
			u := (&url.URL{Scheme: "http", Host: "127.0.0.1:" + port, Path: "/listen/" + st.ShortName + "/" + strings.TrimPrefix(m.Name, "/")}).String()
			if m.OnlySupporters {
				u += "?code=" + ownPass()
			}
			lufs, err := audio.Hear(ctx, u, 6*time.Second)
			switch {
			case err != nil:
				return []Check{{"error", i18n.Note("name_cant_be_heard", "name", name), i18n.Note("no_audio_has_come_out"), "logs", i18n.Note("see_the_logs")}}
			case lufs < -60 || math.IsInf(lufs, 0) || math.IsNaN(lufs):
				return []Check{{"error", i18n.Note("name_is_silent", "name", name), i18n.Note("no_audio_has_come_out"), "queue", i18n.Note("check_the_queue")}}
			case lufs < -28:
				return []Check{{"warning", i18n.Note("name_is_very_quiet", "name", name), i18n.Note("its_volume_is_lufs", "lufs", fmt.Sprintf("%.0f", lufs)), "audio/sound", i18n.Note("open_the_settings")}}
			}
			return []Check{{Level: "ok", Title: i18n.Note("name_can_be_heard", "name", name), Detail: i18n.Note("its_volume_is_lufs", "lufs", fmt.Sprintf("%.0f", lufs))}}
		})
	}
	return together(jobs...)
}

// checkOutside follows the way a visitor and a DJ take.
func (e *Engine) checkOutside(ctx context.Context) []Check {
	a := e.app
	base := a.Settings().BaseURL
	u, err := url.Parse(base)
	if base == "" || err != nil || u.Hostname() == "" {
		return nil // already said
	}
	host := u.Hostname()
	page := func(base string) []Check {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/healthz", nil)
		if err != nil {
			return nil
		}
		res, err := a.HTTP.Do(req)
		if err != nil {
			return []Check{{"error", i18n.Note("name_doesnt_answer", "name", base), Explain(err), "/system", i18n.Note("open_the_settings")}}
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<10))
		if res.Header.Get("X-OpenRegia") != a.Who() {
			return []Check{{"error", i18n.Note("address_leads_somewhere_else", "address", base), i18n.Note("the_domain_must_point_to_this_server"), "/system", i18n.Note("open_the_settings")}}
		}
		out := []Check{{Level: "ok", Title: i18n.Note("address_leads_here", "address", base)}}
		if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
			end := res.TLS.PeerCertificates[0].NotAfter
			c := Check{Level: "ok", Title: i18n.Note("certificate_valid_until", "date", end.Format(time.DateOnly))}
			if time.Until(end) < 10*24*time.Hour {
				c = Check{"warning", c.Title, "", "/system", i18n.Note("open_the_settings")}
			}
			out = append(out, c)
		} else if !strings.HasPrefix(base, "https://") {
			out = append(out, Check{"warning", i18n.Note("visitors_arrive_without_https"), i18n.Note("browsers_then_block_microphone_and_notifications"), "/system", i18n.Note("open_the_settings")})
		}
		return out
	}
	door := func(name, port string) func() []Check {
		return func() []Check {
			d := net.Dialer{Timeout: 6 * time.Second}
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
			if err != nil {
				return []Check{{Level: "warning", Title: i18n.Note("port_port_is_closed", "port", port, "name", name), Detail: i18n.Note("open_it_where_the_server_is")}}
			}
			c.Close()
			return []Check{{Level: "ok", Title: i18n.Note("port_port_is_open", "port", port, "name", name)}}
		}
	}
	list := []func() []Check{func() []Check { return page(base) }}
	if d := a.Settings().SpareDomain; d != "" {
		list = append(list, func() []Check { return page("https://" + d) })
	}
	if e.Station().EnableStreamers {
		list = append(list, door(i18n.Note("dj"), a.Cfg.PublicStream))
	}
	list = append(list, door("SFTP", a.Cfg.PublicSFTP))
	if s := a.Settings(); s.HTTP3 && s.HTTPSDomain != "" {
		list = append(list, func() []Check {
			h := a.HTTP3(ctx)
			switch {
			case h.Open:
				return []Check{{Level: "ok", Title: i18n.Note("udp_port_is_open_http3_works", "port", h.Port)}}
			case h.Here:
				return []Check{{"warning", i18n.Note("udp_port_is_closed", "port", h.Port), i18n.Note("open_it_where_the_server_is"), "/system", i18n.Note("open_the_settings")}}
			}
			return []Check{{"warning", i18n.Note("http3_is_not_running"), i18n.Note("browsers_use_http2_meanwhile"), "/system", i18n.Note("open_the_settings")}}
		})
	}
	return together(list...)
}

// checkPlatforms knocks at the door of the platforms without going live: only a live tells whether a key is right.
func (e *Engine) checkPlatforms(ctx context.Context) []Check {
	var lives []model.LiveVideo
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&lives)
	states, late := e.VideoStates()
	var jobs []func() []Check
	for _, l := range lives {
		p := videoPlatform(l.Platform)
		if p == nil {
			continue
		}
		jobs = append(jobs, func() []Check {
			if s, on := states[strconv.FormatUint(uint64(l.ID), 10)]; on {
				switch s.Status {
				case video.OnAir:
					return []Check{{Level: "ok", Title: i18n.Note("name_is_on_air", "name", l.Name)}}
				case video.Failed:
					return []Check{{"error", i18n.Note("name_isnt_on_air", "name", l.Name), i18n.Pack(ExplainVideo(s.Error)), "audio/video", i18n.Note("live_video")}}
				}
			}
			u, err := url.Parse(cmp.Or(p.Address, l.Address))
			if err != nil || u.Host == "" {
				return nil
			}
			port := u.Port()
			if port == "" {
				port = map[string]string{"rtmp": "1935", "rtmps": "443"}[u.Scheme]
			}
			d := net.Dialer{Timeout: 6 * time.Second}
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
			if err != nil {
				return []Check{{"error", i18n.Note("name_doesnt_answer", "name", l.Name), Explain(err), "audio/video", i18n.Note("live_video")}}
			}
			c.Close()
			detail := i18n.Note("the_key_is_tried_when_you_go_live")
			if p.NewKey {
				detail = i18n.Note("this_platform_wants_a_new_key_every_time")
			}
			return []Check{{Level: "ok", Title: i18n.Note("name_answers", "name", l.Name), Detail: detail}}
		})
	}
	out := together(jobs...)
	if late > 250 { // ten seconds of video
		out = append(out, Check{"warning", i18n.Note("the_video_loses_pictures"), i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server"), "audio/video", i18n.Note("live_video")})
	}
	return out
}

func gb(n uint64) string { return fmt.Sprintf("%.1f", float64(n)/1e9) }

// checkServer looks at the machine: space, memory, processor, database, clock, copies and mail.
func (a *App) checkServer(ctx context.Context) []Check {
	machine := func() (out []Check) {
		if d, err := disk.UsageWithContext(ctx, a.Cfg.DataDir); err == nil {
			c := Check{Level: "ok", Title: i18n.Note("n_gb_free_on_the_disk", "free", gb(d.Free), "total", gb(d.Total))}
			if d.Free < 1e9 {
				c = Check{"error", c.Title, i18n.Note("when_the_disk_is_full_everything_stops"), "/system/status", i18n.Note("server_status")}
			} else if d.Free < 4e9 || d.Free < d.Total/20 {
				c = Check{"warning", c.Title, i18n.Note("when_the_disk_is_full_everything_stops"), "/system/status", i18n.Note("server_status")}
			}
			out = append(out, c)
		}
		if m, err := mem.VirtualMemoryWithContext(ctx); err == nil {
			c := Check{Level: "ok", Title: i18n.Note("n_gb_free_of_memory", "free", gb(m.Available), "total", gb(m.Total))}
			if m.Available < 300e6 {
				c.Level, c.Detail = "warning", i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server")
			}
			out = append(out, c)
		}
		if l, err := load.AvgWithContext(ctx); err == nil {
			use := int(l.Load5 / float64(runtime.NumCPU()) * 100)
			c := Check{Level: "ok", Title: i18n.Note("the_processor_works_at_percent", "percent", use)}
			if use > 90 {
				c.Level, c.Detail = "warning", i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server")
			}
			out = append(out, c)
		}
		return out
	}
	database := func() []Check {
		start := time.Now()
		var n int
		if err := a.DB.WithContext(ctx).Raw("SELECT 1").Scan(&n).Error; err != nil {
			return []Check{{Level: "error", Title: i18n.Note("name_doesnt_answer", "name", i18n.Note("database")), Detail: Explain(err)}}
		}
		if ms := time.Since(start).Milliseconds(); ms > 300 {
			return []Check{{Level: "warning", Title: i18n.Note("name_answers_slowly", "name", i18n.Note("database"), "ms", ms)}}
		}
		return []Check{{Level: "ok", Title: i18n.Note("name_answers", "name", i18n.Note("database"))}}
	}
	internet := func() []Check { // and, on the way, the clock: codes that change every 30 seconds and certificates depend on it
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, clockURL, nil)
		if err != nil {
			return nil
		}
		res, err := a.HTTP.Do(req)
		if err != nil {
			return []Check{{Level: "warning", Title: i18n.Note("the_server_cant_reach_the_internet"), Detail: Explain(err)}}
		}
		res.Body.Close()
		out := []Check{{Level: "ok", Title: i18n.Note("the_server_reaches_the_internet")}}
		if t, err := http.ParseTime(res.Header.Get("Date")); err == nil {
			if off := time.Since(t).Abs(); off > 20*time.Second {
				out = append(out, Check{Level: "warning", Title: i18n.Note("the_servers_clock_is_off_by_n_seconds", "n", int(off.Seconds())), Detail: i18n.Note("programs_start_at_the_wrong_time")})
			}
		}
		return out
	}
	keys := func() []Check {
		page := i18n.Note("backups")
		if a.SomeLocked() {
			return []Check{{"error", i18n.Note("some_keys_and_passwords_are_locked"), "", "/system/backups", page}}
		}
		if !a.Recoverable() {
			return []Check{{"warning", i18n.Note("there_is_no_recovery_code"), i18n.Note("without_one_a_lost_server_loses_its_keys"), "/system/backups", page}}
		}
		return []Check{{Level: "ok", Title: i18n.Note("keys_and_passwords_are_sealed")}}
	}
	copies := func() []Check {
		if w := a.TrialTrouble(); w != nil {
			return []Check{{"error", w.Text, w.Advice, "/system/backups", i18n.Note("backups")}}
		}
		l := a.Backups()
		last := ""
		if len(l) > 0 {
			last = i18n.Note("last_backup_when", "when", l[0].CreatedAt.Format(time.DateOnly))
		}
		switch {
		case len(l) == 0:
			return []Check{{"warning", i18n.Note("no_backups_yet"), i18n.Note("without_one_a_broken_disk_loses_everything"), "/system/backups", i18n.Note("backups")}}
		case time.Since(l[0].CreatedAt) > 8*24*time.Hour:
			return []Check{{"warning", last, i18n.Note("without_one_a_broken_disk_loses_everything"), "/system/backups", i18n.Note("backups")}}
		}
		return []Check{{Level: "ok", Title: last}}
	}
	stores := func() (out []Check) {
		var l []model.StorageLocation
		a.DB.Order("id").Find(&l)
		for _, x := range l {
			if err := a.tryStore(&x); err != nil {
				out = append(out, Check{"error", i18n.Note("name_cant_be_written", "name", x.Name), Explain(err), "/system/storage", i18n.Note("see_the_storage")})
			}
		}
		if len(out) == 0 {
			out = append(out, Check{Level: "ok", Title: i18n.Note("files_can_be_written_and_read")})
		}
		return out
	}
	post := func() []Check {
		s := a.Settings()
		if !a.MailReady() {
			return []Check{{"info", i18n.Note("no_email_server"), i18n.Note("without_it_forgotten_passwords_cant_be_recovered"), "/system", i18n.Note("open_the_settings")}}
		}
		d := net.Dialer{Timeout: 8 * time.Second}
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort)))
		if err != nil {
			return []Check{{"warning", i18n.Note("the_email_server_cant_be_reached", "error", Explain(err)), "", "/system", i18n.Note("open_the_settings")}}
		}
		c.Close()
		return []Check{{Level: "ok", Title: i18n.Note("name_answers", "name", s.SMTPHost)}}
	}
	return together(machine, database, internet, stores, copies, keys, post)
}

// clockURL is a page that answers quickly and says what time it is.
var clockURL = cmp.Or(os.Getenv("CLOCK_URL"), "https://github.com/BranchScope/openregia/releases")

// tryStore writes a small file, reads it again and deletes it.
func (a *App) tryStore(l *model.StorageLocation) error {
	d, err := a.Store.For(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "checkup")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	text := Token(12)
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	name := path.Join("/", ".openregia-"+Token(6))
	if err := d.Put(name, f.Name()); err != nil {
		return err
	}
	defer func() { _ = d.Delete(name) }()
	r, err := d.Open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	if b, err := io.ReadAll(io.LimitReader(r, 100)); err != nil || string(b) != text {
		return errors.Join(err, i18n.Err("what_was_read_isnt_what_was_written"))
	}
	return nil
}
