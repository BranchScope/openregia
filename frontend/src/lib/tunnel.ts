import worklet from './tunnel-worklet.js?url&no-inline'

// When the networks of host and guest don't meet (offices, some phone operators), the sound goes through the server, in
// the same connection that carries the messages. Whoever can open the page can also talk: there is nothing to set up.
// Every packet begins with a byte that says what it is: 1 for Opus, 2 for plain samples (24 kHz, one channel).

export interface Ends {
  opus: boolean // can this side play Opus?
}
type Encoder = { encode(d: any): void; close(): void; readonly encodeQueueSize: number; readonly state: string }

const opus = (channels: number, bitrate: number) => ({ codec: 'opus', sampleRate: 48000, numberOfChannels: channels, bitrate })
export async function ends(): Promise<Ends> {
  const D = (globalThis as any).AudioDecoder
  return { opus: !!D && !!(await D.isConfigSupported(opus(1, 96000)).catch(() => null))?.supported }
}

export class Tunnel {
  private take?: AudioWorkletNode
  private give?: AudioWorkletNode
  private encoder?: Encoder
  private decoder?: { decode(c: any): void; close(): void; readonly state: string }
  private closed = false
  private clock = 0
  private heard = 0

  private constructor(
    private from: AudioNode,
    private send: (b: Uint8Array) => boolean,
  ) {}

  /** Opens one end. `from` is what leaves from here; what arrives comes out of the stream. */
  static async open(ctx: AudioContext, from: AudioNode, channels: 1 | 2, other: Ends, send: (b: Uint8Array) => boolean): Promise<[Tunnel, MediaStream]> {
    const x = new Tunnel(from, send)
    await ctx.audioWorklet.addModule(worklet)
    x.give = new AudioWorkletNode(ctx, 'tunnel-give', { numberOfInputs: 0, outputChannelCount: [2] })
    const out = ctx.createMediaStreamDestination()
    x.give.connect(out)
    const E = (globalThis as any).AudioEncoder, want = opus(channels, channels === 2 ? 160000 : 96000)
    const small = other.opus && !!E && !!(await E.isConfigSupported(want).catch(() => null))?.supported
    if (x.closed) return [x, out.stream]
    const rate = small ? 48000 : 24000, many = small ? channels : 1
    if (small) {
      x.encoder = new E({
        output: (c: any) => {
          const b = new Uint8Array(c.byteLength + 1)
          b[0] = 1
          c.copyTo(b.subarray(1))
          x.send(b)
        },
        error: () => x.close(),
      }) as Encoder
      ;(x.encoder as any).configure(want)
    }
    x.take = new AudioWorkletNode(ctx, 'tunnel-take', { numberOfOutputs: 1, channelCount: many, channelCountMode: 'explicit', processorOptions: { rate, channels: many } })
    x.take.port.onmessage = (e) => x.leave(e.data as Float32Array, rate, many)
    from.connect(x.take)
    x.take.connect(ctx.destination) // it is silent: without a way out some browsers put it to sleep
    return [x, out.stream]
  }
  private leave(sound: Float32Array, rate: number, channels: number) {
    if (this.closed) return
    if (this.encoder) {
      if (this.encoder.state !== 'configured' || this.encoder.encodeQueueSize > 10) return
      const frames = sound.length / channels
      const d = new (globalThis as any).AudioData({ format: 'f32', sampleRate: rate, numberOfFrames: frames, numberOfChannels: channels, timestamp: this.clock, data: sound })
      this.clock += (frames * 1e6) / rate
      this.encoder.encode(d)
      d.close()
      return
    }
    const b = new Uint8Array(1 + sound.length * 2), v = new DataView(b.buffer)
    b[0] = 2
    for (let i = 0; i < sound.length; i++) v.setInt16(1 + i * 2, Math.max(-1, Math.min(1, sound[i])) * 32767, true)
    this.send(b)
  }
  /** A packet from the other end. */
  hear(b: Uint8Array) {
    if (this.closed || !this.give) return
    if (b[0] === 2) {
      const v = new DataView(b.buffer, b.byteOffset + 1, (b.byteLength - 1) & ~1), sound = new Float32Array(v.byteLength / 2)
      for (let i = 0; i < sound.length; i++) sound[i] = v.getInt16(i * 2, true) / 32768
      return this.play(sound, 24000, 1)
    }
    if (b[0] !== 1) return
    if (!this.decoder || this.decoder.state === 'closed') {
      const D = (globalThis as any).AudioDecoder
      const d = new D({
        output: (a: any) => {
          const n = a.numberOfChannels, sound = new Float32Array(a.numberOfFrames * n)
          if (a.format === 'f32') a.copyTo(sound, { planeIndex: 0, format: 'f32' })
          else {
            const one = new Float32Array(a.numberOfFrames)
            for (let c = 0; c < n; c++) {
              a.copyTo(one, { planeIndex: c, format: 'f32-planar' })
              for (let i = 0; i < one.length; i++) sound[i * n + c] = one[i]
            }
          }
          this.play(sound, a.sampleRate, n)
          a.close()
        },
        error: () => undefined, // the next packet opens another one
      })
      d.configure(opus((b[1] >> 2) & 1 ? 2 : 1, 96000)) // the packet itself says whether it is stereo
      this.decoder = d
    }
    this.decoder!.decode(new (globalThis as any).EncodedAudioChunk({ type: 'key', timestamp: (this.heard += 20000), data: b.subarray(1) }))
  }
  private play(sound: Float32Array, rate: number, channels: number) {
    this.give!.port.postMessage({ sound, rate, channels }, [sound.buffer])
  }
  close() {
    if (this.closed) return
    this.closed = true
    for (const x of [this.take, this.give]) {
      x?.port.postMessage(null)
      x?.disconnect()
    }
    if (this.take) this.from.disconnect(this.take)
    if (this.encoder?.state === 'configured') this.encoder.close()
    if (this.decoder && this.decoder.state !== 'closed') this.decoder.close()
  }
}
