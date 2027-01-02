import { GRID, endOf, reelLength, shape, sourceOf, talksOf } from './reel'
import type { ReelClip, ReelTrack } from './reel'

// Plays the desk. The server cuts the sounds in pieces of ten seconds, always at the same points, and here each one starts on its
// sample with the volume of its clip: an hour of work never weighs more than the few pieces around the moment that is heard.

const LONG = 10
const LAP = 0.04 // two pieces of the same sound overlap a little
const AHEAD = 12 // seconds that are ready in advance
const KEPT = 24 // pieces

interface Going {
  src: AudioBufferSourceNode
  g: GainNode
}

export class ReelPlayer {
  private ctx?: AudioContext
  private out?: GainNode

  private pieces = new Map<string, Promise<AudioBuffer>>()
  private going = new Set<Going>()
  private done = new Set<string>() // clip and piece that are already in line
  private timer = 0
  private zero = 0 // when the piece would have begun, on the clock of the sound
  private turn = 0
  private tracks: ReelTrack[] = []
  private only = new Set<string>()
  private at = 0
  state: 'off' | 'wait' | 'on' = 'off'

  constructor(
    private base: string,
    private told: () => void,
  ) {}

  get time() {
    return this.state === 'on' ? Math.max(this.at, this.ctx!.currentTime - this.zero) : this.at
  }
  /** How late a voice recorded over it is: what goes out takes its time, and what comes in too. */
  get late() {
    return 0.03 + (this.ctx?.baseLatency ?? 0.01) + (this.ctx?.outputLatency || 0.02)
  }
  /** What is on the desk now. only: the tracks to listen to, all of them if there are none. */
  set(tracks: ReelTrack[], only: Set<string>) {
    const same = tracks === this.tracks && only === this.only
    this.tracks = tracks
    this.only = only
    if (!same && this.state === 'on') void this.again()
  }
  seek(at: number) {
    this.at = Math.max(0, at)
    if (this.state !== 'off') void this.again(this.at)
    this.told()
  }
  async play() {
    if (!this.ctx) {
      this.ctx = new AudioContext()
      // The finished piece has a limiter too. This one turns everything up by itself, and it is taken back.
      const hold = new DynamicsCompressorNode(this.ctx, { threshold: -3, knee: 0, ratio: 20, attack: 0.003, release: 0.1 })
      this.out = new GainNode(this.ctx)

      this.out.connect(hold).connect(new GainNode(this.ctx, { gain: 10 ** (-1.7 / 20) })).connect(this.ctx.destination)
    }
    if (this.at >= this.end - 0.05) this.at = 0
    this.state = 'wait'
    this.told()
    await this.ctx.resume()
    await this.again(this.at)
  }
  stop() {
    this.at = this.time
    this.state = 'off'
    this.turn++
    clearInterval(this.timer)
    this.quiet()
    this.told()
  }
  close() {
    this.stop()
    void this.ctx?.close()
    this.pieces.clear()
  }
  private get end() {
    return reelLength(this.tracks)
  }

