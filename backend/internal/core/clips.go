package core

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Short videos cut from the recordings of the shows. The words are written by whisper.cpp here on the server: nothing
// of what is said on air goes to anybody else.

// Hearing is a file that recognizes speech. It is downloaded the first time that somebody asks for clips.
type Hearing struct {
	File string `json:"-"`
	Size int64  `json:"size"`
	Sum  string `json:"-"`
}

var (
	hearings = map[bool]Hearing{ // precise or fast
		true:  {"ggml-small-q5_1.bin", 190085487, "ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb"},
		false: {"ggml-base-q5_1.bin", 59707625, "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898"},
	}
	speechURL = cmp.Or(os.Getenv("SPEECH_URL"), "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/")
	whisperAt = cmp.Or(os.Getenv("WHISPER"), "/opt/whisper/whisper-cli")
)

// Phrase is a sentence of a recording, with the times of its words.
type Phrase struct {
	From  float64      `json:"from"`
	To    float64      `json:"to"`
	Text  string       `json:"text"`
	Music bool         `json:"music"` // it is sung, or there is music under it
	Words []video.Word `json:"words"`
}

// Transcript is what was said in a recording.
type Transcript struct {
	Language string   `json:"language"`
	Length   float64  `json:"length"`
	Phrases  []Phrase `json:"phrases"`
	Best     []Moment `json:"best"`
}

// Moment is a piece that could make a good clip: from and to are indexes of phrases, both included.
type Moment struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Listening tells how the transcription of a recording is going.
type Listening struct {
	Status   string  `json:"status"` // none, waiting, downloading, listening, paused, ready, error
	Progress float64 `json:"progress"`
	Error    string  `json:"error"`
	wanted   bool    // somebody is waiting for it
}

type clips struct {
	mu    sync.Mutex
	now   map[string]*Listening // what is being listened to: see recordingKey
	edits map[uint]*Listening   // and the recordings being edited
	turn  sync.Mutex            // one thing at a time, or the music would suffer
	asked atomic.Int32          // people who wait for the turn
}

// mine waits for the turn, for something that a person asked for: what the server does by itself steps aside. It returns how to give
// the turn back.
func (c *clips) mine() func() {
	c.asked.Add(1)
	c.turn.Lock()
	c.asked.Add(-1)
	return c.turn.Unlock
}

// Hears says whether this installation can recognize speech, and what each way of doing it has to download first.
func (a *App) Hears() (able bool, fast, precise int64) {
	_, err := os.Stat(whisperAt)
	need := func(p bool) int64 {
		h := hearings[p]
		if fi, err := os.Stat(a.Path("speech", h.File)); err == nil && fi.Size() == h.Size {
			return 0
		}
		return h.Size
	}
	return err == nil, need(false), need(true)
}

// Precise tells which way suits this server.
func Precise() bool { return runtime.NumCPU() >= 6 }

// wanted tells whether somebody has asked for words that the server was writing by itself.
func (c *clips) wanted(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	x := c.now[key]
	return x != nil && x.wanted
}

// The words of a recording have its number for a name, those of an episode with a sound of its own have an "e" in front.
func recordingKey(id uint) string { return utoa(id) }
func episodeKey(id uint) string   { return "e" + utoa(id) }

func (a *App) transcriptPath(key string) string { return a.Path("transcripts", key+".json") }

func (a *App) TranscriptOf(rec uint) (*Transcript, Listening) { return a.transcript(recordingKey(rec)) }

func (a *App) transcript(key string) (*Transcript, Listening) {
	a.clips.mu.Lock()
	l := a.clips.now[key]
	var now Listening
	if l != nil {
		now = *l
	}
	a.clips.mu.Unlock()
	if l != nil {
		return nil, now
	}
	b, err := os.ReadFile(a.transcriptPath(key))
	var t Transcript
	if err != nil || json.Unmarshal(b, &t) != nil {
		return nil, Listening{Status: "none"}
	}
	return &t, Listening{Status: "ready", Progress: 1}
}

