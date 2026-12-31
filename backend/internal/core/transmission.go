package core

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"openregia/internal/audio"
	"openregia/internal/level"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Transmission is everything that goes out of a station right now, measured and not just planned.
type Transmission struct {
	Running bool       `json:"running"`
	Since   *time.Time `json:"since"`
	Source  AirSource  `json:"source"`
	Station AirStation `json:"station"`
	Audio   []AirAudio `json:"audio"`
	HLS     AirHLS     `json:"hls"`
	Video   AirVideo   `json:"video"`
	Server  AirServer  `json:"server"`
}

// AirSource is where the sound comes from.
type AirSource struct {
	Kind     string        `json:"kind"` // track, jingle, live, relay, or nothing
	Title    string        `json:"title"`
	Artist   string        `json:"artist"`
	File     *audio.Format `json:"file"`
	Loudness *float64      `json:"loudness"`
	Peak     *float64      `json:"peak"`
	Gain     float64       `json:"gain"` // dB, applied to the file
	Live     *LiveView     `json:"live"`
}

// AirStation is what the station does to the sound.
type AirStation struct {
	Rate       int     `json:"rate"`
	Processing string  `json:"processing"`
	Level      bool    `json:"level"` // every track is brought to the same loudness
	Target     float64 `json:"target"`
	Crossfade  float64 `json:"crossfade"` // seconds, 0 without
	Custom     bool    `json:"custom"`    // code of one's own can change it too
}

type AirAudio struct {
	Kind      string `json:"kind"` // mount, hls, relay
	Name      string `json:"name"`
	Format    string `json:"format"`
	Bitrate   int    `json:"bitrate"` // kbps, planned
	Rate      int    `json:"rate"`
	Online    bool   `json:"online"`
	Asleep    bool   `json:"asleep"` // it is encoded when somebody listens, and nobody does
	Kbps      int    `json:"kbps"`   // measured
	Out       int    `json:"out"`    // kbps, to all the listeners together
	Listeners int    `json:"listeners"`
}

// AirHLS counts who listens to the automatic quality: they move from one to the other by themselves.
type AirHLS struct {
	Listeners int `json:"listeners"`
	Out       int `json:"out"` // kbps
}

type AirVideo struct {
	Device   bool         `json:"device"`   // the devices of whoever watches draw it
	Watchers int          `json:"watchers"` // there
	Outputs  []AirPicture `json:"outputs"`
	Late     int64        `json:"late"` // frames skipped because the processor could not keep up
}

