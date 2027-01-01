package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"slices"
	"strconv"
	"time"

	"openregia/internal/fourier"
)

// The piece of a song that people remember. A refrain comes back with the same voice and the same words, while a verse has other
// words on the same music: what counts is how much the seconds after a moment look like other seconds of the same track, far from
// there. Then that somebody sings, and that it is not one of the quiet parts. Where the words are known with their times they
// have their say, see Said.

const (
	hookEvery = singRate / 10     // a picture of the sound, ten times a second
	hookBands = 48                // from 150 to 5000 Hz: where the voices are
	hookFor   = 8 * 60            // seconds listened to
	hookApart = 80                // pictures between two times that count as two: eight seconds
	hookPiece = 20 * singRate * 4 // bytes read at a time
)

// Said is a line of the words of a song, and how much the seconds from there look like its refrain, from 0 to 1.
type Said struct{ At, Worth float64 }

// Hook says from what second of a track to let somebody hear so many seconds of it, for them to recognize it.
func Hook(ctx context.Context, p string, long float64, words []Said) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-t", strconv.Itoa(hookFor)}, In(p), []string{"-vn", "-ac", "2", "-ar", strconv.Itoa(singRate), "-f", "s16le", "-"})...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	h := listenFor(pipe)
	if err := cmd.Wait(); err != nil {
		return 0, err
	}
	return h.best(int(long*singRate/hookEvery), words), nil
}

// heard is what is kept of a track while it goes by: some numbers for each tenth of a second.
type heard struct {
	look  [][hookBands]float32 // the color of the sound, without what is always there
	loud  []float64            // power
	voice []float64            // signs of a voice
}

func listenFor(from io.Reader) *heard {
	const size = 2048
	h, r := &heard{}, bufio.NewReaderSize(from, 1<<16)
	win, buf := fourier.Hann(size), make([]complex128, size)
	var edge [hookBands + 1]int
	for i := range edge {
		edge[i] = int(150 * math.Pow(5000.0/150, float64(i)/hookBands) * size / singRate)
	}
	raw := make([]byte, hookPiece)
	for {
		n, err := io.ReadFull(r, raw)
		n /= 4
		left, right := make([]float64, n), make([]float64, n)
		for i := range n {
			left[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) / 32768
			right[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4+2:]))) / 32768
		}
		voice := voiceOf(voiceSigns(left, right))
		for at := 0; at+hookEvery <= n; at += hookEvery {
			power := 0.0
			for j := range hookEvery {
				m := (left[at+j] + right[at+j]) / 2
				power += m * m
			}
			for j := range size {
				i := min(at+j, n-1)
				buf[j] = complex((left[i]+right[i])/2*win[j], 0)
			}
			fourier.Transform(buf)
			var look [hookBands]float32
			for b := range look {
				s := 0.0
				for k := edge[b]; k < max(edge[b]+1, edge[b+1]); k++ {
					s += fourier.Power(buf[k])
				}
				look[b] = float32(math.Log(s + 1e-3))
			}
			a, b := min(at/singHop, len(voice)-1), min((at+hookEvery)/singHop, len(voice)-1)
			sings := 0.0
			if a >= 0 {
				sings = voice[b] - voice[a]
			}
			h.look, h.loud, h.voice = append(h.look, look), append(h.loud, power/hookEvery), append(h.voice, sings)
		}
		if err != nil {
			return h
		}
	}
}

// best is the moment from which the next pictures, as many as long, are worth hearing the most.
func (h *heard) best(long int, words []Said) float64 {
	n := len(h.look) - long
	if n < 1 {
		return 0
	}
	back, loud, sings := h.comesBack(long), means(h.loud, long), means(h.voice, long)
	for i := range loud {
		loud[i] = 10 * math.Log10(loud[i]+1e-9)
	}
	usual, most := quantile(loud, 0.5), max(quantile(sings, 0.9), 1e-9)
	best, at := math.Inf(-1), 0
	for i := range n {
		worth := back[i] + 0.6*min(sings[i]/most, 1) + 0.04*max(-10, min(loud[i]-usual, 3))
		if len(words) > 0 {
			said := 0.0
			for _, w := range words {
				if d := w.At - float64(i)/10; d > 0.3 && d < 0.8 {
					said = max(said, w.Worth)
				}
			}
			worth = worth/2 + 2*said
		}
		if worth > best {
			best, at = worth, i
		}
	}
	return float64(at) / 10
}

// comesBack tells, for each moment, how much what follows is heard again elsewhere: 0 never, 1 once and the same, 2 many times.
func (h *heard) comesBack(long int) []float64 {
	n := len(h.look)
	var usual [hookBands]float64
	for _, l := range h.look {
		for b, v := range l {
			usual[b] += float64(v) / float64(n)
		}
	}
	for i := range h.look {
		l, mean, all := &h.look[i], 0.0, 0.0
		for b := range l {
			l[b] -= float32(usual[b])
			mean += float64(l[b]) / hookBands
		}
		for b := range l {
			l[b] -= float32(mean / 2)
			all += float64(l[b]) * float64(l[b])
		}
		for b := range l {
			l[b] /= float32(math.Sqrt(all) + 1e-9)
		}
	}
	n -= long
	const first = 120 // what comes back before twelve seconds is a loop
	blocks := (n + hookApart) / hookApart
	type time struct {
		like float32
		at   int32
	}
	times := make([]time, n*(blocks+1)) // the most alike, in each stretch of eight seconds
	var common [200]int
	total := 0
	like := make([]float32, n+long)
	for far := first; far < n; far++ {
		for i := range like[:n+long-far] {
			a, b, s := &h.look[i], &h.look[i+far], float32(0)
			for k := range a {
				s += a[k] * b[k]
			}
			like[i] = s
		}
		sum := float32(0)
		for _, v := range like[:long] {
			sum += v
		}
		for i := range n - far {
			v := sum / float32(long)
			sum += like[i+long] - like[i]
			common[int(max(0, min((v+1)*100, 199)))]++
			total++
			for _, x := range [2][2]int{{i, i + far}, {i + far, i}} {
				if t := &times[x[0]*(blocks+1)+x[1]/hookApart]; v > t.like {
					*t = time{v, int32(x[1])}
				}
			}
		}
	}
	middle, seen := 0.0, 0
	for i, c := range common {
		if seen += c; seen*2 >= total {
			middle = float64(i)/100 - 1
			break
		}
	}
	out := make([]float64, n)
	for i := range out {
		l := times[i*(blocks+1) : (i+1)*(blocks+1)]
		for _, worth := range []float64{1, 0.6, 0.4} {
			top := time{}
			for _, t := range l {
				if t.like > top.like {
					top = t
				}
			}
			out[i] += worth * max(0, (float64(top.like)-middle)/(1-middle))
			for k := range l {
				if d := l[k].at - top.at; d > -hookApart && d < hookApart {
					l[k].like = 0
				}
			}
		}
	}
	return out
}

// means are the averages of the next so many numbers, from each of them on.
func means(l []float64, long int) []float64 {
	out := make([]float64, max(0, len(l)-long))
	sum := 0.0
	for i := range l {
		if sum += l[i]; i >= long {
			out[i-long] = (sum - l[i]) / float64(long)
			sum -= l[i-long]
		}
	}
	return out
}

func quantile(l []float64, at float64) float64 {
	s := slices.Sorted(slices.Values(l))
	return s[int(at*float64(len(s)-1))]
}
