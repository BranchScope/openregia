import { t } from '@/lib/i18n'
import type { Side } from './camera'
import { Earpiece } from './booth'
import { Hall } from './hall'
import { loudest } from './meter'
import type { Mixer } from './mixer'
import { type Ends, ends, Tunnel } from './tunnel'
import type { Said, Use } from './types'

// Guests of a live show. Each one has a line with the server, which gives everybody the voices of the others: see hall.ts.
// Where that does not work within PATIENCE, the sound goes straight between the browser of the host and that of the guest,
// and the server only passes the few messages with which they find each other: then the host makes the offers. If the two
// networks don't meet either, the sound goes through the server in another way: see tunnel.ts.

const PATIENCE = 7000
const CROWDED = 48 << 10 // bytes waiting to leave: with more than this, new sound is thrown away instead of arriving late
const FACE = 1_500_000 // bits a second for a camera
const ID = 16 // the first bytes of every packet between server and host: whose voice it is

interface Msg {
  type: string
  key?: string
  beside?: boolean
  phone?: boolean
  hall?: boolean
  voices?: boolean
  id?: string
  name?: string
  data?: { do?: string; sdp?: RTCSessionDescriptionInit; ice?: RTCIceCandidateInit | null; tunnel?: Ends; camera?: boolean }
  token?: string
  station?: string
  message?: string
  on?: boolean
  ice?: RTCIceServer[]
  said?: Said
  code?: string
}
/** What a guest answered, with the mark of the text they read. The code is that of an earlier answer. */
export interface Consent {
  lang: string
  read: string
  answers: Partial<Record<Use, boolean>>
  code?: string
}

export const guestsSupported = () => typeof RTCPeerConnection !== 'undefined' && !!navigator.mediaDevices?.getUserMedia

/** Voice calls settle for little: this asks the other side for the quality of a studio. */
const studio = (sdp: string, stereo: boolean) => {
  const n = /a=rtpmap:(\d+) opus\/48000/i.exec(sdp)?.[1]
  if (!n) return sdp
  const want = `maxaveragebitrate=${stereo ? 192000 : 128000};stereo=${stereo ? 1 : 0};sprop-stereo=1;useinbandfec=1;minptime=10`
  const line = new RegExp(`a=fmtp:${n} [^\r\n]*`)
  return line.test(sdp) ? sdp.replace(line, `a=fmtp:${n} ${want}`) : sdp.replace(new RegExp(`(a=rtpmap:${n} [^\r\n]*)`), `$1\r\na=fmtp:${n} ${want}`)
}
/** Sets the description of this side. A browser that refuses the changes keeps its own. */
export async function settle(pc: RTCPeerConnection, d: RTCSessionDescriptionInit, stereo: boolean) {
  try {
    await pc.setLocalDescription({ type: d.type, sdp: studio(d.sdp!, stereo) })
  } catch {
    await pc.setLocalDescription(d)
  }
  return { type: d.type, sdp: studio(pc.localDescription!.sdp, stereo) }
}

/** A connection with its own address book: candidates that arrive before the description wait for it. */
class Line {
  private early: RTCIceCandidateInit[] = []
  constructor(
    readonly pc: RTCPeerConnection,
    send: (d: Msg['data']) => void,
  ) {
    pc.onicecandidate = (e) => e.candidate && send({ ice: e.candidate.toJSON() })
  }
  async remote(d: RTCSessionDescriptionInit) {
    await this.pc.setRemoteDescription(d)
    for (const c of this.early.splice(0)) await this.pc.addIceCandidate(c).catch(() => undefined)
  }
  async ice(c?: RTCIceCandidateInit | null) {
    if (!c) return
    if (this.pc.remoteDescription) await this.pc.addIceCandidate(c).catch(() => undefined)
    else this.early.push(c)
  }
}

export interface Guest {
  id: string
  name: string
  state: 'connecting' | 'in' | 'failed'
  on: boolean
  vol: number
  far: boolean // only the voice, through the server
  camera: boolean
  beside: boolean // sits at the desk of the host, from another place
  phone: boolean
  known: boolean // their number can be blocked
  said?: Said // what may be done with the recording, if the station asks
}

