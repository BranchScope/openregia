import { t } from '@/lib/i18n'
import { toast } from '@/ui'
import { handheld } from './camera'
import { loudest } from './meter'
import { VoiceChain } from './voice'
import type { VoiceSettings } from './voice'
// Mixing desk in the browser: microphone and two decks mixed into a single stream,
// sent to the server over a WebSocket. No program to install.

/** again: the line dropped during a live show, and the desk is connecting again by itself. */
export type MixState = 'idle' | 'connecting' | 'live' | 'again' | 'error'
export interface DeckTrack {
  id: string
  title: string
  artist: string
  src: string
  length?: number
}
export type Channel = 'mic' | 'a' | 'b'

/** A button that plays a jingle or an effect. */
export interface Pad {
  id: number
  media_id: number
  label: string
  title: string
  artist: string
  length: number
  color: string
  mode: 'once' | 'loop' | 'hold'
  volume: number
  duck: boolean
  midi: number
  audio: string
}
interface Playing {
  gain: GainNode
  duck: boolean
  length: number
  from: number // on the clock of the desk, 0 until it starts
  loop: boolean
  stop: () => void
}
const PATIENCE = 120_000 // how long a dropped live show tries to come back
const SHORT = 60 // seconds: up to here a jingle waits in memory, and starts the moment the button is pressed

export const mixerSupported = () => typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia
const mime = () => ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'].find((m) => MediaRecorder.isTypeSupported(m))

/** The desk open in this page, for what is outside of it. */
export const desk: { mixer: Mixer | null } = { mixer: null }

export class Mixer {
  ctx = new AudioContext({ latencyHint: 'interactive' })
  state: MixState = 'idle'
  error = ''
  since = 0
  micOn = false
  duck = true
  /** Brings a voice that is too quiet to the right volume. Phones need it: with everything else off, they record very low. */
  even = handheld()
  /** Guests hear the microphone of the host even when it is closed on air. */
  talk = false
  vol: Record<Channel, number> = { mic: 1, a: 1, b: 1 }
  onchange = () => {}
  onended = (_deck: 'a' | 'b') => {}

  private bus = this.ctx.createGain() // everything that goes on air
  private music = this.ctx.createGain() // the decks, lowered while someone talks
  private gains: Record<Channel, GainNode>
  private meters: Record<Channel | 'out', AnalyserNode>
  private limiter = this.ctx.createDynamicsCompressor()
  private dest = this.ctx.createMediaStreamDestination()
  readonly decks: Record<'a' | 'b', HTMLAudioElement>
  private mics = this.ctx.createGain() // the microphone as guests hear it
  private guests = new Map<string, { minus: MediaStreamAudioDestinationNode; gain: GainNode; others: GainNode; meter: AnalyserNode; on: boolean; source?: AudioNode; el?: HTMLAudioElement }>()
  private mic?: { stream: MediaStream; node: MediaStreamAudioSourceNode; split: ChannelSplitterNode }
  private sides: { gain: GainNode; meter: AnalyserNode }[] = [] // left and right of the microphone
  private voice = this.ctx.createGain() // the microphone in the center, at the right volume
  private tone = new VoiceChain(this.ctx) // noise removal and equalizer
  private fx = this.ctx.createGain() // jingles and effects of the buttons
  private sounds = new Map<number, Promise<AudioBuffer>>()
  private playing = new Map<number, Playing>()
  private lift = 1
  private heard = 0 // how loud the voice was lately
  private listen = 0
  private named = '' // the title written by the host
  private said = { artist: '', title: '' } // the one on air: it is said again if the line drops
  private rate = 256_000
  private lost = 0 // when the line dropped
  private retry = 0
  private rec?: MediaRecorder
  private ws?: WebSocket

