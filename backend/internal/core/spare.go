package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/carry"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The waiting music of a station is what people hear when this program is not there and nothing could be prepared: it fell, a DJ was
// live, or an update is taking too long. It is ready before, in the memory of the carrier, in the format of every address. It is made
// again only when something in it changes, and a copy stays on the disk: after an update nothing has to be encoded.

const (
	spareLook  = 10 * time.Minute // how often one looks whether it is still the right one
	spareSoon  = 20 * time.Second // after the station is on air, or after a change
	spareShare = 16 << 20         // for a station, at most
	spareMost  = 4 * time.Minute
	spareLeast = 20 * time.Second
	spareKind  = "1" // changes when the same settings give another sound
)

// waiting is what a spare sound is made from.
type waiting struct {
	Kind     string
	Station  string
	Name     string
	Tracks   []spareTrack // none: the music of OpenRegia
	Mounts   []spareMount
	Lives    bool
	Calls    bool
	Seconds  int
	Loudness float64
	Hz       stream.Hz `json:",omitempty"` // samples a second, when they are not 44100
}

type spareTrack struct {
	File    string
	Size    int64
	Changed int64
	In, Out float64
	Gain    float64
	Title   string
}

type spareMount struct {
	Name    string
	Format  string
	Bitrate int
}

// spares looks after the waiting music of every station.
type spares struct {
	mu   sync.Mutex
	soon chan struct{}
}

// RenewSpares looks again at the waiting music, a little later: something in a station changed.
func (a *App) RenewSpares() {
	a.spares.mu.Lock()
	defer a.spares.mu.Unlock()
	if a.spares.soon != nil {
		select {
		case a.spares.soon <- struct{}{}:
		default:
		}
	}
}

// keepSpares runs for as long as the program does.
func (a *App) keepSpares() {
	soon := make(chan struct{}, 1)
	a.spares.mu.Lock()
	a.spares.soon = soon
	a.spares.mu.Unlock()
	wait := spareSoon
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-soon: // and whatever else is changing in these moments
			wait = spareSoon
			continue
		case <-time.After(wait):
		}
		wait = spareLook
		a.tendSpares()
	}
}

func (a *App) tendSpares() {
	defer caught("spare")
	if a.doors.Load() == nil {
		return
	}
	have, err := carry.Stamps()
	if err != nil {
		return
	}
	if err := a.tendNotice(have[""]); err != nil {
		slog.Warn("the page for when OpenRegia is away could not be left", "err", err)
	}
	l := slices.DeleteFunc(a.Engines(), func(e *Engine) bool { return !e.Current().IsEnabled })
	room := min(spareShare, carry.SpareRoom/max(len(l), 1))
	for _, e := range l {
		name := e.Current().ShortName
		if err := e.tendSpare(have[name], room); err != nil {
			slog.Warn("the waiting music of a station could not be prepared", "station", e.id, "err", err)
		}
		delete(have, name)
		if a.ctx.Err() != nil {
			return
		}
	}
	for name := range have { // of a station that is not there any more
		if name != "" {
			_ = carry.StoreSpare(&carry.Spare{Station: name})
		}
	}
}

// CheckMeanwhile puts in order what a station wants people to hear meanwhile.
func CheckMeanwhile(m *model.Meanwhile) {
	if !slices.Contains([]string{"", "track", "playlist", "emergency", "off"}, m.Play) {
		m.Play = ""
	}
	if m.Play != "track" {
		m.MediaID = 0
	}
	if m.Play != "playlist" {
		m.PlaylistID = 0
	}
	m.Words = strings.TrimSpace(Clip(m.Words, 300))
}

func (e *Engine) spareFile() string { return e.app.Path("cache", "waiting-"+utoa(e.id)+".bin") }