  /** Begins from a moment, once what is heard there has arrived. Without one it goes on from where it is, with what has changed. */
  private async again(at?: number) {
    const turn = ++this.turn
    clearInterval(this.timer)
    this.quiet()
    if (at !== undefined) {
      this.at = at
      this.state = 'wait'
      await Promise.all(this.wanted(at, at + 0.5).map((x) => this.piece(x.clip, x.n).catch(() => null)))
      if (turn !== this.turn) return
      this.zero = this.ctx!.currentTime + 0.06 - at
      this.state = 'on'
      this.told()
    }
    const step = () => {
      const now = this.time
      if (now > this.end + 0.1) {
        this.stop()
        this.at = 0
        return this.told()
      }
      for (const x of this.wanted(now, now + AHEAD)) void this.line(x, turn)
    }
    this.timer = window.setInterval(step, 250)
    step()
  }
  private quiet() {
    this.done.clear()
    const now = this.ctx?.currentTime ?? 0
    for (const { src, g } of this.going) {
      g.gain.cancelScheduledValues(0)
      g.gain.setTargetAtTime(0, now, 0.006)
      src.stop(now + 0.05)
    }
    this.going.clear()
  }
  private wanted(a: number, b: number) {
    const out: { track: ReelTrack; clip: ReelClip; n: number }[] = []
    for (const track of this.tracks) {
      if (track.mute || (this.only.size && !this.only.has(track.key))) continue
      for (const clip of track.clips) {
        if (clip.at >= b || endOf(clip) <= a) continue
        const from = clip.from + Math.max(0, a - clip.at)
        const to = clip.from + Math.min(clip.length, b - clip.at)
        for (let n = Math.floor(from / LONG); n * LONG < to; n++) out.push({ track, clip, n })
      }
    }
    return out
  }
  private piece(c: ReelClip, n: number): Promise<AudioBuffer> {
    const key = `${sourceOf(c)}&from=${Math.max(0, n * LONG - LAP)}&long=${LONG + (n ? 2 : 1) * LAP}`
    let p = this.pieces.get(key)
    if (p) this.pieces.delete(key)
    else {
      p = fetch(`/api${this.base}/cut?${key}&as=${light}`, { headers: { 'X-OpenRegia': '1' } }).then(async (r) => {
        if (!r.ok) throw new Error((await r.json().catch(() => null))?.error)
        return this.ctx!.decodeAudioData(await r.arrayBuffer())
      })
      p.catch(() => this.pieces.delete(key))
    }
    this.pieces.set(key, p) // the last used is the last to go
    for (const k of this.pieces.keys()) if (this.pieces.size > KEPT) this.pieces.delete(k)
    return p
  }
  /** Puts a piece of a clip in line, with its volume. What arrives late starts from where it should be. */
  private async line({ track, clip, n }: { track: ReelTrack; clip: ReelClip; n: number }, turn: number) {
    const id = `${clip.key}/${n}`
    if (this.done.has(id)) return
    this.done.add(id)
    const buffer = await this.piece(clip, n).catch(() => null)
    if (turn !== this.turn || this.state !== 'on') return
    if (!buffer) return void window.setTimeout(() => turn === this.turn && this.done.delete(id), 2000)
    const ctx = this.ctx!
    const begins = Math.max(0, n * LONG - LAP) // of the piece, in its file
    const a = Math.max(clip.from, n ? n * LONG - LAP / 2 : 0)
    const b = Math.min(clip.from + clip.length, (n + 1) * LONG + LAP / 2)
    const toPiece = clip.at - clip.from // from the seconds of the file to those of the desk
    const from = Math.max(a, ctx.currentTime + 0.02 - this.zero - toPiece)
    if (b - from < 0.002) return
    const loud = shape(track, clip, talksOf(this.tracks))
    const points = Math.max(2, Math.ceil((b - from) * GRID) + 1)
    const curve = new Float32Array(points)
    for (let i = 0; i < points; i++) {
      const s = from + ((b - from) * i) / (points - 1)
      let v = loud(s - clip.from)
      if (a > clip.from) v *= Math.min(1, (s - a) / LAP)
      if (b < clip.from + clip.length) v *= Math.min(1, (b - s) / LAP)
      if (from > a) v *= Math.min(1, (s - from) / 0.02)
      curve[i] = Math.max(0, v)
    }
    const g = new GainNode(ctx, { gain: 0 })
    const src = new AudioBufferSourceNode(ctx, { buffer })
    const when = this.zero + toPiece + from
    g.gain.setValueCurveAtTime(curve, when, b - from)
    src.connect(g).connect(this.out!)
    src.start(when, from - begins, b - from)
    const x = { src, g }
    this.going.add(x)
    src.onended = () => (this.going.delete(x), g.disconnect())
  }
}

const light = new Audio().canPlayType('audio/ogg; codecs=opus') ? 'opus' : 'flac'
