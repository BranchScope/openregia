import { t } from '@/lib/i18n'
import { toast } from '@/ui'

// Plays music that lasts as long as who talks. The server gives one small sound: from the beginning to the end of the part that
// goes round, and then the last hit. Everything here is set on the clock of the sound, so nothing is heard of the joints.

/** Where things are in the sound, in seconds. hit is 0 when there is none. */
export interface BedSound {
  from: number
  to: number
  hit: number
  long: number
}
export interface Bed {
  id: number
  media_id: number
  name: string
  color: string
  volume: number
  under: number
  start: number
  loop_from: number
  loop_to: number
  hit: number
  bar: number
  title: string
  artist: string
  length: number
  sound: BedSound
  audio: string
}
type Plays = Pick<Bed, 'id' | 'volume' | 'under' | 'bar' | 'sound'>

interface Now {
  bed: Plays
  buffer: AudioBuffer
  level: GainNode // how loud, with somebody who talks or without
  body: GainNode
  src: AudioBufferSourceNode
  since: number // when its beginning was, on the clock
  talked: boolean
  end?: { at: number; over: number; src?: AudioBufferSourceNode } // at: when the hit comes. over: when nothing is heard any more
  timer?: number
}
const EARLY = 0.02 // the hit is in the sound a little before its moment
const SOON = 0.2 // the music comes back up for at least so long before the hit
const SLOW = 2.2 // seconds: a bar longer than this can end in its middle

export class BedPlayer {
  private now?: Now
  private asked = 0 // the bed that is being read
  private files = new Map<string, Promise<ArrayBuffer>>()
  private last?: { audio: string; buffer: AudioBuffer }

  constructor(
    private ctx: AudioContext,
    private out: AudioNode,
    private talks: () => boolean,
    private onchange: () => void,
  ) {}

  /** The files of these wait here: pressing the button finds them ready. */
  prepare(l: Bed[]) {
    for (const url of this.files.keys()) if (!l.some((b) => b.audio === url)) this.files.delete(url)
    if (!l.some((b) => b.audio === this.last?.audio)) this.last = undefined
    for (const b of l) void this.file(b.audio).catch(() => undefined)
  }
  private file(url: string) {
    let f = this.files.get(url)
    if (!f) {
      f = fetch(url).then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(t('the_bed_did_not_load')))))
      f.catch(() => this.files.delete(url))
      this.files.set(url, f)
    }
    return f
  }

  /** The button: it begins, or it closes. Pressed while it closes, it is silent at once. */
  async press(b: Bed) {
    if (this.now?.bed.id === b.id) return this.now.end ? this.stop() : this.close()
    this.asked = b.id
    this.onchange()
    try {
      const buffer = this.last?.audio === b.audio ? this.last.buffer : await this.ctx.decodeAudioData((await this.file(b.audio)).slice(0))
      this.last = { audio: b.audio, buffer }
      if (this.asked === b.id) this.play(b, buffer)
    } catch (e: any) {
      toast(e.message || t('the_bed_did_not_load'), 'error')
    }
    if (this.asked === b.id) this.asked = 0
    this.onchange()
  }
  /** From its beginning, or from another moment of the sound. */
  play(bed: Plays, buffer: AudioBuffer, from = 0) {
    this.stop(0.12)
    const { ctx } = this
    const at = ctx.currentTime + 0.01
    const level = ctx.createGain()
    const body = ctx.createGain()
    const talks = this.talks()
    level.gain.value = bed.volume * (talks ? bed.under : 1)
    level.connect(this.out)
    body.connect(level)
    const src = Object.assign(ctx.createBufferSource(), { buffer, loop: true, loopStart: bed.sound.from, loopEnd: bed.sound.to })
    src.connect(body)
    src.start(at, from)
    this.now = { bed, buffer, level, body, src, since: at - from, talked: talks }
    this.onchange()
  }
  /** Somebody began to talk, or stopped. */
  heard() {
    const n = this.now
    if (!n) return
    const talks = this.talks()
    if (talks && n.end && n.end.at > this.ctx.currentTime + 0.06) this.reopen(n)
    n.level.gain.cancelScheduledValues(this.ctx.currentTime)
    n.level.gain.setTargetAtTime(n.bed.volume * (talks && !n.end ? n.bed.under : 1), this.ctx.currentTime, talks ? 0.12 : 0.2)
    if (talks) n.talked = true
    else if (n.talked && !n.end) this.close()
  }
  /** Lets it arrive at the next bar, and closes it with its own hit. */
  close() {
    const n = this.now
    if (!n || n.end) return
    const { ctx } = this
    const s = n.bed.sound
    const at = this.due(n)
    n.body.gain.cancelScheduledValues(0)
    if (s.hit) {
      const src = Object.assign(ctx.createBufferSource(), { buffer: n.buffer })
      src.connect(n.level)
      src.start(Math.max(ctx.currentTime, at - EARLY), s.hit - EARLY)
      n.body.gain.setValueAtTime(1, at - 0.004)
      n.body.gain.linearRampToValueAtTime(0, at + 0.03)
      n.end = { at, over: at + s.long - s.hit, src }
    } else {
      n.body.gain.setValueAtTime(1, at)
      n.body.gain.setTargetAtTime(0, at, 0.45)
      n.end = { at, over: at + 2.5 }
    }
    n.timer = window.setTimeout(() => this.now === n && this.stop(), (n.end.over - ctx.currentTime) * 1000 + 60)
    this.heard()
    this.onchange()
  }
  /** Who stopped talking begins again before the hit: it was only a breath. */
  private reopen(n: Now) {
    clearTimeout(n.timer)
    n.end?.src?.stop()
    n.end?.src?.disconnect()
    n.body.gain.cancelScheduledValues(0)
    n.body.gain.setValueAtTime(1, this.ctx.currentTime)
    n.end = undefined
    this.onchange()
  }
  /** When the next bar begins. Without bars, now. */
  private due(n: Now) {
    const { from, to } = n.bed.sound
    const soon = this.ctx.currentTime + SOON
    const bar = n.bed.bar > SLOW ? n.bed.bar / 2 : n.bed.bar
    if (!bar) return this.ctx.currentTime + 0.06
    const at = this.where(n, soon) - from // below zero before it has gone round
    return soon + Math.min(Math.ceil(at / bar - 0.001) * bar - at, to - from - at)
  }
  private where(n: Now, when = this.ctx.currentTime) {
    const { from, to } = n.bed.sound
    const d = when - n.since
    return d < to ? d : from + ((d - from) % (to - from))
  }
  /** Silence. */
  stop(quick = 0.03) {
    this.asked = 0
    const n = this.now
    if (!n) return
    this.now = undefined
    clearTimeout(n.timer)
    n.level.gain.cancelScheduledValues(0)
    n.level.gain.setTargetAtTime(0, this.ctx.currentTime, quick)
    setTimeout(() => {
      n.src.stop()
      n.end?.src?.stop()
      n.level.disconnect()
    }, quick * 7000 + 50)
    this.onchange()
  }

  /** What a bed is doing. */
  state(id: number): '' | 'wait' | 'on' | 'closing' {
    if (this.now?.bed.id === id) return this.now.end ? 'closing' : 'on'
    return this.asked === id ? 'wait' : ''
  }
  get id() {
    return this.now?.bed.id
  }
  /** Where the sound is, in its own seconds. */
  get at() {
    const n = this.now
    if (!n) return 0
    const now = this.ctx.currentTime
    return n.end && n.bed.sound.hit && now >= n.end.at ? n.bed.sound.hit + now - n.end.at : this.where(n)
  }
}
