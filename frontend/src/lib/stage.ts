import type { Face } from './camera'
import { FILMED } from './places'
import type { Rect } from './places'

// What the host puts in the live video besides the cameras: a picture, the screen of the computer, a title with the name of who is
// talking. The browser puts it all together in the picture that leaves with the cameras: see camera.ts. The server has nothing to do.

const { w: W, h: H } = FILMED
const FADE = 0.3 // seconds
const KEPT = 'openregia-titles'

/** How what is shown and the cameras are put together. */
export type Mix = 'whole' | 'corner' | 'side'
export interface Still {
  id: string
  name: string
  url: string
  img: ImageBitmap
}
export interface Title {
  big: string
  small: string
}

let opened: Promise<IDBDatabase> | undefined
const base = () =>
  (opened ??= new Promise<IDBDatabase>((ok, no) => {
    const r = indexedDB.open('openregia-stage', 1)
    r.onupgradeneeded = () => r.result.createObjectStore('pictures', { keyPath: 'id' })
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  }))
const store = async <T>(mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>) => {
  const s = (await base()).transaction('pictures', mode).objectStore('pictures')
  return new Promise<T>((ok, no) => {
    const r = f(s)
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  })
}

export const screenSupported = () => !!navigator.mediaDevices?.getDisplayMedia

export class Stage {
  /** What is in the video in place of the cameras: '' nothing, 'screen', or a picture. */
  on = ''
  mix: Mix = 'corner'
  pictures: Still[] = []
  titles: Title[] = []
  /** The title in the video, and when it leaves by itself. */
  title: Title | null = null
  accent = '#e4572e'
  screen?: { stream: MediaStream; el: HTMLVideoElement }

  private old = Object.assign(document.createElement('canvas'), { width: W, height: H })
  private since = 0 // the last change
  private off = 0

  constructor(
    private canvas: HTMLCanvasElement,
    private changed: () => void,
    /** The sound of what is shared goes on air. */
    private sound: (s: MediaStream | null) => void,
  ) {
    try {
      this.titles = JSON.parse(localStorage.getItem(KEPT) ?? '[]')
    } catch {
      /* private browsing */
    }
    void store('readonly', (s) => s.getAll())
      .then((l) => Promise.all((l as { id: string; name: string; data: Blob }[]).map((x) => this.read(x.id, x.name, x.data))))
      .then((l) => ((this.pictures = [...l.filter((x) => !!x), ...this.pictures]), this.changed()))
      .catch(() => undefined)
  }
  /** Something of it is in the video. */
  get active() {
    return !!this.on || !!this.title
  }
  /** The picture changes: what was there fades away. */
  private turn(f: () => void) {
    this.old.getContext('2d')!.drawImage(this.canvas, 0, 0)
    this.since = performance.now()
    f()
    this.changed()
  }
  show(id: string) {
    if (id !== this.on) this.turn(() => (this.on = id))
  }
  setMix(m: Mix) {
    this.turn(() => (this.mix = m))
  }

