import { settle } from './guests'
import { t } from './i18n'
import { loudest } from './meter'

// Phones as cameras. Each one has a line with the server, which passes its picture on to the browser of the host: see
// backend/internal/api/cameras.go. With the picture goes only how loud it is there, as a number.

const PLACES = 6
const FAINT = 3000
const RATE = 2_500_000
const USED = 'openregia-phones'

interface Msg {
  type: string
  id?: string
  key?: string
  name?: string
  token?: string
  station?: string
  message?: string
  on?: boolean
  n?: number
  data?: any
}

/** The pictures between this browser and the server: one that leaves, or some that arrive. */
class Wire {
  pc?: RTCPeerConnection
  up = false
  onface = (_id: string, _s: MediaStream | null) => {}
  onup = () => {}
  private who: string[] = []
  private out?: RTCRtpSender
  private timer = 0
  private tries = 0
  private closed = false
  constructor(
    private send: (m: Msg) => void,
    private film: MediaStreamTrack | null,
    private places: number,
  ) {}
  async open() {
    clearTimeout(this.timer)
    this.pc?.close()
    this.lost()
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' })
    this.pc = pc
    const mine = this.places ? undefined : pc.addTransceiver(this.film ?? 'video', { direction: 'sendonly', sendEncodings: [{ maxBitrate: RATE }] })
    this.out = mine?.sender
    const faces = Array.from({ length: this.places }, () => pc.addTransceiver('video', { direction: 'recvonly' }))
    for (const x of faces) if ('jitterBufferTarget' in x.receiver) x.receiver.jitterBufferTarget = 0 // as soon as it can: who talks is heard at once
    pc.onconnectionstatechange = () => {
      if (this.pc !== pc) return
      clearTimeout(this.timer)
      if (pc.connectionState === 'connected') {
        this.tries = 0
        this.set(true)
      } else if (pc.connectionState === 'failed') this.again(0)
      else if (pc.connectionState === 'disconnected') this.again(FAINT)
    }
    const d = await settle(pc, await pc.createOffer(), false)
    if (this.pc !== pc) return
    this.send({ type: 'line', data: { sdp: d.sdp, layout: { camera: mine?.mid ?? '', faces: faces.map((x) => x.mid) } } })
    this.again(8000)
  }
  private again(after: number) {
    clearTimeout(this.timer)
    this.timer = window.setTimeout(() => {
      this.set(false)
      if (!this.closed) void this.open()
    }, Math.min(15_000, after + 500 * this.tries++))
  }
  check() {
    if (this.pc?.connectionState !== 'connected') void this.open()
  }
  hear(m: Msg) {
    if (m.type === 'line') void this.pc?.setRemoteDescription({ type: 'answer', sdp: m.data.sdp }).catch(() => this.again(0))
    const now = m.data as string[]
    const list = this.pc?.getTransceivers() ?? []
    if (m.type !== 'slots' || !this.places || now.length !== list.length) return
    list.forEach((x, i) => {
      if (now[i] === this.who[i]) return
      if (this.who[i]) this.onface(this.who[i], null)
      if (now[i]) this.onface(now[i], new MediaStream([x.receiver.track]))
    })
    this.who = now
  }
  private lost() {
    for (const id of this.who) if (id) this.onface(id, null)
    this.who = []
  }
  change(track: MediaStreamTrack) {
    this.film = track
    void this.out?.replaceTrack(track)
  }
  private set(up: boolean) {
    if (this.up === up) return
    this.up = up
    this.onup()
  }
  close() {
    this.closed = true
    clearTimeout(this.timer)
    this.pc?.close()
    this.pc = undefined
    this.lost()
    this.set(false)
  }
}

/** A WebSocket that comes back by itself. */
class Talk {
  refused = ''
  onlost = () => {}
  private ws?: WebSocket
  private retry = 0
  private timer = 0
  constructor(
    private url: string,
    private hello: () => object,
    private hear: (m: Msg) => void,
    private over: (why: string) => void,
  ) {
    this.open()
  }
  private open() {
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', ...this.hello() }))
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data as string) as Msg
      if (m.type === 'error') this.refused = m.message ?? ''
      else {
        this.retry = 0
        this.hear(m)
      }
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      if (this.refused) return this.over(this.refused)
      this.onlost()
      this.timer = window.setTimeout(() => this.open(), Math.min(5000, 400 * 2 ** this.retry++))
    }
  }
  send(m: Msg) {
    if (this.ws?.readyState === 1 && this.ws.bufferedAmount < 30_000) this.ws.send(JSON.stringify(m))
  }
  close() {
    clearTimeout(this.timer)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
  }
}

export interface Phone {
  id: string
  name: string
  stream: MediaStream | null
  /** The host lets it be seen. */
  used: boolean
}

