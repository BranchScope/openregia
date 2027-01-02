import { t } from '@/lib/i18n'
import { dated } from './booth'
import type { Booth } from './booth'
import type { Call, Guest, Room } from './guests'
import { Hall } from './hall'
import type { LineView } from './line'
import { loudest } from './meter'
import type { Safety } from './safety'
import type { Channel, DeckState, DeckTrack, MixState, Mixer, Pad, Side, Table } from './mixer'

// Two hosts in two places with the same desk. The desk is one, in the browser of who opened the studio: who sits beside
// sees how it is and asks for changes. Their voice arrives there like the one of a guest, and they hear everything.

interface Seen {
  state: MixState
  error: string
  line?: LineView
  live: number // seconds
  duck: boolean
  resumes?: boolean
  safety?: Safety
  vol: Record<Channel, number>
  deck: Record<Side, DeckState & { at: number; len: number; plays: boolean }>
  pads: [number, number][] // which ones play, and how much of them is left
  guests: Guest[]
  token: string
  booth?: Booth
}

/** Where the tracks come from: a deck opens only what is on this server. */
const ours = (src: string) => {
  try {
    const u = new URL(src, location.origin)
    return u.origin === location.origin && u.pathname.startsWith('/api/')
  } catch {
    return false
  }
}

/** What the one who sits beside must know of the desk. */
export function describe(m: Mixer, r: Room, pads: Pad[]): Seen {
  const deck = (k: Side) => ({ ...m.deck[k], at: m.at(k), len: m.len(k), plays: m.plays(k) })
  return {
    state: m.state,
    line: m.line,
    error: m.error,
    live: m.since ? (Date.now() - m.since) / 1000 : 0,
    duck: m.duck,
    resumes: m.resumes,
    safety: m.safety,
    vol: m.vol,
    deck: { a: deck('a'), b: deck('b') },
    pads: pads.filter((p) => m.isPlaying(p.id)).map((p) => [p.id, m.padLeft(p.id)]),
    guests: r.guests,
    token: r.token,
    booth: m.booth && { ...m.booth, cues: m.booth.cues.map((c) => ({ ...c, ago: (Date.now() - c.at) / 1000 })) },
  }
}

/** Does what they ask. */
export function obey(m: Mixer, r: Room, id: string, x: any, live: () => void) {
  const k: Side = x.k === 'b' ? 'b' : 'a'
  switch (x.do) {
    case 'add':
      if (x.track && ours(x.track.src)) m.add(k, x.track)
      break
    case 'next':
      m.next(k)
      break
    case 'play':
      m.play(k)
      break
    case 'pause':
      m.pause(k)
      break
    case 'seek':
      m.seek(k, Number(x.at) || 0)
      break
    case 'auto':
      m.setAuto(k, !!x.on)
      break
    case 'drop':
      m.drop(k, Number(x.i))
      break
    case 'vol':
      if (x.c in m.vol) m.setVol(x.c, Math.min(2, Math.max(0, Number(x.v) || 0)))
      break
    case 'duck':
      m.setDuck(!!x.on)
      break
    case 'press':
      if (x.pad && ours(x.pad.audio)) void m.press(x.pad)
      break
    case 'release':
      m.release(x.pad)
      break
    case 'hush':
      m.hush()
      break
    case 'name':
      m.name(String(x.title ?? ''))
      break
    case 'resume':
      m.resume(!!x.on)
      break
    case 'rescue':
      m.rescue()
      break
    case 'answer':
      m.answer(Number(x.id), !!x.on)
      break
    case 'summon':
      m.summon()
      break
    case 'stop':
      m.stop()
      break
    case 'live':
      if (!m.onAir) live()
      break
    case 'me':
      r.setGuest(id, { on: !!x.on })
      break
    case 'guest':
      r.setGuest(String(x.id), x.o ?? {})
      break
    case 'move':
      r.move(String(x.id), Number(x.by))
      break
    case 'remove':
      r.remove(String(x.id))
      break
  }
  r.say(30)
}

const empty = (): Seen['deck']['a'] => ({ list: [], cur: null, auto: true, at: 0, len: 0, plays: false })

