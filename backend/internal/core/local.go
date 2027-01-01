package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// An ad for each area. Everybody's recording goes on air as always, between two short silences; the ones of the areas are made
// ready once, with the character of the station and in every quality, and take its place for who listens from there: see
// internal/stream/local.go. The places come from the addresses of the listeners, on this server.

const (
	localLead  = 0.5  // seconds of silence before everybody's recording
	localPause = 0.4  // and after it
	localCross = 0.05 // how long it stays over what comes before and next
	localMost  = 180.
)

// localAd is an ad with its versions, ready to go on air.
type localAd struct {
	campaign *model.Campaign
	names    []string              // "": who hears no ads
	sounds   []map[string][][]byte // of each version, by kind of address and quality
	long     int64                 // samples of everybody's recording
	free     int                   // the version of who hears no ads. Below zero: there is none
	music    *model.Media          // what they hear
}

func soundKey(kind string, kbps int) string { return kind + "-" + strconv.Itoa(kbps) }

// SyncLocal writes down whether a station has ads that change with the place, or with who listens: its addresses are encoded here then.
func (a *App) SyncLocal(station uint) {
	a.DB.Exec(`UPDATE stations SET local_ads = EXISTS (SELECT 1 FROM campaigns WHERE station_id = stations.id AND is_enabled
		AND jsonb_typeof(versions) = 'array' AND jsonb_array_length(versions) > 0) OR EXISTS (SELECT 1 FROM support_plans WHERE station_id = stations.id AND is_enabled AND no_ads) WHERE id = ?`, station)
	e := a.Engine(station)
	e.Reload()
	go e.safely(e.readyLocal)
}

// readyLocal prepares the sounds of the ads before it is time.
func (e *Engine) readyLocal() {
	if !e.Current().LocalAds {
		return
	}
	var l []model.Campaign
	e.app.DB.Where("station_id = ? AND is_enabled", e.id).Find(&l)
	for _, c := range l {
		for i := range c.Spots {
			if len(c.Versions) > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				if _, _, _, err := e.localSounds(ctx, &c, i); err != nil {
					slog.Warn("the versions of an ad could not be prepared", "sponsor", c.ID, "err", err)
				}
				cancel()
			}
		}
	}
}

// lockLocal waits for its turn: each sound is made once. The music does not wait for the others.
func (e *Engine) lockLocal(ctx context.Context) error {
	for !e.localMu.TryLock() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

// localSounds prepares a recording of a sponsor: everybody's, as samples, and its versions.
func (e *Engine) localSounds(ctx context.Context, c *model.Campaign, spot int) (ad *localAd, all []byte, m *model.Media, err error) {
	if err = e.lockLocal(ctx); err != nil {
		return nil, nil, nil, err
	}
	defer e.localMu.Unlock()
	if all, m, err = e.trimmed(ctx, c.Spots[spot]); err != nil {
		return nil, nil, nil, err
	}
	ad = &localAd{campaign: c, long: int64(len(all) / 4), free: -1}
	qualities := e.localQualities()
	for _, v := range c.Versions {
		sounds := map[string][][]byte{}
		if len(v.Spots) > 0 {
			if sounds, err = e.versionSounds(ctx, v.Spots[spot%len(v.Spots)], ad.long, -1, qualities); err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", v.Name, err)
			}
		}
		ad.names, ad.sounds = append(ad.names, v.Name), append(ad.sounds, sounds)
	}
	return ad, all, m, nil
}

// localQuality is one in which a version is needed.
type localQuality struct {
	format string
	kbps   int
	own    *liq.Own // whose sound it has. nil: that of the station
}

func (e *Engine) localQualities() map[string]localQuality {
	out := map[string]localQuality{}
	st := e.Current()
	owns := map[string]*liq.Own{}
	for _, o := range liq.Owns(st, e.Mounts()) {
		owns[o.ID] = &o
	}
	for _, m := range e.Mounts() {
		if liq.OnDemand(st, &m) {
			own := owns[mountID(&m)]
			out[soundKey(e.lazy(st, m.Format, mountID(&m)).Kind(), m.Bitrate)] = localQuality{m.Format, m.Bitrate, own}
		}
	}
	if h := e.hls.Load(); h != nil {
		for _, q := range h.Qualities {
			out[soundKey(h.Lazy.Kind(), q.Kbps)] = localQuality{"aac", q.Kbps, owns[liq.OwnHLS]}
		}
	}
	return out
}

