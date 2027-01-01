package liq

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"openregia/internal/model"
	"openregia/internal/stream"
)

// The sound that somebody sets by ear. Its numbers can change while it plays: a station does not have to start again for them.

// EarHz are the centers of the bands of the equalizer, EarSplit where the bands of the compressor meet.
var (
	EarHz    = [6]int{60, 150, 400, 1200, 3500, 10000}
	EarSplit = [2]int{200, 3000}
)

// EarStart is a place to start from.
type EarStart struct {
	ID  string    `json:"id"`
	Ear model.Ear `json:"ear"`
}

var EarStarts = []EarStart{
	{"clear", model.Ear{EQ: [6]float64{-10, -3, -2, 1, 4, 1.5}, Squeeze: [3]float64{3, 6, 4}, Speed: 6, Louder: 1, Even: true}},
	{"warm", model.Ear{EQ: [6]float64{1, 3, 1.5, -0.5, -2, -2.5}, Squeeze: [3]float64{4, 3, 4}, Speed: 4, Even: true}},
	{"fm", model.Ear{EQ: [6]float64{2, 1.5, -1, 0, 2, 2.5}, Squeeze: [3]float64{6, 6, 6}, Speed: 6, Louder: 3, Even: true}},
	{"soft", model.Ear{Squeeze: [3]float64{3, 3, 3}, Speed: 3, Even: true}},
}

const plainLevel = -16.0 // LUFS, where a station does not bring its tracks to a level of its own

// earValues are the numbers of openregia_ear, in its order.
func earValues(x model.Ear, c *model.BroadcastConfig) []float64 {
	level := plainLevel
	if c.LoudnessEnabled {
		level = c.LoudnessTarget
	}
	out := append(x.EQ[:len(x.EQ):len(x.EQ)], 0, level-1)
	if x.Even {
		out[6] = 1
	}
	for i, under := range []float64{6, 6, 14} { // there is less in the treble
		ratio := 1 + 0.3*x.Squeeze[i]
		out = append(out, level-under, ratio, 5.6*(1-1/ratio)) // what comes down is given back: measured, it stays as loud as it was
	}
	slow := func(from, to float64) float64 { return from * math.Pow(to/from, x.Speed/10) }
	return append(out, slow(40, 3), slow(400, 60), x.Louder)
}

func earList(x model.Ear, c *model.BroadcastConfig, sep string) string {
	var l []string
	for _, v := range earValues(x, c) {
		s := strconv.FormatFloat(v, 'f', 3, 64)
		l = append(l, s)
	}
	return strings.Join(l, sep)
}

// EarCommand changes the numbers of a sound that is playing. id is that of an Own, or EarStation.
func EarCommand(id string, x model.Ear, c *model.BroadcastConfig) string {
	return "openregia.ear " + id + " " + earList(x, c, " ")
}

const EarStation = "station"

// The bands are divided by filters that, put back together, give what came in: 24 dB an octave, and the same delay for all three.
// The limiter does not look ahead: in Liquidsoap 2.4 that reads memory nobody has written, and the sound is lost.
const earCode = `
# ------------------------------------------------- the sound set by ear
openregia_ears = ref([])
# As normalize, which keeps the sound back by a frame: an address without it would not be together with the others.
def openregia_even(on, target, s) =
  s = rms.smooth(duration=.5, s)
  level = s.rms
  gain = ref(1.)
  def ease(seconds, wanted) = gain := gain() + (1. - exp(0. - frame.duration() / seconds)) * (wanted - gain()) end
  s = source.methods(s)
  s.on_frame(synchronous=true, fun() -> begin
    if not on() then
      ease(.2, 1.)
    elsif level() >= .01 then
      wanted = max(.4, min(2.5, lin_of_dB(target()) / level()))
      ease(if wanted > gain() then 6. else 1. end, wanted)
    end
  end)
  (amplify({gain()}, s):source)
end
def openregia_ear(p, s) =
  def v(n) = {list.nth(default=0., p(), n)} end
  def eq(n, hz, s) = (filter.iir.eq.peak(frequency=hz, q=.9, gain=v(n), s):source) end
  s = eq(5, %d., eq(4, %d., eq(3, %d., eq(2, %d., eq(1, %d., eq(0, %d., s))))))
  s = openregia_even({list.nth(default=0., p(), 6) > 0.}, v(7), s)
  def low(hz, s) = (filter.iir.eq.low(frequency=hz, q=.7071, (filter.iir.eq.low(frequency=hz, q=.7071, s):source)):source) end
  def high(hz, s) = (filter.iir.eq.high(frequency=hz, q=.7071, (filter.iir.eq.high(frequency=hz, q=.7071, s):source)):source) end
  def squeeze(n, s) = (compress(threshold=v(n), ratio=v(n + 1), gain=v(n + 2), attack=v(17), release=v(18), knee=6., s):source) end
  upper = high(%d., s)
  s = add(normalize=false, [squeeze(8, filter.iir.eq.allpass(frequency=%d., bandwidth=1.8428, low(%d., s))), squeeze(11, low(%d., upper)), squeeze(14, high(%d., upper))])
  (compress(threshold=-1.5, ratio=20., attack=.3, release=80., knee=1., pre_gain=v(19), s):source)
end
# New numbers come in over a fifth of a second: all at once they would click.
def openregia_ear_set(words) =
  l = string.split(separator=" ", words)
  ear = list.assoc(default={values=ref([]), turn=ref(0)}, list.hd(default="", l), openregia_ears())
  p = ear.values
  wanted = list.map(fun(x) -> float_of_string(default=0., x), list.tl(l))
  was = p()
  if list.length(wanted) != list.length(was) then
    "NO"
  else
    turn = ear.turn() + 1
    ear.turn := turn
    n = ref(0)
    thread.run.recurrent(delay=0., fun() -> if ear.turn() != turn then -1. else
      n := n() + 1
      p := list.mapi(fun(i, x) -> x + (list.nth(default=0., wanted, i) - x) * float(n()) / 10., was)
      if n() < 10 then .02 else -1. end
    end)
    "OK"
  end
end
server.register(namespace="openregia", "ear", openregia_ear_set)
`

