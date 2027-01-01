package liq

import (
	"fmt"
	"strings"

	"openregia/internal/model"
)

// Channel writes a script that plays tracks at the pace of who listens, one after the other as on air: the same crossfade, the same
// processing. It finds the address of each in a file of the folder, 0, 1, 2…, and waits for the ones that are not there yet. The
// sound goes into a pipe, as an MP3.
func Channel(c model.BroadcastConfig, dir, socket, pipe string, kbps int) string {
	b := &strings.Builder{}
	fmt.Fprintf(b, `settings.log.stdout := true
settings.log.file := false
settings.log.level := 2
settings.server.telnet := false
settings.server.socket := true
settings.server.socket.path := %s
settings.frame.audio.samplerate := %d
settings.request.prefetch := 1
settings.crossfade.assume_autocue := false
openregia_drop = ref(false)
openregia_quick = ref(false)
n = ref(0)
dir = %s
def following() =
  f = "#{dir}/#{n()}"
  if file.exists(f) then
    n := n() + 1
    request.create(resolve_metadata=false, file.contents(f))
  else
    null
  end
end
played = request.dynamic(id="channel", prefetch=1, timeout=10., retry_delay=.3, following)
radio = amplify(override="liq_amplify", 1., played)
`, Q(socket), c.Hz(), Q(dir))
	if c.CrossfadeType != "none" && c.CrossfadeSeconds > 0 {
		crossing(b, c)
		fmt.Fprintf(b, "radio = cross(id=\"cross\", duration=%s, openregia_cross, radio)\n", F(c.CrossfadeSeconds))
	}
	fmt.Fprint(b, `radio.on_metadata(synchronous=false, fun(m) -> if m["openregia_qid"] != "" then print("BEGINS #{m[\"openregia_qid\"]}") end)
server.register(namespace="openregia", "skip", fun(_) -> begin openregia_quick := true played.skip() "OK" end)
`)
	if c.Processing == "ear" {
		earFunctions(b)
	}
	process(b, c)
	fmt.Fprintf(b, "output.file(id=\"out\", fallible=true, flush=true, %s, %s, (mksafe(radio):source))\n", encoder("mp3", kbps, c.Hz()), Q(pipe))
	return b.String()
}
