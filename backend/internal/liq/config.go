// Package liq genera lo script di Liquidsoap di una stazione e gli invia comandi.
package liq

import (
	"fmt"
	"strconv"
	"strings"

	"openregia/internal/model"
)

type Params struct {
	Station    *model.Station
	Mounts     []model.Mount
	HLS        []model.HlsStream
	Relays     []model.Relay
	Remotes    []model.Playlist // playlist che ritrasmettono un flusso esterno
	APIURL     string
	StreamPort int
	HarborPort int
	SocketPath string
	HLSDir     string
	Emergency  string // m3u usato se il gestionale non risponde
	Fallback   string // file di cortesia
}

// Q trasforma un testo qualsiasi in una stringa Liquidsoap sicura.
func Q(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "#{", "# {", "\n", "\\n", "\r", "", "\x00", "")
	return "\"" + r.Replace(s) + "\""
}

func F(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += "."
	}
	return s
}

func encoder(format string, bitrate int) string {
	switch format {
	case "aac":
		return fmt.Sprintf(`%%fdkaac(channels=2, samplerate=44100, bitrate=%d, afterburner=true, aot="mpeg4_aac_lc", transmux="adts", sbr_mode=false)`, bitrate)
	case "aacplus":
		return fmt.Sprintf(`%%fdkaac(channels=2, samplerate=44100, bitrate=%d, afterburner=true, aot="mpeg4_he_aac", transmux="adts", sbr_mode=true)`, min(bitrate, 128))
	case "ogg":
		return fmt.Sprintf(`%%vorbis.cbr(samplerate=44100, channels=2, bitrate=%d)`, bitrate)
	case "opus":
		return fmt.Sprintf(`%%opus(samplerate=48000, channels=2, bitrate=%d, vbr="constrained", application="audio", complexity=8, signal="music")`, bitrate)
	case "flac":
		return `%ogg(%flac(samplerate=44100, channels=2, compression=5, bits_per_sample=16))`
	}
	return fmt.Sprintf(`%%mp3(samplerate=44100, stereo=true, bitrate=%d, id3v2=false)`, bitrate)
}

// L'ffmpeg di Debian non include HE-AAC: per l'HLS si usa sempre AAC-LC.
func hlsEncoder(h model.HlsStream) string {
	return fmt.Sprintf(`%%ffmpeg(format="mpegts", %%audio(codec="aac", samplerate=44100, channels=2, b="%dk"))`, h.Bitrate)
}

func section(b *strings.Builder, title, code string) {
	if strings.TrimSpace(code) != "" {
		fmt.Fprintf(b, "\n# --- Codice personalizzato: %s\n%s\n", title, strings.ReplaceAll(code, "\r", ""))
	}
}

