/** Buttons and keys of a MIDI controller: 1 to 128 are the keys, 129 to 256 the other buttons. Each half of a controller has a
    channel of its own, and a knob says where it is, from 0 to 1. Who answers true keeps that key for itself. */
type Hear = (key: number, down: boolean, channel: number, value: number) => boolean | void

const KEY = 'openregia-midi'
let ears: Hear[] = []
let access: Promise<MIDIAccess> | undefined

export const midiSupported = () => 'requestMIDIAccess' in navigator
export const midiWanted = () => midiSupported() && localStorage.getItem(KEY) === '1'

export async function connectMidi(): Promise<string[]> {
  access ??= navigator.requestMIDIAccess()
  try {
    const a = await access
    const plug = () =>
      a.inputs.forEach((i) => {
        i.onmidimessage = (e) => {
          const [status, n, v] = e.data ?? []
          const kind = status & 0xf0
          if (kind !== 0x80 && kind !== 0x90 && kind !== 0xb0) return
          const key = n + (kind === 0xb0 ? 129 : 1)
          ears.some((f) => f(key, kind !== 0x80 && v > 0, status & 0x0f, v / 127))
        }
      })
    a.onstatechange = plug
    plug()
    localStorage.setItem(KEY, '1')
    return [...a.inputs.values()].map((i) => i.name ?? 'MIDI')
  } catch (e) {
    access = undefined
    throw e
  }
}
/** Turns on the light of a key, on the controllers that have some. Only what we also hear gets it: another output may be a piano. */
export function lightMidi(k: number, on: boolean) {
  void access?.then((a) => {
    const [n, ch] = [k % 256 || 256, Math.floor((k - 1) / 256)]
    const names = new Set([...a.inputs.values()].map((i) => i.name))
    a.outputs?.forEach((o) => names.has(o.name) && o.send([(n > 128 ? 0xb0 : 0x90) | ch, n - (n > 128 ? 129 : 1), on ? 127 : 0]))
  }, () => undefined)
}
/** Calls back at every key pressed or released. Who asks to be first hears it before the others. */
export function onMidi(f: Hear, first = false) {
  ears = first ? [f, ...ears] : [...ears, f]
  return () => void (ears = ears.filter((x) => x !== f))
}
