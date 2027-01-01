package audio

import (
	"context"
	"encoding/binary"
	"math"
	"slices"
	"strconv"
	"time"

	"openregia/internal/fourier"
)

// Where the singing starts. A voice hardly ever stays on one pitch: it slides into a note and trembles on it, with all its
// overtones together, and its color changes at every syllable. Keys, plucked strings and drums do neither. A violin or a
// saxophone that plays alone does both, and is taken for a voice: this is why people can always correct the point.

const (
	singRate = 16000
	singSize = 1024
	singHop  = 256 // 16 ms
	singFor  = 180 // seconds listened to: whoever sings later than that leaves time to talk anyway
)

// Singing says at what second of a file somebody starts to sing. Negative: nobody was heard.
func Singing(ctx context.Context, p string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	raw, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-t", strconv.Itoa(singFor)}, In(p), []string{"-vn", "-ac", "2", "-ar", strconv.Itoa(singRate), "-f", "s16le", "-"})...)
	if err != nil {
		return 0, err
	}
	l, r := make([]float64, len(raw)/4), make([]float64, len(raw)/4)
	for i := range l {
		l[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) / 32768
		r[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4+2:]))) / 32768
	}
	return firstWords(voiceSigns(l, r)), nil
}

// overtone is one of the frequencies that stand out, followed from a step to the next.
type overtone struct {
	hz, amp float64
	pitch   [4]float64 // the last ones, as logarithms
	db      [4]float64
	age     int
}

// sign is what a moment has of a voice: how much of the sound slides together, and how much its color changes.
type sign struct{ slides, color float64 }

func voiceSigns(l, r []float64) []sign {
	const lo, hi = 13, 288 // from 200 to 4500 Hz
	out := make([]sign, max(0, (len(l)-singSize)/singHop))
	win, buf := fourier.Hann(singSize), make([]complex128, singSize)
	db := make([]float64, hi+13)
	var last, now []overtone
	type slide struct{ by, amp, slack float64 }
	var slides []slide
	for i := range out {
		for j := range buf { // the middle of the stereo image and its sides, in one transform
			a, b := l[i*singHop+j], r[i*singHop+j]
			buf[j] = complex((a+b)*win[j]/2, (a-b)*win[j]/2)
		}
		fourier.Transform(buf)
		for k := 1; k < len(db); k++ {
			x, y := buf[k], buf[singSize-k]
			db[k] = 10 * math.Log10(fourier.Power(complex(real(x)+real(y), imag(x)-imag(y)))/4+1e-9)
		}
		now, slides = now[:0], slides[:0]
		for k := lo; k < hi; k++ {
			a, b, c := db[k-1], db[k], db[k+1]
			if b <= a || b < c || b < -45 || b < sumOf(db[k-12:k+13])/25+5 {
				continue
			}
			x, y := buf[k], buf[singSize-k]
			if side := fourier.Power(complex(imag(x)+imag(y), real(y)-real(x))) / 4; math.Pow(10, b/10) < 5*side {
				continue // who sings is in the middle
			}
			top := (a - c) / (2 * (a - 2*b + c)) // between two frequencies
			o := overtone{hz: (float64(k) + top) * singRate / singSize, amp: math.Pow(10, b/20)}
			near := 0.045
			for _, was := range last {
				if d := math.Abs(math.Log(was.hz / o.hz)); d < near {
					near, o.pitch, o.db, o.age = d, was.pitch, was.db, was.age+1
				}
			}
			copy(o.pitch[:], o.pitch[1:])
			copy(o.db[:], o.db[1:])
			o.pitch[3], o.db[3] = math.Log(o.hz), b-(a-c)*top/4
			now = append(now, o)
		}
		all, sum, squares := 0.0, 0.0, 0.0
		for _, o := range now {
			if o.age < 3 {
				continue
			}
			all += o.amp
			d := max(-12, min(o.db[3]-o.db[0], 12))
			sum += d * o.amp
			squares += d * d * o.amp
			by, slack := o.pitch[3]-o.pitch[0], 1.5/o.hz
			straight := func(j int) bool {
				return math.Abs(o.pitch[j]-o.pitch[0]-by*float64(j)/3) < math.Abs(by)/3+slack
			}
			if math.Abs(by) > max(0.012, 3/o.hz) && straight(1) && straight(2) {
				slides = append(slides, slide{by, o.amp, slack})
			}
		}
		most := 0.0
		for _, a := range slides {
			together, n := 0.0, 0
			for _, b := range slides {
				if math.Abs(a.by-b.by) < math.Abs(a.by)/4+b.slack {
					together, n = together+b.amp, n+1
				}
			}
			if n > 1 {
				most = max(most, together)
			}
		}
		if all > 0 {
			out[i] = sign{most / all, math.Sqrt(max(0, squares/all-sum*sum/all/all))}
		}
		last, now = now, last
	}
	return out
}

// voiceOf is how much voice there has been up to each moment, a running total.
func voiceOf(signs []sign) []float64 {
	const around = 15 // steps: half a second
	n := len(signs)
	color, voice := make([]float64, n+1), make([]float64, n+1) // running totals
	for i, s := range signs {
		color[i+1] = color[i] + s.color
	}
	for i, s := range signs {
		a, b := max(0, i-around), min(n, i+around)
		weight := 0.0
		for _, step := range []float64{0, 0.05, 0.1, 0.2} {
			if s.slides > step {
				weight += 0.5
			}
		}
		if s.slides > 0.4 {
			weight++
		}
		voice[i+1] = voice[i] + weight*max(0, min(((color[b]-color[a])/float64(b-a)-2)/1.5, 1))
	}
	return voice
}

// firstWords finds the moment from which the signs of a voice keep coming, more than the song has of its own. The numbers come
// from songs made up by a program, with voices whose beginning was known.
func firstWords(signs []sign) float64 {
	const piece = 250 // steps: four seconds
	n := len(signs)
	if n < piece {
		return -1
	}
	voice := voiceOf(signs)
	pieces := []float64{}
	for a := 0; a+piece <= n; a += piece / 4 {
		pieces = append(pieces, (voice[a+piece]-voice[a])/piece)
	}
	slices.Sort(pieces)
	usual := 0.06 + 2.2*pieces[len(pieces)/20]
	sum, from := 0.0, 0
	for i := range n {
		if sum <= 0 {
			sum, from = 0, i
		}
		if sum += voice[i+1] - voice[i] - usual; sum > 12 {
			return float64(from) * singHop / singRate
		}
	}
	return -1
}
