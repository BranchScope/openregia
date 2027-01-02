import { t } from '@/lib/i18n'
import { toast } from '@/ui'
import { BedPlayer } from './bed-player'
import { Player } from './deck'
import { Line, PIECE } from './line'
import type { LineView } from './line'
import { Earpiece, dated, toneWanted } from './booth'
import type { Booth, BoothView } from './booth'
import { loudest } from './meter'
import { Phones } from './headphones'
import { Strip } from './strip'
import { safetyAsked, thrownAway } from './safety'
import { handheld } from './where'
import type { Safety } from './safety'
import { Share } from './share'
import { VoiceChain } from './voice'
import type { VoiceSettings } from './voice'
// Mixing desk in the browser: microphone and two decks mixed into a single stream,
// sent to the server over a WebSocket. No program to install.

/** again: the line dropped during a live show, and the desk is connecting again by itself. next: they are ready to take the place of who
 * is live, and what leaves from here is not heard yet. */
export type MixState = 'idle' | 'connecting' | 'next' | 'live' | 'again' | 'error'
export interface DeckTrack {
  id: string
  title: string
  artist: string
  src: string
  length?: number
  sings?: number // the second at which the singing starts, when it is known
  note?: string // what the team wrote about it
}
export type Channel = 'mic' | 'a' | 'b'
export type Side = 'a' | 'b'
/** Those of the full mixer. */
export type Lane = Channel | 'fx' | 'guests'
/** What is on a deck, and what comes after it. */
export interface DeckState {
  list: DeckTrack[]
  cur: DeckTrack | null
  auto: boolean
}
/** What the desk shows and does. It is the same for who sits beside the host, in another city: see beside.ts. */
export interface Table {
  readonly state: MixState
  readonly error: string
  readonly since: number
  readonly onAir: boolean
  readonly resumes?: boolean
  /** Only with a line that may drop: see line.ts. */
  readonly line?: LineView
  readonly duck: boolean
  readonly vol: Record<Channel, number>
  readonly deck: Record<Side, DeckState>
  at(k: Side): number
  len(k: Side): number
  plays(k: Side): boolean
  add(k: Side, track: DeckTrack): void
  next(k: Side): void
  play(k: Side): void
  pause(k: Side): void
  seek(k: Side, at: number): void
  setAuto(k: Side, on: boolean): void
  drop(k: Side, i: number): void
  setVol(c: Channel, v: number): void
  setDuck(on: boolean): void
  readonly safety?: Safety
  rescue(): void
  /** Who directs the show from another place, and what they say. */
  readonly booth?: Booth
  answer(id: number, yes: boolean): void
  summon(): void
  level(c: Channel | 'out'): number
  prepare(pads: Pad[]): void
  press(p: Pad): Promise<void>
  release(p: Pad): void
  hush(): void
  isPlaying(id?: number): boolean
  padLeft(id: number): number
  name(title: string): void
  resume(on: boolean): void
  stop(): void
}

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
const AGAIN = -1 // the button that is not there: a piece of the show that goes on air again
const CLOSED = 0.1 // the volume of a deck that nobody hears

export const mixerSupported = () => typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia
export const mime = () => ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'].find((m) => MediaRecorder.isTypeSupported(m))

/** The seconds of reserve that this device was given. Phones have some from the start: their line is the one that drops. */
export function lineHeld() {
  const v = localStorage.getItem('regia-line')
  return v === null ? (handheld() ? 4 : 0) : Math.min(20, Math.max(0, +v || 0))
}

/** The desk open in this page, for what is outside of it. */
export const desk: { mixer: Mixer | null } = { mixer: null }

/** Here the windows of this browser say that one of them is on air: nobody practices beside their own live show. */
const windows = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('openregia-air')
if (windows) windows.onmessage = (e) => e.data === 'who' && desk.mixer?.onAir && windows.postMessage('me')

export class Mixer implements Table {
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
  /** The desk of the practice studio: whatever asks for it, it does not go on air. */
  practice = false
  readonly deck: Record<Side, DeckState> = { a: { list: [], cur: null, auto: true }, b: { list: [], cur: null, auto: true } }

