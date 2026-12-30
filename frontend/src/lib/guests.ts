import { t } from '@/lib/i18n'
import type { Mixer } from './mixer'

// Guests of a live show. The sound goes straight between the browser of the host and those of the guests (WebRTC);
// the server only passes the few messages with which they find each other. The host always makes the offers.

interface Msg {
  type: string
  id?: string
  name?: string
  data?: { sdp?: RTCSessionDescriptionInit; ice?: RTCIceCandidateInit | null }
  token?: string
  station?: string
  message?: string
  on?: boolean
  ice?: RTCIceServer[]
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
async function settle(pc: RTCPeerConnection, d: RTCSessionDescriptionInit, stereo: boolean) {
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
}

/** The host's side: who is in the studio, and the wires between them and the desk. */
export class Room {
  state: 'off' | 'connecting' | 'open' | 'error' = 'off'
  error = ''
  token = ''
  guests: Guest[] = []
  onchange = () => {}
  private ws?: WebSocket
  private ice: RTCIceServer[] = []
  private lines = new Map<string, Line>()
  private retry = 0
  private timer = 0

  constructor(
    private mixer: Mixer,
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}

  /** Opens the studio to guests. `renew` makes a new link and leaves out whoever had the old one. */
  open(renew = false) {
    clearTimeout(this.timer)
    const old = this.ws
    this.ws = undefined
    old?.close()
    if (this.state !== 'open') this.set('connecting')
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let refused = ''
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', on: renew, ...this.creds?.() }))
    ws.onmessage = (e) => {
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
        break
      case 'guest':
        await this.welcome(m.id!, m.name!)
        break
      case 'gone':
        this.forget(m.id!)
        break
      case 'signal': {
        const l = this.lines.get(m.id!)
        if (m.data?.sdp) await l?.remote(m.data.sdp).catch(() => this.mark(m.id!, 'failed'))
        await l?.ice(m.data?.ice)
      }
    }
  }
  private async welcome(id: string, name: string) {
    const was = this.guests.find((g) => g.id === id)
    this.lines.get(id)?.pc.close()
    if (!was) this.guests = [...this.guests, { id, name, state: 'connecting', on: false, vol: 1 }]
    await this.mixer.ctx.resume()
    const pc = new RTCPeerConnection({ iceServers: this.ice, bundlePolicy: 'max-bundle' })
    const l = new Line(pc, (data) => this.send({ type: 'signal', id, data }))
    this.lines.set(id, l)
    const mix = this.mixer.guest(id)
    pc.addTransceiver(mix.getAudioTracks()[0], { direction: 'sendrecv', streams: [mix] })
    pc.ontrack = (e) => {
      this.mixer.plug(id, new MediaStream([e.track]))
      this.apply(id)
    }
    const offer = async () => {
      const d = await settle(pc, await pc.createOffer(), false)
      this.send({ type: 'signal', id, data: { sdp: d } })
    }
    pc.onconnectionstatechange = () => {
      if (this.lines.get(id) !== l) return
      if (pc.connectionState === 'connected') this.mark(id, 'in')
      else if (pc.connectionState === 'failed') {
        this.mark(id, 'failed')
        pc.restartIce()
        void offer()
      } else if (pc.connectionState === 'disconnected') this.mark(id, 'connecting')
    }
    this.onchange()
    await offer()
  }
  private mark(id: string, state: Guest['state']) {
    this.change(id, { state })
    if (state === 'in') this.tell(id)
  }
  private change(id: string, o: Partial<Guest>) {
    this.guests = this.guests.map((g) => (g.id === id ? { ...g, ...o } : g))
    this.onchange()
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
  remove(id: string) {
    this.send({ type: 'out', id })
    this.forget(id)
  }
  private forget(id: string) {
    this.lines.get(id)?.pc.close()
    this.lines.delete(id)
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
    this.clear()
    this.set('off')
  }
}

/** The guest's side: a microphone to send, and what the host sends back. */
export class Visit {
  state: 'off' | 'connecting' | 'waiting' | 'in' | 'over' | 'error' = 'off'
  error = ''
  air = false
  muted = false
  onchange = () => {}
  readonly sound = new Audio()
  private ctx?: AudioContext
  private meter?: AnalyserNode
  private mic?: MediaStream
  private line?: Line
  private ws?: WebSocket
  private retry = 0
  private timer = 0

  constructor(private url: string) {
    this.sound.autoplay = true
  }
  async enter(token: string, name: string, headphones: boolean) {
    this.set('connecting')
    this.close(false)
    // The page plays sound only after a tap: this one.
    this.ctx = new AudioContext()
    void this.ctx.resume()
    try {
      this.mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: !headphones, noiseSuppression: !headphones, autoGainControl: !headphones } })
    } catch (e: any) {
      return this.set('error', e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use') : e.name === 'NotFoundError' ? t('i_cant_find_a_microphone') : t('the_microphone_isnt_available_another_program'))
    }
    this.meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
    this.ctx.createMediaStreamSource(this.mic).connect(this.meter)
    this.mute(this.muted)
    this.call(token, name)
  }
  private call(token: string, name: string) {
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let last = ''
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', token, name }))
    ws.onmessage = (e) => {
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
        this.wire(m.ice ?? [])
        this.set('waiting')
        break
      case 'host': // it came back with a new desk, or went away
        if (!m.on) {
          this.air = false
          this.set('waiting')
        }
        break
      case 'air':
        this.air = !!m.on
        this.onchange()
        break
      case 'signal': {
        if (m.data?.sdp) {
          const fresh = this.line?.pc.remoteDescription && fingerprint(this.line.pc.remoteDescription.sdp) !== fingerprint(m.data.sdp.sdp!)
          if (fresh) this.wire(this.servers) // another desk: the old line is of no use
          const l = this.line!
          await l.remote(m.data.sdp)
          for (const x of l.pc.getTransceivers())
            if (!x.sender.track) {
              x.direction = 'sendrecv'
              await x.sender.replaceTrack(this.mic!.getAudioTracks()[0])
            }
          this.send({ sdp: await settle(l.pc, await l.pc.createAnswer(), true) })
        }
        await this.line?.ice(m.data?.ice)
      }
    }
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
      if (this.line?.pc !== pc) return
      if (pc.connectionState === 'connected') this.set('in')
      else if (pc.connectionState === 'failed') this.set('error', t('the_two_networks_dont_meet'))
      else if (pc.connectionState === 'disconnected') this.set('waiting')
    }
  }
  mute(v: boolean) {
    this.muted = v
    this.mic?.getAudioTracks().forEach((x) => (x.enabled = !v))
    this.onchange()
  }
  level(): number {
    if (!this.meter || this.muted) return 0
    const b = new Float32Array(this.meter.fftSize)
    this.meter.getFloatTimeDomainData(b)
    return Math.min(1, b.reduce((p, x) => Math.max(p, Math.abs(x)), 0))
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
    this.line?.pc.close()
    this.line = undefined
    this.mic?.getTracks().forEach((x) => x.stop())
    this.mic = undefined
    this.meter = undefined
    this.sound.srcObject = null
    void this.ctx?.close()
    this.ctx = undefined
    this.air = false
    if (tell || s !== 'off') this.set(s)
  }
}
const fingerprint = (sdp: string) => /a=fingerprint:(.+)/.exec(sdp)?.[1]
