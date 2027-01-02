import { settle } from './guests'

// The line between this browser and the server during a call. What is sent leaves once, whoever is there, and what the
// others send arrives each in a place of its own. The places are agreed on at the beginning: who sits in them changes.

const VOICES = 8
const PHONES = 3
const FACES = 6
const EARS = 2 // who directs the show: see booth.ts
const FAINT = 3000 // how long a line can be weak before it is opened again

export type Tell = (m: { type: string; data?: unknown; n?: number; id?: string }) => void

export class Hall {
  up = false
  /** A voice has arrived in a place: null when that person left. */
  onvoice = (_id: string, _voice: MediaStream | null) => {}
  onface = (_id: string, _face: MediaStream | null) => {}
  /** Who directs, for the headphones and nothing else. */
  onear = (_id: string, _voice: MediaStream | null) => {}
  onup = (_up: boolean) => {}
  private pc?: RTCPeerConnection
  private places: RTCRtpTransceiver[] = []
  private ears = 0 // the last ones of them
  private who: string[] = []
  private calls: RTCRtpTransceiver[] = []
  private first?: RTCRtpTransceiver
  private camera?: RTCRtpTransceiver
  private filmed?: MediaStreamTrack | null
  private dialed: (MediaStreamTrack | null)[] = Array(PHONES).fill(null)
  private timer = 0
  private tries = 0
  private closed = false

  constructor(
    private send: Tell,
    /** What goes to everybody. */
    private sound: MediaStreamTrack | null,
    /** The voice alone, when it must be recorded. */
    private mic: MediaStreamTrack | null,
    /** Whether this side sees the others and talks to who is on the phone. */
    private desk: boolean,
    /** Who directs: they hear who is on the phone too, and talk only in the headphones. */
    private booth = false,
  ) {}

  async open() {
    clearTimeout(this.timer)
    this.pc?.close()
    this.lost()
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' })
    this.pc = pc
    const put = (kind: 'audio' | 'video', direction: RTCRtpTransceiverDirection, track?: MediaStreamTrack | null) => pc.addTransceiver(track ?? kind, { direction })
    const sound = put('audio', 'sendonly', this.sound)
    this.first = sound
    const mic = this.mic ? put('audio', 'sendonly', this.mic) : undefined
    this.camera = put('video', 'sendonly', this.filmed)
    const voices = Array.from({ length: VOICES }, () => put('audio', 'recvonly'))
    const plain = RTCRtpReceiver.getCapabilities('audio')?.codecs.filter((c) => /pcm[ua]/i.test(c.mimeType)) ?? []
    let phones: RTCRtpTransceiver[] = []
    this.calls = []
    if ((this.desk || this.booth) && plain.length && 'setCodecPreferences' in sound) {
      phones = Array.from({ length: PHONES }, () => put('audio', 'recvonly'))
      if (this.desk) this.calls = this.dialed.map((x) => put('audio', 'sendonly', x))
      for (const x of [...phones, ...this.calls]) x.setCodecPreferences(plain)
    }
    const faces = this.desk ? Array.from({ length: FACES }, () => put('video', 'recvonly')) : []
    const ears = this.booth ? [] : Array.from({ length: EARS }, () => put('audio', 'recvonly'))
    this.ears = ears.length
    this.places = [...voices, ...phones, ...faces, ...ears]
    pc.onconnectionstatechange = () => {
      if (this.pc !== pc) return
      clearTimeout(this.timer)
      if (pc.connectionState === 'connected') {
        this.tries = 0
        this.set(true)
      } else if (pc.connectionState === 'failed') this.again(0)
      else if (pc.connectionState === 'disconnected') this.again(FAINT)
    }
    const d = await settle(pc, await pc.createOffer(), true)
    const mid = (x?: RTCRtpTransceiver) => x?.mid ?? ''
    if (this.pc !== pc) return
    this.send({ type: 'line', data: { sdp: d.sdp, layout: { sound: mid(sound), mic: mid(mic), camera: mid(this.camera), calls: this.calls.map(mid), voices: voices.map(mid), phones: phones.map(mid), faces: faces.map(mid), ears: ears.map(mid) } } })
    this.again(8000)
  }
  private again(after: number) {
    clearTimeout(this.timer)
    this.timer = window.setTimeout(() => {
      this.set(false)
      if (!this.closed && this.tries++ < 6) void this.open()
    }, after + 500 * this.tries)
  }
  /** The connection with the server came back: the line may never have dropped. */
  check() {
    if (this.pc?.connectionState !== 'connected') {
      this.tries = 0
      void this.open()
    }
  }
  /** What the server says about this line. */
  hear(m: { type: string; data?: any }) {
    if (m.type === 'line') void this.pc?.setRemoteDescription({ type: 'answer', sdp: m.data.sdp }).catch(() => this.again(0))
    if (m.type !== 'slots') return
    const now = m.data as string[]
    if (now.length !== this.places.length) return
    this.places.forEach((p, i) => {
      if (now[i] === this.who[i]) return
      if (this.who[i]) this.tell(i, this.who[i], null)
      if (now[i]) this.tell(i, now[i], new MediaStream([p.receiver.track]))
    })
    this.who = now
  }
  private tell(i: number, id: string, s: MediaStream | null) {
    if (i >= this.places.length - this.ears) this.onear(id, s)
    else if (this.places[i]?.receiver.track.kind === 'video') this.onface(id, s)
    else this.onvoice(id, s)
  }
  private lost() {
    for (const [i, id] of this.who.entries()) if (id) this.tell(i, id, null)
    this.who = []
  }
  /** What goes to everybody comes from somewhere else: another microphone. */
  speak(track: MediaStreamTrack) {
    this.sound = track
    void this.first?.sender.replaceTrack(track)
  }
  /** Films, or stops. */
  async film(track: MediaStreamTrack | null, rate: number) {
    this.filmed = track
    const s = this.camera?.sender
    if (!s) return
    await s.replaceTrack(track)
    const p = s.getParameters()
    if (!track || !p.encodings?.length) return
    p.encodings[0].maxBitrate = rate
    await s.setParameters(p).catch(() => undefined)
  }
  /** What somebody on the phone hears. It tells whether there was room for one more. */
  dial(id: string, track: MediaStreamTrack): boolean {
    const i = this.dialed.indexOf(null)
    if (i < 0 || !this.calls[i]) return false
    this.dialed[i] = track
    void this.calls[i].sender.replaceTrack(track)
    this.send({ type: 'dial', n: i, id })
    return true
  }
  hang(track: MediaStreamTrack) {
    const i = this.dialed.indexOf(track)
    if (i < 0) return
    this.dialed[i] = null
    void this.calls[i]?.sender.replaceTrack(null)
    this.send({ type: 'dial', n: i, id: '' })
  }
  private set(up: boolean) {
    if (this.up === up) return
    this.up = up
    this.onup(up)
  }
  close() {
    this.closed = true
    clearTimeout(this.timer)
    this.pc?.close()
    this.pc = undefined
    this.lost()
    this.set(false)
  }
}
