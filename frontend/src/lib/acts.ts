import { useEffect, useRef, useSyncExternalStore } from 'react'
import { connectMidi, midiWanted, onMidi } from './midi'

// What the keys of the keyboard and of a MIDI controller do on the desk, beside the jingles. Each thing has a name, such as
// "a:point:3", and answers only while it is on the page. Which key of the controller it has is kept in this browser.

/** down is false when the key goes up. value is where a knob is, from 0 to 1, and undefined for a key of the keyboard. */
type Act = (down: boolean, value?: number) => void

const KEY = 'openregia-midi-keys'
const acts = new Map<string, Act>()
const subs = new Set<() => void>()
/** on: the next thing that is touched gets a key. pick: what was touched, and waits for it. */
let now: { on: boolean; pick: string; keys: Record<string, number> } = { on: false, pick: '', keys: read() }
function read(): Record<string, number> {
  try {
    return JSON.parse(localStorage.getItem(KEY) ?? '{}') ?? {}
  } catch {
    return {}
  }
}
function set(v: Partial<typeof now>) {
  now = { ...now, ...v }
  subs.forEach((f) => f())
}
const keep = (keys: Record<string, number>) => {
  localStorage.setItem(KEY, JSON.stringify(keys))
  set({ keys, pick: '' })
}
export const learning = {
  start: async () => {
    const names = await connectMidi()
    set({ on: true, pick: '' })
    return names
  },
  stop: () => set({ on: false, pick: '' }),
  pick: (id: string) => set({ pick: now.pick === id ? '' : id }),
  forget: (id: string) => {
    const { [id]: _, ...rest } = now.keys
    keep(rest)
  },
}
export const useLearning = () =>
  useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => now,
  )
/** What is on the page now. */
export const shown = () => [...acts.keys()]
/** Does it, if it is on the page. */
export function act(id: string, down = true) {
  const f = acts.get(id)
  f?.(down)
  return !!f
}
/** While the page shows this thing, a key can do it. */
export function useAct(id: string, f: Act) {
  const last = useRef(f)
  last.current = f
  useEffect(() => {
    acts.set(id, (down, value) => last.current(down, value))
    return () => void acts.delete(id)
  }, [id])
}
/** Listens to the controller for as long as the desk is there. */
export function hearMidi() {
  if (midiWanted()) void connectMidi().catch(() => undefined)
  return onMidi((key, down, channel, value) => {
    const k = channel * 256 + key
    if (now.on) {
      if (now.pick && down) keep({ ...Object.fromEntries(Object.entries(now.keys).filter(([, v]) => v !== k)), [now.pick]: k })
      return true
    }
    const id = Object.keys(now.keys).find((x) => now.keys[x] === k && acts.has(x))
    if (!id || document.querySelector('dialog[open]')) return
    acts.get(id)!(down, key > 128 ? value : undefined)
    return true
  }, true)
}
export const keyName = (k: number) => ((k % 256 || 256) > 128 ? `CC ${(k % 256 || 256) - 129}` : `${(k % 256) - 1}`) + (k > 256 ? ` / ${Math.floor((k - 1) / 256) + 1}` : '')