/** The call as the desk sees it. It is the same for who sits beside the host: see beside.ts. */
export interface Call {
  readonly token: string
  readonly guests: Guest[]
  setGuest(id: string, o: { on?: boolean; vol?: number }): void
  move(id: string, by: number): void
  remove(id: string): void
  video(id: string): MediaStream | undefined
  loud(id: string): number
}

/** The host's side: who is in the studio, and the wires between them and the desk. */
export class Room implements Call {
  state: 'off' | 'connecting' | 'open' | 'error' = 'off'
  error = ''
  token = ''
  guests: Guest[] = []
  onchange = () => {}
  /** The camera of a guest: null when it is off. */
  oncamera = (_g: Guest, _video: MediaStream | null) => {}
  private films = new Map<string, MediaStream>()
  private ws?: WebSocket
  private ice: RTCIceServer[] = []
  private lines = new Map<string, Line>()
  private tunnels = new Map<string, Tunnel>()
  private mixes = new Map<string, MediaStream>()
  private hall?: Hall
  private direct = new Set<string>() // who is not reached through the server
  private waiting = new Map<string, number>()
  private voices = new Map<string, MediaStream>() // from the server
  chair = false // another host may sit beside, from another place
  quiet = false // open only for who directs: nobody was invited
  /** The number that brings people here, if the station has one. */
  phone: { number: string; works: boolean } | null = null
  answers = true
  private chosen = false // here: until then it stays as it was left
  /** What who sits beside asks to do, and how the desk is now: see beside.ts. */
  onask = (_id: string, _what: any) => {}
  describe?: () => unknown
  private described = 0
  private retry = 0
  private timer = 0

  constructor(
    private mixer: Mixer,
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}

