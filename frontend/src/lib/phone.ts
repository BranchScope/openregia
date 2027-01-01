/**
 * Inside the app of the station what plays is the player of the phone, which goes on with the screen off, in the car
 * and from the headphones. This stands in for an <audio>, with only what radio.ts uses of one.
 */
const agent = / OpenRegiaApp\/(\d+)( store)?/.exec(navigator.userAgent)
/** The version of the app this page is in, and whether a store keeps it up to date. Undefined in a browser. */
export const app = agent ? { version: Number(agent[1]), store: !!agent[2], apple: /iPhone|iPad|Macintosh/.test(navigator.userAgent) } : undefined

interface Told {
  event: 'playing' | 'waiting' | 'pause' | 'off' | 'ended' | 'time'
  /** Which play it speaks of: zero when the phone began by itself, from the car or the lock screen. */
  id: number
  live: boolean
  url: string
  at?: number
  length?: number
  title?: string
  artist?: string
  art?: string
}
const queue: object[] = []
let send: (o: object) => void = (o) => void queue.push(o)
let hear: ((o: Told) => void) | undefined
const ready = (how: (o: object) => void) => {
  send = how
  queue.splice(0).forEach(how)
}
if (app) {
  const apple = (window as any).webkit?.messageHandlers?.openregia
  if (apple) {
    ;(window as any).openregia = (o: Told) => hear?.(o)
    ready((o) => apple.postMessage(o))
  } else
    addEventListener('message', (e) => {
      const port = e.data === 'openregia-app' && e.ports[0]
      if (!port) return
      port.onmessage = (m) => hear?.(JSON.parse(m.data))
      ready((o) => port.postMessage(JSON.stringify(o)))
    })
}
/** The color around the page, where the phone writes the time. */
export const paint = (color: string) => {
  const n = /^#[\da-f]{6}$/i.test(color)
    ? color
    : '#' +
      (color.match(/\d+/g) ?? [])
        .slice(0, 3)
        .map((x) => Number(x).toString(16).padStart(2, '0'))
        .join('')
  if (app && n.length === 7) send({ do: 'color', color: n })
}

const none = { length: 0, start: () => 0, end: () => 0 }
export class Phone extends EventTarget {
  preload = ''
  playbackRate = 1
  ended = false
  readonly error = null
  readonly buffered = none
  readonly seekable = none
  duration = NaN
  standby = ''
  about: object = {}
  private url = ''
  private id = 0
  private on = false
  private held = false
  private at = 0
  private then = 0
  private timer = 0
  private loud = 1

  constructor(
    /** The phone is playing something this page did not ask for. */
    private found: (o: Told) => void,
  ) {
    super()
    hear = (o) => this.told(o)
  }
  private told(o: Told) {
    if (o.id !== this.id) {
      if ((o.event !== 'playing' && o.event !== 'pause') || (o.id && this.id)) return // of something that is no longer there
      this.id = o.id
      this.url = o.url
      this.found(o)
    }
    const at = o.at ?? this.currentTime
    if (o.length !== undefined) this.duration = o.length
    this.on = o.event === 'playing' || o.event === 'time'
    ;[this.at, this.then] = [at, Date.now()]
    this.held = o.event === 'pause'
    this.ended = o.event === 'ended'
    if (o.event === 'off' || o.event === 'ended') this.id = 0
    this.dispatchEvent(new Event(o.event === 'off' ? 'pause' : o.event === 'time' ? 'timeupdate' : o.event))
  }
  get currentTime() {
    return this.at + (this.on ? (Date.now() - this.then) / 1000 : 0)
  }
  set currentTime(at: number) {
    ;[this.at, this.then] = [at, Date.now()]
    send({ do: 'seek', at })
  }
  get volume() {
    return this.loud
  }
  set volume(v: number) {
    this.loud = v
    send({ do: 'volume', volume: v })
  }
  get src() {
    return this.url
  }
  set src(u: string) {
    this.url = new URL(u, location.href).href
    this.held = this.ended = false
    ;[this.at, this.then, this.duration] = [0, 0, NaN]
  }
  removeAttribute() {
    this.url = ''
  }
  /** Without an address it stops, unless another one comes at once. */
  load() {
    if (this.id && !this.url) this.timer = window.setTimeout(() => send({ do: 'stop' }))
  }
  pause() {
    if (this.url && !this.live) send({ do: 'pause' })
  }
  private get live() {
    return /^\/(listen|hls)\//.test(new URL(this.url).pathname) || !this.url.startsWith(location.origin)
  }
  async play() {
    clearTimeout(this.timer)
    if (this.held) return send({ do: 'resume' })
    this.id = Date.now()
    send({ do: 'play', id: this.id, url: this.url, live: this.live, standby: this.standby, ...this.about })
  }
  /** An iPhone plays these lists by itself. Android does not play the ones made of pieces of MP4. */
  canPlayType(type: string) {
    return app?.apple || !/mpegurl/i.test(type) ? 'maybe' : ''
  }
  sleep(at: number | null) {
    send({ do: 'sleep', at })
  }
}
