package core

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Live è una diretta in corso. Lo stato appartiene a OpenRegia, non a Liquidsoap: quando
// la connessione finisce il DJ risulta scollegato all'istante.
type Live struct {
	SessionID  uint
	StreamerID uint
	Name       string
	ArtAt      int64
	Client     string
	Started    time.Time
	Bytes      atomic.Int64
	Recording  bool

	mu    sync.Mutex
	title string
	close func()
}

type LiveView struct {
	SessionID  uint      `json:"session_id"`
	StreamerID uint      `json:"streamer_id"`
	Name       string    `json:"name"`
	Client     string    `json:"client"`
	Title      string    `json:"title"`
	Started    time.Time `json:"started_at"`
	Bytes      int64     `json:"bytes"`
	Kbps       int       `json:"kbps"`
	Recording  bool      `json:"recording"`
}

func (l *Live) View() *LiveView {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	v := &LiveView{l.SessionID, l.StreamerID, l.Name, l.Client, l.title, l.Started, l.Bytes.Load(), 0, l.Recording}
	if s := time.Since(l.Started).Seconds(); s > 1 {
		v.Kbps = int(float64(v.Bytes) * 8 / 1000 / s)
	}
	return v
}

func (e *Engine) Live() *Live  { e.lmu.Lock(); defer e.lmu.Unlock(); return e.live }
func (e *Engine) isLive() bool { return e.Live() != nil }

// KickLive scollega il DJ e, se richiesto, gli impedisce di rientrare per un po'.
func (e *Engine) KickLive(ban time.Duration) bool {
	l := e.Live()
	if l == nil {
		return false
	}
	if ban > 0 {
		e.app.DB.Model(&model.Streamer{}).Where("id = ?", l.StreamerID).Update("blocked_until", time.Now().Add(ban))
	}
	l.close()
	return true
}

// AuthStreamer verifica le credenziali di un DJ e spiega perché non può collegarsi.
func (a *App) AuthStreamer(stationID uint, user, pass string) (*model.Streamer, error) {
	user, pass = strings.TrimSpace(user), strings.TrimSpace(pass)
	// Molti programmi mandano sempre "source" come utente: allora la password è "utente:password".
	if u, p, ok := strings.Cut(pass, ":"); ok && (user == "" || user == "source") {
		user, pass = u, p
	}
	e := a.Engine(stationID)
	st := e.Station()
	if !st.EnableStreamers {
		return nil, errors.New("le dirette sono disattivate per questa stazione")
	}
	var s model.Streamer
	if err := a.DB.Preload("Schedule").Where("station_id = ? AND lower(username) = lower(?)", stationID, user).First(&s).Error; err != nil {
		HashPassword(pass) // stesso tempo di risposta anche se l'utente non esiste
		return nil, errors.New("nome utente o password errati")
	}
	if !CheckPassword(s.PasswordHash, pass) {
		return nil, errors.New("nome utente o password errati")
	}
	return &s, a.streamerAllowed(e, &s)
}

func (a *App) streamerAllowed(e *Engine, s *model.Streamer) error {
	if !s.IsActive {
		return errors.New("account DJ disattivato")
	}
	if s.BlockedUntil != nil && s.BlockedUntil.After(time.Now()) {
		return fmt.Errorf("account DJ bloccato fino alle %s", s.BlockedUntil.In(e.loc()).Format("15:04"))
	}
	if s.EnforceSchedule && !schedule.Active(s.Schedule, time.Now().In(e.loc())) {
		return errors.New("fuori dall'orario previsto in palinsesto")
	}
	return nil
}

func djName(s *model.Streamer) string {
	if s.DisplayName != "" {
		return s.DisplayName
	}
	return s.Username
}

func liveExt(ct string) string {
	switch {
	case strings.Contains(ct, "ogg"), strings.Contains(ct, "opus"):
		return "ogg"
	case strings.Contains(ct, "aac"):
		return "aac"
	case strings.Contains(ct, "flac"):
		return "flac"
	}
	return "mp3"
}