func Generate(p Params) string {
	c := p.Station.Broadcast
	b := &strings.Builder{}
	w := func(f string, a ...any) { fmt.Fprintf(b, f+"\n", a...) }

	w("# Generato da OpenRegia: non modificare a mano, le modifiche verrebbero perse.")
	w("# Stazione: %s", Q(p.Station.Name))
	w(`settings.log.stdout := true
settings.log.file := false
settings.log.level := 3
settings.server.telnet := false
settings.server.socket := true
settings.server.socket.path := %s
settings.server.timeout := 30.
settings.frame.audio.samplerate := 44100
settings.request.prefetch := 1
settings.crossfade.assume_autocue := false
`, Q(p.SocketPath))
	section(b, "inizio", c.CustomTop)
	w(`
# ------------------------------------------------- dialogo con il gestionale
openregia_url = %s
openregia_key = %s

def openregia_post(~timeout=8., endpoint, payload) =
  try
    r = http.post(headers=[("Content-Type", "application/json"), ("X-OpenRegia-Key", openregia_key)], timeout=timeout, data=payload, "#{openregia_url}/#{endpoint}")
    if r.status_code == 200 then string.trim(r) else "" end
  catch err do
    log.important(label="openregia", "Il gestionale non risponde (#{endpoint}): #{err}")
    ""
  end
end

# ------------------------------------------------- AutoDJ
openregia_api_ok = ref(true)

def openregia_next() =
  uri = openregia_post("next", "{}")
  if uri == "" then
    null
  else
    request.create(resolve_metadata=false, uri)
  end
end

openregia_drop = ref(false)
autodj_queue = request.dynamic(id="autodj", prefetch=1, retry_delay=1., timeout=45., openregia_next)
autodj = amplify(id="autodj_gain", override="liq_amplify", 1., autodj_queue)`, Q(p.APIURL), Q(p.Station.ApiSecret))
	section(b, "prima delle dissolvenze", c.CustomBeforeFade)

	d := c.CrossfadeSeconds
	switch {
	case c.CrossfadeType == "none" || d <= 0:
		w(`
radio = (autodj:source)
def openregia_skip_autodj() = autodj_queue.skip() end`)
	default:
		w(`
# Le sigle non sfumano: entrano in coda al brano e lasciano partire subito il successivo.
def openregia_cross(old, new) =
  drop = openregia_drop()
  openregia_drop := false
  old_jingle = old.metadata["openregia_jingle"] == "1"
  new_jingle = new.metadata["openregia_jingle"] == "1"
  fade_len = %s
  incoming = if new_jingle or old_jingle then
    (new.source:source)
  else
    (fade.in(initial_metadata=new.metadata, duration=fade_len, new.source):source)
  end
  outgoing = if drop then
    # La diretta ha interrotto questo brano: non se ne riprende la coda.
    (amplify(0., old.source):source)
  elsif old_jingle then
    (old.source:source)
  else
    (fade.out(initial_metadata=old.metadata, duration=fade_len, old.source):source)
  end`, F(d*2/3))
		if c.CrossfadeType == "smart" {
			w(`  # Se uno dei due brani è molto forte la sovrapposizione suonerebbe confusa: si accosta.
  gap = abs(old.db_level - new.db_level)
  if not old_jingle and not new_jingle and (gap > 9. or (old.db_level > -12. and new.db_level > -12.)) then
    (sequence([outgoing, incoming]):source)
  else
    (add(normalize=false, [incoming, outgoing]):source)
  end
end`)
		} else {
			w(`  (add(normalize=false, [incoming, outgoing]):source)
end`)
		}
		w(`autodj_cross = cross(id="autodj_cross", duration=%s, openregia_cross, autodj)
radio = (autodj_cross:source)
def openregia_skip_autodj() = autodj_cross.skip() end`, F(d))
	}

	// ---------------------------------------------- emergenza
	w(`
# ------------------------------------------------- se il gestionale non risponde
openregia_emergency = ref(false)
openregia_missing = ref(0)
emergency = source.available(playlist(id="emergency", mode="randomize", reload_mode="watch", %s), {openregia_emergency()})
def openregia_watch() =
  if autodj_queue.is_ready() then
    openregia_missing := 0
    if openregia_emergency() then openregia_emergency := false end
  else
    openregia_missing := openregia_missing() + 1
    if openregia_missing() >= 5 then openregia_emergency := true end
  end
end
thread.run(every=2., openregia_watch)`, Q(p.Emergency))
	if p.Fallback != "" {
		w("courtesy = single(id=\"courtesy\", %s)", Q(p.Fallback))
	} else {
		w(`courtesy = blank(id="courtesy")`)
	}

	// ---------------------------------------------- flussi esterni
	names := []string{}
	for _, r := range p.Remotes {
		n := fmt.Sprintf("remote_%d", r.ID)
		names = append(names, n)
		w(`
# Ritrasmissione: %s
%s = input.http(id="%s", start=false, max_buffer=%s, poll_delay=5., timeout=10., %s)
server.register(namespace="openregia", "%s_on", fun(_) -> begin %s.start() "OK" end)
server.register(namespace="openregia", "%s_off", fun(_) -> begin %s.stop() "OK" end)`,
			Q(r.Name), n, n, F(max(r.RemoteBuffer, 5)), Q(r.RemoteURL), n, n, n, n)
	}

	section(b, "prima della diretta", c.CustomBeforeLive)

	// ---------------------------------------------- diretta
	buf := max(c.DJBuffer, 1)
	w(`
# ------------------------------------------------- diretta
# I DJ si collegano a OpenRegia, che inoltra qui l'audio già autenticato.
live = input.harbor(id="live", port=%d, user="source", password=%s, buffer=%s, max=%s, timeout=20., replay_metadata=true, "live")
openregia_live = ref(false)
# Finché il DJ è collegato un vuoto di rete resta silenzio: l'AutoDJ non si intromette.
hold = source.available(blank(id="hold"), {openregia_live()})

def openregia_to_live(old, new) =
  openregia_live := true
  openregia_drop := true
  thread.run(delay=3., fun() -> openregia_skip_autodj())
  (add(normalize=false, [(new:source), (fade.out(duration=2., old):source)]):source)
end
def openregia_plain(_, new) = (new:source) end
def openregia_smooth(old, new) =
  (add(normalize=false, [(fade.in(duration=1., new):source), (fade.out(duration=1.5, old):source)]):source)
end`, p.HarborPort, Q(p.Station.HarborPass), F(buf), F(buf*4+10))

	src := []string{"(live:source)", "(hold:source)"}
	tr := []string{"openregia_to_live", "openregia_plain"}
	for _, n := range names {
		src = append(src, "("+n+":source)")
		tr = append(tr, "openregia_smooth")
	}
	src = append(src, "radio", "(emergency:source)", "(courtesy:source)")
	tr = append(tr, "openregia_smooth", "openregia_plain", "openregia_plain")
	w(`radio = fallback(id="openregia", track_sensitive=false, transition_length=2.5, transitions=[%s], [%s])
radio = mksafe(id="safe", radio)`, strings.Join(tr, ", "), strings.Join(src, ", "))
	w(`live.on_disconnect(synchronous=false, fun() -> openregia_live := false)`)

	// ---------------------------------------------- trattamento audio
	switch c.Processing {
	case "soft":
		w(`
# Trattamento: naturale
radio = normalize(id="agc", target=-15., up=8., down=1., gain_min=-6., gain_max=6., radio)
radio = limit(id="limiter", threshold=-1.5, attack=5., release=80., radio)`)
	case "radio":
		w(`
# Trattamento: radio FM
radio = normalize(id="agc", target=-14., up=4., down=.5, gain_min=-8., gain_max=8., radio)
radio = compress(id="comp", threshold=-18., ratio=3., attack=15., release=180., knee=4., gain=4., radio)
radio = limit(id="limiter", threshold=-1., attack=3., release=60., radio)`)
	case "voice":
		w(`
# Trattamento: parlato
radio = filter.iir.butterworth.high(frequency=75., radio)
radio = compress(id="comp", threshold=-20., ratio=4., attack=8., release=150., knee=3., gain=5., radio)
radio = limit(id="limiter", threshold=-1.5, attack=3., release=60., radio)`)
	case "stereotool":
		if c.StereoToolLibrary != "" {
			w("\n# Trattamento: Stereo Tool\nradio = stereotool(library_file=%s, license_key=%s, preset=%s, radio)", Q(c.StereoToolLibrary), Q(c.StereoToolKey), Q(c.StereoToolPreset))
		}
	}

	if c.SilenceSeconds > 0 {
		w(`
# ------------------------------------------------- allarme silenzio
radio = blank.detect(id="silence", max_blank=%s, min_noise=1., threshold=-50., track_sensitive=false, radio)
radio.on_blank(synchronous=false, fun() -> ignore(openregia_post("silence", "{\"on\":true}")))
radio.on_noise(synchronous=false, fun() -> ignore(openregia_post("silence", "{\"on\":false}")))`, F(c.SilenceSeconds))
	}

	w(`
# ------------------------------------------------- informazioni sul brano
def openregia_feedback(m) =
  ignore(openregia_post("feedback", json.stringify(compact=true, m)))
end
radio.on_metadata(synchronous=false, openregia_feedback)

# Le sigle non cambiano il titolo mostrato agli ascoltatori.
openregia_last_meta = ref([])
def openregia_visible(m) =
  if m["openregia_jingle"] == "1" then
    openregia_last_meta()
  else
    clean = list.filter(fun(v) -> list.mem(fst(v), ["title", "artist", "album"]), m)
    openregia_last_meta := clean
    clean
  end
end
radio = metadata.map(id="visible", update=false, openregia_visible, radio)`)
	section(b, "prima delle uscite", c.CustomBeforeOutput)

	// ---------------------------------------------- uscite
	w("\n# ------------------------------------------------- uscite")
	for _, m := range p.Mounts {
		if m.RelayURL != "" {
			continue
		}
		w(`output.icecast(id="mount_%d", %s, host="127.0.0.1", port=%d, user="source", password=%s, mount=%s, encoding="UTF-8", send_icy_metadata=%t, public=false, radio)`,
			m.ID, encoder(m.Format, m.Bitrate), p.StreamPort, Q(p.Station.ApiSecret), Q("/"+p.Station.ShortName+"/"+m.Name), m.Format == "mp3" || m.Format == "aac" || m.Format == "aacplus")
	}
	for _, r := range p.Relays {
		if !r.EnableAutodj || r.SourceHost == "" {
			continue
		}
		user := r.SourceUser
		if user == "" {
			user = "source"
		}
		if r.Type == "icecast" {
			w(`output.icecast(id="relay_%d", %s, host=%s, port=%d, user=%s, password=%s, mount=%s, name=%s, genre=%s, public=%t, encoding="UTF-8", fallible=true, radio)`,
				r.ID, encoder(r.Format, r.Bitrate), Q(r.SourceHost), r.SourcePort, Q(user), Q(r.SourcePassword), Q("/"+strings.TrimPrefix(r.SourceMount, "/")), Q(p.Station.Name), Q(p.Station.Genre), r.IsPublic)
		} else {
			pass := r.SourcePassword
			if r.SourceUser != "" {
				pass = r.SourceUser + ":" + pass
			}
			if r.Type == "shoutcast2" && r.SourceMount != "" {
				pass += ":#" + strings.TrimPrefix(r.SourceMount, "#")
			}
			w(`output.shoutcast(id="relay_%d", %s, host=%s, port=%d, password=%s, name=%s, genre=%s, public=%t, encoding="UTF-8", fallible=true, radio)`,
				r.ID, encoder(r.Format, r.Bitrate), Q(r.SourceHost), r.SourcePort, Q(pass), Q(p.Station.Name), Q(p.Station.Genre), r.IsPublic)
		}
	}
	if p.Station.EnableHLS && len(p.HLS) > 0 {
		var s []string
		for _, h := range p.HLS {
			s = append(s, fmt.Sprintf("(%s, %s)", Q(h.Name), hlsEncoder(h)))
		}
		w(`output.file.hls(id="hls", playlist="live.m3u8", segment_duration=%s, segments=%d, segments_overhead=4, %s, [%s], radio)`,
			F(max(c.HLSSegment, 2)), max(c.HLSSegments, 3), Q(p.HLSDir), strings.Join(s, ",\n  "))
	}

	w(`
# ------------------------------------------------- comandi dal gestionale
server.register(namespace="openregia", "skip", fun(_) -> begin openregia_skip_autodj() "OK" end)
def openregia_refresh(_) =
  autodj_queue.set_queue([])
  autodj_queue.fetch()
  "OK"
end
server.register(namespace="openregia", "refresh", openregia_refresh)
server.register(namespace="openregia", "prepared", fun(_) -> string(list.length(autodj_queue.queue())))
server.register(namespace="openregia", "remaining", fun(_) -> string.float(autodj_queue.remaining()))
server.register(namespace="openregia", "status", fun(_) -> json.stringify({live=live.is_ready(), autodj=autodj_queue.is_ready(), emergency=openregia_emergency()}))
def openregia_live_meta(t) =
  live.insert_metadata([("title", t)])
  "OK"
end
server.register(namespace="openregia", "live_meta", openregia_live_meta)`)
	section(b, "fine", c.CustomBottom)
	return b.String()
}

// Annotate costruisce l'URI con i metadati del brano.
func Annotate(meta [][2]string, path string) string {
	esc := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", " ", "\r", " ")
	var parts []string
	for _, kv := range meta {
		if kv[1] != "" {
			parts = append(parts, kv[0]+"=\""+esc.Replace(kv[1])+"\"")
		}
	}
	return "annotate:" + strings.Join(parts, ",") + ":" + path
}
