/** Buttons and keys of a MIDI controller: 1 to 128 are the keys, 129 to 256 the other buttons. */
type Hear = (key: number, down: boolean) => void

const KEY = 'openregia-midi'
const ears = new Set<Hear>()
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
          for (const f of [...ears]) f(key, kind !== 0x80 && v > 0)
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
/** Calls back at every key pressed or released. The last who listens hears it first. */
export function onMidi(f: Hear) {
  ears.add(f)
  return () => void ears.delete(f)
}