// ListenTo starts to write down what is said in a recording. It goes on by itself: ask TranscriptOf how it is going.
func (a *App) ListenTo(l *model.LiveSession, precise bool) error {
	if l.RecordingPath == "" {
		return i18n.Err("this_show_was_not_recorded")
	}
	rec := *l
	return a.askWords(recordingKey(l.ID), precise, func() (string, func(), error) { return a.recording(&rec) })
}

// askWords is for who asks for the words of one thing. file gives its sound.
func (a *App) askWords(key string, precise bool, file func() (string, func(), error)) error {
	if able, _, _ := a.Hears(); !able {
		return i18n.Err("this_installation_cannot_recognize_speech")
	}
	set, end := a.hearing(key)
	if set == nil {
		return nil
	}
	go func() {
		defer caught("clips")
		defer a.clips.mine()()
		end(a.listen(a.ctx, key, precise, file, set, nil))
	}()
	return nil
}

// hearing says that somebody is writing down these words: set tells how it is going, end how it went. Nothing when somebody is
// already at it.
func (a *App) hearing(key string) (set func(string, float64), end func(error)) {
	a.clips.mu.Lock()
	defer a.clips.mu.Unlock()
	if x := a.clips.now[key]; x != nil && x.Status != "error" {
		x.wanted = true
		return nil, nil
	}
	if a.clips.now == nil {
		a.clips.now = map[string]*Listening{}
	}
	x := &Listening{Status: "waiting"}
	a.clips.now[key] = x
	set = func(status string, p float64) {
		a.clips.mu.Lock()
		if x.Status = status; p >= 0 {
			x.Progress = p
		}
		a.clips.mu.Unlock()
	}
	return set, func(err error) {
		a.clips.mu.Lock()
		defer a.clips.mu.Unlock()
		if err == nil || errors.Is(err, context.Canceled) {
			delete(a.clips.now, key)
			return
		}
		slog.Warn("words not written down", "of", key, "error", err)
		x.Status, x.Error = "error", i18n.Pack(err)
	}
}

// recording copies a recording to this server, when it is somewhere else.
func (a *App) recording(l *model.LiveSession) (file string, done func(), err error) {
	return a.near(l, l.Sound())
}

// near gives a file of a show on this disk.
func (a *App) near(l *model.LiveSession, name string) (file string, done func(), err error) {
	return a.nearFile(a.Engine(l.StationID).Station().RecordingsStorageID, name)
}

func (a *App) nearFile(storage uint, name string) (file string, done func(), err error) {
	d, err := a.Driver(storage)
	if err != nil {
		return "", nil, err
	}
	if p, err := d.Local(name); err == nil && p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, func() {}, nil
		}
	}
	in, err := d.Open(name)
	if err != nil {
		return "", nil, i18n.Err("the_recording_is_no_longer_there")
	}
	defer in.Close()
	tmp, err := os.CreateTemp(a.Path("tmp"), "recording-*"+path.Ext(name))
	if err != nil {
		return "", nil, err
	}
	_, err = io.Copy(tmp, in)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", nil, err
	}
	return tmp.Name(), func() { _ = os.Remove(tmp.Name()) }, nil
}

// listen writes down the words of one thing. The caller holds the turn.
func (a *App) listen(ctx context.Context, key string, precise bool, file func() (string, func(), error), set func(string, float64), free func() bool) error {
	src, done, err := file()
	if err != nil {
		return err
	}
	defer done()
	t, err := a.words(ctx, src, nil, precise, set, free)
	if err != nil {
		return err
	}
	return a.keepWords(key, t)
}

func (a *App) keepWords(key string, t *Transcript) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.Path("transcripts"), 0o755); err != nil {
		return err
	}
	tmp := a.Path("transcripts", "."+key+".part") // a search may be reading the old ones
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.transcriptPath(key))
}

