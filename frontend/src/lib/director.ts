// Who is in the picture, when there are several cameras: the one who is speaking, as somebody at a real desk would cut. It knows only how
// loud it is at each camera, ten times a second or so. Everything here is arithmetic: what it decides can be tried without a camera.

export interface Shot {
  id: string
  /** Pictures keep coming from it. */
  fresh: boolean
}
export type Pace = 'calm' | 'usual' | 'lively'
/** Seconds: how long a picture stays at least, and how long somebody has to speak before they are seen. A "yes" is shorter than that. */
const PACE: Record<Pace, { least: number; before: number }> = { calm: { least: 5, before: 1.3 }, usual: { least: 3, before: 0.8 }, lively: { least: 1.8, before: 0.45 } }
const QUIET = -55 // below it nobody speaks, whatever the microphone
const ABOVE = 9 // dB over the noise of the room
const FALL = 28 // dB a second: two phones that hear the same word never end it at the same moment
const CLEAR = 2.5 // dB
const CLOSE = -3.5 // dB
const SILENCE = 7

interface Ear {
  db: number // the last peak, that goes down slowly
  floor: number
  top?: number // how loud the one who sits there is, once they have spoken
  share: number // how much of the last moments was theirs
  under: number // how far they have been from the loudest: two who speak together are close, one voice heard by two phones is not
  at: number
}

export class Director {
  pace: Pace = 'usual'
  /** The camera that sees everybody. */
  wide: string | null = null
  /** Who is seen now: more than one when they speak together and no camera sees everybody. */
  now: string[] = []
  private ears = new Map<string, Ear>()
  private since = -Infinity
  private lead = '-' // who is the loudest
  private next = '-'
  private nextSince = 0
  private turns: { id: string; at: number }[] = []
  private talked = -Infinity
  private last = 0

  /** How loud it is at a camera, from 0 to 1, at a moment in seconds. */
  hear(id: string, level: number, at: number) {
    const db = level > 0.00003 ? 20 * Math.log10(level) : -90
    const e = this.ears.get(id)
    if (!e) return void this.ears.set(id, { db, floor: Math.max(-80, Math.min(db, -45)), share: 0, under: -20, at })
    const dt = Math.min(1, Math.max(0, at - e.at))
    e.at = at
    e.db = Math.max(db, e.db - FALL * dt)
    e.floor = Math.max(-80, db < e.floor ? e.floor + (db - e.floor) * Math.min(1, dt * 4) : Math.min(-30, e.floor + dt * 0.7))
  }
  forget(id: string) {
    this.ears.delete(id)
  }
  /** From 0 to 1, for a meter. */
  level(id: string) {
    const e = this.ears.get(id)
    return e && e.db > -80 ? Math.min(1, 10 ** (e.db / 20)) : 0
  }
  /** How loud the one at a camera should be. Who has not spoken yet is as loud as the others, for an ear that hears the room as this one does. */
  private top(e: Ear) {
    if (e.top !== undefined) return e.top
    let best: Ear | undefined
    for (const x of this.ears.values()) if (x.top !== undefined && (!best || x.top > best.top!)) best = x
    return best ? best.top! + Math.max(-6, Math.min(6, (e.floor - best.floor) / 2)) : -18
  }
  /** Who is speaking, and for how much of the last moments. */
  private listen(ids: string[], at: number, dt: number) {
    const all = ids
      .map((id) => ({ id, e: this.ears.get(id)! }))
      .filter(({ e }) => e && at - e.at < 1 && e.db > QUIET && e.db > e.floor + ABOVE)
      .map(({ id, e }) => ({ id, e, k: e.db - this.top(e) }))
      .filter((x) => x.k > -20)
      .sort((a, b) => b.k - a.k)
    if (!all.length) return false
    const was = all.find((x) => x.id === this.lead)
    const top = was && all[0].k - was.k < CLEAR ? was : all[0]
    if (top.id !== this.next) [this.next, this.nextSince] = [top.id, at]
    if (top.id !== this.lead && at - this.nextSince >= 0.18) {
      this.lead = top.id
      this.turns.push({ id: top.id, at })
    }
    if (top.id === this.lead) {
      const t = this.top(top.e)
      top.e.top = Math.max(-45, t + (top.e.db - t) * Math.min(1, dt * (top.e.db > t ? 3 : 0.1)))
    }
    const k = 1 - Math.exp(-dt / (PACE[this.pace].before * 1.09)) // six tenths, after that long
    for (const id of ids) {
      const e = this.ears.get(id)
      if (!e) continue
      e.share += ((id === top.id ? 1 : 0) - e.share) * k
      e.under += (Math.max(-20, (all.find((x) => x.id === id)?.k ?? -20) - all[0].k) - e.under) * (1 - Math.exp(-dt / 1.2))
    }
    return true
  }
  /** Decides, among the cameras that can be seen. Called often. */
  decide(list: Shot[], at: number): string[] {
    const dt = Math.min(0.5, Math.max(0, at - this.last))
    this.last = at
    const ok = list.filter((x) => x.fresh).map((x) => x.id)
    if (!ok.length) return (this.now = this.now.filter((id) => list.some((x) => x.id === id))) // the last picture is better than none
    const people = ok.filter((id) => id !== this.wide)
    if (this.listen(people, at, dt)) this.talked = at
    // The one who is the loudest keeps changing: they speak together, or so fast one after the other that it is the same.
    this.turns = this.turns.filter((x) => at - x.at < 3.5)
    const near = people.filter((id) => (this.ears.get(id)?.under ?? -20) > CLOSE && this.ears.get(id)!.top !== undefined)
    const both = at - this.talked > 1 ? [] : near.length > 1 ? near : this.turns.length > 3 ? [...new Set(this.turns.map((x) => x.id))].filter((id) => ok.includes(id)) : []
    const best = people.reduce((a, b) => ((this.ears.get(b)?.share ?? 0) > (this.ears.get(a)?.share ?? 0) ? b : a), people[0] ?? '')
    const share = this.ears.get(best)?.share ?? 0

    const all = this.wide !== null && ok.includes(this.wide) ? this.wide : null
    let want = this.now.filter((id) => ok.includes(id))
    const broken = want.length < this.now.length || !want.length
    if (both.length > 1) want = all !== null ? [all] : both.slice(-4)
    else if (all !== null && at - this.talked > SILENCE) want = [all]
    else if (people.length && at - this.talked < 1 && share > (broken ? 0.1 : 0.6)) want = [best]
    if (!want.length) want = [all ?? ok[0]]
    want.sort()
    if (want.join() === this.now.join()) return this.now
    const more = want.length > 1 && this.now.length > 1 && want.every((id) => this.now.includes(id))
    if (!broken && (more || at - this.since < PACE[this.pace].least)) return this.now
    this.since = at
    return (this.now = want)
  }
  /** Somebody chose by hand: what is seen now stays for a while when it goes back to choosing by itself. */
  took(ids: string[], at: number) {
    this.now = ids
    this.since = at
  }
}
