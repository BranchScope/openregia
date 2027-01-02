package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/gate"
	"openregia/internal/i18n"
	"openregia/internal/ingest"
	"openregia/internal/model"
	"openregia/internal/rtc"
	"openregia/internal/video"
)

// FeedOf returns the key with which a DJ comes in from a video program. The first time it makes one, and again on request.
func (a *App) FeedOf(s *model.Streamer, renew bool) (*model.Feed, error) {
	var f model.Feed
	err := a.DB.Where("streamer_id = ?", s.ID).First(&f).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil && !renew && f.Key != "" {
		return &f, nil
	}
	f.StationID, f.StreamerID, f.Key = s.StationID, s.ID, Token(18)
	f.KeyHash = HashToken(f.Key)
	return &f, a.DB.Save(&f).Error
}

// OpenFeed lets a program in, if its key is good and nobody else is live. from is the address it comes from. The others
// know when it leaves by the function that is returned, and leave is how to send it away.
func (a *App) OpenFeed(station, key, how, from string, leave func()) (ingest.Feed, func(), error) {
	if a, err := netip.ParseAddrPort(from); err == nil {
		from = a.Addr().String()
	}
	from = NetOf(from)
	if !djLimiter.Allow(from, 12, time.Minute) {
		return nil, nil, i18n.Err("too_many_attempts_try_again")
	}
	st := a.StationByName(station)
	var f model.Feed
	if st == nil || key == "" || a.DB.Where("station_id = ? AND key_hash = ?", st.ID, HashToken(key)).First(&f).Error != nil {
		return nil, nil, i18n.Err("this_key_is_not_valid")
	}
	djLimiter.Reset(from)
	var s model.Streamer
	if a.DB.Preload("Schedule").First(&s, f.StreamerID).Error != nil {
		return nil, nil, i18n.Err("this_key_is_not_valid")
	}
	e := a.Engine(st.ID)
	switch {
	case !st.EnableStreamers:
		return nil, nil, i18n.Err("live_shows_are_turned_off")
	case !s.IsActive:
		return nil, nil, i18n.Err("this_dj_account_is_turned_off")
	}
	good := e.knocks.begins(s.ID)
	if e.comes(); !good() { // they gave this one up and tried again: it must not send away the one that came after
		return nil, nil, i18n.Err("name_is_already_live", "name", djName(&s))
	}
	switch l := e.Live(); {
	case !e.Running():
		return nil, nil, i18n.Err("the_station_is_off")
	case l != nil && l.StreamerID != s.ID:
		return nil, nil, i18n.Err("name_is_already_live", "name", l.Name)
	}
	if err := a.streamerAllowed(e, &s); err != nil {
		return nil, nil, err
	}
	e.LeaveLive(s.ID) // the connection dropped, and this one takes its place
	in := &incoming{e: e, s: &s, bare: f.Bare, how: how, leave: leave}
	in.sound, in.play = io.Pipe()
	e.logf("%s: %s connected", how, djName(&s))
	return in, in.end, nil
}

// incoming puts on air what a video program sends: the sound as the one of any DJ, the pictures as the camera of the host.
type incoming struct {
	e     *Engine
	s     *model.Streamer
	bare  bool
	how   string
	leave func()
	sound *io.PipeReader
	play  *io.PipeWriter

	mu    sync.Mutex
	head  []byte
	group []ingest.Piece // from the last complete picture
	size  int
	cam   *video.Camera
	to    *Seen // where its pictures go
	fresh bool  // a recording begins with the next complete picture
	live  bool
	over  bool
}

const mostGroup = 32 << 20 // bytes kept to begin again from the last complete picture

func (in *incoming) Head(b []byte, sound string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.head, in.fresh = b, true
	if in.live || sound == "" || in.over {
		return
	}
	in.live = true
	go func() {
		defer in.leave()
		err := in.e.GoLive(in.s, sound, in.how, "", in.sound, func() { in.sound.CloseWithError(io.EOF) }, nil)
		if err != nil {
			in.e.logf("Live show refused for %q: %v", in.s.Username, err)
		}
		in.sound.CloseWithError(io.EOF)
	}()
}

func (in *incoming) Sound(b []byte) {
	in.mu.Lock()
	live := in.live
	in.mu.Unlock()
	if live {
		_, _ = in.play.Write(b)
	}
}