// words writes down what is said in a file. The caller holds the turn. When it can wait, free tells whether the server has nothing
// better to do: the rest of the time it stands still. part is what ffmpeg needs to take only a piece of it.
func (a *App) words(ctx context.Context, src string, part []string, precise bool, set func(string, float64), free func() bool) (*Transcript, error) {
	h, err := a.hearingFile(ctx, precise, func(p float64) { set("downloading", p) })
	if err != nil {
		return nil, err
	}
	set("listening", 0)
	dir, err := os.MkdirTemp(a.Path("tmp"), "listen-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "a.wav")
	if b, err := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "19", "ffmpeg", "-y", "-v", "error"}, part, audio.In(src), []string{"-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav})...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, short(string(b), 300))
	}
	done, err := a.heavy(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", whisperAt, "-m", h, "-f", wav, "-l", "auto", "-t", strconv.Itoa(max(1, min(8, runtime.NumCPU()/2))), "-ojf", "-of", filepath.Join(dir, "a"), "-np", "-pp", "-sns")
	out, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if free != nil {
		over := make(chan struct{})
		defer close(over)
		go standStill(cmd.Process, free, func() { set("paused", -1) }, over)
	}
	said := ""
	for in := bufio.NewScanner(out); in.Scan(); {
		if m := percent.FindStringSubmatch(in.Text()); m != nil {
			n, _ := strconv.Atoi(m[1])
			set("listening", float64(n)/100)
		} else {
			said = in.Text()
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %s", err, short(said, 300))
	}
	f, err := os.Open(filepath.Join(dir, "a.json"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	t, err := readWhisper(f)
	if err != nil {
		return nil, err
	}
	if err := markMusic(wav, t); err != nil {
		return nil, err
	}
	t.Best = bestMoments(t.Phrases)
	return t, nil
}

var percent = regexp.MustCompile(`progress =\s*(\d+)%`)

// standStill stops a program while the server has something better to do.
func standStill(p *os.Process, free func() bool, still func(), over chan struct{}) {
	look := time.NewTicker(5 * time.Second)
	defer look.Stop()
	for stopped := false; ; {
		select {
		case <-over:
			return
		case <-look.C:
		}
		if now := !free(); now != stopped {
			if stopped = now; stopped {
				still()
				_ = p.Signal(syscall.SIGSTOP)
			} else {
				_ = p.Signal(syscall.SIGCONT)
			}
		}
	}
}

var errNoEars = i18n.Err("the_download_did_not_work")

// hearingFile downloads the file that recognizes speech, the first time.
func (a *App) hearingFile(ctx context.Context, precise bool, progress func(float64)) (string, error) {
	h := hearings[precise]
	p := a.Path("speech", h.File)
	if fi, err := os.Stat(p); err == nil && fi.Size() == h.Size {
		return p, nil
	}
	progress(0)
	if err := download(ctx, speechURL+h.File, p, sha256.New(), h.Sum, h.Size, func(got int64) { progress(float64(got) / float64(h.Size)) }); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		slog.Warn("the file that recognizes speech did not arrive", "error", err)
		return "", errNoEars
	}
	return p, nil
}

// readWhisper takes the words from the JSON of whisper.cpp and puts them back together in sentences.
func readWhisper(r io.Reader) (*Transcript, error) {
	var in struct {
		Result struct {
			Language string `json:"language"`
		} `json:"result"`
		Rows []struct {
			Offsets struct{ From, To int64 } `json:"offsets"`
			Tokens  []struct {
				Text    string                   `json:"text"`
				Offsets struct{ From, To int64 } `json:"offsets"`
			} `json:"tokens"`
		} `json:"transcription"`
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(hide(b), &in); err != nil {
		return nil, err
	}
	t := &Transcript{Language: in.Result.Language, Phrases: []Phrase{}}
	var now Phrase
	end := func() {
		if len(now.Words) == 0 {
			return
		}
		for i := range now.Words {
			now.Words[i].Text = strings.ToValidUTF8(unhide(now.Words[i].Text), "")
		}
		var all []string
		for _, w := range now.Words {
			all = append(all, w.Text)
		}
		now.From, now.To, now.Text = now.Words[0].From, now.Words[len(now.Words)-1].To, strings.Join(all, " ")
		t.Phrases = append(t.Phrases, now)
		now = Phrase{}
	}
	for _, row := range in.Rows {
		t.Length = max(t.Length, float64(row.Offsets.To)/1000)
		fresh := true
		for _, k := range row.Tokens {
			if strings.HasPrefix(k.Text, "[_") || k.Text == "" {
				continue
			}
			from, to := float64(k.Offsets.From)/1000, float64(k.Offsets.To)/1000
			text := strings.TrimSpace(k.Text)
			joined := !fresh && !strings.HasPrefix(k.Text, " ") && len(now.Words) > 0 && !cjk(k.Text)
			fresh = false
			if text == "" {
				continue
			}
			if joined {
				w := &now.Words[len(now.Words)-1]
				w.Text, w.To = w.Text+text, max(w.To, to)
			} else {
				if n := len(now.Words); n > 0 && (ends(now.Words[n-1].Text) || from-now.Words[n-1].To > 1.6 || now.Words[n-1].To-now.Words[0].From > 14) {
					end()
				}
				now.Words = append(now.Words, video.Word{From: from, To: max(to, from+0.05), Text: text})
			}
		}
	}
	end()
	t.Phrases = slices.DeleteFunc(t.Phrases, func(p Phrase) bool { // "[Music]", "(applause)", "♪"
		return noise.MatchString(p.Text)
	})
	tighten(t)
	return t, nil
}

// tighten corrects the sentences next to a song or a long silence: the recognizer stretches them over it, and whoever takes
// the song out would leave a piece of it.
func tighten(t *Transcript) {
	const gap = 2
	need := func(w video.Word) float64 { // to say it, slowly
		n := float64(utf8.RuneCountInString(w.Text))
		if cjk(w.Text) {
			return 0.3 + 0.3*n
		}
		return 0.3 + 0.09*n
	}
	for i := range t.Phrases {
		p := &t.Phrases[i]
		before := i == 0 && p.From > gap || i > 0 && p.From-t.Phrases[i-1].To > gap
		after := i+1 < len(t.Phrases) && t.Phrases[i+1].From-p.To > gap || i+1 == len(t.Phrases) && t.Length-p.To > gap
		if before == after {
			continue
		}
		w := p.Words
		if before { // its end is right: from there backwards, until a word lasts what it should
			to := p.To
			for j := len(w) - 1; j >= 0; j-- {
				w[j].To = to
				w[j].From = max(w[j].From, to-need(w[j]))
				to = w[j].From
				if j > 0 && w[j-1].To < to-0.01 && w[j-1].To-w[j-1].From > 0.1 {
					to = w[j-1].To
				}
			}
			p.From = w[0].From
			continue
		}
		from := p.From
		for j := range w {
			w[j].From = max(from, min(w[j].From, w[j].To))
			w[j].To = min(w[j].To, w[j].From+need(w[j]))
			from = w[j].To
		}
		p.To = w[len(w)-1].To
	}
}

// A letter can be split between two tokens, and JSON does not carry half letters: those bytes travel as other signs, and
// are put back once the words are whole.
const hidden = 0xE000

func hide(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	out := make([]byte, 0, len(b)+64)
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			out = utf8.AppendRune(out, hidden+rune(b[0]))
		} else {
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	return out
}

func unhide(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= hidden && r < hidden+256 }) {
		return s
	}
	var b []byte
	for _, r := range s {
		if r >= hidden && r < hidden+256 {
			b = append(b, byte(r-hidden))
		} else {
			b = utf8.AppendRune(b, r)
		}
	}
	return string(b)
}

var noise = regexp.MustCompile(`^\s*([\[(*♪].*[\])*♪]|[\p{P}\p{S}\s]*)\s*$`)

func ends(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(s, `"'»”)`))
	return strings.ContainsRune(".?!…。？！", r)
}

func cjk(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x3040 && r <= 0x30ff || r >= 0x4e00 && r <= 0x9fff })
}

