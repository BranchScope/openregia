import { t } from '@/lib/i18n'
import { toast } from '@/ui'
import type { Mixer } from './mixer'
import { FILMED, cell, cuts, remember, remembered } from './places'
import type { Plan, Rect } from './places'
import { Stage } from './stage'

// The camera of the host, and those of the guests who are on air, become one picture. It leaves with the same sound that
// goes on air: the server compares the two and shows each picture together with its words.

const { w: W, h: H } = FILMED
const FPS = 30
const FULL = 3_000_000
const LOWEST = 500_000

/** What this browser says it can record. A phone may say so and then send something nobody can read: see check. */
const kinds = () => ['video/webm;codecs=vp8,opus', 'video/mp4;codecs=avc1.42E01F,mp4a.40.2', 'video/webm;codecs=h264,opus', 'video/webm', 'video/mp4'].filter((m) => MediaRecorder.isTypeSupported(m))
const PATIENCE = 8 // seconds before trying another one
export const cameraSupported = () => typeof MediaRecorder !== 'undefined' && !!HTMLCanvasElement.prototype.captureStream && !!navigator.mediaDevices?.getUserMedia && kinds().length > 0

export type CameraMode = 'voice' | 'always' | 'never'
export type Side = 'user' | 'environment'
/** A phone or a tablet: it has a camera in front and one behind, each with several lenses that nobody knows by name. */
export const handheld = () => matchMedia('(pointer: coarse)').matches && navigator.maxTouchPoints > 0
export interface Face {
  id: string // empty: the host
  name: string
  el: HTMLVideoElement
  stream: MediaStream
  /** Listeners hear them. */
  on: boolean
  /** Whether they can be in the video: the host decides. */
  shown: boolean
}

const player = (stream: MediaStream) => {
  const el = Object.assign(document.createElement('video'), { muted: true, playsInline: true, srcObject: stream })
  void el.play().catch(() => undefined)
  return el
}

export class Camera {
  on = false
  mode: CameraMode = 'voice'
  /** What the server says: whether a live video is running, whether picture and voice are in step, seconds of delay,
   * whether it hears something, how many pictures it showed (-1: nobody asked for them). */
  server: { video: boolean; found: boolean; lag: number; sound: boolean; pictures: number } | null = null
  visible = false
  device = ''
  /** On a phone: the camera in front or the one behind. */
  side: Side = 'user'
  onchange = () => {}
  /** Where the cameras go in the video. */
  plan: Plan = remembered()
  readonly canvas = Object.assign(document.createElement('canvas'), { width: W, height: H })
  private pen = this.canvas.getContext('2d', { alpha: false })!
  /** Pictures, titles and the screen of the computer. */
  readonly stage = new Stage(this.canvas, () => (this.run(), this.sync(), this.onchange()), (s) => this.mixer.bring(s))
  private own?: Face
  private guests = new Map<string, Face>()
  private kept = new Set<string>() // who must not be seen, also when they turn their camera off and on
  private who = '' // the faces in the picture, and the part of it that each one fills
  private parts: Rect[] = []
  private told = ''
  private telling = 0
  private clock?: Worker
  private ws?: WebSocket
  private rec?: MediaRecorder
  private rate = FULL
  private kind = 0
  private since = 0 // with this kind of recording
  private shown = 0 // since when the camera must be seen
  private hide = 0
  private retry = 0

  constructor(
    private mixer: Mixer,
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}