func (in *incoming) Piece(p ingest.Piece) {
	in.mu.Lock()
	defer in.mu.Unlock()
	switch {
	case in.over || !in.live: // a video without sound cannot be a radio show
		return
	case p.Video && p.Key:
		in.group, in.size = append(in.group[:0:0], p), len(p.Data)
		if in.cam == nil {
			in.cam = in.e.NewCamera(in.again)
			in.to = in.e.See(in.cam, in.later)
			in.to.Show(video.Turn{On: true, Bare: in.bare})
			go in.e.Film(in.cam, nil)
		}
		if in.fresh {
			in.begin()
			return
		}
	case len(in.group) == 0:
		return
	default:
		if in.size += len(p.Data); in.size > mostGroup {
			in.group, in.size = nil, 0
		} else {
			in.group = append(in.group, p)
		}
	}
	if !in.fresh {
		in.to.Write(p.Data)
	}
}

// later begins a recording from the next complete picture: those of before have been thrown away.
func (in *incoming) later() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.group, in.size, in.fresh = nil, 0, true
}

// begin starts a recording from the last complete picture. With in.mu held.
func (in *incoming) begin() {
	in.fresh = false
	in.to.Start(float64(in.group[0].At) / 1000)
	in.to.Write(in.head)
	for _, p := range in.group {
		in.to.Write(p.Data)
	}
}

// again is for who begins to watch now: at once when a complete picture passed a moment ago, otherwise from the next one.
func (in *incoming) again() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if n := len(in.group); n > 0 && in.group[n-1].At-in.group[0].At < 4000 && !in.over {
		in.begin()
	} else {
		in.fresh = true
	}
}

func (in *incoming) end() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.over {
		return
	}
	in.over = true
	in.play.Close()
	in.group = nil
	if in.cam != nil {
		in.to.End()
	}
}

// ---------------------------------------------------------------- the ways in

func (a *App) door(how string) ingest.Door {
	return func(station, key string, c net.Conn) (ingest.Feed, func(), error) {
		f, over, err := a.OpenFeed(station, key, how, c.RemoteAddr().String(), func() { c.Close() })
		if err != nil {
			slog.Info("video program refused", "how", how, "station", station, "reason", err)
		}
		return f, over, err
	}
}

// ServeRTMP takes in one program.
func (a *App) ServeRTMP(c net.Conn) { _ = ingest.RTMP(c, a.door("RTMP")) }

// OpenDoor opens the UDP side of the port of the DJs, for SRT and for WebRTC. calls are the TCP connections of the browsers
// that cannot use UDP.
func (a *App) OpenDoor(addr string, calls net.Listener) error {
	var once sync.Once
	u, err := gate.Listen(addr, func() string {
		once.Do(func() {
			if _, err := ingest.SRT(a.Cfg.SRTAddr, a.door("SRT")); err != nil {
				slog.Warn("SRT not available", "err", err)
			}
		})
		return a.Cfg.SRTAddr
	})
	if err != nil {
		return err
	}
	a.RTC, err = rtc.New(u, calls, a.Cfg.PublicStream, a.Cfg.PublicIP)
	return err
}

// Here are the addresses at which a browser that opened this page can reach the server. stunServer tells the one it
// has from outside.
func (a *App) Here(ctx context.Context, host string) []string {
	return a.RTC.Where(ctx, host, a.StunServer())
}

// WHIP takes in a program that uses WebRTC, and gives it the answer.
func (a *App) WHIP(ctx context.Context, station, key, offer, host, from string, ended func()) (answer string, leave func(), err error) {
	if a.RTC == nil {
		return "", nil, i18n.Err("webrtc_is_not_available_on_this_server")
	}
	gone := make(chan struct{})
	var bye func()
	var mu sync.Mutex
	f, over, err := a.OpenFeed(station, key, "WHIP", from, func() {
		mu.Lock()
		defer mu.Unlock()
		if bye != nil {
			bye()
		}
	})
	if err != nil {
		return "", nil, err
	}
	answer, leave, err = a.RTC.Take(offer, a.Here(ctx, host), ingest.NewWebRTC(f, gone), func() { close(gone); over(); ended() })
	mu.Lock()
	bye = leave
	mu.Unlock()
	return answer, leave, err
}