  private bus = this.ctx.createGain() // everything that goes on air
  private music = this.ctx.createGain() // the decks, lowered while someone talks
  private gains: Record<Channel, GainNode>
  private meters: Record<Channel | 'out', AnalyserNode>
  private limiter = this.ctx.createDynamicsCompressor()
  private dest = this.ctx.createMediaStreamDestination()
  readonly players: Record<Side, Player>
  /** The knobs of each channel, and what the host hears: see strip.ts and phones.ts. */
  readonly strips: Record<Lane, Strip>
  readonly phones: Phones
  private unsaid: Partial<Record<Side, boolean>> = {} // tracks that only the host hears for now
  private crowd?: MediaStreamAudioDestinationNode // see together
  private lone?: MediaStreamAudioDestinationNode // see alone
  private mics = this.ctx.createGain() // the microphone as guests hear it
  private guests = new Map<string, { minus: MediaStreamAudioDestinationNode; gain: GainNode; others: GainNode; meter: AnalyserNode; on: boolean; linked: boolean; source?: AudioNode; el?: HTMLAudioElement }>()
  private mic?: { stream: MediaStream; node: MediaStreamAudioSourceNode; split: ChannelSplitterNode }
  private sides: { gain: GainNode; meter: AnalyserNode }[] = [] // left and right of the microphone
  private voice = this.ctx.createGain() // the microphone in the center, at the right volume
  readonly share = new Share(this.ctx, this.bus) // the voices on air, when they balance themselves
  private tone = new VoiceChain(this.ctx) // noise removal and equalizer
  private fx = this.ctx.createGain() // jingles and effects of the buttons
  private sounds = new Map<number, Promise<AudioBuffer>>()
  private playing = new Map<number, Playing>()
  private shared?: MediaStreamAudioSourceNode // see bring
  readonly beds: BedPlayer // music that lasts as long as who talks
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
  private wire?: Line
  private turn = Promise.resolve() // pieces of the recording, in order
  private leaving = 0 // seconds of the last show that are still here
  /** Seconds of reserve before the listeners hear, for a line that drops. 0: a steady one, with nothing in between. */
  held = lineHeld()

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
    const s = () => new Strip(this.ctx)
    this.strips = { a: s(), b: s(), mic: s(), fx: s(), guests: s() }
    this.phones = new Phones(this.ctx, { a: this.strips.a.output, b: this.strips.b.output })
    const deck = (k: Side) => {
      const el = new Player(this.ctx)
      el.out.connect(this.strips[k].input)
      this.strips[k].output.connect(this.gains[k])
      this.gains[k].connect(this.music)
      this.gains[k].connect(this.meters[k])
      el.addEventListener('ended', () => this.next(k, this.deck[k].auto))
      for (const e of ['play', 'pause', 'loadedmetadata', 'ready', 'change']) el.addEventListener(e, () => this.onchange())
      return el
    }
    this.players = { a: deck('a'), b: deck('b') }
    this.sides = [1, 0].map((v) => {
      const gain = g()
      gain.gain.value = v
      gain.connect(this.voice)
      return { gain, meter: m() }
    })
    this.voice.channelCount = 1
    this.voice.channelCountMode = 'explicit'
    this.voice.connect(this.tone.input)
    this.tone.output.connect(this.strips.mic.input)
    for (const n of [this.gains.mic, this.mics, this.meters.mic]) this.strips.mic.output.connect(n)
    if (this.tone.now.clean || this.tone.now.tone !== 'off') void this.tone.set(this.tone.now).catch(() => undefined)
    this.beds = new BedPlayer(this.ctx, this.strips.fx.input, () => this.voices(), () => this.onchange())
    this.strips.fx.output.connect(this.fx)
    this.strips.guests.output.connect(this.bus)
    this.fx.connect(this.bus)
    this.fx.connect(this.phones.program)
    this.share.add(this.gains.mic)
    this.music.connect(this.bus)
    this.music.connect(this.phones.program) // headphones get the music only: hearing your own voice would echo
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
  /** The same, for what listens to it in this page. */
  get program(): AudioNode {
    return this.limiter
  }
  /** The voice of the host as it is in there, without the rest. */
  spoken(): MediaStream {
    const to = new MediaStreamAudioDestinationNode(this.ctx, { channelCount: 1 })
    this.gains.mic.connect(to)
    return to.stream
  }
  /** Whether somebody is talking to the listeners. */
  voices() {
    return this.micOn || [...this.guests.values()].some((g) => g.on)
  }
  private apply() {
    this.ramp(this.gains.mic.gain, this.micOn ? this.vol.mic : 0, 0.02)
    this.ramp(this.mics.gain, this.micOn || this.talk ? this.vol.mic : 0, 0.02)
    this.ramp(this.music.gain, (this.voices() && this.duck) || [...this.playing.values()].some((p) => p.duck) ? 0.22 : 1, 0.15)
    this.beds.heard()
    this.onchange()
  }
  setVol(c: Channel, v: number) {
    this.vol[c] = v
    if (c === 'mic') this.apply()
    else {
      this.ramp(this.gains[c].gain, v, 0.03)
      if (this.unsaid[c] && v > CLOSED && this.plays(c)) this.announce(c)
    }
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
    this.say({ type: 'mic', on })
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
    stream.getAudioTracks()[0].onended = () => { // unplugged, or taken by a call: it never comes back by itself
      if (this.mic?.stream !== stream) return
      split.disconnect()
      node.disconnect()
      this.mic = undefined
      void this.setMic(false)
      toast(t('the_microphone_was_disconnected'), 'error')
    }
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

  /** The sound of what the host shows in the video, for instance a clip in another tab. The host hears it there already. */
  bring(stream: MediaStream | null) {
    this.shared?.disconnect()
    this.shared = stream ? this.ctx.createMediaStreamSource(stream) : undefined
    this.shared?.connect(this.bus)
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
    this.strips.mic.output.connect(to)
    const rec = new MediaRecorder(to.stream, { mimeType: mime(), audioBitsPerSecond: 256_000 })
    const parts: Blob[] = []
    rec.ondataavailable = (e) => parts.push(e.data)
    const over = new Promise((ok) => (rec.onstop = ok))
    rec.start()
    step('talk')
    await new Promise((ok) => setTimeout(ok, seconds * 1000))
    rec.stop()
    await over
    this.strips.mic.output.disconnect(to)
    step('listen')
    const src = this.ctx.createBufferSource()
    src.buffer = await this.ctx.decodeAudioData(await new Blob(parts).arrayBuffer())
    src.connect(this.ctx.destination)
    src.start()
    await new Promise((ok) => (src.onended = ok))
  }

  // ---- buttons with jingles and effects
  sound(p: Pad): Promise<AudioBuffer> {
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
  private pads: Pad[] = []
  prepare(pads: Pad[]) {
    this.pads = pads
    for (const p of pads) if (p.length <= SHORT) void this.sound(p).catch(() => undefined)
    for (const id of this.sounds.keys()) if (!pads.some((p) => p.media_id === id)) this.sounds.delete(id)
  }
  /** What was pressed on a keypad, or at home: see core/home.go. */
  private outside(m: { [k: string]: any }) {
    const p = m.do === 'pad' && this.pads.find((x) => x.id === m.pad)
    if (m.do === 'mic') void this.setMic(!this.micOn).catch(() => undefined)
    else if (p) void this.press(p)
  }
  async press(p: Pad) {
    const was = this.playing.get(p.id)
    was?.stop()
    if (was && p.mode === 'loop') return
    const gain = this.ctx.createGain()
    gain.gain.value = p.volume
    gain.connect(this.strips.fx.input)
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
  /** Puts a sound that is already here on air, once. */
  async again(buffer: AudioBuffer) {
    this.sounds.set(AGAIN, Promise.resolve(buffer))
    await this.press({ id: AGAIN, media_id: AGAIN, label: '', title: '', artist: '', length: 0, color: '', mode: 'once', volume: 1, duck: true, midi: 0, audio: '' })
    this.sounds.delete(AGAIN)
  }
  get againPlays() {
    return this.playing.has(AGAIN)
  }
  againStop() {
    this.playing.get(AGAIN)?.stop()
  }
  release(p: Pad) {
    if (p.mode === 'hold') this.playing.get(p.id)?.stop()
  }
  hush() {
    for (const p of [...this.playing.values()]) p.stop()
    this.beds.stop()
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

  // ---- guests. Those who are reached through the server all get the same sound, and the server adds the others to it.
  /** What is sent to them: everything except their voices. */
  get together(): MediaStream {
    if (!this.crowd) {
      this.crowd = this.ctx.createMediaStreamDestination()
      for (const n of [this.music, this.mics, this.fx]) n.connect(this.crowd)
      for (const g of this.guests.values()) if (!g.linked) g.others.connect(this.crowd)
    }
    return this.crowd.stream
  }
  /** The voice of the host, without anything else. */
  get alone(): MediaStream {
    if (!this.lone) {
      this.lone = this.ctx.createMediaStreamDestination()
      this.mics.connect(this.lone)
    }
    return this.lone.stream
  }
  /** Whether the server gives the voice of a guest to the others, or it must be mixed here. */
  link(id: string, on: boolean) {
    const g = this.guests.get(id)
    if (!g || g.linked === on) return
    g.linked = on
    if (this.crowd) on ? g.others.disconnect(this.crowd) : g.others.connect(this.crowd)
  }
  // Each of the other guests gets everything except their own voice, or it would come back to them as an echo.
  guest(id: string): MediaStream {
    this.dropGuest(id)
    const minus = this.ctx.createMediaStreamDestination()
    const gain = this.ctx.createGain() // on air
    const others = this.ctx.createGain() // to the other guests and to the headphones of the host, on air or not
    gain.gain.value = 0
    const meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
    this.share.add(gain, this.strips.guests.input)
    others.connect(this.phones.program)
    this.music.connect(minus)
    this.mics.connect(minus)
    this.fx.connect(minus)
    for (const g of this.guests.values()) {
      g.others.connect(minus)
      others.connect(g.minus)
    }
    if (this.crowd) others.connect(this.crowd)
    this.guests.set(id, { minus, gain, others, meter, on: false, linked: false })
    return minus.stream
  }
  /** The voice of a guest has arrived. */
  plug(id: string, stream: MediaStream) {
    const g = this.guests.get(id)
    if (!g) return
    g.source?.disconnect()
    g.el?.pause()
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
    this.share.drop(g.gain)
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

  // ---- the decks
  at(k: Side) {
    return this.players[k].currentTime
  }
  len(k: Side) {
    const n = this.players[k].duration
    return isFinite(n) ? n : (this.deck[k].cur?.length ?? 0)
  }
  plays(k: Side) {
    return !!this.deck[k].cur && !this.players[k].paused
  }
  add(k: Side, track: DeckTrack) {
    if (this.deck[k].cur) this.deck[k].list = [...this.deck[k].list, track]
    else this.load(k, track)
    this.onchange()
  }
  next(k: Side, play = this.plays(k)) {
    const [track, ...rest] = this.deck[k].list
    this.deck[k].list = rest
    this.load(k, track ?? null)
    if (track && play) this.play(k)
    this.onchange()
  }
  play(k: Side) {
    const x = this.deck[k].cur
    if (!x) return
    void this.players[k].play().catch(() => undefined)
    // In the headphones of the host and nowhere else: listeners read its title once they hear it.
    if (this.phones.on[k] && this.vol[k] <= CLOSED) this.unsaid[k] = true
    else this.announce(k)
  }
  private announce(k: Side) {
    const x = this.deck[k].cur
    this.unsaid[k] = false
    if (x) this.title(x.artist, x.title)
  }
  /** Listens to a deck in the headphones. One that is still is closed on air: who prepares a track does not want it heard. */
  hear(k: Side, on: boolean) {
    this.phones.hear(k, on)
    if (on && !this.plays(k) && this.vol[k] > CLOSED) this.setVol(k, 0)
    this.onchange()
  }
  /** To a point of the track. A deck that is still begins to play from there. */
  async jump(k: Side, at: number, keep: boolean) {
    await this.players[k].jump(at, keep)
    if (!this.plays(k)) this.play(k)
  }
  pause(k: Side) {
    this.players[k].pause()
  }
  seek(k: Side, at: number) {
    this.players[k].currentTime = at
    this.onchange()
  }
  setAuto(k: Side, on: boolean) {
    this.deck[k].auto = on
    this.onchange()
  }
  drop(k: Side, i: number) {
    this.deck[k].list = this.deck[k].list.filter((_, j) => j !== i)
    this.onchange()
  }
  private load(k: Side, track: DeckTrack | null) {
    this.deck[k].cur = track
    this.players[k].open(track?.src ?? '', track?.length)
  }

  // ---- the key that saves who talks: see safety.ts
  safety?: Safety
  /** The last piece that the key throws away, until the server says that it did: the line may be down. */
  plea = 0
  /** It was pressed, and the line is down. */
  get stuck() {
    return !!this.plea && !(this.wire ? this.wire.view.on : this.ws?.readyState === WebSocket.OPEN)
  }
  /** Grows each time something is thrown away, from here or from another page: what the desk remembers of it goes too. See ui/again.tsx. */
  thrown = 0
  private forget() {
    this.thrown++
    this.againStop()
  }
  rescue() {
    this.plea = (this.wire?.newest ?? 0) + 2
    this.forget()
    this.beg()
    this.onchange()
  }
  private beg() {
    if (this.plea) this.say({ type: 'rescue', upto: this.plea })
  }
  private safer(m: any) {
    if (m.type === 'rescued') {
      this.plea = 0
      this.forget()
      thrownAway(m.gone)
    } else if (m.safety || this.safety) {
      if (m.safety?.deaf || (m.safety?.covered > 0 && !this.safety?.covered)) this.forget()
      this.safety = m.safety
    } else return
    this.onchange()
  }

  // ---- who directs: see booth.ts
  booth?: Booth
  readonly ear = new Earpiece()
  private cued = 0
  private directed(v: BoothView) {
    this.booth = dated(v)
    const top = Math.max(0, ...v.cues.map((c) => c.id))
    if (top > this.cued && toneWanted() && v.cues.some((c) => c.id > this.cued && !c.answer)) this.ear.tone()
    this.cued = top
    this.phones.dim(v.directors.some((d) => d.talks))
    this.onchange()
  }
  answer(id: number, yes: boolean) {
    this.say({ type: 'answer', cue: String(id), on: yes })
  }
  /** Asks who directs to look here. */
  summon() {
    this.say({ type: 'call' })
  }

  /** Whether the track interrupted by the live show goes on when it ends. It can change until then. */
  resumes?: boolean
  resume(on: boolean) {
    this.resumes = on
    this.onchange()
    this.say({ type: 'after', after: on ? 'resume' : 'next' })
  }
  /** next: when who is live gives them the line. */
  async live(url: string, user = '', password = '', next = false) {
    if (this.practice) return
    await this.ctx.resume()
    this.since = this.lost = this.plea = 0
    this.early = false
    this.safety = undefined
    this.said = { artist: '', title: this.named }
    this.rate = 256_000
    this.set(next ? 'next' : 'connecting')
    if (this.held > 0 && !next) this.overLine(url, user, password) // a reserve cannot be there from the first word
    else this.dial(url, user, password)
  }
  private say(m: object) {
    if (this.state !== 'live') return
    if (this.wire) this.wire.say(m)
    else if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }

  // ---- the change of the guard: see ui/guard.tsx
  /** They are on air, and the last words of who was there before are still going out. */
  early = false
  private self?: GainNode
  /** Hears their own voice, to be sure that it is there. It needs headphones. */
  async hearSelf(on: boolean, deviceId?: string) {
    if (on && !this.mic) await this.openMic(deviceId)
    if (on && !this.self) {
      this.self = this.ctx.createGain()
      this.self.gain.value = 0
      this.strips.mic.output.connect(this.self).connect(this.ctx.destination)
    }
    if (this.self) this.ramp(this.self.gain, on ? 1 : 0, 0.03)
    this.hearsSelf = on
    this.onchange()
  }
  hearsSelf = false
  /** Takes the line when nobody is there any more. */
  take() {
    if (this.state === 'next' && this.ws?.readyState === 1) this.ws.send(JSON.stringify({ type: 'take' }))
  }
  give() {
    this.say({ type: 'give' })
  }
  agree(on: boolean) {
    this.say({ type: 'agree', on })
  }
  /** Somebody has taken the line: the sound of this desk leaves quickly, and the show is over. */
  private relieved(name: string) {
    const g = this.bus.gain
    const now = this.ctx.currentTime
    g.cancelScheduledValues(now)
    g.setValueAtTime(g.value, now)
    g.linearRampToValueAtTime(0, now + 0.15)
    const end = () => {
      if (this.onAir) this.stop()
      this.ramp(g, 1)
    }
    setTimeout(() => {
      const rec = this.rec
      if (this.wire || rec?.state !== 'recording') return end()
      rec.addEventListener('stop', end) // after its last piece
      rec.stop()
    }, 170)
    toast(t('name_is_on_air_now', { name }))
  }

  // ---- over a line that drops
  get line() {
    return this.wire?.view
  }
  /** Seconds of the show that ended that have still to leave: the page has to stay open. */
  get left() {
    return this.leaving
  }
  setHeld(v: number) {
    this.held = v
    localStorage.setItem('regia-line', String(v))
    this.onchange()
  }
  /** Two networks at once: see roads.ts. */
  get roads() {
    return localStorage.getItem('regia-roads') === '1'
  }
  setRoads(on: boolean) {
    localStorage.setItem('regia-roads', on ? '1' : '0')
    this.wire?.two(on)
    this.onchange()
  }
  private overLine(url: string, user: string, password: string) {
    const l = new Line(url, { user, password, held: this.held, safety: safetyAsked(), after: this.resumes === undefined ? '' : this.resumes ? 'resume' : 'next' })
    this.wire = l
    l.two(this.roads)
    let calm = 0
    l.onchange = () => {
      if (this.wire !== l) {
        this.leaving = l.view.waiting
        return this.onchange()
      }
      // The line is up, and still cannot carry it all: it has to weigh less.
      if (l.view.on && l.view.waiting > 12 && Date.now() - calm > 15_000 && this.rate > 64_000) {
        calm = Date.now()
        this.rate = Math.max(64_000, this.rate / 2)
        this.tape(l)
      }
      if (!l.view.on) calm = Date.now()
      this.onchange()
    }
    l.onfresh = () => this.tape(l)
    l.onopen = () => {
      if (this.wire !== l) return
      if (this.state === 'connecting') {
        this.set('live')
        this.tape(l)
        this.since = Date.now()
      }
      this.tell()
      this.beg()
    }
    l.onword = (m) => {
      if (this.wire !== l) return
      if (m.type === 'ready') {
        this.resumes ??= m.after !== 'next'
        this.tell()
        this.onchange()
      }
      if (m.type === 'after') this.back(m.back)
      if (m.type === 'state' || m.type === 'rescued') this.safer(m)
      if (m.type === 'booth') this.directed(m.data)
      if (m.type === 'press') this.outside(m)
      if (m.type === 'relieved') this.relieved(m.name)
    }
    l.onend = (why) => {
      if (this.wire !== l) return void (l.close(), (this.leaving = 0), this.onchange())
      this.wire = undefined
      this.untape()
      if (why) l.close()
      else l.finish()
      this.set('error', why || t('the_live_show_was_closed'))
    }
    l.ondone = () => {
      this.leaving = 0
      this.onchange()
    }
    l.start().catch(() => l.onend(t('the_server_didnt_answer_try_again')))
  }
  /** Begins to record for the line, or begins again: what the recorder before this one still has to say comes first. */
  private tape(l: Line) {
    const type = mime()
    if (!type) return l.onend(t('this_browser_cant_record_audio'))
    const old = this.rec
    let first = true
    let ready = old?.state !== 'recording'
    let early: Blob[] = []
    const give = (b: Blob) => {
      this.turn = this.turn.then(async () => {
        const data = await b.arrayBuffer()
        l.push(first, data)
        first = false
      })
    }
    const rec = new MediaRecorder(this.dest.stream, { mimeType: type, audioBitsPerSecond: Math.min(this.rate, 192_000) })
    rec.ondataavailable = (e) => {
      if (!e.data.size) return
      if (ready) give(e.data)
      else early.push(e.data)
    }
    rec.start(PIECE)
    this.rec = rec
    if (ready || !old) return
    old.addEventListener('stop', () => {
      ready = true
      early.forEach(give)
      early = []
    })
    old.stop()
  }
  private untape() {
    if (this.rec?.state === 'recording') this.rec.stop()
    this.rec = undefined
  }
  private back(comes: boolean) {
    if (!this.resumes || comes) return
    this.resumes = false
    this.onchange()
    toast(t('that_track_is_gone_a_new'))
  }

  // ---- over a steady one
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
      if (was === 'live' || (was === 'next' && !this.lost)) {
        this.lost = Date.now()
        tries = 0
      }
      if (was === 'connecting') return this.set('error', refused || t('the_server_didnt_answer_try_again'))
      if (ended || (was === 'next' && refused) || Date.now() - this.lost > PATIENCE) return this.set('error', ended || why)
      this.retry = window.setTimeout(() => this.dial(url, user, password, tries + 1), Math.min(15_000, 500 * 2 ** tries))
      this.set(was === 'next' ? 'next' : 'again')
    }
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', user, password, next: this.state === 'next', again: this.state === 'again', safety: safetyAsked(), after: this.resumes === undefined ? '' : this.resumes ? 'resume' : 'next' }))
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data)
      if (m.type === 'waits') {
        this.lost = 0
        this.record(ws, over)
      }
      if (m.type === 'turn') {
        void this.hearSelf(false)
        this.early = true
        this.since = Date.now()
        this.set('live')
      }
      if (m.type === 'relieved') this.relieved(m.name)
      if (m.type === 'ready') {
        this.resumes ??= m.after !== 'next'
        if (this.early) this.aired()
        else this.record(ws, over)
      }
      if (m.type === 'error') refused = m.message
      if (m.type === 'ended' && !m.again) ended = t('the_live_show_was_closed')
      if (m.type === 'after') this.back(m.back)
      if (m.type === 'safety' || m.type === 'rescued') this.safer(m)
      if (m.type === 'booth') this.directed(m.data)
      if (m.type === 'press') this.outside(m)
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
    if (this.state !== 'next') this.aired()
  }
  private aired() {
    this.early = false
    this.since ||= Date.now()
    this.set('live')
    this.tell()
    this.beg()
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
    this.say({ type: 'mic', on: this.micOn })
    if (this.said.title) this.say({ type: 'title', ...this.said })
  }
  stop() {
    const l = this.wire
    if (l) {
      const rec = this.rec
      this.wire = this.rec = undefined
      const end = () => void this.turn.then(() => l.finish()) // after its last piece
      if (rec?.state === 'recording') {
        rec.addEventListener('stop', end)
        rec.stop()
      } else end()
      return this.set('idle')
    }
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
    if (this.booth && !this.onAir) {
      this.booth = undefined
      this.phones.dim(false)
    }
    if (s === 'live') windows?.postMessage('me')
    this.onchange()
  }
  close() {
    this.stop()
    clearInterval(this.listen)
    this.mic?.stream.getTracks().forEach((track) => track.stop())
    this.load('a', null)
    this.load('b', null)
    this.phones.close()
    this.ear.close()
    void this.ctx.close()
  }
}
