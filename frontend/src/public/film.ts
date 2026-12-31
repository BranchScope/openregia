import { here } from '@/lib/api'
import { middle } from '@/lib/places'
import type { Cut, Rect } from '@/lib/places'

/** Whether this browser can show the pictures of a camera by itself. Without HTTPS it keeps its decoder to itself. */
export const films = { ok: 'VideoDecoder' in window }

interface Shot {
  at: number // seconds, by the clock of the camera
  config?: Uint8Array // what the decoder must know: only complete pictures have it
  data: Uint8Array
}

/** From a moment on the camera is seen, or not: in the whole video, or each face in a place of its own. */
export interface Turn {
  at: number
  on: boolean
  bare?: boolean // the picture as it comes, without writing over it
  spot?: 'cover' | 'free'
  cuts?: Cut[]
}

const AHEAD = 0.35 // seconds decoded before they are needed
const HELD = 8 // pictures: phones have few of them to give

/**
 * The camera of the host, shown over the sound this device is playing. The pictures arrive as soon as they are filmed,
 * before the sound that goes with them: each one waits here until that sound is heard.
 */
export class Film {
  private zero = 0 // the moment of the broadcast when the clock of the camera began
  private turns: Turn[] = []
  private over = 0
  private shots: Shot[] = [] // still to be decoded
  private config?: Uint8Array
  private ready: VideoFrame[] = []
  private decoder: VideoDecoder | null = null
  private known = '' // the configuration of the decoder
  private wrong = 0
  private drawn = ''
  private whole = false // everything has arrived
  private gone = new AbortController()

  constructor(
    private short: string,
    readonly id: number,
    private now: () => number,
    private failed: () => void,
  ) {
    void this.read()
  }

  close() {
    this.gone.abort()
    this.clear()
  }

  private clear() {
    if (this.decoder?.state !== 'closed') this.decoder?.close()
    this.decoder = null
    for (const f of this.ready.splice(0)) f.close()
  }

  private async read() {
    for (let i = 0; i < 6 && !this.gone.signal.aborted; i++) {
      try {
        const r = await fetch(here(`/api/public/${this.short}/camera?id=${this.id}&from=${Math.round(this.now())}`), { signal: this.gone.signal })
        if (!r.ok || !r.body) break
        this.shots = []
        this.clear()
        const reader = r.body.getReader()
        let rest = new Uint8Array(0)
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          const all = new Uint8Array(rest.length + value.length)
          all.set(rest)
          all.set(value, rest.length)
          const view = new DataView(all.buffer)
          let p = 0
          while (all.length - p >= 4) {
            const n = view.getUint32(p)
            if (all.length - p - 4 < n) break
            this.piece(all.slice(p + 4, p + 4 + n))
            p += 4 + n
          }
          rest = all.slice(p)
        }
        break
      } catch {
        await new Promise((f) => setTimeout(f, 1000)) // the network went away
      }
    }
    this.whole = true
  }

  private piece(b: Uint8Array) {
    const kind = String.fromCharCode(b[0])
    if (kind === 'S') {
      const s = JSON.parse(new TextDecoder().decode(b.subarray(1)))
      this.zero = s.zero
      this.turns = s.turns ?? []
      this.over = s.over
      return
    }
    const at = new DataView(b.buffer).getFloat64(1)
    const data = b.subarray(9)
    if (kind === 'C') this.config = data
    else this.shots.push({ at, data, config: kind === 'K' ? this.config : undefined })
    if (this.shots.length > 1500) this.skip(this.shots[300].at) // nobody is watching
  }

  /** Forgets the pictures before the last complete one at this time. */
  private skip(at: number) {
    const i = this.shots.findLastIndex((s) => s.config && s.at <= at)
    if (i > 0) this.shots.splice(0, i)
  }

  private open(config: Uint8Array) {
    const d = new VideoDecoder({
      output: (f) => void this.ready.push(f),
      error: () => {
        if (this.decoder !== d) return
        this.decoder = null // it begins again from the next complete picture
        if (++this.wrong > 4 && films.ok) {
          films.ok = false
          this.failed()
        }
      },
    })
    this.decoder = d
    this.known = String(config)
    d.configure({ codec: 'avc1.' + [...config.subarray(1, 4)].map((x) => x.toString(16).padStart(2, '0')).join(''), description: config, optimizeForLatency: true })
  }

  private feed(at: number) {
    if (this.shots.length && at - this.shots[0].at > 1) this.skip(at)
    while (this.shots.length && this.shots[0].at < at + AHEAD && this.ready.length + (this.decoder?.decodeQueueSize ?? 0) < HELD) {
      const { at: time, config, data } = this.shots.shift()!
      if (config && (!this.decoder || this.known !== String(config))) {
        this.clear()
        this.open(config)
      }
      if (this.decoder?.state === 'configured') this.decoder.decode(new EncodedVideoChunk({ type: config ? 'key' : 'delta', timestamp: Math.round(time * 1e6), data }))
    }
  }

  /** Draws the picture that goes with a moment of the broadcast, on the first canvas when it takes the whole video and
   * on the second one when each face has a place, which is a part of it. It tells whether the camera must be seen then. */
  draw(moment: number, c: HTMLCanvasElement, faces: HTMLCanvasElement, place: (t: Turn, x: Cut) => Rect): Turn | null {
    if (!this.zero) return null
    const at = (moment - this.zero) / 1000
    const turn = (x: number) => (!this.over || x < this.over ? this.turns.findLast((y) => y.at <= x) : undefined)
    const now = turn(at)
    if (!now?.on && !turn(at + 1)?.on) return (this.drawn = ''), null // the pictures are ready before they are needed
    this.feed(at)
    let f: VideoFrame | undefined
    while (this.ready.length && this.ready[0].timestamp / 1e6 <= at + 0.01) {
      f?.close()
      f = this.ready.shift()
    }
    const kind = now?.on ? (now.spot ? 'faces' : 'whole') : ''
    if (f && kind === 'faces') {
      const g = faces.getContext('2d')!
      const { width: w, height: h } = faces
      g.clearRect(0, 0, w, h)
      for (const x of now!.cuts ?? []) {
        const [a, b, cw, ch] = place(now!, x)
        const [sx, sy, sw, sh] = middle(x.src, (cw * w) / (ch * h), f.displayWidth / f.displayHeight) // what is left over is cut away
        g.drawImage(f, sx * f.displayWidth, sy * f.displayHeight, sw * f.displayWidth, sh * f.displayHeight, a * w, b * h, cw * w, ch * h)
      }
      this.drawn = kind
    } else if (f && kind) {
      if (c.width !== f.displayWidth || c.height !== f.displayHeight) Object.assign(c, { width: f.displayWidth, height: f.displayHeight })
      c.getContext('2d', { alpha: false })!.drawImage(f, 0, 0)
      this.drawn = kind
    }
    f?.close()
    return kind && this.drawn === kind ? now! : null
  }

  /** Nothing of it has to be seen any longer. */
  ended(moment: number) {
    return this.whole && (!this.zero || !this.over || moment > this.zero + this.over * 1000 + 500)
  }
}