type AirPicture struct {
	video.State
	Name    string `json:"name"` // of the live; empty for the public page and the calls
	Page    bool   `json:"page"`
	Calls   bool   `json:"calls"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	FPS     int    `json:"fps"`
	Picture int    `json:"picture"` // kbps, planned
	Sound   int    `json:"sound"`   // kbps, planned
	Kbps    int    `json:"kbps"`    // measured
	Peak    int    `json:"peak"`    // KB of the heaviest second in the last minute
	Times   int64  `json:"times"`   // connections opened
	By      string `json:"by"`      // the computer that makes it. Empty: the server
}

type AirServer struct {
	CPU    float64 `json:"cpu"`
	Cores  int     `json:"cores"`
	Memory uint64  `json:"memory"`
	Total  uint64  `json:"total"`
	In     float64 `json:"in"` // bytes a second
	Out    float64 `json:"out"`
}

// probed remembers the format of the file on air.
type probed struct {
	mu   sync.Mutex
	id   uint
	file *audio.Format
}

func (p *probed) of(a *App, m *model.Media) *audio.Format {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id != m.ID {
		p.id, p.file = m.ID, nil
		go func() {
			d, err := a.Driver(m.StorageID)
			if err != nil {
				return
			}
			f, err := d.Local(m.Path)
			if err != nil {
				return
			}
			if x, err := audio.ProbeFormat(f); err == nil {
				p.mu.Lock()
				if p.id == m.ID {
					p.file = x
				}
				p.mu.Unlock()
			}
		}()
	}
	return p.file
}

func (e *Engine) Transmission() Transmission {
	st, status := e.Station(), e.Status()
	b := st.Broadcast
	t := Transmission{Running: status.Running, Since: status.StartedAt, Audio: []AirAudio{}, Server: e.app.serverLoad(),
		Station: AirStation{Rate: 44100, Processing: cmp.Or(b.Processing, "none"), Level: b.LoudnessEnabled, Target: b.LoudnessTarget,
			Custom: b.CustomTop+b.CustomBeforeFade+b.CustomBeforeLive+b.CustomBeforeOutput+b.CustomBottom != ""}}
	if b.CrossfadeType != "none" {
		t.Station.Crossfade = b.CrossfadeSeconds
	}
	t.Source = e.airSource(b)

	hub := e.app.Hub
	_, per := hub.Count(st.ID)
	var mounts []model.Mount
	e.app.DB.Where("station_id = ?", st.ID).Order("is_default DESC, id").Find(&mounts)
	for _, m := range mounts {
		x := AirAudio{Kind: "mount", Name: cmp.Or(m.DisplayName, m.Name), Format: m.Format, Bitrate: m.Bitrate, Rate: 44100, Listeners: per[st.ShortName+"/"+m.Name].Total}
		if m.Format == "opus" {
			x.Rate = 48000
		}
		if h := hub.Mount(st.ShortName + "/" + m.Name); h != nil {
			f := h.Flow()
			x.Online, x.Asleep, x.Kbps, x.Out = f.Online, f.Asleep, f.In.Kbps, f.Out.Kbps
		}
		t.Audio = append(t.Audio, x)
	}
	if st.EnableHLS {
		var vs []model.HlsStream
		e.app.DB.Where("station_id = ?", st.ID).Order("bitrate").Find(&vs)
		t.HLS.Out = hub.HLSOut(st.ID).Kbps
		for _, v := range vs {
			x := AirAudio{Kind: "hls", Name: v.Name, Format: v.Format, Bitrate: v.Bitrate, Rate: 44100}
			if h := e.lazyHLS(); h != nil {
				x.Kbps, x.Asleep = h.Kbps(v.Name)
			} else {
				x.Kbps = hlsKbps(e.HLSDir(), v.Name)
			}
			x.Online = (x.Kbps > 0 || x.Asleep) && status.Running
			t.HLS.Listeners += per[v.Name].Total
			t.Audio = append(t.Audio, x)
		}
	}
	var relays []model.Relay
	e.app.DB.Where("station_id = ?", st.ID).Order("id").Find(&relays)
	for _, r := range relays {
		s := e.app.relays.get(r.ID)
		t.Audio = append(t.Audio, AirAudio{Kind: "relay", Name: relayName(r), Format: r.Format, Bitrate: r.Bitrate, Rate: 44100, Online: status.Running, Listeners: s.Total})
	}
	t.Video = e.airVideo(&st)
	return t
}

func (e *Engine) airSource(b model.BroadcastConfig) AirSource {
	s := AirSource{}
	now := e.OnAirNow()
	if l := e.Live(); l != nil {
		s.Kind, s.Live = "live", l.View()
		if now != nil {
			s.Title, s.Artist = now.Title, now.Artist
		}
		return s
	}
	if now == nil || !e.Running() {
		return s
	}
	s.Kind, s.Title, s.Artist = "track", now.Title, now.Artist
	if now.Jingle {
		s.Kind = "jingle"
	}
	var m model.Media
	if now.MediaID == nil {
		s.Kind = "relay"
	} else if e.app.DB.First(&m, *now.MediaID).Error == nil {
		s.File, s.Loudness, s.Peak = e.probed.of(e.app, &m), m.Loudness, m.TruePeak
		s.Gain, _ = gain(&m, b)
	}
	return s
}

func (e *Engine) airVideo(st *model.Station) AirVideo {
	v := AirVideo{Device: st.EnablePublicPage && st.Video.OnDevice(), Watchers: int(e.watchers.Load()), Outputs: []AirPicture{}}
	x := e.video.Load()
	if x == nil {
		return v
	}
	var lives []model.LiveVideo
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&lives)
	flows, by := x.Flows(), map[video.Quality]string{}
	for _, c := range x.Encoders() {
		by[c.Quality] = c.By
	}
	add := func(id string, p AirPicture) {
		f, ok := flows[id]
		if !ok {
			return
		}
		p.State, p.W, p.H, p.FPS = f.State, f.Quality.Size.W, f.Quality.Size.H, cmp.Or(f.Quality.Frames, video.FPS)
		p.Picture, p.Sound, p.Kbps, p.Peak, p.Times = f.Quality.Video, f.Quality.Audio, f.Sent.Kbps, f.Sent.Peak, f.Times
		p.By = by[f.Quality]
		v.Outputs = append(v.Outputs, p)
	}
	for _, l := range lives {
		add(strconv.Itoa(int(l.ID)), AirPicture{Name: l.Name})
	}
	add(pageVideo, AirPicture{Page: true})
	add(callsVideo, AirPicture{Calls: true})
	for _, c := range x.Encoders() {
		v.Late += c.Late
	}
	return v
}

var hlsPiece = regexp.MustCompile(`#EXTINF:([\d.]+)[^\n]*\n(?:#[^\n]*\n)*([^#\n]+)`)

// hlsKbps measures the pieces of an HLS quality that are on the disk.
func hlsKbps(dir, name string) int {
	b, err := os.ReadFile(filepath.Join(dir, name+".m3u8"))
	if err != nil {
		return 0
	}
	size, seconds := int64(0), 0.0
	for _, m := range hlsPiece.FindAllStringSubmatch(string(b), -1) {
		s, _ := strconv.ParseFloat(m[1], 64)
		if fi, err := os.Stat(filepath.Join(dir, filepath.Base(strings.TrimSpace(m[2])))); err == nil && s > 0 {
			size += fi.Size()
			seconds += s
		}
	}
	if seconds == 0 {
		return 0
	}
	return int(float64(size) * 8 / 1000 / seconds)
}

// Levels measures the sound as it leaves the station. ok is false while there is none.
func (e *Engine) Levels() (m *level.Meter, stop func(), ok bool) {
	src := e.master()
	if src == nil {
		return nil, nil, false
	}
	ch, stop := src.Tap()
	m = level.New()
	go func() {
		for b := range ch {
			m.Add(b)
		}
		m.Stop()
	}()
	return m, stop, true
}

// ---------------------------------------------------------------- the server

type serverLoad struct {
	mu     sync.Mutex
	at     time.Time
	busy   cpu.TimesStat
	rx, tx uint64
	last   AirServer
}

// serverLoad says how busy the server has been since the last time, at least a second ago.
func (a *App) serverLoad() AirServer {
	l := &a.load
	l.mu.Lock()
	defer l.mu.Unlock()
	dt := time.Since(l.at).Seconds()
	if dt < 0.9 {
		return l.last
	}
	fresh := dt > 30 // too long ago to say anything about now
	if n, err := cpu.Counts(true); err == nil {
		l.last.Cores = n
	}
	if ts, err := cpu.Times(false); err == nil && len(ts) > 0 {
		t := ts[0]
		if all := cpuTime(t) - cpuTime(l.busy); !fresh && all > 0 {
			l.last.CPU = 100 * (1 - (t.Idle+t.Iowait-l.busy.Idle-l.busy.Iowait)/all)
		}
		l.busy = t
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		l.last.Memory, l.last.Total = vm.Used, vm.Total
	}
	if io, err := psnet.IOCounters(false); err == nil && len(io) > 0 {
		if !fresh {
			l.last.In, l.last.Out = float64(io[0].BytesRecv-l.rx)/dt, float64(io[0].BytesSent-l.tx)/dt
		}
		l.rx, l.tx = io[0].BytesRecv, io[0].BytesSent
	}
	l.at = time.Now()
	return l.last
}

func cpuTime(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
}