// tendSpare makes the waiting music if the one the carrier has is another one.
func (e *Engine) tendSpare(have string, room int) error {
	st := e.Current()
	if st.Meanwhile.Play == "off" {
		if have != "" {
			os.Remove(e.spareFile())
			return carry.StoreSpare(&carry.Spare{Station: st.ShortName})
		}
		return nil
	}
	w := e.waiting(room)
	b, _ := json.Marshal(w)
	sum := sha256.Sum256(b)
	stamp := hex.EncodeToString(sum[:12])
	if stamp == have {
		return nil
	}
	if s := readSpare(e.spareFile(), stamp); s != nil {
		return carry.StoreSpare(s)
	}
	began := time.Now()
	s, err := e.makeSpare(audio.Behind(e.app.ctx), w)
	if err != nil {
		return err
	}
	s.Stamp = stamp
	var out bytes.Buffer
	if gob.NewEncoder(&out).Encode(s) == nil {
		tmp := e.spareFile() + ".new"
		if os.WriteFile(tmp, out.Bytes(), 0o600) == nil {
			_ = os.Rename(tmp, e.spareFile())
		}
	}
	if err := carry.StoreSpare(s); err != nil {
		return err
	}
	slog.Info("the waiting music of a station is ready", "station", e.id, "lasts", s.Long.Round(time.Second), "mb", s.Size()>>20, "took", time.Since(began).Round(time.Millisecond))
	return nil
}

func readSpare(file, stamp string) *carry.Spare {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	s := &carry.Spare{}
	if gob.NewDecoder(f).Decode(s) != nil || s.Stamp != stamp {
		return nil
	}
	return s
}

// waiting puts together what it should be.
func (e *Engine) waiting(room int) waiting {
	st := e.Current()
	w := waiting{Kind: spareKind, Station: st.ShortName, Name: st.Name, Lives: len(e.Lives()) > 0, Calls: len(e.Calls()) > 0, Loudness: -16}
	if st.Broadcast.LoudnessEnabled {
		w.Loudness = st.Broadcast.LoudnessTarget
	}
	kbps := 0
	for _, m := range e.Mounts() {
		if m.RelayURL == "" {
			w.Mounts = append(w.Mounts, spareMount{m.Name, m.Format, m.Bitrate})
			switch m.Format {
			case "flac":
				kbps += 1000
			default:
				kbps += model.Bitrate(m.Format, m.Bitrate)
			}
		}
	}
	if w.Lives {
		kbps += 2 * 128
	}
	if w.Calls {
		kbps += 128
	}
	w.Seconds = int(min(time.Duration(room/125/max(kbps, 1))*time.Second, spareMost).Seconds()) * 9 / 10 // what is around the sound takes some too
	if hz := e.hz(); hz == stream.HighRate {
		w.Hz = hz
	}
	w.Tracks = e.spareTracks(float64(w.Seconds))
	return w
}

// spareTracks are the ones chosen by the station, as long as they fill some seconds. What cannot be found now is left out.
func (e *Engine) spareTracks(seconds float64) (out []spareTrack) {
	st := e.Current()
	var ms []model.Media
	switch st.Meanwhile.Play {
	case "emergency":
		if fi, err := os.Stat(st.FallbackPath); err == nil {
			return []spareTrack{{File: st.FallbackPath, Size: fi.Size(), Changed: fi.ModTime().Unix(), Title: st.Name}}
		}
	case "track":
		e.app.DB.Where("id = ? AND storage_id = ?", st.Meanwhile.MediaID, st.MediaStorageID).Find(&ms)
	case "playlist":
		e.app.DB.Raw(`SELECT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id WHERE p.id = ? AND p.station_id = ? ORDER BY pm.position, pm.id LIMIT 100`, st.Meanwhile.PlaylistID, st.ID).Scan(&ms)
	}
	for i := range ms {
		m := &ms[i]
		d, err := e.app.Driver(m.StorageID)
		if err != nil {
			continue
		}
		file, err := fetch(d, m.Path, time.Minute)
		if err != nil {
			continue
		}
		fi, err := os.Stat(file)
		if err != nil {
			continue
		}
		t := spareTrack{File: file, Size: fi.Size(), Title: songText(m.Artist, m.Title)}
		t.In, t.Out = cues(m, st.Broadcast)
		if g, ok := gain(m, st.Broadcast); ok {
			t.Gain = g
		}
		out = append(out, t)
		if seconds -= t.Out - t.In; seconds <= 0 {
			break
		}
	}
	return
}

