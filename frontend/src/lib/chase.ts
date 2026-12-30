/**
 * Keeps a live stream from falling far behind the moment it leaves the studio.
 *
 * After every network gap a normal player stays behind forever: the delay only ever grows. Here we look at
 * how much audio is buffered: the control room jumps ahead, everybody else starts over when it is really too
 * much. The speed never changes: music played a little faster to catch up can be heard to sound worse.
 * If the network stutters often, we keep more in reserve.
 */
export class Chase {
  private base = 0 // the right reserve for this connection, measured during the first seconds
  private extra = 0
  private low = Infinity
  private ticks = 0
  private calm = 0

  constructor(
    private el: HTMLMediaElement,
    /** As close to live as possible, for whoever is working in the control room. */
    private tight: boolean,
    /** Too far behind to catch up: better to reconnect. */
    private restart: () => void,
  ) {}

  /** Seconds of audio received and not played yet. */
  private ahead() {
    const { buffered: b, currentTime: time } = this.el
    const n = b.length ? b.end(b.length - 1) - time : NaN
    return n >= 0 && n < 120 ? n : NaN
  }
  stalled() {
    if (!this.base) return // still starting
    this.extra = Math.min(6, this.extra + (this.tight ? 0.3 : 1))
    this.calm = 0
  }
  /** Call it twice a second while playing. */
  tick() {
    const n = this.ahead()
    if (Number.isNaN(n)) return
    this.low = Math.min(this.low, n) // audio arrives in chunks: the lowest point is what counts
    if (++this.ticks % 8) return
    const low = this.low
    this.low = Infinity
    if (!this.base) {
      this.base = Math.max(this.tight ? 0.3 : 0.8, low)
      return
    }
    if (++this.calm > 45 && this.extra) {
      this.extra-- // three minutes without a hitch: move closer again
      this.calm = 0
    }
    const over = low - this.base - this.extra
    if (this.tight && over > 1 && this.el.seekable.length && this.el.seekable.end(0) > this.el.currentTime + over) {
      this.el.currentTime += over // in the control room hearing it now matters more than an audible jump
      return
    }
    if (over > (this.tight ? 6 : 15)) this.restart()
  }
}
