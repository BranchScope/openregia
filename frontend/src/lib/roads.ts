import { settle } from './guests'
import type { Piece } from './line'

// Two networks at once. A page cannot say by which network a request leaves, but a WebRTC connection tries each one the device has, and
// our server answers the second connection only if it comes from elsewhere. Each piece of the show leaves by both, and the first copy
// that arrives is the one that counts. See backend/internal/api/roads.go.

const QUIET = 3000 // ms without a word: that network is gone, even if nobody says so
const OPENS = 9000
const AGAIN = 6000
const LOOKS = 20_000
const MOST = 60_000 // bytes of one message

interface Way {
  pc?: RTCPeerConnection
  dc?: RTCDataChannel
  sent: number
  heard: number
  next: number // when to try again
}

export class Roads {
  /** How many networks are bringing the show, as the server sees them. */
  networks = 0
  private ways: [Way, Way] = [
    { sent: 0, heard: 0, next: 0 },
    { sent: 0, heard: 0, next: 0 },
  ]
  private born = Date.now()
  constructor(
    private ask: (m: object) => boolean,
    private hear: (m: any) => void,
  ) {}
  private ok(w: Way) {
    return w.dc?.readyState === 'open' && Date.now() - w.heard < QUIET
  }
  get up() {
    return this.ways.some((w) => this.ok(w))
  }
  /** Writes to the server by a road that works. */
  say(m: object) {
    const w = this.ways.find((x) => this.ok(x))
    w?.dc!.send(JSON.stringify(m))
    return !!w
  }
  /** Called often: it opens what is missing, and sends what has not left. */
  pump(pieces: Piece[]) {
    const now = Date.now()
    this.ways.forEach((w, n) => {
      if (w.pc && now - w.heard > (w.dc?.readyState === 'open' ? QUIET : OPENS)) this.drop(w)
      if (!w.pc && now > w.next && (this.ok(this.ways[1 - n]) || n === 0)) void this.open(w, n) // one at a time: together they would take the same network
      if (w.dc?.readyState !== 'open') return
      for (const p of pieces) {
        if (p.n <= w.sent) continue
        if (w.dc.bufferedAmount > 64 << 10 || p.data.byteLength > MOST) return
        w.dc.send(framed(p))
        w.sent = p.n
      }
    })
    if (!this.up) this.networks = now - this.born > LOOKS ? 1 : 0 // none of this kind gets through: only the one of the page
  }
  private async open(w: Way, n: number) {
    const pc = new RTCPeerConnection()
    w.pc = pc
    w.heard = Date.now()
    const dc = pc.createDataChannel('road')
    dc.onopen = () => {
      if (w.pc !== pc) return
      w.dc = dc
      w.heard = Date.now()
      w.sent = 0 // from the first that the server does not have
    }
    dc.onmessage = (e) => {
      if (w.pc !== pc) return
      w.heard = Date.now()
      const m = JSON.parse(e.data as string)
      if (m.type === 'road') return void this.answer(m)
      if (m.type === 'state') this.networks = m.networks
      this.hear(m)
    }
    dc.onclose = () => w.pc === pc && this.drop(w)
    try {
      const d = await settle(pc, await pc.createOffer(), false)
      if (w.pc === pc && !this.ask({ type: 'road', n, sdp: d.sdp })) this.drop(w)
    } catch {
      if (w.pc === pc) this.drop(w)
    }
  }
  async answer(m: { n: number; sdp?: string }) {
    const w = this.ways[m.n]
    if (!w?.pc || w.pc.signalingState !== 'have-local-offer') return
    if (!m.sdp) return this.drop(w)
    await w.pc.setRemoteDescription({ type: 'answer', sdp: m.sdp }).catch(() => this.drop(w))
  }
  private drop(w: Way) {
    const pc = w.pc
    w.pc = w.dc = undefined
    w.next = Date.now() + (w === this.ways[0] ? 1000 : AGAIN)
    pc?.close()
  }
  close() {
    for (const w of this.ways) this.drop(w)
    this.networks = 0
  }
}

/** A piece as it travels: its number, whether a recording begins with it, and the sound. */
export function framed(p: Piece) {
  const b = new Uint8Array(5 + p.data.byteLength)
  new DataView(b.buffer).setUint32(0, p.n)
  b[4] = p.begins ? 1 : 0
  b.set(new Uint8Array(p.data), 5)
  return b
}
