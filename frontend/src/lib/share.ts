import worklet from './share-worklet.js?url&no-inline'

const KEY = 'openregia-share'
const MOST = 8 // the host, and six guests

/** The voices on their way to the listeners. When the host asks for it, and there are two guests or more, they share one gain. */
export class Share {
  on = false
  private lines: AudioNode[] = []
  private ways = new Map<AudioNode, AudioNode>() // where each one goes after this
  private slots: (AudioNode | undefined)[] = Array(MOST).fill(undefined)
  private node?: AudioWorkletNode
  private turn = 0

  constructor(
    private ctx: AudioContext,
    private out: AudioNode,
  ) {
    try {
      this.on = localStorage.getItem(KEY) === '1'
    } catch {
      /* private browsing */
    }
  }
  /** Whether they are sharing it now. */
  get works() {
    return !!this.node
  }
  add(n: AudioNode, to = this.out) {
    this.lines.push(n)
    this.ways.set(n, to)
    if (!this.node || !this.plug(n)) n.connect(to)
    void this.set().catch(() => undefined)
  }
  drop(n: AudioNode) {
    n.disconnect()
    this.lines = this.lines.filter((x) => x !== n)
    this.ways.delete(n)
    const i = this.slots.indexOf(n)
    if (i >= 0) {
      this.slots[i] = undefined
      this.node?.disconnect(i)
    }
    void this.set().catch(() => undefined)
  }
  /** It rejects when the browser cannot do it: the voices go on air as they are. */
  async set(on = this.on) {
    if (on !== this.on) {
      this.on = on
      try {
        localStorage.setItem(KEY, on ? '1' : '')
      } catch {
        /* private browsing */
      }
    }
    const want = on && this.lines.length > 2
    if (want === this.works) return void this.turn++
    const turn = ++this.turn
    if (!want) {
      for (const n of this.slots) n?.disconnect(this.node!)
      for (const n of this.slots) n?.connect(this.ways.get(n)!)
      this.slots.fill(undefined)
      this.node!.disconnect()
      this.node!.port.postMessage('over')
      this.node = undefined
      return
    }
    await this.ctx.audioWorklet.addModule(worklet)
    if (turn !== this.turn) return
    const node = new AudioWorkletNode(this.ctx, 'share', { numberOfInputs: MOST, numberOfOutputs: MOST, outputChannelCount: Array(MOST).fill(2) })
    await new Promise((ok) => (node.port.onmessage = ok)) // until then it would be silent
    if (turn !== this.turn) return node.port.postMessage('over')
    this.node = node
    for (const n of this.lines) if (this.plug(n)) n.disconnect(this.ways.get(n)!)
  }
  private plug(n: AudioNode): boolean {
    const i = this.slots.indexOf(undefined)
    if (i < 0) return false
    this.slots[i] = n
    n.connect(this.node!, 0, i)
    this.node!.connect(this.ways.get(n)!, i)
    return true
  }
}
