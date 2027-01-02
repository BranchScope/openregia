package video

import (
	"bufio"
	"context"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openregia/internal/flv"
)

// The whole path with real programs: a sound plays, and the video ends up in a folder. Needs ffmpeg.
func TestEngine(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not here")
	}
	if testing.Short() {
		t.Skip()
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		b, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, b)
		}
		return string(b)
	}
	// A track with a video of its own: the picture is black, then white from second 20. The sound changes all the time.
	clip := filepath.Join(dir, "clip.mp4")
	run("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=640x360:r=25:d=20[a];color=white:s=640x360:r=25:d=40[b];[a][b]concat", "-f", "lavfi", "-i", "anoisesrc=d=60:c=pink:r=44100:a=0.6,tremolo=f=0.7:d=0.9,lowpass=2500", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", clip)
	sound := filepath.Join(dir, "sound.mp3")
	run("ffmpeg", "-v", "error", "-i", clip, "-vn", "-af", "volume=0.5", "-b:a", "128k", sound)
	mp3, _ := os.ReadFile(sound)

	started := time.Now()
	e := &Engine{Log: slog.Default(), Listen: func() (<-chan []byte, string, func(), bool) {
		ch, ctx := make(chan []byte), context.Background()
		ctx, cancel := context.WithCancel(ctx)
		go func() {
			defer close(ch)
			for i, at := 0, started; i+1600 <= len(mp3); i, at = i+1600, at.Add(100*time.Millisecond) { // 128 kbps
				if time.Until(at) < -time.Second {
					continue
				}
				time.Sleep(time.Until(at))
				select {
				case ch <- mp3[i : i+1600]:
				case <-ctx.Done():
					return
				}
			}
		}()
		return ch, "mp3", cancel, true
	}}
	e.Show(Look{Station: "Test"}, Card{Title: "Track", Started: started, Length: 60}, &Clip{Path: clip, Started: started, Length: 60})
	out := filepath.Join(dir, "hls")
	q := Quality{Size: Size{640, 360}, Video: 700, Audio: 96, Seconds: true}
	outputs := []Output{{ID: "page", Quality: q, Dir: out}, {ID: "nobody", Quality: q, URL: "rtmp://127.0.0.1:9/live/secret", Secret: "secret"}, {ID: "platform", Quality: q, URL: filepath.Join(dir, "sent.flv")}}
	e.Set(outputs, true)
	time.Sleep(7300 * time.Millisecond)
	calls := filepath.Join(dir, "calls") // somebody calls while the encoder is already at work
	e.Set(append(outputs, Output{ID: "calls", Quality: q, Dir: calls, Opus: true}), true)
	time.Sleep(20700 * time.Millisecond)
	st := e.States()
	if st["page"].Status != OnAir || st["calls"].Status != OnAir {
		t.Errorf("page: %+v, calls: %+v", st["page"], st["calls"])
	}
	if s := st["nobody"]; s.Status != Failed || s.Error == "" || strings.Contains(s.Error, "secret") {
		t.Errorf("nobody: %+v", s)
	}
	if n := e.Late(); n > 0 {
		t.Errorf("%d frames skipped", n)
	}
	pieces := e.Shelf("page").File("video.m3u8")
	if !strings.Contains(string(pieces), "#EXTINF:") {
		t.Errorf("no pieces: %s", pieces)
	}
	for _, l := range strings.Split(string(pieces), "\n") {
		if d, ok := strings.CutPrefix(l, "#EXTINF:"); ok && math.Abs(num(d)-1) > 0.05 {
			t.Errorf("a piece lasts %s seconds, not one", d)
		}
	}
	// A platform that trusts the first thing it reads must already know the format of the sound.
	if f, err := os.Open(filepath.Join(dir, "sent.flv")); err != nil {
		t.Error(err)
	} else {
		r, first := bufio.NewReader(f), map[byte][]byte{}
		_, _ = r.Discard(len(flv.Opening))
		for range 20 {
			if tag, err := flv.Read(r); err == nil && first[tag[0]] == nil {
				first[tag[0]] = tag
			}
		}
		_ = f.Close()
		s := first[flv.Sound] // AAC-LC, 48 kHz, stereo
		if len(s) < 19 || s[12] != 0 || s[13] != 0x11 || s[14] != 0x90 {
			t.Errorf("the sound does not begin with its format: % x", s)
		}
		if v := first[flv.Picture]; len(v) < 30 || v[12] != 0 {
			t.Errorf("the pictures do not begin with their format: % x", v)
		}
	}
	var all []string
	for _, from := range []string{out, calls} {
		list, _ := filepath.Glob(from + "/*.ts")
		if len(list) < 5 {
			t.Fatalf("%d segments", len(list))
		}
		f, _ := os.Create(from + ".ts")
		for i := range 100 {
			for _, p := range list {
				if strings.HasSuffix(p, "_"+itoa(i)+".ts") {
					b, _ := os.ReadFile(p)
					_, _ = f.Write(b)
				}
			}
		}
		_ = f.Close()
		all = append(all, from+".ts")
	}
	e.Set(nil, false)
	for i, codec := range []string{"aac", "opus"} {
		told := run("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,width,height,r_frame_rate,sample_rate", "-of", "csv=p=0", all[i])
		t.Log(strings.Fields(told))
		if !strings.Contains(told, codec) {
			t.Errorf("the sound is not %s", codec)
		}
		inTime(t, run, clip, all[i])
	}
}

// inTime looks at the brightness of each picture, and at the sound: what they show and what they say must go together.
func inTime(t *testing.T, run func(...string) string, clip, all string) {
	t.Helper()
	dir := filepath.Dir(all)
	// Where the picture turns white must be where second 20 of the sound is heard.
	white := run("ffmpeg", "-hide_banner", "-nostats", "-i", all, "-map", "0:v", "-vf", "crop=600:200:20:20,blackdetect=d=0.3:pix_th=0.2", "-f", "null", "-")
	t.Log(white[strings.Index(white, "black_start"):])
	_, after, ok := strings.Cut(white, "black_end:")
	if !ok {
		t.Fatal("the video of the track never showed up")
	}
	seen := num(after)
	piece := run("sh", "-c", "ffmpeg -y -v error -ss 18 -t 4 -i "+clip+" -vn -f f32le -ac 1 -ar 4000 "+dir+"/p.raw; ffmpeg -y -v error -i "+all+" -vn -f f32le -ac 1 -ar 4000 "+dir+"/s.raw; ffprobe -v error -select_streams v -show_entries stream=start_time -of csv=p=0 "+all+"; ffprobe -v error -select_streams a -show_entries stream=start_time -of csv=p=0 "+all)
	starts := strings.Fields(piece)
	at, score := find(floats(dir+"/p.raw"), floats(dir+"/s.raw"))
	heard := float64(at)/4000 + 2 + num(starts[1]) - num(starts[0])
	t.Logf("picture at %.3f, sound at %.3f, score %.2f", seen, heard, score)
	if math.Abs(seen-heard) > 0.09 {
		t.Errorf("picture and sound are %.0f ms apart", (seen-heard)*1000)
	}
}