  /** The line with the server, for who directs the show. */
  listen() {
    if (this.state !== 'off' && this.state !== 'error') return
    this.quiet = true
    this.open()
  }
  /** Opens the studio to guests. `renew` makes a new link and leaves out whoever had the old one. */
  invite(renew = false) {
    const there = this.quiet && this.state === 'open'
    this.quiet = false
    if (there && !renew) this.onchange()
    else this.open(renew)
  }
  private open(renew = false) {
    clearTimeout(this.timer)
    const old = this.ws
    this.ws = undefined
    old?.close()
    if (this.state !== 'open') this.set('connecting')
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let refused = ''
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', on: renew, ...this.creds?.() }))
    ws.onmessage = (e) => {
      if (typeof e.data !== 'string') {
        const b = new Uint8Array(e.data as ArrayBuffer)
        return this.tunnels.get(String.fromCharCode(...b.subarray(0, ID)))?.hear(b.subarray(ID))
      }
      const m = JSON.parse(e.data) as Msg
      if (m.type === 'error') refused = m.message ?? ''
      else if (m.type === 'moved') refused = t('the_guests_moved_to_another_window')
      else void this.hear(m)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      if (refused || this.retry > 8) {
        this.clear()
        return this.set('error', refused || t('the_server_didnt_answer_try_again'))
      }
      this.timer = window.setTimeout(() => this.open(), Math.min(8000, 500 * 2 ** this.retry++)) // guests already in keep talking meanwhile
    }
  }
  private send(m: Msg) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }
  private async hear(m: Msg) {
    switch (m.type) {
      case 'room':
        this.retry = 0
        this.ice = m.ice ?? []
        this.token = m.token!
        this.set('open')
        if (!m.hall) this.shut()
        else if (this.hall) this.hall.check()
        else this.build(!!m.voices)
        if (this.chair) this.send({ type: 'chair', on: true })
        if (this.chosen) this.send({ type: 'calls', on: this.answers })
        break
      case 'guest':
        await this.arrive(m)
        break
      case 'phone':
        this.phone = m.phone ? { number: m.name!, works: !!m.hall } : null
        this.answers = !!m.on
        this.onchange()
        break
      case 'linked':
        this.link(m.id!, !!m.on)
        break
      case 'line':
      case 'slots':
        this.hall?.hear(m)
        break
      case 'do':
        this.onask(m.id!, m.data)
        break
      case 'tell':
        this.say()
        break
      case 'said':
        this.guests = this.guests.map((g) => (g.id === m.id ? { ...g, said: m.said } : g))
        this.onchange()
        break
      case 'gone':
        this.forget(m.id!)
        break
      case 'signal': {
        const l = this.lines.get(m.id!)
        if (m.data?.tunnel) return this.dig(m.id!, m.data.tunnel)
        if (m.data?.camera !== undefined) return this.film(m.id!, m.data.camera)
        if (m.data?.sdp) await l?.remote(m.data.sdp).catch(() => this.mark(m.id!, 'failed'))
        await l?.ice(m.data?.ice)
      }
    }
  }
  /** Whether who calls the number of the station ends up here. */
  answer(on: boolean) {
    this.answers = on
    this.chosen = true
    this.send({ type: 'calls', on })
    this.onchange()
  }
  /** Who calls from there finds the phone busy, from now on. */
  block(id: string) {
    this.send({ type: 'block', id })
    this.forget(id)
  }
  /** The line with the server, for everybody who can use it. */
  private build(voices: boolean) {
    const h = new Hall((m) => this.send(m as Msg), this.mixer.together.getAudioTracks()[0], voices ? this.mixer.alone.getAudioTracks()[0] : null, true)
    this.hall = h
    h.onvoice = (id, v) => {
      if (v) this.voices.set(id, v)
      else this.voices.delete(id)
      if (v && this.guests.some((g) => g.id === id) && !this.direct.has(id)) this.plug(id, v)
    }
    h.onear = (id, v) => this.mixer.ear.voice(id, v)
    h.onface = (id, v) => {
      if (this.direct.has(id)) return
      if (v) this.films.set(id, v)
      else this.films.delete(id)
      this.film(id)
    }
    void h.open()
  }
  private shut() {
    this.hall?.close()
    this.hall = undefined
  }
  private plug(id: string, voice: MediaStream) {
    this.mixer.plug(id, voice)
    this.apply(id)
  }
  /** Somebody came in. The server says when their line works: if it takes too long, there are other ways. */
  private async arrive(m: Msg) {
    const id = m.id!
    if (this.guests.some((g) => g.id === id)) return
    this.guests = [...this.guests, { id, name: m.name || t('hidden_number'), state: 'connecting', on: false, vol: 1, far: false, camera: false, beside: !!m.beside, phone: !!m.phone, known: !!m.phone && !!m.on, said: m.said }]
    await this.mixer.ctx.resume()
    if (!this.hall && !m.beside && !m.phone) return this.welcome(id)
    const mix = this.mixer.guest(id)
    this.mixes.set(id, mix)
    if (m.phone) this.hall?.dial(id, mix.getAudioTracks()[0])
    const v = this.voices.get(id)
    if (v) this.plug(id, v)
    this.wait(id)
    this.onchange()
  }
  private wait(id: string) {
    clearTimeout(this.waiting.get(id))
    const g = this.guests.find((x) => x.id === id)
    if (!g || g.beside || g.phone) return // without the server there is no other way for them
    this.waiting.set(
      id,
      window.setTimeout(() => void this.welcome(id), PATIENCE),
    )
  }
  private link(id: string, on: boolean) {
    if (!this.guests.some((g) => g.id === id)) return
    if (on) {
      clearTimeout(this.waiting.get(id))
      if (this.direct.delete(id)) {
        this.lines.get(id)?.pc.close()
        this.lines.delete(id)
        this.tunnels.get(id)?.close()
        this.tunnels.delete(id)
        this.change(id, { far: false })
        const v = this.voices.get(id)
        if (v) this.plug(id, v)
      }
      this.mixer.link(id, true)
      this.mark(id, 'in')
    } else if (!this.direct.has(id)) {
      this.mixer.link(id, false)
      this.mark(id, 'connecting')
      this.wait(id)
    }
  }
  /** Straight to the browser of the guest. */
  private async welcome(id: string) {
    const was = this.guests.find((g) => g.id === id)
    if (!was) return
    this.direct.add(id)
    this.lines.get(id)?.pc.close()
    this.tunnels.get(id)?.close()
    await this.mixer.ctx.resume()
    const pc = new RTCPeerConnection({ iceServers: this.ice, bundlePolicy: 'max-bundle' })
    const l = new Line(pc, (data) => this.send({ type: 'signal', id, data }))
    this.lines.set(id, l)
    const mix = this.mixer.guest(id)
    this.mixes.set(id, mix)
    if (was.far) return this.around(id) // it was needed a moment ago
    pc.addTransceiver(mix.getAudioTracks()[0], { direction: 'sendrecv', streams: [mix] })
    pc.addTransceiver('video', { direction: 'recvonly' }) // there even if they never turn on a camera: nothing to agree on later
    pc.ontrack = (e) => {
      if (e.track.kind === 'video') {
        this.films.set(id, new MediaStream([e.track]))
        return this.film(id)
      }
      this.mixer.plug(id, new MediaStream([e.track]))
      this.apply(id)
    }
    const offer = async () => {
      const d = await settle(pc, await pc.createOffer(), false)
      this.send({ type: 'signal', id, data: { sdp: d } })
      setTimeout(() => this.lines.get(id) === l && pc.connectionState !== 'connected' && this.around(id), PATIENCE)
    }
    let met = false
    pc.onconnectionstatechange = () => {
      if (this.lines.get(id) !== l) return
      if (pc.connectionState === 'connected') {
        met = true
        this.mark(id, 'in')
      } else if (pc.connectionState === 'failed') {
        this.mark(id, 'connecting')
        if (!met) return this.around(id)
        pc.restartIce()
        void offer()
      } else if (pc.connectionState === 'disconnected') this.mark(id, 'connecting')
    }
    this.onchange()
    await offer()
  }
  /** Their camera may arrive before the news that it is on, or after. */
  private film(id: string, on?: boolean) {
    if (on !== undefined) this.change(id, { camera: on })
    const g = this.guests.find((x) => x.id === id)
    if (!g) return
    this.oncamera(g, (g.camera && this.films.get(id)) || null)
  }
  /** There is no direct way: the guest is asked to go through the server. */
  private around(id: string) {
    this.lines.get(id)?.pc.close()
    this.lines.delete(id)
    this.films.delete(id)
    this.film(id, false)
    void ends().then((tunnel) => this.send({ type: 'signal', id, data: { tunnel } }))
  }
  private async dig(id: string, other: Ends) {
    const mix = this.mixes.get(id)
    if (!mix) return
    this.tunnels.get(id)?.close()
    const head = Uint8Array.from(id, (c) => c.charCodeAt(0))
    try {
      const [x, voice] = await Tunnel.open(this.mixer.ctx, this.mixer.ctx.createMediaStreamSource(mix), 2, other, (b) => {
        if (this.ws?.readyState !== 1 || this.ws.bufferedAmount > CROWDED) return false
        const p = new Uint8Array(ID + b.length)
        p.set(head)
        p.set(b, ID)
        this.ws.send(p)
        return true
      })
      if (!this.guests.some((g) => g.id === id)) return x.close()
      this.tunnels.set(id, x)
      this.mixer.plug(id, voice)
      this.apply(id)
      this.change(id, { far: true })
      this.mark(id, 'in')
    } catch {
      this.mark(id, 'failed')
    }
  }
  private mark(id: string, state: Guest['state']) {
    this.change(id, { state })
    if (state === 'in') this.tell(id)
  }
  private change(id: string, o: Partial<Guest>) {
    this.guests = this.guests.map((g) => (g.id === id ? { ...g, ...o } : g))
    this.onchange()
  }
  /** Keeps a chair free for another host, or takes it back. */
  offer(on: boolean) {
    this.chair = on
    this.quiet &&= !on
    if (this.state === 'open') this.send({ type: 'chair', on })
    else if (on) this.invite()
    this.onchange()
  }
  /** Tells who sits beside how the desk is, a moment after it changed. */
  say(after = 0) {
    if (this.described || !this.guests.some((g) => g.beside)) return
    this.described = window.setTimeout(() => {
      this.described = 0
      if (this.describe) this.send({ type: 'desk', data: this.describe() as Msg['data'] })
    }, after)
  }
  loud(id: string) {
    return this.mixer.guestLevel(id)
  }
  private apply(id: string) {
    const g = this.guests.find((x) => x.id === id)
    if (g) this.mixer.setGuest(id, g.on, g.vol)
  }
  setGuest(id: string, o: { on?: boolean; vol?: number }) {
    this.change(id, o)
    this.apply(id)
    this.tell(id)
  }
  /** Guests see whether the listeners hear them. */
  tell(id?: string) {
    for (const g of this.guests) if (!id || g.id === id) this.send({ type: 'air', id: g.id, on: g.on && this.mixer.state === 'live' })
  }
  /** What the camera of a guest shows. */
  video(id: string) {
    return this.films.get(id)
  }
  /** Earlier or later among the others: the cameras follow the same order. */
  move(id: string, by: number) {
    const i = this.guests.findIndex((g) => g.id === id)
    const j = i + by
    if (i < 0 || j < 0 || j >= this.guests.length) return
    const list = [...this.guests]
    ;[list[i], list[j]] = [list[j], list[i]]
    this.guests = list
    this.onchange()
  }
  remove(id: string) {
    this.send({ type: 'out', id })
    this.forget(id)
  }
  private forget(id: string) {
    clearTimeout(this.waiting.get(id))
    this.waiting.delete(id)
    this.direct.delete(id)
    const mix = this.mixes.get(id)
    if (mix) this.hall?.hang(mix.getAudioTracks()[0])
    this.films.delete(id)
    this.film(id, false)
    this.lines.get(id)?.pc.close()
    this.lines.delete(id)
    this.tunnels.get(id)?.close()
    this.tunnels.delete(id)
    this.mixes.delete(id)
    this.mixer.dropGuest(id)
    this.guests = this.guests.filter((g) => g.id !== id)
    this.onchange()
  }
  private clear() {
    for (const g of this.guests) this.forget(g.id)
  }
  private set(s: Room['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close() {
    clearTimeout(this.timer)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.shut()
    this.clear()
    this.set('off')
  }
}

