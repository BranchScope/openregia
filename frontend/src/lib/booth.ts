import { t } from './i18n'
import { Hall } from './hall'
import { loudest } from './meter'

// Who directs a live show from another place. They hear the studio through the server, as a guest does, and talk in the headphones of
// the host. Their voice never goes near the show: here it is played by an audio context that has nothing else in it, and a browser
// refuses to connect the sound of one context to another. See backend/internal/api/booth.go.

export interface Cue {
  id: number
  kind: string // one of the ready ones. Empty: the text
  text: string
  seconds: number
  ago: number
  from: string
  answer: '' | 'yes' | 'wait'
}
export interface BoothView {
  host: string
  studio: boolean
  readers: number
  directors: { id: string; name: string; talks: boolean; wide: boolean }[]
  cues: Cue[]
  called: boolean
  host_id: number
  /** When the time of who is live is over, and in how many seconds. */
  ends: string | null
  left: number
  /** Who comes after them. */
  next: { name: string; ready: boolean; agreed: boolean } | null
}
/** The ready cues, in the order of the buttons. */
export const READY: Record<string, () => string> = {
  wrap_up: () => t('cue_wrap_up'),
  thirty_seconds: () => t('cue_thirty_seconds'),
  guest_on_the_line: () => t('cue_guest_on_the_line'),
  play_a_track: () => t('cue_play_a_track'),
  go_on_talking: () => t('cue_go_on_talking'),
  read_the_messages: () => t('cue_read_the_messages'),
  closer_to_the_microphone: () => t('cue_closer_to_the_microphone'),
  slow_down: () => t('cue_slow_down'),
}
export const cueText = (c: Pick<Cue, 'kind' | 'text'>) => READY[c.kind]?.() ?? c.text

/** When each cue came, by the clock of this page: the seconds go on by themselves. */
export const dated = (v: BoothView) => ({ ...v, over: Date.now() + v.left * 1000, cues: v.cues.map((c) => ({ ...c, at: Date.now() - c.ago * 1000 })) })
export type Booth = ReturnType<typeof dated>

const TONE = 'openregia-cue-tone'
export const toneWanted = () => localStorage.getItem(TONE) === '1'

/** What only the headphones of this computer get: the voice of who directs, and a short tone when a cue comes. */
export class Earpiece {
  private ctx?: AudioContext
  private voices = new Map<string, { el: HTMLAudioElement; from: AudioNode }>()
  private get here() {
    this.ctx ??= new AudioContext({ latencyHint: 'interactive' })
    void this.ctx.resume()
    return this.ctx
  }
  voice(id: string, stream: MediaStream | null) {
    const was = this.voices.get(id)
    was?.from.disconnect()
    if (was) was.el.srcObject = null
    this.voices.delete(id)
    if (!stream) return
    const el = Object.assign(new Audio(), { muted: true, srcObject: stream }) // Chrome wants the same voice to play somewhere, even muted: see Mixer.plug
    void el.play().catch(() => undefined)
    const from = this.here.createMediaStreamSource(stream)
    from.connect(this.here.destination)
    this.voices.set(id, { el, from })
  }
  tone() {
    const c = this.here
    for (const [i, f] of [880, 1175].entries()) {
      const o = new OscillatorNode(c, { frequency: f })
      const g = new GainNode(c, { gain: 0 })
      const at = c.currentTime + 0.02 + i * 0.14
      g.gain.setValueAtTime(0, at)
      g.gain.linearRampToValueAtTime(0.12, at + 0.01)
      g.gain.setTargetAtTime(0, at + 0.08, 0.02)
      o.connect(g).connect(c.destination)
      o.start(at)
      o.stop(at + 0.25)
    }
  }
  setTone(on: boolean) {
    localStorage.setItem(TONE, on ? '1' : '0')
    if (on) this.tone()
  }
  close() {
    for (const id of [...this.voices.keys()]) this.voice(id, null)
    void this.ctx?.close()
    this.ctx = undefined
  }
}

/** The line with the booth: the side of who directs, that of a page that only shows the cues, and that of who comes next. */
export class BoothLine {
  state: 'off' | 'connecting' | 'in' | 'error' = 'off'
  error = ''
  me = ''
  dj = 0 // who they are live as
  view?: Booth
  /** Whether who opened a page of the cues can answer them, and whether who can is on air from the Studio with their own account. */
  voice = { can: true, studio: false }
  /** The sound of the studio: there is none, it is on its way, it is here. */
  sound: 'none' | 'coming' | 'here' = 'none'
  talking = false
  wide = false // the guests hear it too
  deaf = false // there is no microphone to talk with
  onchange = () => {}
  onfresh = (_cues: Cue[]) => {}
  private ws?: WebSocket
  private hall?: Hall
  private mic?: MediaStream
  private ctx?: AudioContext
  private meter?: AnalyserNode
  private heard = new Map<string, HTMLAudioElement>()
  private volume = 1
  private last = 0
  private retry = 0
  private timer = 0