// markMusic tells the talking from the music. Who talks stops all the time, between a word and the next: music does not.
func markMusic(wav string, t *Transcript) error {
	f, err := os.Open(wav)
	if err != nil {
		return err
	}
	defer f.Close()
	const rate, step = 16000, 320 // 20 ms
	read := func(from, to float64) []float64 {
		n := int((to - from) * rate / step)
		if n < 25 {
			return nil
		}
		buf := make([]byte, n*step*2)
		m, _ := f.ReadAt(buf, 44+int64(from*rate)*2)
		out := make([]float64, 0, n)
		for i := 0; i+step*2 <= m; i += step * 2 {
			e := 0.
			for j := i; j < i+step*2; j += 2 {
				v := float64(int16(uint16(buf[j])|uint16(buf[j+1])<<8)) / 32768
				e += v * v
			}
			out = append(out, math.Sqrt(e/step))
		}
		return out
	}
	for i := range t.Phrases {
		p := &t.Phrases[i]
		from, to := p.From, p.To
		if to-from < 4 { // too short to tell: some of what is around it helps
			from, to = max(0, from-1.5), to+1.5
		}
		p.Music = !talking(read(from, to))
	}
	// One sentence alone, different from those around it, is a mistake.
	for i := 1; i+1 < len(t.Phrases); i++ {
		if a, b := t.Phrases[i-1].Music, t.Phrases[i+1].Music; a == b && t.Phrases[i].Music != a {
			t.Phrases[i].Music = a
		}
	}
	return nil
}