// spotFile finds a recording, and a name for what is made from it: another one when the file changes, or how it has to sound.
func (e *Engine) spotFile(id uint, own *liq.Own) (m *model.Media, file, key string, err error) {
	if m, err = first[model.Media](e.app, id); err != nil {
		return nil, "", "", err
	}
	d, err := e.app.Driver(m.StorageID)
	if err != nil {
		return nil, "", "", err
	}
	if file, err = fetch(d, m.Path, 20*time.Second); err != nil {
		return nil, "", "", err
	}
	b := e.Station().Broadcast
	in, out := cues(m, b)
	g, _ := gain(m, b)
	if own != nil {
		b = own.Of(b)
	}
	say := []any{1, m.StorageID, m.Path, m.Size, m.Mtime, in, out, g, b.Processing, b.StereoToolLibrary, b.StereoToolPreset}
	if b.Processing == "ear" {
		say = append(say, liq.EarCommand("", b.Ear, &b))
	}
	how, _ := json.Marshal(say)
	h := sha256.Sum256(how)
	return m, file, hex.EncodeToString(h[:12]), nil
}

func first[T any](a *App, id uint) (*T, error) { v := new(T); return v, a.DB.First(v, id).Error }

// trimmed returns the samples of a recording without the silence around it.
func (e *Engine) trimmed(ctx context.Context, id uint) ([]byte, *model.Media, error) {
	m, file, key, err := e.spotFile(id, nil)
	if err != nil {
		return nil, nil, err
	}
	hz := e.hz()
	kept := e.app.Path("ads", key+atRate(hz)+".pcm")
	if b, err := os.ReadFile(kept); err == nil && len(b) > 0 {
		now := time.Now()
		_ = os.Chtimes(kept, now, now)
		return b, m, nil
	}
	in, out := cues(m, e.Station().Broadcast)
	const cut = "silenceremove=start_periods=1:start_threshold=-50dB:detection=peak"
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", fmt.Sprintf("%.3f", in), "-t", fmt.Sprintf("%.3f", min(out-in, localMost)), "-i", file, "-vn", "-map", "0:a:0",
		"-af", "aresample="+hz.String()+","+cut+",areverse,"+cut+",areverse", "-f", "s16le", "-ar", hz.String(), "-ac", "2", "pipe:1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	b, err := cmd.Output()
	if err != nil {
		return nil, nil, err
	}
	if b = b[:len(b)/4*4]; len(b) < hz.Num()*4/2 {
		return nil, nil, errors.New("there is no sound in the recording")
	}
	return b, m, e.keepSound(kept, b)
}

// atRate keeps the sounds of a station apart from those made before its rate was changed.
func atRate(hz stream.Hz) string {
	if hz.Num() == 44100 {
		return ""
	}
	return "-" + hz.String()
}

