import type { Mixer } from './mixer'

// The camera of the host, and those of the guests who are on air, become one picture. It leaves with the same sound that
// goes on air: the server compares the two and shows each picture together with its words.

const W = 1280
const H = 720
const FPS = 30
const FULL = 3_000_000
const LOWEST = 500_000

const kind = () => ['video/webm;codecs=vp8,opus', 'video/webm;codecs=h264,opus', 'video/webm', 'video/mp4'].find((m) => MediaRecorder.isTypeSupported(m))
export const cameraSupported = () => typeof MediaRecorder !== 'undefined' && !!HTMLCanvasElement.prototype.captureStream && !!navigator.mediaDevices?.getUserMedia && !!kind()

export type CameraMode = 'voice' | 'always' | 'never'
interface Face {
  el: HTMLVideoElement
  name: string
  on: boolean
}

const player = (stream: MediaStream) => {
  const el = Object.assign(document.createElement('video'), { muted: true, playsInline: true, srcObject: stream })
  void el.play().catch(() => undefined)
  return el
}

export class Camera {
  on = false
  mode: CameraMode = 'voice'
  /** What the server says: whether a live video is running, whether picture and voice are in step, seconds of delay. */
  server: { video: boolean; found: boolean; lag: number } | null = null
  visible = false
  device = ''
  onchange = () => {}
  readonly canvas = Object.assign(document.createElement('canvas'), { width: W, height: H })
  private pen = this.canvas.getContext('2d', { alpha: false })!
  private own?: { stream: MediaStream; el: HTMLVideoElement }
  private guests = new Map<string, Face>()
  private clock?: Worker
  private ws?: WebSocket
  private rec?: MediaRecorder
  private rate = FULL
  private hide = 0
  private retry = 0

  constructor(
    private mixer: Mixer,
    private url: string,
    private creds?: () => { user: string; password: string },
  ) {}

  async turnOn(device = this.device) {
    const stream = await navigator.mediaDevices.getUserMedia({ video: { deviceId: device ? { exact: device } : undefined, width: { ideal: W }, height: { ideal: H }, frameRate: { ideal: FPS } } })
    this.own?.stream.getTracks().forEach((x) => x.stop())
    this.own = { stream, el: player(stream) }
    this.device = stream.getVideoTracks()[0].getSettings().deviceId ?? device
    if (!this.on) {
      this.on = true
      // The timers of a page in the background go once per second, those of a worker do not.
      const u = URL.createObjectURL(new Blob([`setInterval(() => postMessage(0), ${1000 / FPS})`], { type: 'text/javascript' }))
      this.clock = new Worker(u)
      URL.revokeObjectURL(u)
      this.clock.onmessage = () => this.draw()
    }
    this.sync()
    this.onchange()
  }
  turnOff() {
    this.on = false
    this.clock?.terminate()
    this.clock = undefined
    this.own?.stream.getTracks().forEach((x) => x.stop())
    this.own = undefined
    this.leave()
    this.onchange()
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
    if (stream) this.guests.set(id, { el: player(stream), name, on: was?.on ?? false })
    else this.guests.delete(id)
  }
  /** Listeners see the guests that they hear. */
  air(id: string, on: boolean) {
    const g = this.guests.get(id)
    if (g) g.on = on
    this.sync()
  }

  /** Called whenever something changes on the desk. */
  sync() {
    if (this.on && this.mixer.state === 'live') this.enter()
    else return this.leave()
    const want = this.mode === 'always' || (this.mode === 'voice' && this.mixer.voices())
    if (want) {
      clearTimeout(this.hide)
      this.hide = 0
      this.show(true)
    } else if (this.visible && !this.hide) this.hide = window.setTimeout(() => ((this.hide = 0), this.show(false)), this.mode === 'never' ? 0 : 1500)
  }
  private show(on: boolean) {
    if (this.visible === on) return
    this.visible = on
    this.send({ type: 'show', on, at: now() })
    this.onchange()
  }

  private draw() {
    const faces = [this.own && { el: this.own.el, name: '' }, ...[...this.guests.values()].filter((g) => g.on)].filter((f) => f && f.el.videoWidth > 0) as { el: HTMLVideoElement; name: string }[]
    const p = this.pen
    p.fillStyle = '#101416'
    p.fillRect(0, 0, W, H)
    const cols = faces.length < 2 ? 1 : faces.length === 2 || faces.length === 4 ? 2 : 3
    const rows = Math.ceil(faces.length / cols)
    const gap = faces.length > 1 ? 8 : 0
    const w = (W - gap * (cols - 1)) / cols
    const h = (H - gap * (rows - 1)) / Math.max(1, rows)
    faces.forEach((f, i) => {
      const x = (i % cols) * (w + gap)
      const y = Math.floor(i / cols) * (h + gap)
      const k = Math.max(w / f.el.videoWidth, h / f.el.videoHeight)
      const sw = w / k
      const sh = h / k
      p.drawImage(f.el, (f.el.videoWidth - sw) / 2, (f.el.videoHeight - sh) / 2, sw, sh, x, y, w, h)
      if (!f.name) return
      p.font = '600 26px "Archivo Variable", Archivo, sans-serif'
      const long = Math.min(p.measureText(f.name).width, w - 72)
      p.fillStyle = 'rgba(0,0,0,.6)'
      p.fillRect(x + 20, y + h - 64, long + 32, 44)
      p.fillStyle = '#fff'
      p.fillText(f.name, x + 36, y + h - 33, long)
    })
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
    const rec = new MediaRecorder(new MediaStream([...this.canvas.captureStream(FPS).getVideoTracks(), ...this.mixer.air.getAudioTracks()]), { mimeType: kind(), videoBitsPerSecond: this.rate, audioBitsPerSecond: 96_000 })
    rec.onstart = () => this.rec === rec && this.send({ type: 'start', at: now() })
    rec.ondataavailable = (e) => e.data.size && this.rec === rec && ws.readyState === 1 && ws.send(e.data)
    this.rec = rec
    rec.start(100)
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