const used = (): string[] => {
  try {
    return JSON.parse(sessionStorage.getItem(USED) ?? '[]')
  } catch {
    return []
  }
}

/** The side of the host. */
export class Phones {
  state: 'off' | 'connecting' | 'open' | 'error' = 'off'
  error = ''
  token = ''
  list: Phone[] = []
  onchange = () => {}
  /** Its picture: null when there is none, or it must not be seen. */
  onfilm = (_p: Phone, _s: MediaStream | null) => {}
  onlevel = (_id: string, _level: number) => {}
  onlag = (_id: string, _ms: number) => {}
  private talk?: Talk
  private wire?: Wire
  private films = new Map<string, MediaStream>()
  private ok = new Set(used())
  private told = new Map<string, boolean>()
  constructor(
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}
  /** renew: another link, and who had the old one goes out. */
  open(renew = false) {
    this.talk?.close()
    if (this.state !== 'open') this.set('connecting')
    this.talk = new Talk(
      this.url,
      () => {
        const on = renew
        renew = false
        return { on, ...this.creds?.() }
      },
      (m) => this.hear(m),
      (why) => {
        this.clear()
        this.set('error', why)
      },
    )
  }
  private hear(m: Msg) {
    if (m.type === 'room') {
      this.token = m.token!
      this.set('open')
      if (this.wire) return this.wire.check()
      const w = new Wire((x) => this.talk?.send(x), null, PLACES)
      this.wire = w
      w.onface = (id, s) => {
        if (s) this.films.set(id, s)
        else this.films.delete(id)
        this.show(id)
      }
      void w.open()
    } else if (m.type === 'moved') {
      this.clear()
      this.set('error', t('the_cameras_moved_to_another_window'))
    } else if (m.type === 'guest') {
      if (this.list.some((p) => p.id === m.id)) return
      this.list = [...this.list, { id: m.id!, name: m.name || t('camera_n', { n: this.list.length + 1 }), stream: null, used: this.ok.has(m.id!) }]
      this.show(m.id!)
    } else if (m.type === 'gone') this.forget(m.id!)
    else if (m.type === 'level') {
      this.onlevel(m.id!, (m.n ?? 0) / 1000)
      if (typeof m.data?.late === 'number') void this.late(m.id!, m.data.late)
    } else this.wire?.hear(m)
  }
  private show(id: string) {
    this.list = this.list.map((p) => (p.id === id ? { ...p, stream: this.films.get(id) ?? null } : p))
    const p = this.list.find((x) => x.id === id)
    if (p) this.onfilm(p, p.used ? p.stream : null)
    this.onchange()
  }
  /** Lets one be seen, or not any more. */
  use(id: string, on: boolean) {
    if (on) this.ok.add(id)
    else this.ok.delete(id)
    try {
      sessionStorage.setItem(USED, JSON.stringify([...this.ok].slice(-20)))
    } catch {
      /* private browsing */
    }
    this.list = this.list.map((p) => (p.id === id ? { ...p, used: on } : p))
    this.show(id)
  }
  remove(id: string) {
    this.talk?.send({ type: 'out', id })
    this.forget(id)
  }
  private forget(id: string) {
    const p = this.list.find((x) => x.id === id)
    if (!p) return
    this.onfilm(p, null)
    this.films.delete(id)
    this.told.delete(id)
    this.list = this.list.filter((x) => x.id !== id)
    this.onchange()
  }
  /** The light on the phone of who is seen. */
  light(ids: string[]) {
    for (const p of this.list) {
      const on = ids.includes(p.id)
      if (this.told.get(p.id) === on) continue
      this.told.set(p.id, on)
      this.talk?.send({ type: 'air', id: p.id, on })
    }
  }
  /** How late a picture is here: what it took to leave, the way, what this browser keeps aside, and the moment to take it and to draw it. */
  private async late(id: string, ms: number) {
    const track = this.films.get(id)?.getVideoTracks()[0]
    const r = this.wire?.pc?.getReceivers().find((x) => x.track === track)
    if (!r) return
    let way = 1000 / 30
    for (const s of (await r.getStats()).values()) {
      if (s.type === 'candidate-pair' && s.nominated && s.currentRoundTripTime) way += s.currentRoundTripTime * 500
      if (s.type === 'inbound-rtp' && s.framesDecoded > 0) way += (1000 * ((s.jitterBufferDelay ?? 0) / (s.jitterBufferEmittedCount || 1))) + (1000 * (s.totalDecodeTime ?? 0)) / s.framesDecoded
    }
    this.onlag(id, ms + way)
  }
  private clear() {
    for (const p of [...this.list]) this.forget(p.id)
    this.wire?.close()
    this.wire = undefined
    this.talk?.close()
    this.talk = undefined
    this.token = ''
  }
  private set(s: Phones['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close() {
    this.clear()
    this.set('off')
  }
}

/** The side of the phone. */
export class Lens {
  state: 'off' | 'connecting' | 'in' | 'over' | 'error' = 'off'
  error = ''
  station = ''
  /** Somebody is at the desk. */
  host = false
  /** People see this picture. */
  air = false
  side: 'environment' | 'user' = 'environment'
  stream?: MediaStream
  deaf = false
  onchange = () => {}
  private me: { id?: string; key?: string }
  private talk?: Talk
  private wire?: Wire
  private ctx?: AudioContext
  private meter?: AnalyserNode
  private beat = 0
  private n = 0
  constructor(
    private url: string,
    private token: string,
  ) {
    try {
      this.me = JSON.parse(sessionStorage.getItem(`openregia-lens-${token}`) ?? '{}')
    } catch {
      this.me = {}
    }
  }
  get up() {
    return !!this.wire?.up
  }
  async enter(name: string) {
    this.set('connecting')
    try {
      await this.film(this.side)
    } catch (e: any) {
      return this.set('error', e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use_the_camera') : e.name === 'NotFoundError' || e.name === 'OverconstrainedError' ? t('i_cant_find_a_camera') : t('the_camera_isnt_available_another_program'))
    }
    await this.listen()
    this.talk = new Talk(
      this.url,
      () => ({ token: this.token, name, ...this.me }),
      (m) => this.hear(m),
      (why) => (this.close(), this.set('error', why)),
    )
    this.talk.onlost = () => this.onchange()
    this.beat = window.setInterval(() => void this.tell(), 120)
  }
  /** The camera in front or the one behind. */
  async film(side: Lens['side']) {
    const old = this.stream
    old?.getTracks().forEach((x) => x.stop()) // first: an iPhone keeps only one camera open
    const s = await navigator.mediaDevices.getUserMedia({ video: { facingMode: side, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 30 } } })
    this.side = side
    this.stream = s
    const v = s.getVideoTracks()[0]
    v.contentHint = 'motion'
    v.onended = () => this.stream === s && this.state === 'in' && void this.film(side).catch(() => undefined) // a phone call took it
    this.wire?.change(v)
    this.onchange()
  }
  /** Only to know how loud it is here. Without it, the camera works all the same. */
  private async listen() {
    try {
      const s = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } })
      const ctx = (this.ctx = new AudioContext())
      void ctx.resume()
      this.meter = Object.assign(ctx.createAnalyser(), { fftSize: 4096 })
      ctx.createMediaStreamSource(s).connect(this.meter)
      this.mic = s
    } catch {
      this.deaf = true
    }
  }
  private mic?: MediaStream
  private hear(m: Msg) {
    if (m.type === 'in') {
      this.me = { id: m.id, key: m.key }
      try {
        sessionStorage.setItem(`openregia-lens-${this.token}`, JSON.stringify(this.me))
      } catch {
        /* private browsing */
      }
      this.station = m.station ?? ''
      this.host = !!m.on
      this.set('in')
      if (this.wire) return this.wire.check()
      this.wire = new Wire((x) => this.talk?.send(x), this.stream?.getVideoTracks()[0] ?? null, 0)
      this.wire.onup = () => this.onchange()
      void this.wire.open()
    } else if (m.type === 'air') {
      this.air = !!m.on
      this.onchange()
    } else if (m.type === 'host') {
      this.host = !!m.on
      if (!this.host) this.air = false
      this.onchange()
    } else if (m.type === 'out') {
      this.close()
      this.set('over')
    } else this.wire?.hear(m)
  }
  private async tell() {
    const n = this.meter ? Math.round(Math.min(1, loudest(this.meter)) * 1000) : 0
    const m: Msg = { type: 'level', n }
    if (this.n++ % 16 === 0) {
      let late = 0
      const all = (await this.wire?.pc?.getStats()) ?? new Map()
      for (const s of all.values()) {
        if (s.type === 'candidate-pair' && s.nominated && s.currentRoundTripTime) late += s.currentRoundTripTime * 500
        if (s.type === 'outbound-rtp' && s.framesEncoded > 0) late += (1000 * (s.totalEncodeTime ?? 0)) / s.framesEncoded + (1000 * (s.totalPacketSendDelay ?? 0)) / (s.packetsSent || 1)
      }
      m.data = { late: Math.round(late) }
    }
    this.talk?.send(m)
  }
  private set(s: Lens['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close() {
    clearInterval(this.beat)
    this.talk?.send({ type: 'leave' }) // not a line that dropped: nobody keeps its place
    this.talk?.close()
    this.wire?.close()
    this.talk = this.wire = undefined
    for (const s of [this.stream, this.mic]) s?.getTracks().forEach((x) => x.stop())
    this.stream = this.mic = undefined
    void this.ctx?.close()
    this.ctx = this.meter = undefined
    this.air = false
    if (this.state === 'in') this.set('off')
  }
}
