package liq

import (
	"fmt"
	"strings"

	"openregia/internal/model"
)

// Stock writes a script that plays some tracks as fast as the processor can, with the character of the station, into a file of
// samples. It says when each one begins. They do not fade one into the other: the sound must be able to change hands between two.
func Stock(c model.BroadcastConfig, tracks []string, file string, most float64) string {
	b := &strings.Builder{}
	var l []string
	for _, t := range tracks {
		l = append(l, Q(t))
	}
	fmt.Fprintf(b, `settings.log.stdout := true
settings.log.file := false
settings.log.level := 2
settings.server.telnet := false
settings.server.socket := false
settings.frame.audio.samplerate := 44100
settings.request.prefetch := 1
tracks = ref([%s])
def following() =
  if list.is_empty(tracks()) then
    null
  else
    t = list.hd(default="", tracks())
    tracks := list.tl(tracks())
    request.create(resolve_metadata=false, t)
  end
end
radio = request.dynamic(id="stock", synchronous=true, prefetch=1, timeout=10., following)
radio = amplify(override="liq_amplify", 1., radio)
began = ref(false)
radio.on_track(synchronous=true, fun(m) -> begin
  began := true
  print("BEGINS #{source.time(radio)} #{m[\"openregia_qid\"]}")
end)
thread.run(delay=10., fun() -> if not began() then shutdown(code=1) end) # files that are not there any more
`, strings.Join(l, ", "))
	if c.Processing == "ear" {
		earFunctions(b)
	}
	process(b, c)
	fmt.Fprintf(b, `
written = output.file(fallible=true, %%wav(stereo=true, samplerate=44100, samplesize=16, header=false), %s, radio)
written.on_stop(synchronous=true, fun() -> shutdown())
source.run(every=1., radio, fun() -> if source.time(radio) > %s then shutdown() end)
clock.assign_new(sync="none", [written])
`, Q(file), F(most))
	return b.String()
}
