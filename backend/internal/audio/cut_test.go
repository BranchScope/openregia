package audio

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTidyCuts(t *testing.T) {
	got := TidyCuts([]Cut{{5, 7}, {-1, 2}, {1.5, 3}, {9, 99}, {4, 4}, {math.NaN(), 3}, {7.01, 8}}, 10)
	want := []Cut{{0, 3}, {5, 8}, {9, 10}}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatal(got)
		}
	}
}

// The samples count from the beginning: what is left must be the right ones.
func TestSplice(t *testing.T) {
	const rate = 1000
	var in bytes.Buffer
	for i := range 10 * rate {
		_ = binary.Write(&in, binary.LittleEndian, []int16{int16(i), int16(-i)})
	}
	var out bytes.Buffer
	if err := splice(bufio.NewReader(&in), bufio.NewWriter(&out), []Cut{{0, 1}, {3, 4.5}, {9, 10}}, rate, 2, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	s := make([]int16, out.Len()/2)
	_ = binary.Read(&out, binary.LittleEndian, s)
	if n := len(s) / 2; n < 6500 || n > 6515 {
		t.Fatal("frames left:", n)
	}
	at := func(sec float64) int { return int(s[int(sec*rate)*2]) }
	if at(0.5) != 1500 || at(1.9) != 2900 || at(2.1) != 4600 || at(6.4) != 8900 {
		t.Fatal(at(0.5), at(1.9), at(2.1), at(6.4))
	}
	if s[1000] != -s[1001] {
		t.Fatal("the two channels got mixed")
	}
}

// A tone, a silence, another tone. A cut that ends a little early or late finds the silence by itself.
func TestTakeOut(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	dir := t.TempDir()
	for _, ext := range []string{"mp3", "aac", "ogg", "opus"} {
		src := filepath.Join(dir, "a."+ext)
		tone := "aevalsrc='if(lt(mod(t,2),1.8),0.5*sin(2*PI*t*if(lt(t,2),300,if(lt(t,4),900,2400))),0)':s=48000:d=6"
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", tone, "-ac", "2", src).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		dst := filepath.Join(dir, "b."+ext)
		if err := TakeOut(t.Context(), src, dst, []Cut{{1.8, 3.77}}, func(float64) {}); err != nil {
			t.Fatal(ext, err)
		}
		inf, err := Probe(dst)
		if err != nil || inf.Duration < 3.7 || inf.Duration > 4.25 {
			t.Fatal(ext, inf, err)
		}
		// Nothing of the 900 Hz in the middle is left.
		for hz, loud := range map[string]bool{"300": true, "900": false, "2400": true} {
			b, _ := exec.Command("ffmpeg", "-hide_banner", "-i", dst, "-af", "bandpass=f="+hz+":width_type=h:w=20,bandpass=f="+hz+":width_type=h:w=20,volumedetect", "-f", "null", "-").CombinedOutput()
			var v float64
			i := bytes.Index(b, []byte("mean_volume: "))
			if _, err := fmt.Sscan(string(b[i+13:]), &v); err != nil || (v > -40) != loud {
				t.Fatal(ext, hz, "Hz:", v, err)
			}
		}
	}
	if err := TakeOut(t.Context(), filepath.Join(dir, "a.mp3"), filepath.Join(dir, "c.mp3"), []Cut{{0, 6}}, func(float64) {}); err == nil {
		t.Fatal("a recording without anything left")
	}
}
