package audio

import (
	"bufio"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
)

// DemoTrack describes a track generated on the fly: original music, free of rights, handy
// for trying the station before uploading a real library.
type DemoTrack struct {
	Title, Artist, Album, Genre string
	BPM                         float64
	Root                        float64
	Chords                      [][]int
	Seed                        int64
	Bars                        int
}

func DemoTracks() []DemoTrack {
	maj, min := []int{0, 4, 7}, []int{0, 3, 7}
	shift := func(c []int, n int) []int { return []int{c[0] + n, c[1] + n, c[2] + n} }
	return []DemoTrack{
		{"Dawn over the Harbor", "Synthetic Orchestra", "Broadcast Tests", "Ambient", 84, 220, [][]int{min, shift(maj, -4), shift(maj, 3), shift(maj, -2)}, 1, 18},
		{"Ring Road at Night", "Synthetic Orchestra", "Broadcast Tests", "Electronic", 112, 196, [][]int{min, shift(min, 5), shift(maj, -4), shift(maj, -2)}, 2, 24},
		{"Coffee at Seven", "The Generators", "Broadcast Tests", "Lounge", 96, 261.6, [][]int{maj, shift(min, 9), shift(maj, 5), shift(maj, 7)}, 3, 20},
		{"Sunday Afternoon", "The Generators", "Broadcast Tests", "Lounge", 90, 233.1, [][]int{maj, shift(maj, 5), shift(min, 2), shift(maj, 7)}, 4, 19},
		{"Time Signal", "Synthetic Orchestra", "Broadcast Tests", "Electronic", 120, 174.6, [][]int{min, shift(maj, 3), shift(maj, 8), shift(maj, 10)}, 5, 26},
		{"Rain in the Tunnel", "Binary Quartet", "Broadcast Tests", "Ambient", 76, 207.7, [][]int{min, shift(maj, 8), shift(min, 5), shift(maj, 7)}, 6, 16},
	}
}

// RenderDemo writes a 44.1 kHz stereo WAV.
func RenderDemo(t DemoTrack, dst string) error {
	const sr = 44100
	r := rand.New(rand.NewSource(t.Seed))
	beat := 60 / t.BPM
	bar := beat * 4
	total := int((bar*float64(t.Bars) + 2) * sr)
	L, R := make([]float64, total), make([]float64, total)
	freq := func(semi int) float64 { return t.Root * math.Pow(2, float64(semi)/12) }
	note := func(at, dur, f, vol, pan, attack float64, shape func(float64) float64) {
		s, n := int(at*sr), int(dur*sr)
		for i := 0; i < n && s+i < total; i++ {
			x := float64(i) / sr
			env := math.Min(1, x/attack) * math.Exp(-2.2*x/dur) * math.Min(1, (dur-x)/0.05)
			v := shape(2*math.Pi*f*x) * env * vol
			L[s+i] += v * (1 - pan)
			R[s+i] += v * pan
		}
	}
	soft := func(p float64) float64 { return math.Sin(p) + 0.25*math.Sin(2*p) + 0.08*math.Sin(3*p) }
	pluck := func(p float64) float64 { return math.Sin(p) + 0.4*math.Sin(3*p) + 0.15*math.Sin(5*p) }
	scale := []int{0, 1, 2, 1, 0, 2, 1, 2}
	for b := 0; b < t.Bars; b++ {
		at := float64(b) * bar
		ch := t.Chords[b%len(t.Chords)]
		for i, s := range ch {
			note(at, bar*1.15, freq(s), 0.10, 0.3+0.2*float64(i), 0.35, soft)
			note(at, bar*1.15, freq(s)*1.004, 0.06, 0.7-0.2*float64(i), 0.5, soft)
		}
		note(at, beat*1.8, freq(ch[0]-24), 0.26, 0.5, 0.01, soft)
		note(at+2.5*beat, beat*1.2, freq(ch[0]-24), 0.2, 0.5, 0.01, soft)
		if b >= 2 {
			for i := 0; i < 8; i++ {
				if r.Float64() < 0.72 {
					oct := 12 * r.Intn(2)
					note(at+float64(i)*beat/2, beat*0.9, freq(ch[scale[(i+b)%8]]+oct), 0.12, 0.25+0.5*r.Float64(), 0.005, pluck)
				}
			}
		}
		if b >= 4 && b < t.Bars-2 {
			for i := 0; i < 4; i++ { // synthetic kick and hi-hat
				s := int((at + float64(i)*beat) * sr)
				for j := 0; j < sr/6 && s+j < total; j++ {
					x := float64(j) / sr
					v := math.Sin(2*math.Pi*(48*x+4*(1-math.Exp(-30*x)))) * math.Exp(-18*x) * 0.34
					L[s+j] += v
					R[s+j] += v
				}
				h := int((at + (float64(i)+0.5)*beat) * sr)
				for j := 0; j < sr/25 && h+j < total; j++ {
					v := (r.Float64()*2 - 1) * math.Exp(-130*float64(j)/sr) * 0.07
					L[h+j] += v
					R[h+j] += v * 0.8
				}
			}
		}
	}
	return writeWAV(dst, L, R, sr)
}

// RenderJingle creates a short jingle.
func RenderJingle(dst string) error {
	const sr = 44100
	n := int(3.2 * sr)
	L, R := make([]float64, n), make([]float64, n)
	for k, s := range []int{0, 4, 7, 12, 16} {
		f := 392 * math.Pow(2, float64(s)/12)
		st := int(float64(k) * 0.14 * sr)
		for i := 0; st+i < n; i++ {
			x := float64(i) / sr
			v := (math.Sin(2*math.Pi*f*x) + 0.3*math.Sin(4*math.Pi*f*x)) * math.Exp(-2.4*x) * math.Min(1, x/0.004) * 0.2
			L[st+i] += v * (1 - 0.15*float64(k))
			R[st+i] += v * (0.4 + 0.15*float64(k))
		}
	}
	return writeWAV(dst, L, R, sr)
}

func writeWAV(dst string, L, R []float64, sr int) error {
	round := func(l []float64) []float64 {
		out := make([]float64, len(l))
		for i, v := range l {
			out[i] = math.Tanh(v*1.3) * 30000 / 32767
		}
		return out
	}
	return writePlain(dst, round(L), round(R), sr)
}

// writePlain writes it as it is: nothing is louder than 1.
func writePlain(dst string, L, R []float64, sr int) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	size := uint32(len(L) * 4)
	w.WriteString("RIFF")
	binary.Write(w, binary.LittleEndian, 36+size)
	w.WriteString("WAVEfmt ")
	binary.Write(w, binary.LittleEndian, []uint32{16})
	binary.Write(w, binary.LittleEndian, []uint16{1, 2})
	binary.Write(w, binary.LittleEndian, []uint32{uint32(sr), uint32(sr * 4)})
	binary.Write(w, binary.LittleEndian, []uint16{4, 16})
	w.WriteString("data")
	binary.Write(w, binary.LittleEndian, size)
	var b [4]byte
	for i := range L {
		binary.LittleEndian.PutUint16(b[0:], uint16(int16(L[i]*32767)))
		binary.LittleEndian.PutUint16(b[2:], uint16(int16(R[i]*32767)))
		w.Write(b[:])
	}
	return w.Flush()
}
