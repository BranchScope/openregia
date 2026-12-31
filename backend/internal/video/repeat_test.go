package video

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"openregia/internal/flv"
)

// The added pictures must be real ones for whoever reads the stream: ffmpeg is asked to complain about anything.
func TestRepeats(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	for _, s := range []Size{{640, 360}, {720, 1280}, {1920, 1080}} {
		dir := t.TempDir()
		run := func(args ...string) string {
			t.Helper()
			b, err := exec.Command(args[0], args[1:]...).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v %s", args, err, b)
			}
			return string(b)
		}
		// Six seconds: half of the pictures are missing, except in the third second, when all of them are there.
		const total = 6 * FPS
		pics, _ := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s="+strconv.Itoa(s.W)+"x"+strconv.Itoa(s.H)+":r=30", "-frames:v", strconv.Itoa(total), "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1").Output()
		weight := s.W * s.H * 3 / 2
		if len(pics) != total*weight {
			t.Fatal(len(pics))
		}
		var in bytes.Buffer
		in.Write(ivfOpening(s, FPS))
		r := repeats{fps: FPS}
		var want []int
		for n := range total {
			if n%2 == 1 && n/FPS != 2 {
				r.skip(int64(n))
				want = append(want, n-1)
				continue
			}
			want = append(want, n)
			in.Write(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint32(nil, uint32(weight)), uint64(n)))
			in.Write(pics[n*weight:][:weight])
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "ivf", "-i", "pipe:0", "-f", "lavfi", "-t", "6", "-i", "sine=r=48000", "-fps_mode", "passthrough", "-enc_time_base", "1:30", "-force_key_frames", "expr:gte(t,n_forced*2)",
			"-c:v", "libx264", "-preset", "superfast", "-x264-params", "rc-lookahead=10:mbtree=1", "-g", "60", "-bf", "0", "-sc_threshold", "0", "-b:v", "3000k", "-c:a", "aac", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1")
		cmd.Stdin = &in
		var said bytes.Buffer
		cmd.Stderr = &said
		film, err := cmd.Output()
		if err != nil {
			t.Fatal(err, said.String())
		}
		to := filepath.Join(dir, "film.flv")
		out := bytes.NewBuffer(append([]byte{}, film[:len(flv.Opening)]...))
		passed := 0
		for in := bufio.NewReader(bytes.NewReader(film[len(flv.Opening):])); ; {
			tag, err := flv.Read(in)
			if err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			r.pass(tag, func(b flv.Tag) {
				if b[0] == flv.Picture {
					passed++
				}
				out.Write(b)
			})
		}
		_ = os.WriteFile(to, out.Bytes(), 0o600)
		t.Log(s, "pictures", passed-1, "weight", len(film), out.Len())

		if said := run("ffmpeg", "-v", "warning", "-err_detect", "explode", "-xerror", "-i", to, "-map", "0:v", "-fps_mode", "passthrough", "-f", "null", "-"); strings.TrimSpace(said) != "" {
			t.Errorf("%v: a player complains: %s", s, said)
		}
		times := strings.Fields(run("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "packet=pts_time", "-of", "csv=p=0", to))
		if len(times) < total-1 {
			t.Errorf("%v: %d pictures instead of %d", s, len(times), total)
		}
		for i := 1; i < len(times); i++ {
			if d := num(times[i]) - num(times[i-1]); d < 0.030 || d > 0.037 {
				t.Errorf("%v: %v seconds after picture %d", s, d, i)
				break
			}
		}
		// Each added picture is the one before it, dot by dot.
		seen, err := exec.Command("ffmpeg", "-v", "error", "-i", to, "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1").Output()
		if err != nil {
			t.Fatal(err)
		}
		for n := 1; (n+1)*weight <= len(seen); n++ {
			same := bytes.Equal(seen[n*weight:][:weight], seen[(n-1)*weight:][:weight])
			if same != (want[n] != n) {
				t.Errorf("%v: picture %d, the same as before: %v", s, n, same)
				break
			}
		}
	}
}
