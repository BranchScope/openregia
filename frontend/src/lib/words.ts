import type { Transcript, TranscriptState } from './types'

/** Somebody is listening to it right now, or it is waiting for its turn. */
export const beingWritten = (x?: TranscriptState) => ['waiting', 'downloading', 'listening', 'paused'].includes(x?.state.status ?? '')

/** What can be taken out of a recording: a word, a pause, or a stretch without words. */
export interface Item {
  kind: 'word' | 'pause' | 'gap'
  from: number
  to: number
  text: string
  music: boolean
}
export type Cut = [number, number]

const PAUSE = 1.2 // seconds without words that sound like a pause
const LEFT = 0.3 // what stays of a pause, on each side
const GAP = 8 // beyond this it is no longer a pause: a song, a jingle, or nothing
const SONG = 40

/** The words of a recording one after the other, with what is between them. */
export function itemsOf(x: Transcript): Item[] {
  const out: Item[] = []
  let end = 0
  let music = false
  const between = (from: number, to: number, m: boolean) => {
    const long = to - from
    if (long >= GAP) out.push({ kind: 'gap', from, to, text: '', music: true })
    else if (long >= PAUSE && out.length) out.push({ kind: 'pause', from, to, text: '', music: m })
  }
  for (const p of x.phrases)
    for (const w of p.words) {
      between(end, w.from, music && p.music)
      out.push({ kind: 'word', from: Math.max(w.from, end), to: Math.max(w.to, end), text: w.text, music: p.music })
      end = Math.max(end, w.to)
      music = p.music
    }
  if (x.length - end >= GAP) out.push({ kind: 'gap', from: end, to: x.length, text: '', music: true })
  return out
}

/** The pieces to take out, in seconds. A word goes away with the short silence after it. */
export function cutsOf(items: Item[], off: Uint8Array): Cut[] {
  const out: Cut[] = []
  for (let i = 0; i < items.length; i++) {
    if (!off[i]) continue
    const a = items[i]
    while (off[i + 1]) i++
    const b = items[i]
    const next = items[i + 1]
    const from = a.kind === 'pause' ? a.from + LEFT : a.from
    const to = b.kind === 'pause' ? b.to - LEFT : next ? Math.max(next.from, b.to) : b.to
    if (to > from) out.push([from, to])
  }
  return out
}

/** The other way round, for a recording that was already edited. */
export function offOf(items: Item[], cuts: Cut[]): Uint8Array {
  const off = new Uint8Array(items.length)
  let c = 0
  items.forEach((x, i) => {
    const mid = (x.from + x.to) / 2
    while (c < cuts.length && cuts[c][1] < mid) c++
    if (c < cuts.length && cuts[c][0] <= mid) off[i] = 1
  })
  return off
}

export const total = (cuts: Cut[]) => cuts.reduce((n, [a, b]) => n + b - a, 0)

/** The item being heard at a moment, or -1. */
export function itemAt(items: Item[], at: number) {
  let a = 0
  let b = items.length - 1
  while (a <= b) {
    const m = (a + b) >> 1
    if (items[m].to < at) a = m + 1
    else if (items[m].from > at) b = m - 1
    else return m
  }
  return -1
}

/** Where songs play: the long stretches without words, and the sung words right next to them. */
export function songs(items: Item[]): number[] {
  const out = new Set<number>()
  items.forEach((x, i) => {
    if (x.kind !== 'gap' || x.to - x.from < SONG) return
    out.add(i)
    for (const step of [-1, 1]) for (let j = i + step; items[j]?.music; j += step) out.add(j)
  })
  return [...out]
}

const HESITATION = /^(e+h*m+|u+h*m+|u+h+|a+h+m+|e+h+|m+h*m+|h+m+|ö+h*m*|ä+h*m+|euh+|eee+|э+м*|ээ+|え[ーえ]*と|えっと|呃+|嗯+)$/i
export const hesitations = (items: Item[]) => items.flatMap((x, i) => (x.kind === 'word' && HESITATION.test(x.text.replace(/[\s.,…!?;:、。-]+$/u, '')) ? [i] : []))
export const pauses = (items: Item[]) => items.flatMap((x, i) => (x.kind === 'pause' && !x.music ? [i] : []))