func earFunctions(b *strings.Builder) {
	z, s := EarHz, EarSplit
	fmt.Fprintf(b, earCode, z[5], z[4], z[3], z[2], z[1], z[0], s[0], s[1], s[0], s[1], s[1])
}

// ear gives a source the sound that was set. What is in this line can change without starting again: see Settled.
func ear(b *strings.Builder, id, out, in string, x model.Ear, c *model.BroadcastConfig) {
	fmt.Fprintf(b, "openregia_values_%s = ref([%s])\n", id, earList(x, c, ", "))
	fmt.Fprintf(b, "openregia_ears := list.add((%s, {values=openregia_values_%s, turn=ref(0)}), openregia_ears())\n%s = openregia_ear(openregia_values_%s, %s)\n", Q(id), id, out, id, in)
}

// Settled is a script without what can change while it runs.
func Settled(script string) string {
	var b strings.Builder
	for l := range strings.Lines(script) {
		if name, _, ok := strings.Cut(l, " = ref(["); ok && strings.HasPrefix(name, "openregia_values_") {
			l = name + "\n"
		}
		b.WriteString(l)
	}
	return b.String()
}

// Own is the sound of an address that is not that of the station.
type Own struct {
	ID    string // of its address. OwnHLS: the automatic quality
	Plain bool   // nothing changes the music
	Ear   model.Ear
	Rests bool // it is made while somebody listens, and encoded by OpenRegia: see stream.Own
}

const OwnHLS = "auto"

// Of is how a station is set that gives everybody this sound.
func (o *Own) Of(c model.BroadcastConfig) model.BroadcastConfig {
	if c.Processing, c.Ear = "ear", o.Ear; o.Plain {
		c.Processing = "none"
	}
	return c
}

// OwnMount is where it arrives.
func OwnMount(id string) string { return ".own-" + id }

// Owns are the sounds that a station makes besides its own.
func Owns(st *model.Station, mounts []model.Mount) (out []Own) {
	add := func(id, sound string, x model.Ear, rests bool) {
		if sound == "ear" || sound == "plain" && processed(&st.Broadcast) {
			out = append(out, Own{ID: id, Plain: sound == "plain", Ear: x, Rests: rests})
		}
	}
	for _, m := range mounts {
		if m.RelayURL == "" {
			add(strconv.FormatUint(uint64(m.ID), 10), m.Sound, m.Ear, OnDemand(st, &m))
		}
	}
	if st.EnableHLS {
		add(OwnHLS, st.Broadcast.HLSSound, st.Broadcast.HLSEar, true)
	}
	return out
}

// processed tells whether the station changes the music.
func processed(c *model.BroadcastConfig) bool {
	return c.Processing != "" && c.Processing != "none" && (c.Processing != "stereotool" || c.StereoToolLibrary != "")
}

// make writes the source of a sound, from the one that nothing has changed yet.
func (o *Own) make(b *strings.Builder, out, in string, c *model.BroadcastConfig) {
	if o.Plain {
		fmt.Fprintf(b, "%s = (%s:source)\n", out, in)
		return
	}
	ear(b, o.ID, out, in, o.Ear, c)
}

// untouched is the sound that the addresses of their own begin from, before process. Where that keeps the sound back by a frame, as
// normalize does, this waits as well: one goes from one sound to the other at the same place of the music.
func untouched(c *model.BroadcastConfig) string {
	if c.Processing == "soft" || c.Processing == "radio" {
		return "(delay_line({0.}, radio):source)"
	}
	return "radio"
}