/** The guest's side: a microphone to send, and what the host sends back. */
export class Visit {
  /** Who directs the show is talking to them, and the listeners do not hear it. */
  directed = ''
  private ear = new Earpiece()
  state: 'off' | 'connecting' | 'waiting' | 'in' | 'over' | 'error' = 'off'
  error = ''
  air = false
  muted = false
  gone = false // the microphone was unplugged, and there is no other
  camera?: MediaStream
  side: Side = 'user'
  onchange = () => {}
  /** What opens the page with their answer, when the station asks for one. */
  oncode = (_code: string) => {}
  private consent?: Consent
  readonly sound = new Audio()
  private ctx?: AudioContext
  private meter?: AnalyserNode
  private mic?: MediaStream
  private plugged?: AudioNode
  private voice?: AudioNode
  private clean = false
  private line?: Line
  private tunnel?: Tunnel
  private ws?: WebSocket
  private retry = 0
  private timer = 0
  private hall?: Hall
  private heard = new Map<string, HTMLAudioElement>()
  private me: { id?: string; key?: string } = {} // to be the same person after the connection drops

  constructor(private url: string) {
    this.sound.autoplay = true
  }
  async enter(token: string, name: string, headphones: boolean, consent?: Consent) {
    this.consent = consent
    this.set('connecting')
    this.close(false)
    // The page plays sound only after a tap: this one.
    this.ctx = new AudioContext()
    void this.ctx.resume()
    this.voice = this.ctx.createGain()
    this.meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
    this.voice.connect(this.meter)
    this.clean = !headphones
    try {
      await this.plug()
    } catch (e: any) {
      return this.set('error', e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use') : e.name === 'NotFoundError' ? t('i_cant_find_a_microphone') : t('the_microphone_isnt_available_another_program'))
    }
    if (this.mic) this.call(token, name)
  }
  private async plug() {
    const ctx = this.ctx
    const on = this.clean
    const mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: on, noiseSuppression: on, autoGainControl: on } })
    if (!ctx || this.ctx !== ctx) return mic.getTracks().forEach((x) => x.stop()) // they left meanwhile
    this.plugged?.disconnect()
    this.mic = mic
    this.plugged = ctx.createMediaStreamSource(mic)
    this.plugged.connect(this.voice!)
    const track = mic.getAudioTracks()[0]
    track.onended = () => this.mic === mic && void this.again()
    this.mute(this.muted)
    this.hall?.speak(track)
    for (const x of this.line?.pc.getSenders() ?? []) if (x.track?.kind === 'audio') void x.replaceTrack(track)
  }
  /** It was unplugged, and the browser closed it for good: the one that is there takes its place, now or as soon as there is one. */
  private async again() {
    const ctx = this.ctx
    while (this.ctx === ctx) {
      try {
        await this.plug()
        this.gone = false
        return this.onchange()
      } catch {
        this.gone = true
        this.onchange()
      }
      await new Promise((ok) => setTimeout(ok, 1000))
    }
  }
  private call(token: string, name: string) {
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let last = ''
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', token, name, consent: this.consent, ...this.me }))
    ws.onmessage = (e) => {
      if (typeof e.data !== 'string') return this.tunnel?.hear(new Uint8Array(e.data as ArrayBuffer))
      const m = JSON.parse(e.data) as Msg
      if (m.type === 'error') last = m.message ?? '?'
      else if (m.type === 'out') last = 'out'
      else void this.hear(m)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      if (last === 'out') this.close(false, 'over')
      else if (last || this.retry > 8) {
        this.close(false)
        this.set('error', last || t('the_server_didnt_answer_try_again'))
      } else this.timer = window.setTimeout(() => this.call(token, name), Math.min(8000, 500 * 2 ** this.retry++))
    }
  }
  private send(data: Msg['data']) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify({ type: 'signal', data }))
  }
  private async hear(m: Msg) {
    switch (m.type) {
      case 'in':
        this.retry = 0
        if (this.me.id !== m.id) this.wire(m.ice ?? [])
        this.me = { id: m.id, key: m.key }
        if (m.code && this.consent) {
          this.consent.code = m.code
          this.oncode(m.code)
        }
        if (!m.hall) this.leave()
        else if (this.hall) this.hall.check()
        else this.join()
        this.set(this.hall?.up && m.on ? 'in' : 'waiting')
        break
      case 'line':
      case 'slots':
        this.hall?.hear(m)
        break
      case 'host': // it came back with a new desk, or went away
        if (!m.on) {
          this.fill()
          this.air = false
          this.set('waiting')
        }
        break
      case 'air':
        this.air = !!m.on
        this.onchange()
        break
      case 'ear':
        this.directed = m.on ? (m.name ?? '') : ''
        this.onchange()
        break
      case 'signal': {
        if (m.data?.tunnel) return this.dig(m.data.tunnel)
        if (m.data?.sdp) {
          this.fill()
          const fresh = this.line?.pc.remoteDescription && fingerprint(this.line.pc.remoteDescription.sdp) !== fingerprint(m.data.sdp.sdp!)
          if (fresh) this.wire(this.servers) // another desk: the old line is of no use
          const l = this.line!
          await l.remote(m.data.sdp)
          for (const x of l.pc.getTransceivers())
            if (x.receiver.track.kind === 'video') {
              x.direction = 'sendonly'
              await this.aim(x.sender)
            } else if (!x.sender.track) {
              x.direction = 'sendrecv'
              await x.sender.replaceTrack(this.mic!.getAudioTracks()[0])
            }
          this.send({ sdp: await settle(l.pc, await l.pc.createAnswer(), true) })
          if (this.camera) this.send({ camera: true })
        }
        await this.line?.ice(m.data?.ice)
      }
    }
  }
  /** The line with the server: the voices of the host and of the other guests arrive each on its own. */
  private join() {
    const h = new Hall((m) => this.ws?.readyState === 1 && this.ws.send(JSON.stringify(m)), this.mic!.getAudioTracks()[0], null, false)
    this.hall = h
    h.onvoice = (id, v) => {
      this.heard.get(id)?.pause()
      this.heard.delete(id)
      if (v) {
        const el = Object.assign(new Audio(), { autoplay: true, srcObject: v })
        this.heard.set(id, el)
        void el.play().catch(() => undefined)
      }
      // The voices come in one way at a time.
      const here = this.heard.has('host')
      for (const el of this.heard.values()) el.muted = !here
      if (here) {
        this.fill()
        this.sound.srcObject = null
      }
      if (id === 'host') this.set(v ? 'in' : 'waiting')
    }
    h.onear = (id, v) => this.ear.voice(id, v)
    if (this.camera) void h.film(this.camera.getVideoTracks()[0], FACE)
    void h.open()
  }
  private leave() {
    this.hall?.close()
    this.hall = undefined
  }
  /** The host asks to go through the server. */
  private async dig(other: Ends) {
    this.fill()
    this.wire(this.servers)
    this.send({ tunnel: await ends() })
    try {
      const [x, desk] = await Tunnel.open(this.ctx!, this.voice!, 1, other, (b) => {
        if (this.ws?.readyState !== 1 || this.ws.bufferedAmount > CROWDED) return false
        this.ws.send(b as Uint8Array<ArrayBuffer>)
        return true
      })
      if (!this.ctx) return x.close()
      this.tunnel = x
      this.sound.srcObject = desk
      void this.sound.play().catch(() => undefined)
      this.set('in')
    } catch {
      this.set('error', t('the_two_networks_dont_meet'))
    }
  }
  private fill() {
    this.tunnel?.close()
    this.tunnel = undefined
  }
  private servers: RTCIceServer[] = []
  private wire(ice: RTCIceServer[]) {
    this.servers = ice
    this.line?.pc.close()
    const pc = new RTCPeerConnection({ iceServers: ice, bundlePolicy: 'max-bundle' })
    this.line = new Line(pc, (d) => this.send(d))
    pc.ontrack = (e) => {
      this.sound.srcObject = new MediaStream([e.track])
      void this.sound.play().catch(() => undefined)
    }
    pc.onconnectionstatechange = () => {
      if (this.line?.pc !== pc || this.hall?.up) return
      if (pc.connectionState === 'connected') this.set('in')
      else if (pc.connectionState === 'failed' || pc.connectionState === 'disconnected') this.set('waiting') // the host tries another way
    }
  }
  /** Turns the camera on or off, or takes the one on the other side of the phone. The host sees it at once, the listeners when the host puts this guest on air. */
  async film(on: boolean, side = this.side) {
    const open = (x: Side) => navigator.mediaDevices.getUserMedia({ video: { width: { ideal: 960 }, height: { ideal: 540 }, frameRate: { ideal: 30 }, facingMode: x } })
    if (!on || side !== this.side) {
      this.camera?.getTracks().forEach((x) => x.stop()) // first: an iPhone keeps only one camera open
      this.camera = undefined
    }
    this.side = side
    try {
      if (on) this.camera ??= await open(side)
      const x = this.camera?.getVideoTracks()[0]
      if (x) x.onended = () => void this.film(false) // unplugged: without this the host goes on seeing the last picture
    } finally {
      const x = this.line?.pc.getTransceivers().find((o) => o.receiver.track.kind === 'video')
      if (x) await this.aim(x.sender)
      await this.hall?.film(this.camera?.getVideoTracks()[0] ?? null, FACE)
      this.send({ camera: !!this.camera })
      this.onchange()
    }
  }
  private async aim(s: RTCRtpSender) {
    await s.replaceTrack(this.camera?.getVideoTracks()[0] ?? null)
    const p = s.getParameters()
    if (!this.camera || !p.encodings?.length) return
    p.encodings[0].maxBitrate = FACE
    await s.setParameters(p).catch(() => undefined)
  }
  /** Only the voice goes through the server. */
  get far() {
    return !!this.tunnel
  }
  mute(v: boolean) {
    this.muted = v
    this.mic?.getAudioTracks().forEach((x) => (x.enabled = !v))
    this.onchange()
  }
  level(): number {
    return this.meter && !this.muted ? loudest(this.meter) : 0
  }
  private set(s: Visit['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close(tell = true, s: Visit['state'] = 'off') {
    clearTimeout(this.timer)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.fill()
    this.leave()
    this.me = {}
    this.line?.pc.close()
    this.line = undefined
    this.mic?.getTracks().forEach((x) => x.stop())
    this.mic = undefined
    this.plugged = this.voice = undefined
    this.camera?.getTracks().forEach((x) => x.stop())
    this.camera = undefined
    this.meter = undefined
    this.ear.close()
    this.directed = ''
    this.sound.srcObject = null
    void this.ctx?.close()
    this.ctx = undefined
    this.gone = false
    this.air = false
    if (tell || s !== 'off') this.set(s)
  }
}
const fingerprint = (sdp: string) => /a=fingerprint:(.+)/.exec(sdp)?.[1]