// GoLive inoltra l'audio del DJ a Liquidsoap e lo registra. Blocca fino alla fine.
// ready viene chiamata quando la diretta è stata accettata.
func (e *Engine) GoLive(s *model.Streamer, ctype, client string, r io.Reader, closeFn func(), ready func() error) error {
	if !e.Running() {
		return errors.New("la stazione è spenta")
	}
	if ctype == "" {
		ctype = "audio/mpeg"
	}
	st := e.Station()
	l := &Live{StreamerID: s.ID, Name: djName(s), ArtAt: s.ArtAt, Client: client, Started: time.Now(), Recording: st.Broadcast.RecordStreams}
	var once sync.Once
	stop := make(chan struct{})
	l.close = func() { once.Do(func() { close(stop); closeFn() }) }

	// Se il turno precedente sta finendo proprio adesso si attende qualche secondo.
	deadline := time.Now().Add(6 * time.Second)
	for {
		e.lmu.Lock()
		if e.live == nil {
			e.live = l
			e.lmu.Unlock()
			break
		}
		other := e.live.Name
		e.lmu.Unlock()
		if time.Now().After(deadline) {
			return fmt.Errorf("è già in diretta %s", other)
		}
		time.Sleep(150 * time.Millisecond)
	}
	release := func() { e.lmu.Lock(); e.live = nil; e.lmu.Unlock() }

	hb, err := e.dialHarbor(ctype, st.HarborPass)
	if err != nil {
		release()
		return err
	}
	defer hb.Close()

	sess := &model.LiveSession{StationID: e.id, StreamerID: s.ID, StartedAt: l.Started, Client: client}
	e.app.DB.Create(sess)
	l.SessionID = sess.ID
	var rec *os.File
	if l.Recording {
		if rec, err = os.CreateTemp(e.app.Path("tmp"), "rec-*."+liveExt(ctype)); err != nil {
			slog.Error("registrazione non avviata", "err", err)
			l.Recording = false
		}
	}
	e.logf("Diretta: %s si è collegato (%s)", l.Name, client)
	e.SetLiveTitle(l, "")
	go e.app.Fire(e.id, "live_connect", nil)
	if ready != nil {
		if err = ready(); err != nil {
			l.close()
		}
	}

	timeout := time.Duration(max(st.Broadcast.DJTimeout, 5)) * time.Second
	data := make(chan []byte, 64)
	go func() {
		defer close(data)
		for {
			b := make([]byte, 8192)
			n, err := r.Read(b)
			if n > 0 {
				select {
				case data <- b[:n]:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	reason := "si è scollegato"
	idle := time.NewTimer(timeout)
loop:
	for {
		select {
		case b, ok := <-data:
			if !ok {
				break loop
			}
			idle.Reset(timeout)
			l.Bytes.Add(int64(len(b)))
			if rec != nil {
				if _, err := rec.Write(b); err != nil {
					slog.Error("registrazione interrotta", "err", err)
					rec.Close()
					os.Remove(rec.Name())
					rec = nil
				}
			}
			_ = hb.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := hb.Write(b); err != nil {
				// Liquidsoap riavviato durante la diretta: si riaggancia senza buttare fuori il DJ.
				hb.Close()
				if hb, err = e.redialHarbor(ctype, st.HarborPass, stop); err != nil {
					reason = "è stato scollegato: la regia non risponde"
					break loop
				}
			}
		case <-idle.C:
			reason = fmt.Sprintf("non inviava audio da %s", timeout)
			break loop
		case <-stop:
			reason = "è stato scollegato"
			break loop
		}
	}
	idle.Stop()
	l.close()
	hb.Close()
	release()
	e.closeSong()
	now := time.Now()
	e.app.DB.Model(sess).Update("ended_at", now)
	e.logf("Diretta: %s %s", l.Name, reason)
	e.app.Bus.Publish(e.id, "live", nil, false)
	e.publish()
	go e.app.Fire(e.id, "live_disconnect", nil)
	if rec != nil {
		rec.Close()
		go e.saveRecording(sess, s, st, rec.Name(), liveExt(ctype))
	}
	return nil
}

func (e *Engine) saveRecording(sess *model.LiveSession, s *model.Streamer, st model.Station, tmp, ext string) {
	defer os.Remove(tmp)
	fi, err := os.Stat(tmp)
	if err != nil || fi.Size() < 16*1024 { // connessione di prova: non vale una registrazione
		return
	}
	d, err := e.app.Driver(st.RecordingsStorageID)
	if err == nil {
		p := path.Join(SafeName(s.Username), sess.StartedAt.In(e.loc()).Format("2006-01-02_15-04-05")+"."+ext)
		if err = d.Put(p, tmp); err == nil {
			err = e.app.DB.Model(sess).Updates(map[string]any{"recording_path": p, "recording_size": fi.Size()}).Error
		}
	}
	if err != nil {
		slog.Error("registrazione non salvata", "stazione", e.id, "err", err)
		e.logf("Registrazione non salvata: %v", err)
		return
	}
	e.app.Bus.Publish(e.id, "live", nil, false)
}

func (e *Engine) dialHarbor(ctype, pass string) (net.Conn, error) {
	var last error
	for range 25 { // il turno precedente può impiegare un attimo a liberare l'ingresso
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", e.harborPort()), 2*time.Second)
		if err != nil {
			last = errors.New("la regia non accetta dirette in questo momento")
			time.Sleep(200 * time.Millisecond)
			continue
		}
		_ = c.SetDeadline(time.Now().Add(6 * time.Second))
		fmt.Fprintf(c, "SOURCE /live HTTP/1.0\r\nHost: localhost\r\nAuthorization: Basic %s\r\nUser-Agent: OpenRegia\r\nContent-Type: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString([]byte("source:"+pass)), ctype)
		line, err := bufio.NewReader(c).ReadString('\n')
		if err == nil && strings.Contains(line, " 200") {
			_ = c.SetDeadline(time.Time{})
			return c, nil
		}
		c.Close()
		last = fmt.Errorf("la regia ha rifiutato la diretta (%s)", strings.TrimSpace(line))
		if strings.Contains(line, "415") || strings.Contains(strings.ToLower(line), "mime") {
			return nil, fmt.Errorf("formato audio non supportato: %s", ctype)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, last
}

func (e *Engine) redialHarbor(ctype, pass string, stop chan struct{}) (net.Conn, error) {
	for range 8 {
		select {
		case <-stop:
			return nil, errors.New("fermata")
		default:
		}
		if c, err := e.dialHarbor(ctype, pass); err == nil {
			return c, nil
		}
	}
	return nil, errors.New("la regia non è tornata disponibile")
}

// SetLiveTitle registra il brano annunciato dal DJ. Se il programma non manda titoli si
// mostra comunque chi è in onda, invece di lasciare il campo vuoto.
func (e *Engine) SetLiveTitle(l *Live, title string) {
	title = strings.TrimSpace(title)
	l.mu.Lock()
	if title != "" && title == l.title {
		l.mu.Unlock()
		return
	}
	l.title = title
	l.mu.Unlock()
	st := e.Station()
	o := &OnAir{Live: true, StreamerID: &l.StreamerID}
	if title == "" {
		o.Title, o.Artist = st.Broadcast.LiveMessage, l.Name
	} else if a, t, ok := strings.Cut(title, " - "); ok {
		o.Artist, o.Title = strings.TrimSpace(a), strings.TrimSpace(t)
	} else {
		o.Title = title
	}
	o.SongID = SongID(o.Artist, o.Title)
	e.mu.Lock()
	if e.now != nil && !e.now.Live {
		e.held = e.now.QID
	}
	e.startSong(o)
	e.mu.Unlock()
	go func() {
		// L'ingresso di Liquidsoap diventa attivo dopo il buffer iniziale: il titolo si manda appena c'è.
		for range 40 {
			if s, err := e.command("openregia.status"); err == nil && strings.Contains(s, `"live": true`) || strings.Contains(s, `"live":true`) {
				break
			}
			time.Sleep(400 * time.Millisecond)
		}
		_, _ = e.command("openregia.live_meta " + songText(o.Artist, o.Title))
	}()
	e.app.Bus.Publish(e.id, "live", nil, false)
	e.announceSong()
}

// GoLiveBrowser riceve l'audio del microfono dal browser (WebM/Opus, Ogg o MP4) e lo converte.
func (e *Engine) GoLiveBrowser(ctx context.Context, s *model.Streamer, r io.Reader, closeFn func(), ready func() error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-fflags", "+nobuffer", "-probesize", "4096", "-analyzeduration", "0",
		"-i", "pipe:0", "-vn", "-ac", "2", "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "192k", "-flush_packets", "1", "-f", "mp3", "pipe:1")
	cmd.Stdin = r
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	return e.GoLive(s, "audio/mpeg", "Studio nel browser", out, func() { closeFn(); cancel() }, ready)
}