// needsEar tells whether a script has to know how to do it.
func needsEar(c *model.BroadcastConfig, owns []Own) bool {
	for _, o := range owns {
		if !o.Plain {
			return true
		}
	}
	return c.Processing == "ear"
}

// resting writes the output of a sound that is made only while somebody listens. It says how
// much later than the sound of the station it was connected, so that it can take its place to the sample.
func (o *Own) resting(b *strings.Builder, p *Params) {
	fmt.Fprintf(b, `own_%[1]s = output.icecast(id="own_%[1]s", start=false, %[2]s, host="127.0.0.1", port=%[3]d, user="source", password=%[4]s, mount=%[5]s, encoding="UTF-8", send_icy_metadata=false, public=false, sound_%[1]s)
own_%[1]s_since = ref(-1.)
own_%[1]s.on_connect(synchronous=true, fun() -> own_%[1]s_since := source.time(radio))
server.register(namespace="openregia", "own_%[1]s_on", fun(_) -> begin own_%[1]s.start() "OK" end)
server.register(namespace="openregia", "own_%[1]s_off", fun(_) -> begin own_%[1]s_since := -1. own_%[1]s.stop() "OK" end)
server.register(namespace="openregia", "own_%[1]s_at", fun(_) -> if own_%[1]s_since() < 0. then "NO" else "#{own_%[1]s_since() - openregia_since()}" end)
`, o.ID, masterFormat(p.Station.Broadcast.Hz()), p.StreamPort, Q(p.Station.ApiSecret), Q("/"+p.Station.ShortName+"/"+OwnMount(o.ID)))
}

func rawFile(hz int) string {
	return fmt.Sprintf(`%%wav(stereo=true, samplerate=%d, samplesize=16, header=false)`, hz)
}

func masterFormat(hz int) string { return rawFile(hz) + `, format="` + stream.Hz(hz).Kind() + `"` }

// Try writes a script that plays some music at the pace of who listens, twice at the same moment: as an address sounds now, and as it
// would. Each goes into a file of samples, which is a pipe. It is made of the same pieces as the station, away from the air.
func Try(c model.BroadcastConfig, tracks []string, now, then *Own, socket, before, after string) string {
	b := &strings.Builder{}
	var l []string
	for _, t := range tracks {
		l = append(l, Q(t))
	}
	fmt.Fprintf(b, `settings.log.stdout := true
settings.log.file := false
settings.log.level := 2
settings.server.telnet := false
settings.server.socket := true
settings.server.socket.path := %s
settings.server.timeout := 30.
settings.frame.audio.samplerate := %d
settings.request.prefetch := 1
tracks = ref([%s])
def following() =
  t = list.hd(default="", tracks())
  tracks := list.append(list.tl(tracks()), [t]) # around and around
  request.create(resolve_metadata=false, t)
end
played = request.dynamic(id="try", prefetch=1, timeout=10., retry_delay=1., following)
played.on_track(synchronous=false, fun(m) -> print("BEGINS #{m[\"openregia_qid\"]}"))
def openregia_play(t) =
  if t != "" then tracks := list.add(t, tracks()) end
  played.set_queue([])
  played.skip()
  "OK"
end
server.register(namespace="openregia", "play", openregia_play)
radio = (mksafe(amplify(override="liq_amplify", 1., played)):source)
openregia_untouched = %s
`, Q(socket), c.Hz(), strings.Join(l, ", "), untouched(&c))
	earFunctions(b)
	process(b, c)
	for _, s := range []struct {
		id, file string
		own      *Own
	}{{"before", before, now}, {"after", after, then}} {
		fmt.Fprintf(b, "\n# %s\n", s.id)
		ear(b, s.id, "ear_"+s.id, "openregia_untouched", s.own.Ear, &c)
		fmt.Fprintf(b, `how_%[1]s = ref(%[2]s)
server.register(namespace="openregia", "%[1]s", fun(v) -> begin how_%[1]s := v "OK" end)
sound_%[1]s = switch(track_sensitive=false, [({how_%[1]s() == "ear"}, (ear_%[1]s:source)), ({how_%[1]s() == "plain"}, (openregia_untouched:source)), ({true}, (radio:source))])
output.file(id="try_%[1]s", fallible=true, flush=true, %[3]s, %[4]s, sound_%[1]s)
`, s.id, Q(s.own.how()), rawFile(c.Hz()), Q(s.file))
	}
	return b.String()
}

// how is the name of a sound in Try. An own sound that is none of them is that of the station.
func (o *Own) how() string {
	switch {
	case o.Plain:
		return "plain"
	case o.ID == "":
		return "station"
	}
	return "ear"
}

// TryHow changes which sound one hears on a side, before or after.
func TryHow(side string, o *Own) string { return "openregia." + side + " " + o.how() }