// sound is the music itself, and what is playing at each place of it.
func (w *waiting) sound(ctx context.Context) (pcm []byte, titles []awayTitle, err error) {
	rate := w.Hz.Num()
	most := w.Seconds * rate * 4
	for _, t := range w.Tracks {
		args := []string{"-v", "error"}
		if t.In > 0 {
			args = append(args, "-ss", strconv.FormatFloat(t.In, 'f', 3, 64))
		}
		long := float64(most-len(pcm)) / 4 / float64(rate)
		if t.Out > t.In {
			long = min(long, t.Out-t.In)
		}
		args = append(args, "-t", strconv.FormatFloat(long, 'f', 3, 64), "-i", t.File, "-vn", "-map", "0:a:0", "-af", fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false", t.Gain), "-f", "s16le", "-ar", w.Hz.String(), "-ac", "2", "pipe:1")
		b, err := audio.Command(ctx, "ffmpeg", args...).Output()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil || len(b) < rate*4 {
			continue
		}
		titles = append(titles, awayTitle{int64(len(pcm) / 4), t.Title})
		if pcm = append(pcm, b[:len(b)/4*4]...); len(pcm) >= most-rate*4 {
			break
		}
	}
	if len(pcm) == 0 { // the one of OpenRegia, which goes round by itself
		const phrase = 4 * 4 * 36750 * 4 // bytes
		pcm, titles = audio.Waiting(), []awayTitle{{0, w.Name}}
		louden(pcm, min(w.Loudness+16.2, 5)) // it is at -16.2, and its peaks at -6
		if len(pcm) > most {
			pcm = pcm[:max(most/phrase, 1)*phrase]
			fadeEnds(pcm, 0)
		}
		if w.Hz == stream.HighRate {
			cmd := audio.Command(ctx, "ffmpeg", "-v", "error", "-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0", "-f", "s16le", "-ar", w.Hz.String(), "-ac", "2", "pipe:1")
			cmd.Stdin = bytes.NewReader(pcm)
			pcm, err = cmd.Output()
			pcm = pcm[:len(pcm)/4*4]
		}
		return pcm, titles, err
	}
	fadeEnds(pcm, w.Hz)
	for once := pcm; len(pcm) < int(spareLeast.Seconds())*rate*4; { // a jingle goes round more than once
		pcm = append(pcm, once...)
	}
	return pcm, titles, nil
}

type awayTitle struct {
	pos   int64
	title string
}

// louden changes how loud some samples are, in decibels.
func louden(pcm []byte, db float64) {
	g := math.Pow(10, db/20)
	for i := 0; i+1 < len(pcm); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i:]))) * g
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(max(-32768, min(v, 32767)))))
	}
}

// fadeEnds lets the sound come and go, so that its end can be followed by its beginning.
func fadeEnds(pcm []byte, hz stream.Hz) {
	n := len(pcm) / 4
	in, out := min(hz.Num()/2, n/4), min(3*hz.Num(), n/4)
	scale := func(i int, g float64) {
		for k := i * 4; k < i*4+4; k += 2 {
			binary.LittleEndian.PutUint16(pcm[k:], uint16(int16(float64(int16(binary.LittleEndian.Uint16(pcm[k:])))*g)))
		}
	}
	for i := range in {
		scale(i, float64(i)/float64(in))
	}
	for i := range out {
		scale(n-1-i, float64(i)/float64(out))
	}
}

