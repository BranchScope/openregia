import { radio, setsVolume } from './radio'

export interface Due {
  id: number
  name: string
  at: number
  sound: string
  fresh: boolean
}

/** How long it takes the radio to go down, and to come back. */
const DOWN = 600
const UP = 1400
/** How much of the radio is left under a voice. */
const UNDER = 0.12
/** After this it makes no sense any more. */
const LATE = 60_000
const FRESH = 180_000

/** What is due by now, among what nobody has said yet. */
export const dueNow = (says: Due[], now: number, done: Set<string>, ahead = 1500) => says.filter((d) => !done.has(d.id + '@' + d.at) && d.at - now < ahead && now - d.at < LATE)

/** Says things over the radio at their moment: it lowers what plays, and brings it back. The clock is the one of the server. */
export class Teller {
  private ctx: AudioContext | null = null
  private gain: GainNode | null = null
  private sounds = new Map<string, Promise<AudioBuffer>>()
  private done = new Set<string>()
  private talking = 0
  private until = 0
  private ahead = 0 // what to add to the clock of this device
  private trip = Infinity
  last: { id: number; at: number } | null = null

  constructor(private address: (d: Due) => string) {}

  /** The clock of the server, as it was while an answer was on its way. The quickest answer is the one that knows it best. */
  clock(server: number, asked: number, came: number) {
    const trip = came - asked
    if (trip > this.trip * 1.5 + 20) return
    this.trip = trip
    this.ahead = server - (asked + came) / 2
  }
  now = () => Date.now() + this.ahead

  /** Only a touch may open the sound, in the browsers that want one. */
  wake() {
    if (!this.ctx) {
      this.ctx = new AudioContext()
      this.gain = this.ctx.createGain()
      this.gain.connect(this.ctx.destination)
    }
    void this.ctx.resume().catch(() => undefined)
  }

  private get(d: Due) {
    const key = d.id + d.sound + (d.fresh ? '@' + d.at : '')
    let x = this.sounds.get(key)
    if (!x) {
      x = fetch(this.address(d)).then(async (r) => {
        if (!r.ok) throw new Error(String(r.status))
        return this.ctx!.decodeAudioData(await r.arrayBuffer())
      })
      x.catch(() => setTimeout(() => this.sounds.delete(key), 15_000)) // it tries again in a while
      this.sounds.set(key, x)
    }
    return x
  }

  /** To call often. on: the place is open and nobody stopped the radio. */
  tick(says: Due[], on: boolean) {
    if (!this.ctx || !this.gain) return
    const now = this.now()
    this.gain.gain.value = setsVolume() ? radio().get().volume : 1
    const keys = new Set(says.map((d) => d.id + d.sound + (d.fresh ? '@' + d.at : '')))
    for (const k of this.sounds.keys()) if (!keys.has(k) && !this.talking) this.sounds.delete(k)
    for (const d of says) if (d.at - now < (d.fresh ? FRESH : Infinity) && d.at > now - 5000) this.get(d).catch(() => undefined)
    if (!on) return
    for (const d of dueNow(says, now, this.done)) {
      this.done.add(d.id + '@' + d.at)
      void this.say(d)
    }
  }

  private async say(d: Due) {
    const { ctx, gain } = this
    if (!ctx || !gain) return
    let sound: AudioBuffer
    try {
      sound = await this.get(d)
    } catch {
      return
    }
    if (ctx.state !== 'running') await Promise.race([ctx.resume().catch(() => undefined), new Promise((ok) => setTimeout(ok, 500))])
    if (ctx.state !== 'running' || this.now() - d.at > LATE) return
    const at = Math.max(d.at, this.now() + (this.talking ? 0 : DOWN), this.until + 400) // two at the same time: one after the other
    this.until = at + sound.duration * 1000
    this.talking++
    setTimeout(() => radio().duck(UNDER, DOWN), Math.max(0, at - this.now() - DOWN))
    const src = ctx.createBufferSource()
    src.buffer = sound
    src.connect(gain)
    src.onended = () => {
      this.last = { id: d.id, at: Math.round(at) }
      if (!--this.talking) radio().duck(1, UP)
    }
    src.start(ctx.currentTime + Math.max(0, at - this.now()) / 1000)
  }

  close() {
    radio().duck(1, 0)
    void this.ctx?.close().catch(() => undefined)
    this.ctx = null
  }
}
