package audio

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"
	"strings"
)

// The sounds of a jingle are made here, so that nobody has to look for them, or to pay for them.

const effectRate = 48000

// Effects are the sounds that go with the voice of a jingle. At is the second of the sound that falls on the first word, or on the
// end of the last one.
var Effects = map[string]struct {
	Length, At float64
	After      bool // it closes the jingle instead of opening it
}{
	"whoosh": {1.3, 0.85, false},
	"bells":  {2.4, 0.95, false},
	"riser":  {2.1, 1.9, false},
	"hit":    {2.2, 0.02, true},
}

// even brings the quiet words up, as on every radio.
const even = "highpass=f=70,acompressor=threshold=-22dB:ratio=3:attack=6:release=150"

// Tones are how the voice of a jingle can sound, as filters of ffmpeg: on the voice, and on the room around it, with the seconds
// that it rings for.
var Tones = map[string]struct {
	voice, room string
	tail        float64
}{
	"":      {even, "", 0},
	"echo":  {even, "aecho=1:0.9:230|460|690:0.38|0.2|0.1", 0.8},
	"hall":  {even, "aecho=1:0.8:29|43|67|97|139|193|269|367:0.34|0.31|0.28|0.25|0.2|0.16|0.12|0.08", 0.6},
	"phone": {"highpass=f=420,highpass=f=420,lowpass=f=2900,lowpass=f=2900,acompressor=threshold=-26dB:ratio=6:attack=3:release=90", "", 0},
	"deep":  {"asetrate=44160,aresample=48000,atempo=1.07," + even + ",bass=g=5:f=130", "", 0},
}

// RenderEffect writes one of them.
func RenderEffect(kind, dst string) error {
	e, ok := Effects[kind]
	if !ok {
		return fmt.Errorf("unknown effect %q", kind)
	}
	const sr = effectRate
	n := int(e.Length * sr)
	l, r := make([]float64, n), make([]float64, n)
	rnd := rand.New(rand.NewSource(3))
	// noise goes through a filter that moves: hz and the volume are functions of the time.
	noise := func(hz, amp func(t float64) float64, pan func(t float64) float64) {
		var low, band float64
		for i := range n {
			t := float64(i) / sr
			f := 2 * math.Sin(math.Pi*min(hz(t), 7000)/sr)
			high := (rnd.Float64()*2 - 1) - low - 0.5*band
			band += f * high
			low += f * band
			v, p := band*amp(t), pan(t)
			l[i] += v * math.Sqrt(1-p)
			r[i] += v * math.Sqrt(p)
		}
	}
	middle := func(float64) float64 { return 0.5 }
	switch kind {
	case "whoosh":
		near := func(t float64) float64 { return math.Exp(-math.Pow((t-e.At)/0.2, 2)) }
		noise(func(t float64) float64 { return 350 + 4800*near(t) }, func(t float64) float64 { return 0.75 * (near(t) + 0.15*math.Sin(math.Pi*t/e.Length)) }, func(t float64) float64 { return 0.1 + 0.8*t/e.Length })
	case "riser":
		up := func(t float64) float64 { return min(1, t/e.At) }
		gone := func(t float64) float64 { return max(0, 1-max(0, t-e.At)/(e.Length-e.At)) }
		noise(func(t float64) float64 { return 300 * math.Pow(18, up(t)) }, func(t float64) float64 { return 0.5 * up(t) * up(t) * gone(t) }, middle)
		phase := 0.0
		for i := range n {
			t := float64(i) / sr
			phase += 2 * math.Pi * 110 * math.Pow(8, up(t)) / sr
			v := 0.16 * (math.Sin(phase) + 0.4*math.Sin(2*phase)) * up(t) * gone(t)
			l[i] += v
			r[i] += v
		}
	case "bells":
		for k, hz := range []float64{783.99, 1046.5, 1318.5} {
			from := 0.3 * float64(k)
			for i := int(from * sr); i < n; i++ {
				t := float64(i)/sr - from
				v := 0.0
				for j, p := range []float64{1, 2.76, 5.4} { // of a struck bar
					v += math.Sin(2*math.Pi*hz*p*t) * math.Exp(-t*(2.6+3.5*float64(j))) / float64(1+2*j)
				}
				v *= 0.3 * min(1, t/0.002) * min(1, (e.Length-from-t)/0.1)
				l[i] += v * (0.9 - 0.2*float64(k))
				r[i] += v * (0.5 + 0.2*float64(k))
			}
		}
	case "hit":
		noise(func(t float64) float64 { return 300 + 5200*math.Exp(-t*9) }, func(t float64) float64 { return 0.8 * min(1, t/0.002) * math.Exp(-t*4.5) * min(1, (e.Length-t)/0.2) }, middle)
		for i := range n {
			t := float64(i) / sr
			v := 0.95 * math.Sin(2*math.Pi*(42*t+7*(1-math.Exp(-t*16)))) * min(1, t/0.003) * math.Exp(-t*2.6) * min(1, (e.Length-t)/0.2)
			l[i] += v
			r[i] += v
		}
	}
	return writeWAV(dst, l, r, sr)
}

