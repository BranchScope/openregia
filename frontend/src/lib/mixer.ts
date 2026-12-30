import { t } from '@/lib/i18n'
// Mixing desk in the browser: microphone and two decks mixed into a single stream,
// sent to the server over a WebSocket. No program to install.

export type MixState = 'idle' | 'connecting' | 'live' | 'error'
export interface DeckTrack {
  id: string
  title: string
  artist: string
  src: string
  length?: number
}
export type Channel = 'mic' | 'a' | 'b'

export const mixerSupported = () => typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia
const mime = () => ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'].find((m) => MediaRecorder.isTypeSupported(m))

export class Mixer {
  ctx = new AudioContext({ latencyHint: 'interactive' })
  state: MixState = 'idle'
  error = ''
  since = 0
  micOn = false
  duck = true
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
  private mic?: { stream: MediaStream; node: MediaStreamAudioSourceNode }
  private rec?: MediaRecorder
  private ws?: WebSocket

  constructor() {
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
    this.ramp(this.music.gain, this.voices() && this.duck ? 0.22 : 1, 0.15)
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
    this.mic?.node.disconnect()
    this.mic?.stream.getTracks().forEach((track) => track.stop())
    const node = this.ctx.createMediaStreamSource(stream)
    // Microphones often only fill the left channel: bring them to the center.
    node.channelCount = 1
    node.channelCountMode = 'explicit'
    node.connect(this.gains.mic)
    node.connect(this.mics)
    node.connect(this.meters.mic)
    this.mic = { stream, node }
  }

  async setTalk(on: boolean, deviceId?: string) {
    if (on && !this.mic) await this.openMic(deviceId)
    this.talk = on
    this.apply()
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
    for (const x of this.guests.values()) x.others.disconnect(g.minus)
    if (g.el) g.el.srcObject = null
    this.apply()
  }

  /** Peak level from 0 to 1. */
  level(c: Channel | 'out'): number {
    return this.peak(this.meters[c])
  }
  guestLevel(id: string): number {
    const g = this.guests.get(id)
    return g ? this.peak(g.meter) : 0
  }
  private peak(m: AnalyserNode): number {
    const b = new Float32Array(m.fftSize)
    m.getFloatTimeDomainData(b)
    let p = 0
    for (const x of b) p = Math.max(p, Math.abs(x))
    return Math.min(1, p)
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

  async live(url: string, user = '', password = '') {
    await this.ctx.resume()
    this.set('connecting')
    const ws = new WebSocket(url.replace(/^http/, 'ws'))
    this.ws = ws
    let ended = ''
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', user, password }))
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data)
      if (m.type === 'ready') this.record(ws)
      if (m.type === 'error') ended = m.message
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      const was = this.state
      this.rec?.state === 'recording' && this.rec.stop()
      this.rec = undefined
      this.ws = undefined
      if (ended) this.set('error', ended)
      else if (was === 'connecting') this.set('error', t('the_server_didnt_answer_try_again'))
      else if (was === 'live') this.set('error', t('the_live_show_was_closed'))
    }
  }
  private record(ws: WebSocket) {
    const type = mime()
    if (!type) {
      ws.close()
      return this.set('error', t('this_browser_cant_record_audio'))
    }
    const rec = new MediaRecorder(this.dest.stream, { mimeType: type, audioBitsPerSecond: 256_000 })
    rec.ondataavailable = (e) => e.data.size && ws.readyState === 1 && ws.send(e.data)
    rec.start(100) // small pieces: any waiting here is delay on air
    this.rec = rec
    this.since = Date.now()
    this.set('live')
  }
  title(artist: string, title: string) {
    if (this.ws?.readyState === 1 && this.state === 'live') this.ws.send(JSON.stringify({ type: 'title', artist, title }))
  }
  stop() {
    const ws = this.ws
    this.ws = undefined
    this.rec?.state === 'recording' && this.rec.stop()
    this.rec = undefined
    if (ws?.readyState === 1) {
      ws.send(JSON.stringify({ type: 'stop' }))
      setTimeout(() => ws.close(), 1500)
    } else ws?.close()
    this.set('idle')
  }
  private set(s: MixState, error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close() {
    this.stop()
    this.mic?.stream.getTracks().forEach((track) => track.stop())
    this.load('a', null)
    this.load('b', null)
    void this.ctx.close()
  }
}
