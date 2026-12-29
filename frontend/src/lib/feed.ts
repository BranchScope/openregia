/**
 * Hands a live stream to the browser piece by piece, as soon as it arrives.
 *
 * An <audio> element pointed at the stream reads 32 KB blocks: at 128 kbps that is two seconds of
 * waiting. Here the audio is heard as soon as it arrives, which is what the control room needs.
 */
const KINDS: Record<string, string> = { 'audio/mpeg': 'audio/mpeg', 'audio/aac': 'audio/aac', 'audio/aacp': 'audio/aac' }

export const canFeed = () => typeof MediaSource !== 'undefined' && MediaSource.isTypeSupported('audio/mpeg')

export class Feed {
  private stop = new AbortController()
  private ms = new MediaSource()
  private src = URL.createObjectURL(this.ms)
  private wait: Uint8Array[] = []
  private sb?: SourceBuffer

  constructor(
    private el: HTMLAudioElement,
    url: string,
    /** The stream ended or dropped. native: only the regular player can read this format. */
    private onend: (native: boolean) => void,
  ) {
    el.src = this.src
    this.ms.addEventListener('sourceopen', () => void this.run(url), { once: true })
  }
  private async run(url: string) {
    let native = false
    try {
      const res = await fetch(url, { signal: this.stop.signal, cache: 'no-store' })
      if (!res.ok || !res.body) throw new Error(String(res.status))
      const kind = KINDS[(res.headers.get('Content-Type') ?? '').split(';')[0]]
      if (!kind || !MediaSource.isTypeSupported(kind)) {
        native = true
        throw new Error('format')
      }
      this.sb = this.ms.addSourceBuffer(kind)
      this.sb.addEventListener('updateend', () => this.pump())
      const r = res.body.getReader()
      for (;;) {
        const { done, value } = await r.read()
        if (done) break
        this.wait.push(value)
        this.pump()
      }
    } catch {
      /* reported below */
    }
    if (this.stop.signal.aborted) return
    this.stop.abort()
    this.onend(native)
  }
  private pump() {
    const b = this.sb
    if (!b || b.updating || this.stop.signal.aborted || this.ms.readyState !== 'open') return
    const time = this.el.currentTime
    if (b.buffered.length && time - b.buffered.start(0) > 60) return b.remove(0, time - 20) // audio already heard does not stay in memory
    const next = this.wait.shift()
    if (next) b.appendBuffer(next as BufferSource)
  }
  close() {
    this.stop.abort()
    URL.revokeObjectURL(this.src)
  }
}