  constructor(
    private url: string,
    private as: 'direct' | 'read' | 'next',
    private creds?: () => { user: string; password: string },
  ) {}

  async enter() {
    this.close(false)
    this.set('connecting')
    if (this.as === 'direct') {
      // The page plays sound, and asks for the microphone, only after a tap: this one.
      try {
        this.mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } })
        this.ctx = new AudioContext()
        void this.ctx.resume()
        this.meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
        this.ctx.createMediaStreamSource(this.mic).connect(this.meter)
        for (const x of this.mic.getAudioTracks()) x.enabled = false
        this.deaf = false
      } catch {
        this.deaf = true // they can still listen, and press the cues
      }
    }
    if (this.state === 'connecting') this.call()
  }
  private call() {
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let refused = ''
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', as: this.as, ...this.creds?.() }))
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data)
      if (m.type === 'error') refused = m.message
      else this.hear(m)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      this.talk(false)
      if (refused || this.retry > 30) {
        this.close(false)
        return this.set('error', refused || t('the_server_didnt_answer_try_again'))
      }
      this.silence()
      this.set('connecting')
      this.timer = window.setTimeout(() => this.call(), Math.min(5000, 500 * 2 ** this.retry++))
    }
  }
  private send(m: object) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }
  private hear(m: any) {
    if (m.type === 'in') {
      this.retry = 0
      this.me = m.id
      this.dj = m.n ?? 0
      this.set('in')
    } else if (m.type === 'room') {
      this.silence()
      if (m.hall) this.listen()
      this.onchange()
    } else if (m.type === 'voice') {
      this.voice = m.data // the cues come right after it
    } else if (m.type === 'booth') {
      this.view = dated(m.data)
      const fresh = this.view.cues.filter((c) => c.id > this.last && !c.answer)
      this.last = Math.max(0, ...this.view.cues.map((c) => c.id))
      if (fresh.length) this.onfresh(fresh)
      this.onchange()
    } else this.hall?.hear(m)
  }
  private listen() {
    const h = new Hall((m) => this.send(m), this.mic?.getAudioTracks()[0] ?? null, null, false, true)
    this.hall = h
    this.sound = 'coming'
    h.onvoice = (id, v) => {
      this.heard.get(id)?.pause()
      this.heard.delete(id)
      if (v) {
        const el = Object.assign(new Audio(), { autoplay: true, srcObject: v, volume: this.volume })
        this.heard.set(id, el)
        void el.play().catch(() => undefined)
      }
      this.sound = this.heard.has('host') ? 'here' : 'coming'
      this.onchange()
    }
    void h.open()
  }
  private silence() {
    this.hall?.close()
    this.hall = undefined
    this.sound = 'none'
  }
  talk(on: boolean) {
    if (on === this.talking || (on && (this.deaf || this.sound !== 'here'))) return
    this.talking = on
    for (const x of this.mic?.getAudioTracks() ?? []) x.enabled = on
    this.send({ type: 'talk', on, beside: this.wide })
    this.onchange()
  }
  setWide(on: boolean) {
    this.wide = on
    if (this.talking) this.send({ type: 'talk', on: true, beside: on })
    this.onchange()
  }
  cue(c: { kind?: string; text?: string; seconds?: number }) {
    this.send({ type: 'cue', name: c.kind, message: c.text, n: c.seconds })
  }
  undo(id: number) {
    this.send({ type: 'undo', id: String(id) })
  }
  answer(id: number, yes: boolean) {
    this.send({ type: 'answer', id: String(id), on: yes })
  }
  summon() {
    this.send({ type: 'call' })
  }
  seen() {
    this.send({ type: 'seen' })
  }
  give() {
    this.send({ type: 'give' })
  }
  agree(on: boolean) {
    this.send({ type: 'agree', on })
  }
  loud(v: number) {
    this.volume = v
    for (const el of this.heard.values()) el.volume = v
  }
  level() {
    return this.meter && this.talking ? loudest(this.meter) : 0
  }
  private set(s: BoothLine['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close(tell = true) {
    clearTimeout(this.timer)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.silence()
    this.talking = false
    this.view = undefined
    this.mic?.getTracks().forEach((x) => x.stop())
    this.mic = this.meter = undefined
    void this.ctx?.close()
    this.ctx = undefined
    this.last = this.retry = 0
    if (tell) this.set('off')
  }
}