/** The side of who sits beside. */
export class Beside implements Table, Call {
  sitting: 'off' | 'connecting' | 'in' | 'error' = 'off'
  wrong = ''
  host = ''
  heard = false // the sound of the desk arrives
  camera?: MediaStream
  onchange = () => {}
  private seen: Seen = { state: 'idle', error: '', live: 0, duck: true, vol: { mic: 1, a: 1, b: 1 }, deck: { a: empty(), b: empty() }, pads: [], guests: [], token: '' }
  private when = 0
  private me: { id?: string; key?: string } = {}
  private ws?: WebSocket
  private hall?: Hall
  private retry = 0
  private timer = 0
  private players = new Map<string, { el: HTMLAudioElement; from: MediaStreamAudioSourceNode; meter: AnalyserNode }>()
  private faces = new Map<string, MediaStream>()

  constructor(
    private mixer: Mixer,
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}

  sit() {
    clearTimeout(this.timer)
    if (this.sitting !== 'in') this.set('connecting')
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let refused = ''
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', beside: true, ...this.me, ...this.creds?.() }))
    ws.onmessage = (e) => {
      if (typeof e.data !== 'string') return
      const m = JSON.parse(e.data)
      if (m.type === 'error') refused = m.message
      else if (m.type === 'out') refused = t('the_host_has_closed_your_connection')
      else void this.hear(m)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      if (refused || this.retry > 8) {
        this.leave()
        return this.set('error', refused || t('the_server_didnt_answer_try_again'))
      }
      this.timer = window.setTimeout(() => this.sit(), Math.min(8000, 500 * 2 ** this.retry++))
    }
  }
  private async hear(m: any) {
    switch (m.type) {
      case 'beside':
        this.retry = 0
        this.me = { id: m.id, key: m.key }
        this.host = m.name
        if (this.hall) this.hall.check()
        else await this.build()
        this.set('in')
        break
      case 'desk':
        this.seen = m.data
        if (this.seen.booth) this.seen.booth = dated(this.seen.booth)
        this.when = Date.now()
        this.onchange()
        break
      case 'host':
        if (!m.on) this.heard = false
        this.onchange()
        break
      case 'line':
      case 'slots':
        this.hall?.hear(m)
    }
  }
  private async build() {
    await this.mixer.ctx.resume()
    const h = new Hall((m) => this.send(m), this.mixer.alone.getAudioTracks()[0], null, true)
    this.hall = h
    h.onvoice = (id, v) => {
      const was = this.players.get(id)
      was?.el.pause()
      was?.from.disconnect()
      this.players.delete(id)
      if (v) {
        const el = Object.assign(new Audio(), { autoplay: true, srcObject: v })
        void el.play().catch(() => undefined)
        const meter = Object.assign(this.mixer.ctx.createAnalyser(), { fftSize: 1024 })
        const from = this.mixer.ctx.createMediaStreamSource(v)
        from.connect(meter)
        this.players.set(id, { el, from, meter })
      }
      if (id === 'host') this.heard = !!v
      this.onchange()
    }
    h.onear = (id, v) => this.mixer.ear.voice(id, v)
    h.onface = (id, v) => {
      if (v) this.faces.set(id, v)
      else this.faces.delete(id)
      this.onchange()
    }
    void h.open()
  }
  private send(m: object) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }
  private ask(what: string, o: object = {}) {
    this.send({ type: 'do', data: { do: what, ...o } })
  }
  private set(s: Beside['sitting'], wrong = '') {
    this.sitting = s
    this.wrong = wrong
    this.onchange()
  }
  private leave() {
    this.hall?.close()
    this.hall = undefined
    this.me = {}
    this.camera?.getTracks().forEach((x) => x.stop())
    this.camera = undefined
    this.heard = false
  }
  close() {
    clearTimeout(this.timer)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.leave()
    this.set('off')
  }
  async film(on: boolean) {
    this.camera?.getTracks().forEach((x) => x.stop())
    this.camera = undefined
    try {
      if (on) this.camera = await navigator.mediaDevices.getUserMedia({ video: { width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 30 }, facingMode: 'user' } })
      const x = this.camera?.getVideoTracks()[0]
      if (x) x.onended = () => void this.film(false) // unplugged
    } finally {
      await this.hall?.film(this.camera?.getVideoTracks()[0] ?? null, 2_500_000)
      this.send({ type: 'signal', data: { camera: !!this.camera } })
      this.onchange()
    }
  }

  // ---- the desk
  private get late() {
    return (Date.now() - this.when) / 1000
  }
  get state() {
    return this.seen.state
  }
  get error() {
    return this.seen.error
  }
  get line() {
    return this.seen.line
  }
  get since() {
    return this.when - this.seen.live * 1000
  }
  get onAir() {
    return this.state === 'live' || this.state === 'again'
  }
  get resumes() {
    return this.seen.resumes
  }
  get duck() {
    return this.seen.duck
  }
  get vol() {
    return this.seen.vol
  }
  get deck() {
    return this.seen.deck
  }
  at(k: Side) {
    const d = this.seen.deck[k]
    return Math.min(d.at + (d.plays ? this.late : 0), d.len || Infinity)
  }
  len(k: Side) {
    return this.seen.deck[k].len
  }
  plays(k: Side) {
    return this.seen.deck[k].plays
  }
  add(k: Side, track: DeckTrack) {
    this.ask('add', { k, track })
  }
  next(k: Side) {
    this.ask('next', { k })
  }
  play(k: Side) {
    this.ask('play', { k })
  }
  pause(k: Side) {
    this.ask('pause', { k })
  }
  seek(k: Side, at: number) {
    this.seen.deck[k].at = at
    this.when = Date.now()
    this.ask('seek', { k, at })
    this.onchange()
  }
  setAuto(k: Side, on: boolean) {
    this.ask('auto', { k, on })
  }
  drop(k: Side, i: number) {
    this.ask('drop', { k, i })
  }
  setVol(c: Channel, v: number) {
    this.seen.vol = { ...this.seen.vol, [c]: v }
    this.ask('vol', { c, v })
    this.onchange()
  }
  setDuck(on: boolean) {
    this.ask('duck', { on })
  }
  level(_: Channel | 'out') {
    return this.loud('host')
  }
  prepare() {}
  async press(pad: Pad) {
    this.ask('press', { pad })
  }
  release(pad: Pad) {
    if (pad.mode === 'hold') this.ask('release', { pad })
  }
  hush() {
    this.ask('hush')
  }
  isPlaying(id?: number) {
    return id === undefined ? this.seen.pads.length > 0 : this.seen.pads.some((p) => p[0] === id)
  }
  padLeft(id: number) {
    return this.seen.pads.find((p) => p[0] === id)?.[1] ?? 0
  }
  name(title: string) {
    this.ask('name', { title })
  }
  resume(on: boolean) {
    this.ask('resume', { on })
  }
  get safety() {
    return this.seen.safety
  }
  rescue() {
    this.ask('rescue')
  }
  get booth() {
    return this.seen.booth
  }
  answer(id: number, on: boolean) {
    this.ask('answer', { id, on })
  }
  summon() {
    this.ask('summon')
  }
  live() {
    this.ask('live')
  }
  stop() {
    this.ask('stop')
  }
  /** The microphone here. The desk puts it on air. */
  async mic(on: boolean, device?: string) {
    await this.mixer.setMic(on, device)
    this.ask('me', { on })
  }

  // ---- the call
  get token() {
    return this.seen.token
  }
  get guests() {
    return this.seen.guests.filter((g) => g.id !== this.me.id)
  }
  setGuest(id: string, o: { on?: boolean; vol?: number }) {
    this.seen.guests = this.seen.guests.map((g) => (g.id === id ? { ...g, ...o } : g))
    this.ask('guest', { id, o })
    this.onchange()
  }
  move(id: string, by: number) {
    this.ask('move', { id, by })
  }
  remove(id: string) {
    this.ask('remove', { id })
  }
  video(id: string) {
    return this.faces.get(id)
  }
  loud(id: string) {
    const p = this.players.get(id)
    return p ? loudest(p.meter) : 0
  }
}