  /** Which one: the id of a camera or, on a phone, its side. */
  async turnOn(which?: string) {
    const hand = handheld()
    const was = hand ? this.side : this.device
    const open = async (x: string) => {
      const stream = await navigator.mediaDevices.getUserMedia({ video: { ...(hand ? { facingMode: x } : x && { deviceId: { exact: x } }), width: { ideal: W }, height: { ideal: H }, frameRate: { ideal: FPS } } })
      this.own = { id: '', name: '', on: true, shown: !this.kept.has(''), stream, el: player(stream) }
      this.own.el.onresize = () => this.onchange() // the phone was turned
      stream.getVideoTracks()[0].onended = () => { // unplugged: without this the last picture stays in the video
        if (this.own?.stream !== stream) return
        this.turnOff()
        toast(t('the_camera_was_disconnected'), 'error')
      }
      if (hand) this.side = x as Side
      else this.device = stream.getVideoTracks()[0].getSettings().deviceId ?? x
    }
    this.own?.stream.getTracks().forEach((x) => x.stop()) // first: an iPhone keeps only one camera open
    try {
      await open(which ?? was)
    } catch (e) {
      if (this.on) await open(was).catch(() => this.turnOff())
      throw e
    }
    this.on = true
    this.run()
    this.sync()
    this.onchange()
  }
  /** The picture is drawn while there is something in it: a camera, of the host or of a guest, or what the host shows. */
  private run() {
    const want = !!this.own || this.guests.size > 0 || !!this.stage?.active
    if (want === !!this.clock) return
    if (!want) {
      this.clock!.terminate()
      this.clock = undefined
      return
    }
    // The timers of a page in the background go once per second, those of a worker do not.
    const u = URL.createObjectURL(new Blob([`setInterval(() => postMessage(0), ${1000 / FPS})`], { type: 'text/javascript' }))
    this.clock = new Worker(u)
    URL.revokeObjectURL(u)
    this.clock.onmessage = () => this.draw()
  }
  /** The phone is held upright, and most of the picture is cut away. */
  get upright() {
    return !!this.own && this.own.el.videoHeight > this.own.el.videoWidth
  }
  turnOff() {
    this.on = false
    this.own?.stream.getTracks().forEach((x) => x.stop())
    this.own = undefined
    this.run()
    this.sync()
    this.onchange()
  }
  /** The page is closing. */
  close() {
    this.stage.close()
    for (const id of [...this.guests.keys()]) this.face(id, '', null)
    this.turnOff()
    this.leave()
  }
  setMode(m: CameraMode) {
    this.mode = m
    this.sync()
    this.onchange()
  }
  /** A guest turned their camera on (stream) or off. */
  face(id: string, name: string, stream: MediaStream | null) {
    const was = this.guests.get(id)
    if (was) was.el.srcObject = null
    if (stream) this.guests.set(id, { id, stream, el: player(stream), name, on: was?.on ?? false, shown: !this.kept.has(id) })
    else this.guests.delete(id)
    this.run()
    this.sync()
    this.onchange()
  }
  /** Everybody who has a camera on, the host first. */
  get everybody(): Face[] {
    return [...(this.own ? [this.own] : []), ...this.guests.values()]
  }
  /** Those who are in the picture. */
  get faces(): Face[] {
    return this.everybody.filter((f) => f.on && f.shown && f.el.videoWidth > 0)
  }
  /** Keeps somebody out of the video, or lets them in again. */
  keep(id: string, shown: boolean) {
    if (shown) this.kept.delete(id)
    else this.kept.add(id)
    for (const f of this.everybody) if (f.id === id) f.shown = shown
    this.onchange()
  }
  out(id: string) {
    return this.kept.has(id)
  }
  /** The guests, in the order they are shown. */
  order(ids: string[]) {
    this.guests = new Map(ids.flatMap((id) => (this.guests.has(id) ? [[id, this.guests.get(id)!]] : [])))
    this.onchange()
  }
  /** Puts the cameras somewhere else. later: they are still moving. */
  put(plan: Plan, later = false) {
    this.plan = plan
    remember(plan)
    clearTimeout(this.telling)
    if (later) this.telling = window.setTimeout(() => this.sync(), 250)
    else {
      this.who = '' // the faces are cut in another way
      this.sync()
    }
    this.onchange()
  }
  /** Listeners see the guests that they hear. */
  air(id: string, on: boolean) {
    const g = this.guests.get(id)
    if (g) g.on = on
    this.sync()
  }

  /** Called whenever something changes on the desk. */
  sync() {
    if (this.clock && this.mixer.state === 'live' && this.mixer.line?.air !== false) this.enter()
    else return this.leave()
    const want = this.stage.active || this.faces.length > 0 && (this.mode === 'always' || (this.mode === 'voice' && this.mixer.voices()))
    if (want) {
      clearTimeout(this.hide)
      this.hide = 0
      this.show(true)
    } else if (this.visible && !this.hide) this.hide = window.setTimeout(() => ((this.hide = 0), this.show(false)), this.mode === 'never' || !this.faces.length ? 0 : 1500)
    else this.show(this.visible) // perhaps in another place
  }
  private show(on: boolean) {
    const list = this.stage.active ? [] : cuts(this.plan, this.faces.length) // what the host shows takes the whole video
    const spot = !list.length ? '' : this.plan.spot === 'cover' ? 'cover' : 'free'
    const key = JSON.stringify([on, spot, list])
    if (this.told === key || this.ws?.readyState !== 1) return
    this.told = key
    this.send({ type: 'show', on, at: now(), spot, cuts: list })
    if (this.visible === on) return
    this.visible = on
    this.shown = on ? now() : 0
    this.onchange()
  }