// Jingle is what goes into one.
type Jingle struct {
	Voice   string // files
	Bed     string // music under the voice. Empty: none
	BedFrom float64
	BedGain float64 // to bring it to the volume of the voice
	Tone    string
	Effect  string
}

// duck is how much the music goes down under the voice, in dB.
const duck = 13

// Make puts it together: a 48 kHz WAV. The volume of the voice is measured first, because a few words are too short for the filters
// that even it out while it plays.
func (j Jingle) Make(ctx context.Context, dst string) error {
	tone, ok := Tones[j.Tone]
	if !ok {
		return fmt.Errorf("unknown tone %q", j.Tone)
	}
	voice, sound := dst+".voice.wav", dst+".sound.wav"
	defer os.Remove(voice)
	defer os.Remove(sound)
	graph := "aresample=48000,aformat=sample_fmts=fltp:channel_layouts=mono,silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.03," + tone.voice
	if _, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-y", "-v", "error"}, In(j.Voice), []string{"-af", graph, "-ar", "48000", "-c:a", "pcm_f32le", voice})...); err != nil {
		return err
	}
	info, err := Probe(voice)
	if err != nil {
		return err
	}
	heard, err := Analyze(ctx, voice, info.Duration)
	if err != nil {
		return err
	}
	long := max(heard.CueOut, 0.3) // until the last word
	before, after := 0.05, 0.25+tone.tail
	if j.Bed != "" {
		before, after = 1, max(after, 1.9)
	}
	e, effect := Effects[j.Effect]
	at := 0.0 // where the effect begins
	if effect {
		if err := RenderEffect(j.Effect, sound); err != nil {
			return err
		}
		if e.After {
			after = max(after, e.Length-e.At)
			at = before + long - e.At
		} else {
			before = max(before, e.At)
			at = before - e.At
		}
	}
	whole := before + long + after
	args := slices.Concat([]string{"-y", "-v", "error"}, In(voice))
	room := ""
	if tone.room != "" {
		room = "," + tone.room
	}
	g := []string{fmt.Sprintf("[0:a]volume=%.2fdB,aformat=sample_fmts=fltp:channel_layouts=stereo,adelay=%d:all=1,apad=whole_dur=%.3f%s[voice]", max(-20, min(-16-heard.Loudness, 24)), int(before*1000), whole, room)}
	parts := "[voice]"
	n := 1
	if effect {
		args = append(args, In(sound)...)
		g = append(g, fmt.Sprintf("[%d:a]aformat=sample_fmts=fltp:channel_layouts=stereo,volume=-3dB,adelay=%d:all=1,apad=whole_dur=%.3f[sound]", n, int(at*1000), whole))
		parts += "[sound]"
		n++
	}
	if j.Bed != "" {
		args = slices.Concat(args, []string{"-stream_loop", "-1", "-ss", fmt.Sprintf("%.2f", max(0, j.BedFrom))}, In(j.Bed))
		down := fmt.Sprintf("(clip((t-%.3f)/0.3,0,1)-clip((t-%.3f)/0.5,0,1))", before-0.3, before+long)
		g = append(g, fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=0:%.3f,asetpts=PTS-STARTPTS,asetnsamples=240,volume='pow(10,(%.2f-%d*%s)/20)':eval=frame,afade=t=in:d=0.05,afade=t=out:st=%.3f:d=1.5[bed]",
			n, whole, j.BedGain-3, duck, down, whole-1.5))
		parts += "[bed]"
		n++
	}
	g = append(g, fmt.Sprintf("%samix=inputs=%d:duration=first:normalize=0,atrim=0:%.3f,alimiter=limit=0.84:level=false:attack=3:release=60[all]", parts, n, whole))
	_, _, err = run(ctx, "ffmpeg", append(args, "-filter_complex", strings.Join(g, ";"), "-map", "[all]", "-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le", dst)...)
	return err
}

// Save writes it as a track of the library, with its name inside.
func (j Jingle) Save(ctx context.Context, src, dst, title, artist string) error {
	_, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-y", "-v", "error"}, In(src), []string{"-map_metadata", "-1", "-metadata", "title=" + title, "-metadata", "artist=" + artist, "-id3v2_version", "3", "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "256k", arg(dst)})...)
	return err
}

// Passage cuts some seconds out of a track, for people who have not got the track: no name inside, and a fade at both ends.
func Passage(ctx context.Context, src, dst string, from, long, gain float64) error {
	_, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-y", "-v", "error", "-ss", fmt.Sprintf("%.2f", from), "-t", fmt.Sprintf("%.2f", long)}, In(src), []string{"-vn", "-map_metadata", "-1", "-map_chapters", "-1",
		"-af", fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false,afade=t=in:d=0.4,afade=t=out:st=%.2f:d=0.6", gain, long-0.6), "-ar", "44100", "-ac", "2", "-c:a", "libmp3lame", "-b:a", "128k", arg(dst)})...)
	return err
}
