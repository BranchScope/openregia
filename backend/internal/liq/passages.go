package liq

import (
	"fmt"
	"strconv"
	"strings"

	"openregia/internal/model"
)

// Passage is the joint between two tracks, each one with what the station says about it: see Annotate.
type Passage struct {
	Tracks []string
	File   string // where its samples go
}

// Passages writes a script that plays some joints as fast as the processor can, with the crossfade and the character of the
// station, each one into a file of its own. It says DONE for each.
func Passages(c model.BroadcastConfig, l []Passage) string {
	b := &strings.Builder{}
	fmt.Fprintf(b, `settings.log.stdout := true
settings.log.file := false
settings.log.level := 2
settings.server.telnet := false
settings.server.socket := false
settings.frame.audio.samplerate := %d
settings.request.prefetch := 1
settings.crossfade.assume_autocue := false
openregia_drop = ref(false)
openregia_quick = ref(false)
left = ref(%d)
`, c.Hz(), len(l))
	fades := c.CrossfadeType != "none" && c.CrossfadeSeconds > 0
	if fades {
		crossing(b, c)
	}
	if needsEar(&c, nil) {
		earFunctions(b)
	}
	b.WriteString(`
def joint(n, tracks, file) =
  waiting = ref(tracks)
  def following() =
    if list.is_empty(waiting()) then
      null
    else
      t = list.hd(default="", waiting())
      waiting := list.tl(waiting())
      request.create(resolve_metadata=false, t)
    end
  end
  radio = request.dynamic(id="joint_#{n}", synchronous=true, prefetch=1, timeout=10., following)
  radio = amplify(override="liq_amplify", 1., radio)
`)
	if fades {
		fmt.Fprintf(b, "  radio = cross(id=\"cross_#{n}\", duration=%s, openregia_cross, radio)\n", F(c.CrossfadeSeconds))
	}
	process(b, c)
	b.WriteString(`
  written = output.file(id="file_#{n}", fallible=true, %wav(stereo=true, samplerate=` + strconv.Itoa(c.Hz()) + `, samplesize=16), file, radio)
  written.on_stop(synchronous=true, fun() -> begin
    print("DONE #{n}")
    left := left() - 1
    if left() <= 0 then shutdown() end
  end)
  written
end
outputs = [
`)
	for i, p := range l {
		var t []string
		for _, x := range p.Tracks {
			t = append(t, Q(x))
		}
		fmt.Fprintf(b, "  joint(%d, [%s], %s),\n", i, strings.Join(t, ", "), Q(p.File))
	}
	b.WriteString("]\nclock.assign_new(sync=\"none\", outputs)\n")
	return b.String()
}
