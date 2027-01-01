import { t } from './i18n'
import { mime } from './mixer'
import type { Mixer, Side } from './mixer'

// A practice: the desk records what would have gone on air, and the voice alone, in this browser. Nothing leaves it before the end.

/** A track that could be heard, in seconds of the practice. */
export interface Heard {
  media_id: number // 0: a file of this computer
  title: string
  artist: string
  from: number
  to: number
  at: number // where the track was when it began to be heard
}
export interface Taken {
  sound: Blob
  voice: Blob
  tracks: Heard[]
}
export const MOST = 2 * 3600 // seconds
const AUDIBLE = 0.1 // the volume of a deck that is almost closed

/** Whether another window of this browser is on air. */
export const liveElsewhere = () =>
  new Promise<boolean>((ok) => {
    const stop = onLive(() => ok(true), 'who')
    setTimeout(() => (stop(), ok(false)), 250)
  })
/** Another window of this browser went on air. */
export function onLive(f: () => void, ask = '') {
  if (typeof BroadcastChannel === 'undefined') return () => undefined
  const c = new BroadcastChannel('openregia-air')
  c.onmessage = (e) => e.data === 'me' && f()
  if (ask) c.postMessage(ask)
  return () => c.close()
}

export class Take {
  private recs: { rec: MediaRecorder; parts: Blob[] }[]
  private start = 0
  private now: Partial<Record<Side, { id: string; x: Heard }>> = {}
  private tracks: Heard[] = []
  private timer: number

  constructor(private m: Mixer) {
    const type = mime()
    if (!type) throw new Error(t('this_browser_cant_record_audio'))
    this.recs = ([[m.air, 128_000], [m.spoken(), 64_000]] as const).map(([stream, audioBitsPerSecond]) => {
      const rec = new MediaRecorder(stream, { mimeType: type, audioBitsPerSecond })
      const parts: Blob[] = []
      rec.ondataavailable = (e) => e.data.size && parts.push(e.data)
      return { rec, parts }
    })
    for (const x of this.recs) x.rec.start(1000)
    this.start = m.ctx.currentTime
    this.timer = window.setInterval(() => this.look(), 200)
  }
  get seconds() {
    return this.m.ctx.currentTime - this.start
  }
  /** Follows the decks: what plays, and from where. A jump inside a track is another piece of it. */
  private look() {
    const at = this.seconds
    for (const k of ['a', 'b'] as const) {
      const cur = this.m.deck[k].cur
      const on = cur && this.m.plays(k) && this.m.vol[k] > AUDIBLE
      const pos = this.m.at(k)
      const was = this.now[k]
      if (was && (!on || was.id !== cur.id || Math.abs(pos - was.x.at - (at - was.x.from)) > 0.8)) this.close(k, at)
      if (on && !this.now[k]) this.now[k] = { id: cur.id, x: { media_id: cur.src.startsWith('blob:') ? 0 : Number(cur.id) || 0, title: cur.title, artist: cur.artist, from: at, to: at, at: pos } }
    }
  }
  private close(k: Side, at: number) {
    const x = this.now[k]?.x
    if (x && at - x.from > 0.5 && this.tracks.length < 1000) this.tracks.push({ ...x, to: at })
    delete this.now[k]
  }
  async stop(): Promise<Taken> {
    clearInterval(this.timer)
    const at = this.seconds
    this.close('a', at)
    this.close('b', at)
    const [sound, voice] = await Promise.all(
      this.recs.map(
        ({ rec, parts }) =>
          new Promise<Blob>((ok) => {
            rec.onstop = () => ok(new Blob(parts, { type: rec.mimeType }))
            rec.stop()
          }),
      ),
    )
    return { sound, voice, tracks: this.tracks.sort((a, b) => a.from - b.from) }
  }
  /** Throws everything away. */
  drop() {
    clearInterval(this.timer)
    for (const { rec } of this.recs) if (rec.state !== 'inactive') rec.stop()
  }
}