func (e *Engine) keepSound(file string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// versionSounds are the frames of a version in every quality, as long as everybody's recording at most. from: the second of a track
// where it begins. Below zero it is a recording, whole and without the silence around it.
func (e *Engine) versionSounds(ctx context.Context, id uint, long int64, from float64, qualities map[string]localQuality) (map[string][][]byte, error) {
	out := map[string][][]byte{}
	played := map[string][]byte{} // with each sound
	hz := e.hz()
	for q, of := range qualities {
		m, src, key, err := e.spotFile(id, of.own)
		if err != nil {
			return nil, err
		}
		if from >= 0 {
			key += fmt.Sprintf("-%d", int(from*1000))
		}
		file := e.app.Path("ads", fmt.Sprintf("%s-%d-%s", key+atRate(hz), long, q))
		if b, err := os.ReadFile(file); err == nil {
			if l, err := stream.Split(b); err == nil {
				now := time.Now()
				_ = os.Chtimes(file, now, now)
				out[q] = l
				continue
			}
		}
		if played[key] == nil {
			var raw []byte
			if from >= 0 {
				raw, err = songPart(ctx, src, from, long, hz)
			} else {
				raw, _, err = e.trimmed(ctx, id)
			}
			if err != nil {
				return nil, err
			}
			if played[key], err = e.asOnAir(ctx, m, raw, long, of.own); err != nil {
				return nil, err
			}
		}
		l, err := stream.Prepare(ctx, of.format, of.kbps, hz, played[key])
		if err != nil {
			return nil, err
		}
		if err := e.keepSound(file, bytes.Join(l, nil)); err != nil {
			return nil, err
		}
		out[q] = l
	}
	return out, nil
}

// asOnAir plays a recording as the station would, or an address of its own.
func (e *Engine) asOnAir(ctx context.Context, m *model.Media, raw []byte, long int64, own *liq.Own) ([]byte, error) {
	hz := e.hz()
	if most := (int(long) + hz.Num()/20) * 4; len(raw) > most { // the end of what is too long fades in a moment
		raw = bytes.Clone(raw[:most])
		fade := hz.Num() / 20
		for i := range fade {
			at := most - (i+1)*4
			for c := at; c < at+4; c += 2 {
				binary.LittleEndian.PutUint16(raw[c:], uint16(int16(float64(int16(binary.LittleEndian.Uint16(raw[c:])))*float64(i)/float64(fade))))
			}
		}
	}
	dir, err := os.MkdirTemp(e.app.Path("tmp"), "ad")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	wav, script, file := filepath.Join(dir, "ad.wav"), filepath.Join(dir, "ad.liq"), filepath.Join(dir, "ad.pcm")
	around := hz.Num() * 3 / 10
	b := e.Station().Broadcast
	b.SampleRate = hz.Num()
	if err := writeWav(wav, hz, around, raw, around); err != nil {
		return nil, err
	}
	if own != nil {
		b = own.Of(b)
	}
	meta := [][2]string{{"openregia_qid", "1"}}
	if g, ok := gain(m, b); ok {
		meta = append(meta, [2]string{"liq_amplify", strconv.FormatFloat(g, 'f', 2, 64) + " dB"})
	}
	uri := liq.Annotate(meta, wav)
	// Twice: what sets the volume by itself has settled by the second time.
	if err := os.WriteFile(script, []byte(liq.Stock(b, []string{uri, uri}, file, 2*localMost+10)), 0o600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "liquidsoap", script)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if said, err := cmd.Output(); err != nil {
		return nil, fmt.Errorf("liquidsoap: %w: %s", err, complaint(said))
	}
	pcm, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	whole := (len(raw)/4 + 2*around) * 4
	if len(pcm) < whole*3/2 {
		return nil, errors.New("the recording did not play to its end")
	}
	from := min(whole, len(pcm)-whole+around*4)
	return bytes.Clone(pcm[from+(around-hz.Num()/10)*4:]), nil // a tenth of a second of silence stays before it
}

// writeWav writes some samples, with silence around them.
func writeWav(file string, hz stream.Hz, before int, pcm []byte, after int) error {
	size := uint32((before+after)*4 + len(pcm))
	h := stream.MasterHead(hz)
	binary.LittleEndian.PutUint32(h[4:], size+uint32(len(h))-8)
	binary.LittleEndian.PutUint32(h[len(h)-4:], size)
	return os.WriteFile(file, slices.Concat(h, make([]byte, before*4), pcm, make([]byte, after*4)), 0o600)
}

// localSpot prepares an ad that is about to be handed over. Nothing changes if it is the same everywhere, or if something goes wrong:
// then everybody hears the same.
func (e *Engine) localSpot(q *model.QueueItem, m *model.Media, file string) (*model.Media, string) {
	if q.CampaignID == nil || q.MediaID == nil || !e.Current().LocalAds {
		return m, file
	}
	c, err := first[model.Campaign](e.app, *q.CampaignID)
	free := e.supported()
	if err != nil || len(c.Versions) == 0 && !free {
		return m, file
	}
	i := slices.Index(c.Spots, *q.MediaID)
	if i < 0 {
		return m, file
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ad, pcm, _, err := e.localSounds(ctx, c, i)
	if err != nil {
		e.logf("The versions of %s for each area are not ready: everybody hears the same (%v)", c.Name, err)
		return m, file
	}
	if free {
		if err = e.lockLocal(ctx); err == nil {
			var sounds map[string][][]byte
			if ad.music, sounds, err = e.instead(ctx, ad.long); err == nil {
				ad.free, ad.names, ad.sounds = len(ad.sounds), append(ad.names, ""), append(ad.sounds, sounds)
			}
			e.localMu.Unlock()
		}
		if err != nil {
			e.logf("There is no music for who hears no ads: everybody hears %s (%v)", c.Name, err)
			if len(c.Versions) == 0 {
				return m, file
			}
		}
	}
	dir := e.app.Path("ads")
	if l, err := filepath.Glob(filepath.Join(dir, fmt.Sprintf("air-%d-*.wav", e.id))); err == nil {
		for _, old := range l {
			if fi, err := os.Stat(old); err == nil && time.Since(fi.ModTime()) > 3*time.Hour {
				_ = os.Remove(old)
			}
		}
	}
	air := filepath.Join(dir, fmt.Sprintf("air-%d-%d.wav", e.id, q.ID))
	hz := e.hz()
	before := int(hz.Of(localCross + localLead))
	if err := writeWav(air, hz, before, pcm, int(hz.Of(localPause))); err != nil {
		return m, file
	}
	x := *m
	x.Length = hz.Sec(int64(before+len(pcm)/4)) + localPause
	none, next := 0., x.Length-localCross
	x.CueIn, x.CueOut, x.AutoCueIn, x.AutoCueOut, x.FadeIn, x.FadeOut, x.StartNext = nil, nil, nil, nil, &none, &none, &next
	q.Duration = x.Length
	e.mu.Lock()
	e.local = map[uint]*localAd{q.ID: ad}
	e.mu.Unlock()
	return &x, air
}

// beginLocal is called when an item goes on air. With e.mu held.
func (e *Engine) beginLocal(qid uint) {
	ad := e.local[qid]
	if ad == nil {
		return
	}
	e.local = nil
	master := e.master()
	if master == nil {
		return
	}
	at := master.Until()
	sec := master.Hz().Of
	x := &stream.Local{Versions: len(ad.sounds), Long: ad.long, After: at - sec(0.2), Until: at + sec(localLead+0.5),
		Of: func(ear string) int {
			if _, ip, ok := strings.Cut(ear, " "); ok {
				if ad.free >= 0 {
					return ad.free
				}
				ear = ip
			}
			return ad.campaign.VersionFor(e.app.Geo.Lookup(ear).Spot())
		},
		Sound: func(v int, kind string, kbps int) [][]byte { return ad.sounds[v][soundKey(kind, kbps)] }}
	e.airing, e.airingID = x, qid
	e.app.Hub.SetLocal(e.id, x)
	time.AfterFunc(3*time.Second, func() { e.heardLocal(qid, ad, x) })
}

// heardLocal writes down how many heard each version.
func (e *Engine) heardLocal(qid uint, ad *localAd, x *stream.Local) {
	if !x.Began() {
		e.logf("%s: there was no silence before the ad, and everybody heard the same", ad.campaign.Name)
		return
	}
	n, free := map[string]int{}, 0
	for _, c := range e.app.Hub.Clients(e.id) {
		if c.Kind != "hls" {
			if m := e.app.Hub.Mount(c.Mount); m == nil || !m.Localized() {
				continue
			}
		}
		v := c.Hears(x)
		if v < 0 || len(ad.sounds[v]) == 0 {
			continue
		}
		if ad.names[v] != "" {
			n[ad.names[v]]++
		} else if v == ad.free {
			free++
		}
	}
	e.mu.Lock()
	id := uint(0)
	if e.now != nil && e.now.QID == qid {
		id = e.now.HistoryID
	}
	e.mu.Unlock()
	if id > 0 && len(n) > 0 {
		e.app.DB.Model(&model.SongHistory{ID: id}).Select("areas").Updates(&model.SongHistory{Areas: n})
	}
	if m := ad.music; free > 0 && m != nil {
		e.app.DB.Create(&model.InsteadPlay{StationID: e.id, StartedAt: time.Now().Add(-3 * time.Second), MediaID: m.ID, Title: m.Title, Artist: m.Artist, Album: m.Album, Seconds: e.hz().Sec(ad.long), Listeners: free})
	}
}

// endLocal brings everybody together when what is on air ends. With e.mu held.
func (e *Engine) endLocal() {
	if e.airing == nil {
		return
	}
	if m := e.master(); m != nil {
		e.airing.Stop(m.Until())
	}
	e.airing, e.airingID = nil, 0
}

// Spot is the place of an address.
func (g GeoInfo) Spot() model.Spot { return model.Spot{Country: g.Country, Lat: g.Lat, Lon: g.Lon} }

// tendLocal throws away the sounds that nobody has used for a month.
func (a *App) tendLocal() {
	l, _ := os.ReadDir(a.Path("ads"))
	for _, f := range l {
		if fi, err := f.Info(); err == nil && (time.Since(fi.ModTime()) > 30*24*time.Hour || strings.HasPrefix(f.Name(), "air-") && time.Since(fi.ModTime()) > 24*time.Hour) {
			_ = os.Remove(a.Path("ads", f.Name()))
		}
	}
}

// complaint is the part of what Liquidsoap printed that says what went wrong: its error, or else the last words.
func complaint(said []byte) string {
	if i := bytes.Index(said, []byte("Error ")); i >= 0 {
		said = said[i:min(len(said), i+400)]
	}
	return string(bytes.TrimSpace(said[max(0, len(said)-400):]))
}