  private draw() {
    const faces = this.faces
    const who = faces.map((f) => f.id).join() + faces.length
    if (who !== this.who) { // somebody came in or left: the places change with the picture
      this.who = who
      const list = cuts(this.plan, faces.length)
      this.parts = faces.map((_, i) => list[i]?.src ?? cell(i, faces.length))
      this.sync()
    }
    const st = this.stage
    const alone = st.active || this.plan.spot === 'full'
    const p = this.pen
    p.fillStyle = '#101416'
    p.fillRect(0, 0, W, H)
    const face = (f: Face, at: Rect) => {
      const [x, y, w, h] = at.map((v, j) => v * (j % 2 ? H : W))
      const k = Math.max(w / f.el.videoWidth, h / f.el.videoHeight)
      const sw = w / k
      const sh = h / k
      p.drawImage(f.el, (f.el.videoWidth - sw) / 2, (f.el.videoHeight - sh) / 2, sw, sh, x, y, w, h)
      if (!f.name) return
      const s = alone ? Math.max(0.6, Math.min(1, w / 480)) : Math.max(1, (Math.min(w, h * 1.4) * 0.075) / 26) // it gets smaller with the face
      p.font = `600 ${26 * s}px "Archivo Variable", Archivo, sans-serif`
      const long = Math.min(p.measureText(f.name).width, w - 72 * s)
      p.fillStyle = 'rgba(0,0,0,.6)'
      p.fillRect(x + 20 * s, y + h - 64 * s, long + 32 * s, 44 * s)
      p.fillStyle = '#fff'
      p.fillText(f.name, x + 36 * s, y + h - 33 * s, long)
    }
    const all = () => faces.forEach((f, i) => face(f, st.active ? cell(i, faces.length) : this.parts[i]))
    if (st.active) st.draw(p, this.mode === 'never' ? [] : faces, face, all)
    else all()
    st.fade(p)
    if (this.rec && this.ws && this.ws.bufferedAmount > this.rate / 4) this.slower() // two seconds are waiting: the network can't keep up
  }

  private enter() {
    if (this.ws) return
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    let refused = false
    ws.onopen = () => {
      ws.send(JSON.stringify({ type: 'hello', ...this.creds?.() }))
      this.visible = false
      this.told = ''
      this.since = now()
      this.show(false) // where they will be: the recording is read in the right size
      this.record()
      this.sync()
    }
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data as string)
      if (m.type === 'again') this.again()
      else if (m.type === 'error') refused = true
      else if (m.type === 'state') {
        this.retry = 0
        this.server = m
        this.check()
        this.onchange()
      }
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.drop()
      this.onchange()
      if (++this.retry < 20) setTimeout(() => this.sync(), refused ? 1500 : 3000)
    }
  }
  private leave() {
    this.retry = 0
    clearTimeout(this.hide)
    this.hide = 0
    this.drop()
  }
  private drop() {
    const ws = this.ws
    this.ws = undefined
    this.stopRec()
    ws?.close()
    this.server = null
    this.visible = false
  }
  private send(m: object) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }
  private stopRec() {
    const r = this.rec
    this.rec = undefined
    if (r) {
      r.ondataavailable = r.onstop = null
      if (r.state !== 'inactive') r.stop()
    }
  }
  private record() {
    const ws = this.ws
    if (ws?.readyState !== 1) return
    const kind = kinds()[this.kind]
    const rec = new MediaRecorder(new MediaStream([...this.canvas.captureStream(FPS).getVideoTracks(), ...this.mixer.air.getAudioTracks()]), { mimeType: kind, videoBitsPerSecond: this.rate, audioBitsPerSecond: 96_000 })
    rec.onstart = () => this.rec === rec && this.send({ type: 'start', at: now(), kind: rec.mimeType || kind })
    rec.ondataavailable = (e) => e.data.size && this.rec === rec && ws.readyState === 1 && ws.send(e.data)
    this.rec = rec
    rec.start(100)
  }
  /** The server cannot read what arrives: record it in another way. */
  private check() {
    const s = this.server!
    const deaf = !s.sound
    const blind = s.pictures === 0 && this.shown > 0 && now() - this.shown > PATIENCE
    if ((!deaf && !blind) || now() - this.since < PATIENCE || this.kind >= kinds().length - 1) return
    this.kind++
    this.since = now()
    this.again()
  }
  /** A new recording, from its beginning. */
  private again() {
    this.stopRec()
    this.record()
  }
  private slower() {
    this.rate = Math.max(LOWEST, this.rate / 2)
    this.stopRec()
    const wait = setInterval(() => {
      if (this.ws && this.ws.bufferedAmount > 20_000) return
      clearInterval(wait)
      if (this.ws && !this.rec) this.record()
    }, 200)
  }
}

const now = () => performance.now() / 1000