  constructor() {
    // A phone call or another app stops the sound: come back as soon as it is allowed.
    this.ctx.onstatechange = () => this.state === 'live' && this.ctx.state !== 'running' && void this.ctx.resume().catch(() => undefined)
    const g = () => this.ctx.createGain()
    this.gains = { mic: g(), a: g(), b: g() }
    this.gains.mic.gain.value = 0
    this.mics.gain.value = 0
    const m = () => Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
    this.meters = { mic: m(), a: m(), b: m(), out: m() }
    Object.assign(this.limiter.threshold, { value: -3 })
    this.limiter.knee.value = 0
    this.limiter.ratio.value = 20
    this.limiter.attack.value = 0.003
    this.limiter.release.value = 0.1
    const deck = (k: 'a' | 'b') => {
      const el = new Audio()
      el.preload = 'auto'
      this.ctx.createMediaElementSource(el).connect(this.gains[k])
      this.gains[k].connect(this.music)
      this.gains[k].connect(this.meters[k])
      el.addEventListener('ended', () => this.onended(k))
      for (const e of ['play', 'pause', 'loadedmetadata']) el.addEventListener(e, () => this.onchange())
      return el
    }
    this.decks = { a: deck('a'), b: deck('b') }
    this.sides = [1, 0].map((v) => {
      const gain = g()
      gain.gain.value = v
      gain.connect(this.voice)
      return { gain, meter: m() }
    })
    this.voice.channelCount = 1
    this.voice.channelCountMode = 'explicit'
    this.voice.connect(this.tone.input)
    this.tone.output.connect(this.gains.mic)
    this.tone.output.connect(this.mics)
    this.tone.output.connect(this.meters.mic)
    if (this.tone.now.clean || this.tone.now.tone !== 'off') void this.tone.set(this.tone.now).catch(() => undefined)
    this.fx.connect(this.bus)
    this.fx.connect(this.ctx.destination)
    this.gains.mic.connect(this.bus)
    this.music.connect(this.bus)
    this.music.connect(this.ctx.destination) // headphones get the music only: hearing your own voice would echo
    this.bus.connect(this.limiter)
    this.limiter.connect(this.dest)
    this.limiter.connect(this.meters.out)
  }