  // ---- the screen
  async share() {
    // the sound of a tab, never that of the whole computer: the desk itself would come back in
    const stream = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 30 }, audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false }, systemAudio: 'exclude', selfBrowserSurface: 'exclude' } as DisplayMediaStreamOptions)
    this.unshare()
    const el = Object.assign(document.createElement('video'), { muted: true, playsInline: true, srcObject: stream })
    void el.play().catch(() => undefined)
    this.screen = { stream, el }
    stream.getVideoTracks()[0].addEventListener('ended', () => this.screen?.stream === stream && this.unshare())
    this.sound(stream.getAudioTracks().length ? stream : null)
    this.show('screen')
    this.changed()
  }
  unshare() {
    if (!this.screen) return
    if (this.on === 'screen') this.show('')
    this.screen.stream.getTracks().forEach((x) => x.stop())
    this.screen.el.srcObject = null
    this.screen = undefined
    this.sound(null)
    this.changed()
  }

  // ---- the pictures
  private async read(id: string, name: string, data: Blob): Promise<Still | null> {
    try {
      return { id, name, url: URL.createObjectURL(data), img: await createImageBitmap(data) }
    } catch {
      return null
    }
  }
  /** Adds pictures of this device. It tells how many cannot be read. */
  async add(files: Iterable<File>) {
    let bad = 0
    for (const f of files) {
      const id = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
      const p = await this.read(id, f.name.replace(/\.[^.]+$/, ''), f)
      if (!p) {
        bad++
        continue
      }
      this.pictures = [...this.pictures, p]
      void store('readwrite', (s) => s.put({ id, name: p.name, data: f })).catch(() => undefined)
    }
    this.changed()
    return bad
  }
  drop(id: string) {
    if (this.on === id) this.show('')
    const p = this.pictures.find((x) => x.id === id)
    this.pictures = this.pictures.filter((x) => x.id !== id)
    if (p) setTimeout(() => (URL.revokeObjectURL(p.url), p.img.close()), 1000)
    void store('readwrite', (s) => s.delete(id)).catch(() => undefined)
    this.changed()
  }

  // ---- the titles
  write(l: Title[]) {
    this.titles = l
    try {
      localStorage.setItem(KEPT, JSON.stringify(l))
    } catch {
      /* private browsing */
    }
    this.changed()
  }
  /** Shows a title, for some seconds or until it is taken away (0). */
  say(x: Title | null, seconds = 0) {
    clearTimeout(this.off)
    this.turn(() => (this.title = x))
    if (x && seconds) this.off = window.setTimeout(() => this.say(null), seconds * 1000)
  }
  close() {
    clearTimeout(this.off)
    this.unshare()
    for (const p of this.pictures) URL.revokeObjectURL(p.url)
    this.on = ''
    this.title = null
  }

  // ---- drawing
  /** The picture with everything in its place. face draws one of the cameras in a part of it. */
  draw(p: CanvasRenderingContext2D, faces: Face[], face: (f: Face, at: Rect) => void, all: () => void) {
    const el = this.on === 'screen' ? this.screen?.el : this.pictures.find((x) => x.id === this.on)?.img
    if (el) {
      const n = this.mix === 'whole' ? 0 : Math.min(faces.length, 4)
      const side = this.mix === 'side' && n > 0
      this.fit(p, el, side ? [0, 0, 0.7, 1] : [0, 0, 1, 1])
      const w = side ? 0.28 : 0.22
      const h = side ? Math.min(0.47, 0.96 / n - 0.02) : 0.22
      const high = n * h + (n - 1) * 0.02
      faces.slice(0, n).forEach((f, i) => face(f, [side ? 0.71 : 0.75, (side ? (1 - high) / 2 : 0.95 - high) + i * (h + 0.02), w, h]))
    } else if (faces.length) all()
    else {
      const g = p.createLinearGradient(0, 0, W, H)
      g.addColorStop(0, this.accent)
      g.addColorStop(1, '#101416')
      p.fillStyle = g
      p.fillRect(0, 0, W, H)
    }
    if (this.title) this.name(p, this.title)
  }
  /** What was there before goes on for a moment, and fades. */
  fade(p: CanvasRenderingContext2D) {
    const k = 1 - (performance.now() - this.since) / 1000 / FADE
    if (k <= 0) return
    p.globalAlpha = k
    p.drawImage(this.old, 0, 0)
    p.globalAlpha = 1
  }
  private fit(p: CanvasRenderingContext2D, el: HTMLVideoElement | ImageBitmap, [x, y, w, h]: Rect) {
    const [iw, ih] = el instanceof HTMLVideoElement ? [el.videoWidth, el.videoHeight] : [el.width, el.height]
    p.fillStyle = '#101416'
    p.fillRect(0, 0, W, H)
    if (!iw || !ih) return
    const k = Math.min((w * W) / iw, (h * H) / ih)
    p.imageSmoothingQuality = 'high'
    p.drawImage(el, (x + w / 2) * W - (iw * k) / 2, (y + h / 2) * H - (ih * k) / 2, iw * k, ih * k)
  }
  /** Low on the left, above the place where the video writes the song. */
  private name(p: CanvasRenderingContext2D, t: Title) {
    const FONT = '"Archivo Variable", Archivo, sans-serif'
    const long = W * 0.62
    const x = W * 0.05
    let y = H * 0.755
    const line = (s: string, size: number, weight: number, back: string, ink: string) => {
      if (!s) return
      p.font = `${weight} ${size}px ${FONT}`
      const w = Math.min(p.measureText(s).width, long)
      const h = size * 1.5
      p.fillStyle = back
      p.fillRect(x, y - h, w + size, h)
      p.fillStyle = ink
      p.textBaseline = 'middle'
      p.fillText(s, x + size / 2, y - h / 2 + size * 0.05, long)
      p.textBaseline = 'alphabetic'
      y -= h
    }
    line(t.small, 27, 500, '#101416', '#ffffff')
    line(t.big, 46, 750, this.accent, bright(this.accent) ? '#101416' : '#ffffff')
  }
}

const bright = (c: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16) / 255)
  return 0.2126 * r ** 2.2 + 0.7152 * g ** 2.2 + 0.0722 * b ** 2.2 > 0.36
}
