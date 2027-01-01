import worklet from './interpreter-worklet.js?url&no-inline'
import { t } from './i18n'
import { loudest } from './meter'

// The interpreter of a live show: hears the station as it leaves the server, and talks. What they say goes back with the place in the
// broadcast of what they were hearing, so there the two stay together. See backend/internal/stream/over.go.

const CROWDED = 96 << 10 // bytes waiting to leave, two seconds: what comes after would be too late anyway

export class Interpreter {
  state: 'off' | 'connecting' | 'in' | 'lost' | 'over' | 'error' = 'off'
  error = ''
  language = ''
  station = ''
  /** Nobody hears them until they open the microphone. */
  open = false
  live = false
  title = ''
  listeners = 0
  /** Their line does not keep up. */
  slow = false
  onchange = () => {}
  private ctx?: AudioContext
  private node?: AudioWorkletNode
  private volume?: GainNode
  private meter?: AnalyserNode
  private mic?: MediaStream
  private plugged?: AudioNode
  private ws?: WebSocket
  private tries = 0
  private retry = 0
  private seen = 0
  private watch = 0
  private late = 0

  constructor(private url: string) {}

  async enter(token: string, name: string) {
    this.close(false)
    this.set('connecting')
    const ctx = (this.ctx = new AudioContext({ latencyHint: 'interactive' })) // after a tap: this one
    void ctx.resume()
    try {
      await ctx.audioWorklet.addModule(worklet)
      if (this.ctx !== ctx) return
      this.node = new AudioWorkletNode(ctx, 'interpreter', { numberOfInputs: 1, channelCount: 1, channelCountMode: 'explicit', outputChannelCount: [1] })
      this.volume = ctx.createGain()
      this.node.connect(this.volume).connect(ctx.destination)
      this.meter = Object.assign(ctx.createAnalyser(), { fftSize: 1024 })
      this.node.port.onmessage = (e) => this.say(e.data)
      await this.plug(ctx)
    } catch (e: any) {
      this.close(false)
      return this.set('error', e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use') : e.name === 'NotFoundError' ? t('i_cant_find_a_microphone') : t('the_microphone_isnt_available_another_program'))
    }
    if (this.ctx === ctx) this.call(token, name)
  }
  private async plug(ctx: AudioContext) {
    const mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } })
    if (this.ctx !== ctx) return mic.getTracks().forEach((x) => x.stop())
    this.plugged?.disconnect()
    this.mic = mic
    this.plugged = ctx.createMediaStreamSource(mic)
    this.plugged.connect(this.node!)
    this.plugged.connect(this.meter!)
    mic.getAudioTracks()[0].onended = async () => { // unplugged: the one that is there takes its place, now or as soon as there is one
      while (this.ctx === ctx && this.mic === mic)
        await this.plug(ctx).catch(() => new Promise((ok) => setTimeout(ok, 1000)))
    }
  }
  private call(token: string, name: string) {
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    this.seen = Date.now()
    let last = ''
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', token, name }))
    clearInterval(this.watch)
    this.watch = window.setInterval(() => Date.now() - this.seen > 6000 && ws.close(), 1000) // it looks alive, and nothing comes
    ws.onmessage = (e) => {
      this.seen = Date.now()
      if (typeof e.data !== 'string') {
        const at = new DataView(e.data as ArrayBuffer).getFloat64(0, true)
        const pcm = new Int16Array((e.data as ArrayBuffer).slice(8))
        return this.node?.port.postMessage({ at, pcm }, [pcm.buffer])
      }
      const m = JSON.parse(e.data)
      if (m.type === 'error') last = m.message
      else if (m.type === 'out') last = 'out'
      else if (m.type === 'in') {
        this.tries = 0
        this.language = m.name
        this.station = m.station
        this.set('in')
      } else if (m.type === 'state') {
        this.live = !!m.on
        this.title = m.message ?? ''
        this.listeners = m.n ?? 0
        this.slow = !!m.voices && this.open
        this.onchange()
      }
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = undefined
      if (last === 'out') this.close(true, 'over')
      else if (last) {
        this.close(false)
        this.set('error', last)
      } else if (this.tries > 20) {
        this.close(false)
        this.set('error', t('the_server_didnt_answer_try_again'))
      } else {
        this.set('lost')
        this.retry = window.setTimeout(() => this.call(token, name), Math.min(5000, 300 * 2 ** this.tries++))
      }
    }
  }
  private say({ at, pcm }: { at: number; pcm: Int16Array }) {
    const ws = this.ws
    if (!this.open || ws?.readyState !== 1 || ws.bufferedAmount > CROWDED) return
    // What they hear was played a moment ago, and what they say was said a moment ago: both for what the computer takes.
    const late = Math.min(0.5, (this.ctx!.outputLatency || this.ctx!.baseLatency || 0) + ((this.mic?.getAudioTracks()[0]?.getSettings() as any)?.latency ?? 0))
    if (Math.abs(late - this.late) > 0.01) this.late = late // it trembles, and each step is a small hole
    const b = new Uint8Array(8 + pcm.byteLength)
    new DataView(b.buffer).setFloat64(0, Math.max(0, at - Math.round(this.late * 24000)), true)
    b.set(new Uint8Array(pcm.buffer), 8)
    ws.send(b)
  }
  speak(on: boolean) {
    this.open = on
    this.slow = false
    this.onchange()
  }
  loud(v: number) {
    if (this.volume) this.volume.gain.value = v
  }
  level() {
    return this.meter && this.open ? loudest(this.meter) : 0
  }
  private set(s: Interpreter['state'], error = '') {
    this.state = s
    this.error = error
    this.onchange()
  }
  close(tell = true, s: Interpreter['state'] = 'off') {
    clearTimeout(this.retry)
    clearInterval(this.watch)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.mic?.getTracks().forEach((x) => x.stop())
    this.mic = undefined
    this.node?.port.postMessage(null)
    this.node = this.plugged = this.meter = this.volume = undefined
    void this.ctx?.close()
    this.ctx = undefined
    this.open = false
    if (tell) this.set(s)
  }
}