  private ramp(p: AudioParam, v: number, s = 0.08) {
    p.cancelScheduledValues(this.ctx.currentTime)
    p.setTargetAtTime(v, this.ctx.currentTime, s)
  }
  /** Everything that goes on air. */
  get air() {
    return this.dest.stream
  }
  /** Whether somebody is talking to the listeners. */
  voices() {
    return this.micOn || [...this.guests.values()].some((g) => g.on)
  }
  private apply() {
    this.ramp(this.gains.mic.gain, this.micOn ? this.vol.mic : 0, 0.02)
    this.ramp(this.mics.gain, this.micOn || this.talk ? this.vol.mic : 0, 0.02)
    this.ramp(this.music.gain, (this.voices() && this.duck) || [...this.playing.values()].some((p) => p.duck) ? 0.22 : 1, 0.15)
    this.onchange()
  }
  setVol(c: Channel, v: number) {
    this.vol[c] = v
    if (c === 'mic') this.apply()
    else this.ramp(this.gains[c].gain, v, 0.03)
    this.onchange()
  }
  setDuck(v: boolean) {
    this.duck = v
    this.apply()
  }
  async setMic(on: boolean, deviceId?: string) {
    if (on && !this.mic) await this.openMic(deviceId)
    this.micOn = on
    this.apply()
  }
  async openMic(deviceId?: string) {
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: { deviceId: deviceId ? { exact: deviceId } : undefined, echoCancellation: false, noiseSuppression: false, autoGainControl: false } })
    } catch (e: any) {
      throw new Error(e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use') : e.name === 'NotFoundError' ? t('i_cant_find_a_microphone') : t('the_microphone_isnt_available_another_program'))
    }
    this.mic?.split.disconnect()
    this.mic?.node.disconnect()
    this.mic?.stream.getTracks().forEach((track) => track.stop())
    const node = this.ctx.createMediaStreamSource(stream)
    const split = this.ctx.createChannelSplitter(2)
    node.connect(split)
    this.sides.forEach((x, i) => {
      split.connect(x.gain, i)
      split.connect(x.meter, i)
    })
    this.mic = { stream, node, split }
    clearInterval(this.listen)
    this.listen = window.setInterval(() => this.center(), 100)
  }
  /** Many microphones only fill the left channel (iPhones do): the voice goes to the center, whichever side it comes from. */
  private center() {
    const [l, r] = this.sides.map((x) => loudest(x.meter))
    const most = Math.max(l, r)
    if (most < 0.004) return // silence says nothing
    const both = Math.min(l, r) > most * 0.05
    this.ramp(this.sides[0].gain.gain, both ? 0.5 : l > r ? 1 : 0)
    this.ramp(this.sides[1].gain.gain, both ? 0.5 : l > r ? 0 : 1)
    this.heard = Math.max(both ? (l + r) / 2 : most, this.heard * 0.97)
    const want = this.even ? Math.min(16, Math.max(1, 0.4 / this.heard)) : 1
    this.lift += (want - this.lift) * (want < this.lift ? 0.6 : 0.06) // quick to lower, slow to raise
    this.ramp(this.voice.gain, this.lift)
  }
  setEven(v: boolean) {
    this.even = v
    this.onchange()
  }

  async setTalk(on: boolean, deviceId?: string) {
    if (on && !this.mic) await this.openMic(deviceId)
    this.talk = on
    this.apply()
  }

  // ---- how the voice sounds
  get sounding() {
    return this.tone.now
  }
  async setTone(v: VoiceSettings) {
    try {
      await this.tone.set(v)
    } catch {
      toast(t('this_browser_cannot_remove_the_noise'), 'error')
    }
    this.onchange()
  }
  /** Records the voice for a few seconds as it would go on air, and plays it back in the headphones only. */
  async hearMe(seconds = 5, deviceId?: string, step = (_: 'talk' | 'listen') => {}) {
    if (!this.mic) await this.openMic(deviceId)
    const to = this.ctx.createMediaStreamDestination()
    this.tone.output.connect(to)
    const rec = new MediaRecorder(to.stream, { mimeType: mime(), audioBitsPerSecond: 256_000 })
    const parts: Blob[] = []
    rec.ondataavailable = (e) => parts.push(e.data)
    const over = new Promise((ok) => (rec.onstop = ok))
    rec.start()
    step('talk')
    await new Promise((ok) => setTimeout(ok, seconds * 1000))
    rec.stop()
    await over
    this.tone.output.disconnect(to)
    step('listen')
    const src = this.ctx.createBufferSource()
    src.buffer = await this.ctx.decodeAudioData(await new Blob(parts).arrayBuffer())
    src.connect(this.ctx.destination)
    src.start()
    await new Promise((ok) => (src.onended = ok))
  }

  // ---- buttons with jingles and effects
  private sound(p: Pad): Promise<AudioBuffer> {
    let b = this.sounds.get(p.media_id)
    if (!b) {
      b = fetch(p.audio)
        .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(t('the_jingle_did_not_load')))))
        .then((x) => this.ctx.decodeAudioData(x))
      b.catch(() => this.sounds.delete(p.media_id))
      this.sounds.set(p.media_id, b)
    }
    return b
  }
  /** Gets the short ones ready, so they start without waiting. */
  prepare(pads: Pad[]) {
    for (const p of pads) if (p.length <= SHORT) void this.sound(p).catch(() => undefined)
    for (const id of this.sounds.keys()) if (!pads.some((p) => p.media_id === id)) this.sounds.delete(id)
  }
  async press(p: Pad) {
    const was = this.playing.get(p.id)
    was?.stop()
    if (was && p.mode === 'loop') return
    const gain = this.ctx.createGain()
    gain.gain.value = p.volume
    gain.connect(this.fx)
    let halt = () => {}
    const x: Playing = {
      gain,
      duck: p.duck,
      length: p.length,
      from: 0,
      loop: p.mode === 'loop',
      stop: () => {
        if (this.playing.get(p.id) !== x) return
        this.playing.delete(p.id)
        this.ramp(gain.gain, 0, 0.015)
        setTimeout(() => (halt(), gain.disconnect()), 120)
        this.apply()
      },
    }
    this.playing.set(p.id, x)
    this.apply()
    try {
      if (p.length <= SHORT) {
        const buffer = await this.sound(p)
        if (this.playing.get(p.id) !== x) return // the button was released before it was ready
        const src = Object.assign(this.ctx.createBufferSource(), { buffer, loop: x.loop })
        src.connect(gain)
        src.onended = () => x.stop()
        halt = () => src.stop()
        src.start()
        x.length = buffer.duration
      } else {
        const el = Object.assign(new Audio(p.audio), { loop: x.loop })
        const src = this.ctx.createMediaElementSource(el)
        src.connect(gain)
        halt = () => (el.pause(), el.removeAttribute('src'), src.disconnect())
        el.onended = () => x.stop()
        await el.play()
      }
      x.from = this.ctx.currentTime
    } catch (e: any) {
      const on = this.playing.get(p.id) === x
      x.stop()
      if (on) toast(e.message, 'error')
    }
    this.onchange()
  }
  release(p: Pad) {
    if (p.mode === 'hold') this.playing.get(p.id)?.stop()
  }
  hush() {
    for (const p of [...this.playing.values()]) p.stop()
  }
  isPlaying(id?: number) {
    return id === undefined ? this.playing.size > 0 : this.playing.has(id)
  }
  /** How much of a jingle is left, from 1 to 0. */
  padLeft(id: number): number {
    const p = this.playing.get(id)
    if (!p) return 0
    if (!p.from || !p.length) return 1
    const at = (this.ctx.currentTime - p.from) / p.length
    return 1 - (p.loop ? at % 1 : Math.min(1, at))
  }

  // ---- guests. Each one gets everything except their own voice, or it would come back to them as an echo.
  guest(id: string): MediaStream {
    this.dropGuest(id)
    const minus = this.ctx.createMediaStreamDestination()
    const gain = this.ctx.createGain() // on air
    const others = this.ctx.createGain() // to the other guests and to the headphones of the host, on air or not
    gain.gain.value = 0
    const meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
    gain.connect(this.bus)
    others.connect(this.ctx.destination)
    this.music.connect(minus)
    this.mics.connect(minus)
    this.fx.connect(minus)
    for (const g of this.guests.values()) {
      g.others.connect(minus)
      others.connect(g.minus)
    }
    this.guests.set(id, { minus, gain, others, meter, on: false })
    return minus.stream
  }
  /** The voice of a guest has arrived. */
  plug(id: string, stream: MediaStream) {
    const g = this.guests.get(id)
    if (!g) return
    g.source?.disconnect()
    // Chrome gives silence to the desk unless something else is playing the same voice, even if muted.
    g.el = Object.assign(new Audio(), { muted: true, srcObject: stream })
    void g.el.play().catch(() => undefined)
    g.source = this.ctx.createMediaStreamSource(stream)
    for (const n of [g.gain, g.others, g.meter]) g.source.connect(n)
  }
  setGuest(id: string, on: boolean, vol: number) {
    const g = this.guests.get(id)
    if (!g) return
    g.on = on
    this.ramp(g.gain.gain, on ? vol : 0, 0.02)
    this.ramp(g.others.gain, vol, 0.02)
    this.apply()
  }
  dropGuest(id: string) {
    const g = this.guests.get(id)
    if (!g) return
    this.guests.delete(id)
    g.source?.disconnect()
    g.gain.disconnect()
    g.others.disconnect()
    this.music.disconnect(g.minus)
    this.mics.disconnect(g.minus)
    this.fx.disconnect(g.minus)
    for (const x of this.guests.values()) x.others.disconnect(g.minus)
    if (g.el) g.el.srcObject = null
    this.apply()
  }

  /** Peak level from 0 to 1. */
  level(c: Channel | 'out'): number {
    return loudest(this.meters[c])
  }
  guestLevel(id: string): number {
    const g = this.guests.get(id)
    return g ? loudest(g.meter) : 0
  }
  load(k: 'a' | 'b', track: DeckTrack | null) {
    const el = this.decks[k]
    if (track) el.src = track.src
    else {
      el.pause()
      el.removeAttribute('src')
      el.load()
    }
  }

  /** Whether the track interrupted by the live show goes on when it ends. It can change until then. */
  resumes?: boolean
  resume(on: boolean) {
    this.resumes = on
    this.onchange()
    if (this.ws?.readyState === 1 && this.state === 'live') this.ws.send(JSON.stringify({ type: 'after', after: on ? 'resume' : 'next' }))
  }
  async live(url: string, user = '', password = '') {
    await this.ctx.resume()
    this.since = this.lost = 0
    this.said = { artist: '', title: this.named }
    this.rate = 256_000
    this.set('connecting')
    this.dial(url, user, password)
  }
  private dial(url: string, user: string, password: string, tries = 0) {
    const ws = new WebSocket(url.replace(/^http/, 'ws'))
    this.ws = ws
    let ended = '' // why the server does not want us anymore
    let refused = ''
    const over = () => {
      if (this.ws !== ws) return
      this.hang()?.close()
      const was = this.state
      const why = refused || t('the_live_show_was_closed')
      if (was === 'live') {
        this.lost = Date.now()
        tries = 0
      }
      if (was === 'connecting') return this.set('error', refused || t('the_server_didnt_answer_try_again'))
      if (ended || Date.now() - this.lost > PATIENCE) return this.set('error', ended || why)
      this.retry = window.setTimeout(() => this.dial(url, user, password, tries + 1), Math.min(15_000, 500 * 2 ** tries))
      this.set('again')
    }
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', user, password, again: this.state === 'again', after: this.resumes === undefined ? '' : this.resumes ? 'resume' : 'next' }))
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data)
      if (m.type === 'ready') {
        this.resumes ??= m.after !== 'next'
        this.record(ws, over)
      }
      if (m.type === 'error') refused = m.message
      if (m.type === 'ended' && !m.again) ended = t('the_live_show_was_closed')
      if (m.type === 'after' && this.resumes && !m.back) {
        this.resumes = false
        this.onchange()
        toast(t('that_track_is_gone_a_new'))
      }
    }
    ws.onclose = over
  }
  private record(ws: WebSocket, over: () => void) {
    const type = mime()
    if (!type) {
      this.hang()?.close()
      return this.set('error', t('this_browser_cant_record_audio'))
    }
    const rec = new MediaRecorder(this.dest.stream, { mimeType: type, audioBitsPerSecond: this.rate })
    rec.ondataavailable = (e) => {
      if (!e.data.size || ws.readyState !== 1) return
      ws.send(e.data)
      if (ws.bufferedAmount < this.rate) return
      // Eight seconds are waiting: the line is stuck or too slow. A new connection starts from now, and weighs less.
      this.rate = Math.max(96_000, this.rate / 2)
      over()
    }
    rec.start(100) // small pieces: any waiting here is delay on air
    this.rec = rec
    this.since ||= Date.now()
    this.set('live')
    this.tell()
  }
  /** Leaves the connection and what was feeding it. */
  private hang() {
    const ws = this.ws
    this.ws = undefined
    clearTimeout(this.retry)
    if (this.rec?.state === 'recording') this.rec.stop()
    this.rec = undefined
    return ws
  }
  /** The title the host writes. Before going live it waits. */
  name(title: string) {
    this.named = title.trim()
    this.title('', this.named)
  }
  title(artist: string, title: string) {
    if (!this.onAir) return
    this.said = { artist, title }
    this.tell()
  }
  private tell() {
    if (this.said.title && this.ws?.readyState === 1 && this.state === 'live') this.ws.send(JSON.stringify({ type: 'title', ...this.said }))
  }
  stop() {
    const ws = this.hang()
    if (ws?.readyState === 1) {
      ws.send(JSON.stringify({ type: 'stop' }))
      setTimeout(() => ws.close(), 1500)
    } else ws?.close()
    this.set('idle')
  }
  /** Live, or about to be again. */
  get onAir() {
    return this.state === 'live' || this.state === 'again'
  }
  private set(s: MixState, error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close() {
    this.stop()
    clearInterval(this.listen)
    this.mic?.stream.getTracks().forEach((track) => track.stop())
    this.load('a', null)
    this.load('b', null)
    void this.ctx.close()
  }
}
