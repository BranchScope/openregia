import { t } from './i18n'
import { toast } from '@/ui'
import type { Side } from './mixer'

// What the host hears: the show, and the track that is being prepared, which nobody else does.

const KEY = 'openregia-headphones'
export const canChooseOutput = () => 'setSinkId' in HTMLMediaElement.prototype

export class Phones {
  /** What goes on air and the host hears too. */
  readonly program: GainNode
  /** Where the prepared track is heard: empty in the left ear, with the show in the right one, or the number of another output. */
  output = localStorage.getItem(KEY) ?? ''
  volume = 1
  readonly on: Record<Side, boolean> = { a: false, b: false }
  private plain: GainNode
  private cue: GainNode
  private taps: Record<Side, GainNode>
  private ears?: GainNode
  private far?: { el: HTMLAudioElement; to: MediaStreamAudioDestinationNode }

  constructor(private ctx: AudioContext, decks: Record<Side, AudioNode>) {
    const g = (v = 1) => {
      const x = ctx.createGain()
      x.gain.value = v
      return x
    }
    this.program = g()
    this.plain = g()
    this.program.connect(this.plain).connect(ctx.destination)
    this.cue = g()
    this.taps = { a: g(0), b: g(0) }
    for (const k of ['a', 'b'] as const) decks[k].connect(this.taps[k]).connect(this.cue)
  }
  private ramp(g: GainNode, v: number) {
    g.gain.cancelScheduledValues(this.ctx.currentTime)
    g.gain.setTargetAtTime(v, this.ctx.currentTime, 0.01)
  }
  hear(k: Side, on: boolean) {
    this.on[k] = on
    this.ramp(this.taps[k], on ? 1 : 0)
    void this.place()
  }
  /** The show goes down for as long as somebody talks in the headphones. */
  dim(on: boolean) {
    this.ramp(this.program, on ? 0.3 : 1)
  }
  setVolume(v: number) {
    this.volume = v
    this.ramp(this.cue, v)
  }
  async setOutput(id: string) {
    this.output = id
    localStorage.setItem(KEY, id)
    await this.place()
  }
  private async place() {
    const on = this.on.a || this.on.b
    if (on && this.output && canChooseOutput()) {
      try {
        if (!this.far) {
          const to = this.ctx.createMediaStreamDestination()
          this.far = { to, el: Object.assign(new Audio(), { srcObject: to.stream }) }
          this.cue.connect(to)
        }
        await this.far.el.setSinkId(this.output)
        await this.far.el.play()
      } catch { // unplugged
        this.output = ''
        toast(t('that_output_is_not_there'), 'error')
      }
    }
    const far = on && !!this.output
    if (!far) this.far?.el.pause()
    const ears = on && !far
    if (ears) this.ears ??= this.split()
    if (this.ears) this.ramp(this.ears, ears ? 1 : 0)
    this.ramp(this.plain, ears ? 0 : 1)
  }
  /** One ear each. */
  private split() {
    const both = this.ctx.createChannelMerger(2)
    ;[this.cue, this.program].forEach((from, ear) => {
      const mono = new GainNode(this.ctx, { channelCount: 1, channelCountMode: 'explicit' })
      from.connect(mono).connect(both, 0, ear)
    })
    const out = this.ctx.createGain()
    out.gain.value = 0
    both.connect(out).connect(this.ctx.destination)
    return out
  }
  close() {
    this.far?.el.pause()
  }
}