// talking looks at how often the sound almost stops.
func talking(loud []float64) bool {
	if len(loud) < 25 {
		return true
	}
	quiet, all := 0, 0
	for i := 0; i+25 <= len(loud); i += 25 { // half a second at a time
		part := loud[i:min(i+50, len(loud))]
		mean := 0.
		for _, v := range part {
			mean += v
		}
		mean /= float64(len(part))
		for _, v := range part {
			if v < mean*0.35 {
				quiet++
			}
		}
		all += len(part)
	}
	return float64(quiet)/float64(all) > 0.12
}

// bestMoments looks for pieces that stand on their own: somebody talks without long stops, from the beginning of a
// sentence to the end of another, for half a minute or so.
func bestMoments(p []Phrase) []Moment {
	type found struct {
		Moment
		score, from, to float64
	}
	var all []found
	for i := range p {
		if p[i].Music || len(p[i].Words) < 3 {
			continue
		}
		words, asks := 0, 0
		for j := i; j < len(p); j++ {
			if p[j].Music || j > i && p[j].From-p[j-1].To > 2.2 {
				break
			}
			long := p[j].To - p[i].From
			if long > 62 {
				break
			}
			words += len(p[j].Words)
			if strings.HasSuffix(p[j].Text, "?") || strings.HasSuffix(p[j].Text, "!") {
				asks++
			}
			if long < 14 || !ends(p[j].Text) {
				continue
			}
			s := 2 - math.Abs(math.Log(float64(words)/long/2.6))*1.6 - math.Abs(math.Log(long/30))*0.9 + math.Min(float64(asks), 3)*0.25
			if i == 0 || ends(p[i-1].Text) {
				s += 0.4
			}
			if i > 0 {
				s += math.Min(p[i].From-p[i-1].To, 1.5) * 0.4 // it begins after a breath
			}
			if j+1 < len(p) {
				s += math.Min(p[j+1].From-p[j].To, 1.5) * 0.5 // and ends on one
			}
			if strings.HasSuffix(p[i].Text, "?") {
				s += 0.4 // a question makes people stay
			}
			all = append(all, found{Moment{i, j}, s, p[i].From, p[j].To})
		}
	}
	slices.SortStableFunc(all, func(a, b found) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	var out []found
	for _, x := range all {
		if len(out) == 6 {
			break
		}
		if !slices.ContainsFunc(out, func(y found) bool { return x.from < y.to+5 && y.from < x.to+5 }) {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b found) int { return a.Moment.From - b.Moment.From })
	list := []Moment{}
	for _, x := range out {
		list = append(list, x.Moment)
	}
	return list
}

// ------------------------------------------------ the videos

func (a *App) ClipPath(id uint) string { return a.Path("clips", utoa(id)+".mp4") }

// MakeClip draws the video of a piece of a recording. Words are in seconds of the recording.
func (a *App) MakeClip(c *model.Clip) {
	go func() {
		defer caught("clips")
		defer a.clips.mine()()
		set := func(v map[string]any) {
			a.DB.Model(&model.Clip{}).Where("id = ?", c.ID).Updates(v)
			a.Bus.Publish(c.StationID, "clips", c.ID, false)
		}
		set(map[string]any{"status": "working"})
		if err := a.drawClip(c, func(p float64) { set(map[string]any{"progress": p}) }); err != nil {
			slog.Warn("clip not made", "clip", c.ID, "error", err)
			set(map[string]any{"status": "error", "error": i18n.Pack(err)})
			return
		}
		fi, err := os.Stat(a.ClipPath(c.ID))
		if err != nil {
			return
		}
		set(map[string]any{"status": "ready", "progress": 1, "size": fi.Size(), "error": ""})
	}()
}

func (a *App) drawClip(c *model.Clip, progress func(float64)) error {
	var l model.LiveSession
	if a.DB.First(&l, c.SessionID).Error != nil {
		return i18n.Err("the_recording_is_no_longer_there")
	}
	t, _ := a.TranscriptOf(l.ID)
	if t == nil {
		return i18n.Err("the_recording_is_no_longer_there")
	}
	src, done, err := a.recording(&l)
	if err != nil {
		return err
	}
	defer done()
	look, _, _ := a.Engine(c.StationID).VideoScene()
	v := video.Short{Look: look, Audio: src, From: max(0, c.From-0.15), Size: video.Size{W: 1080, H: 1920}}
	v.Long = min(c.To+0.35, t.Length+0.5) - v.From
	if c.Shape == "wide" {
		v.Size = video.Size{W: 1920, H: 1080}
	}
	for _, p := range t.Phrases {
		for _, w := range p.Words {
			if w.From >= c.From-0.05 && w.To <= c.To+0.3 {
				w.From, w.To = w.From-v.From, w.To-v.From
				v.Words = append(v.Words, w)
			}
		}
	}
	var sh model.Show
	if a.DB.Where("station_id = ? AND streamers @> ?::jsonb", c.StationID, fmt.Sprintf("[%d]", l.StreamerID)).Order("id").First(&sh).Error == nil {
		v.Show = sh.Name
		v.Cover = openImage(a.ShowArt(sh.ID))
	}
	if err := os.MkdirAll(a.Path("clips"), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Minute)
	defer cancel()
	tmp := a.ClipPath(c.ID) + ".part"
	if err := v.Render(ctx, tmp, progress); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return i18n.Err("it_took_too_long")
		}
		return err
	}
	return os.Rename(tmp, a.ClipPath(c.ID))
}

// resumeClips starts again the videos that were interrupted when the server went off.
func (a *App) resumeClips() {
	var list []model.Clip
	a.DB.Where("status IN ('waiting', 'working')").Order("id").Find(&list)
	for i := range list {
		a.MakeClip(&list[i])
	}
}

func (a *App) DeleteClip(c *model.Clip) error {
	a.discardLocal(a.ClipPath(c.ID))
	return a.DB.Delete(c).Error
}
