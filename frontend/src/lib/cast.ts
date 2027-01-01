import silence from '@/assets/silence.mp3?url'

/** What Safari has for AirPlay. */
interface Apple extends HTMLAudioElement {
  webkitShowPlaybackTargetPicker?: () => void
  webkitCurrentPlaybackTargetIsWireless?: boolean
}
export type Sent = 'ok' | 'none' | 'no' | 'error'

/** Sends the sound to the speakers and TVs that the browser knows by itself: Chromecast, or AirPlay on Apple's devices. */
export class Cast {
  /** There is at least one around. */
  near = false
  /** The sound comes from there. */
  on = false
  /** It works also with the pieces the page puts together by itself. */
  readonly any: boolean
  private probe: HTMLAudioElement | null = null
  private looking = false

  constructor(
    private el: Apple,
    private tell: () => void,
  ) {
    this.any = !!el.webkitShowPlaybackTargetPicker
    if (this.any) el.addEventListener('webkitcurrentplaybacktargetiswirelesschanged', () => this.set({ on: !!el.webkitCurrentPlaybackTargetIsWireless }))
    else {
      el.remote?.addEventListener('connect', () => this.set({ on: true }))
      el.remote?.addEventListener('disconnect', () => this.set({ on: false }))
    }
  }
  private set(p: { near?: boolean; on?: boolean }) {
    Object.assign(this, p)
    this.tell()
  }
  private found = (e: Event) => this.set({ near: (e as Event & { availability?: string }).availability === 'available' })

  /** Searching the network has a cost for the battery: only while somebody listens. */
  look() {
    if (this.looking || !(this.any || this.el.remote)) return
    this.looking = true
    if (this.any) return this.el.addEventListener('webkitplaybacktargetavailabilitychanged', this.found)
    // Chrome answers only for a file it could send, and what is playing may not be one: it is asked about some silence.
    const a = (this.probe = new Audio(silence))
    a.preload = 'metadata'
    a.remote.watchAvailability((near) => this.probe === a && this.set({ near })).catch((e: Error) => {
      if (this.probe === a && e.name === 'NotSupportedError') this.set({ near: true }) // it cannot search all the time, but it can when asked
    })
  }
  rest() {
    if (!this.looking || this.on) return
    this.looking = false
    this.el.removeEventListener('webkitplaybacktargetavailabilitychanged', this.found)
    this.probe?.remote.cancelWatchAvailability().catch(() => {})
    this.probe?.removeAttribute('src')
    this.probe = null
    this.set({ near: false })
  }
  /** Opens the list of the browser. It has to be called right after a tap. */
  async ask(): Promise<Sent> {
    if (this.any) return this.el.webkitShowPlaybackTargetPicker!(), 'ok'
    try {
      await this.el.remote.prompt()
      return 'ok'
    } catch (e) {
      const { name } = e as Error
      return name === 'NotFoundError' ? 'none' : name === 'NotAllowedError' || name === 'AbortError' ? 'no' : 'error'
    }
  }
}
