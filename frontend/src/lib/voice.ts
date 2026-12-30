import worklet from './voice-worklet.js?url&no-inline'

/** How a voice sounds on air. Everything happens here in the browser. */
export type Tone = 'off' | 'natural' | 'warm' | 'bright' | 'big'
export const tones: Tone[] = ['off', 'natural', 'warm', 'bright', 'big']

type Band = [BiquadFilterType, number, number, number] // where, how wide, how many decibels
const recipes: Record<Exclude<Tone, 'off'>, { bands: Band[]; squeeze: [number, number, number, number]; level: number }> = {
  natural: { bands: [['highpass', 75, 0.7, 0], ['peaking', 3500, 0.8, 1.5]], squeeze: [-20, 2, 0.006, 0.2], level: 0.95 },
  warm: { bands: [['highpass', 65, 0.7, 0], ['lowshelf', 190, 0.7, 4], ['peaking', 420, 1, -2.5], ['highshelf', 9000, 0.7, -1.5]], squeeze: [-22, 2.5, 0.008, 0.25], level: 0.75 },
  bright: { bands: [['highpass', 110, 0.7, 0], ['lowshelf', 200, 0.7, -2], ['peaking', 4200, 0.8, 4], ['highshelf', 9500, 0.7, 3.5]], squeeze: [-22, 3, 0.004, 0.18], level: 0.75 },
  big: { bands: [['highpass', 55, 0.8, 0], ['peaking', 115, 0.8, 5], ['peaking', 380, 1, -3.5], ['peaking', 4800, 0.8, 4], ['highshelf', 11000, 0.7, 2]], squeeze: [-30, 5, 0.003, 0.14], level: 0.62 },
}

const KEY = 'openregia-voice'
export interface VoiceSettings {
  tone: Tone
  clean: boolean
}
export function voiceSettings(): VoiceSettings {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}')
    return { tone: tones.includes(v.tone) ? v.tone : 'off', clean: !!v.clean }
  } catch {
    return { tone: 'off', clean: false }
  }
}

const loaded = new WeakMap<BaseAudioContext, Promise<void>>()

/** From the microphone to the desk: noise out, then the tone. */
export class VoiceChain {
  readonly input: GainNode
  readonly output: GainNode
  now = voiceSettings()
  private nodes: AudioNode[] = []
  private turn = 0

  constructor(readonly ctx: BaseAudioContext) {
    this.input = Object.assign(ctx.createGain(), { channelCount: 1, channelCountMode: 'explicit' as const })
    this.output = ctx.createGain()
    this.input.connect(this.output)
  }
  /** It rejects when the browser cannot take the noise out: the tone works anyway. */
  async set(v: VoiceSettings) {
    this.now = v
    try {
      localStorage.setItem(KEY, JSON.stringify(v))
    } catch {
      /* private browsing */
    }
    const turn = ++this.turn
    let failed: unknown
    const chain: AudioNode[] = []
    if (v.clean) {
      try {
        if (!loaded.has(this.ctx)) loaded.set(this.ctx, this.ctx.audioWorklet.addModule(worklet))
        await loaded.get(this.ctx)
        if (turn !== this.turn) return
        chain.push(new AudioWorkletNode(this.ctx, 'clean', { numberOfInputs: 1, numberOfOutputs: 1, outputChannelCount: [1], channelCount: 1, channelCountMode: 'explicit' }))
      } catch (e) {
        loaded.delete(this.ctx)
        if (turn !== this.turn) return
        failed = e
      }
    }
    if (v.tone !== 'off') {
      const r = recipes[v.tone]
      for (const [type, at, q, db] of r.bands) {
        const f = Object.assign(this.ctx.createBiquadFilter(), { type })
        f.frequency.value = at
        f.Q.value = q
        f.gain.value = db
        chain.push(f)
      }
      const c = this.ctx.createDynamicsCompressor()
      ;[c.threshold.value, c.ratio.value, c.attack.value, c.release.value] = r.squeeze
      c.knee.value = 8
      const level = this.ctx.createGain() // the browser already raises what the compressor lowered
      level.gain.value = r.level
      chain.push(c, level)
    }
    this.input.disconnect()
    for (const n of this.nodes) {
      n.disconnect()
      if (n instanceof AudioWorkletNode) n.port.postMessage('over')
    }
    this.nodes = chain
    ;[this.input, ...chain].reduce((a, b) => a.connect(b)).connect(this.output)
    if (failed) throw failed
  }
}