// makeSpare encodes it for every address.
func (e *Engine) makeSpare(ctx context.Context, w waiting) (*carry.Spare, error) {
	if w.Seconds < int(spareLeast.Seconds()) {
		return nil, errors.New("the addresses are too many for the memory it can take")
	}
	pcm, titles, err := w.sound(ctx)
	if err != nil {
		return nil, err
	}
	n := int64(len(pcm) / 4)
	title := func(pos int64) string {
		now := ""
		for _, t := range titles {
			if pos >= t.pos {
				now = t.title
			}
		}
		return now
	}
	st := e.Current()
	s := &carry.Spare{Station: w.Station, Long: w.Hz.Time(n), Reels: map[string]*carry.Reel{}}
	for _, m := range w.Mounts { // one after the other: nobody is in a hurry
		key := w.Station + "/" + m.Name
		kind := stream.LazyFormats[m.Format]
		if h := e.app.Hub.Mount(key); h != nil && kind == "" {
			kind = h.Kind()
		}
		r, err := spareReel(ctx, pcm, w.Hz, n, title, m, cmp.Or(kind, "application/ogg"), e.listenMeta(st, model.Mount{}))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.Warn("an address has no waiting music", "station", e.id, "mount", m.Name, "err", err)
			continue
		}
		s.Reels[key] = r
		s.Main = cmp.Or(s.Main, key)
	}
	if w.Lives {
		s.Lives = map[int][][]byte{}
		for _, rate := range []int{44100, 48000} {
			if s.Lives[rate], err = stream.Raw(ctx, rate, 128, w.Hz, pcm); err != nil {
				return nil, err
			}
		}
	}
	if w.Calls {
		if s.Calls, err = stream.OpusPackets(ctx, 128, w.Hz, pcm); err != nil {
			return nil, err
		}
		s.Calls = s.Calls[:min(len(s.Calls), int(n*50/int64(w.Hz.Num())))]
	}
	if len(s.Reels)+len(s.Lives)+len(s.Calls) == 0 {
		return nil, errors.New("no sound came out")
	}
	return s, nil
}

func spareReel(ctx context.Context, pcm []byte, hz stream.Hz, n int64, title func(int64) string, m spareMount, kind string, meta stream.Meta) (*carry.Reel, error) {
	r := &carry.Reel{Head: listenHead(meta, kind, m.Bitrate, false)}
	if stream.LazyFormats[m.Format] == "" {
		pages, err := stream.Pages(ctx, m.Format, m.Bitrate, hz, pcm, 0)
		if err != nil {
			return nil, err
		}
		r.Opens = map[int][]byte{0: pages[0].Data}
		for i, p := range pages[1:] {
			if i == 0 {
				p.Data = append(slices.Clone(pages[0].Data), p.Data...)
			}
			r.Pieces = append(r.Pieces, carry.Piece{At: p.Till, Data: p.Data})
		}
		return r, nil
	}
	r.Titled = listenHead(meta, kind, m.Bitrate, true)
	tape := stream.NewTape(slices.Clone(pcm), hz, 0, time.Unix(0, 0), title)
	frames, err := tape.Frames(ctx, m.Format, m.Bitrate, aheadEncoder, 0, n)
	if len(frames) == 0 {
		return nil, cmp.Or(err, errors.New("no sound came out"))
	}
	var p carry.Piece
	from := frames[0].Pos
	for i, f := range frames {
		p.Data, p.Title = append(p.Data, f.Data...), f.Title
		if f.Last-from >= hz.Of(.25) || i == len(frames)-1 || frames[i+1].Title != f.Title {
			p.At = hz.Time(f.Last)
			r.Pieces = append(r.Pieces, p)
			p, from = carry.Piece{}, f.Last
		}
	}
	return r, nil
}

// listenHead is how who listens to an address is answered.
func listenHead(meta stream.Meta, kind string, kbps int, titled bool) string {
	h := http.Header{}
	stream.ListenHead(h, meta, kind, kbps, titled)
	var b strings.Builder
	b.WriteString("HTTP/1.1 200 OK\r\n")
	_ = h.Write(&b)
	b.WriteString("Connection: close\r\n\r\n")
	return b.String()
}
