import { newKey } from './pieces'

// The editing desk: what is heard of each file, where and how loud. The finished piece is put together by the server: see core/reel.go.

export interface ReelPoint {
  t: number // second of the file
  v: number // 1: as it is
}
export interface ReelClip {
  key: string
  media?: number
  recording?: number
  sound?: string
  title: string
  at: number
  from: number
  length: number
  level: number // dB
  gain?: number
  in?: number
  out?: number
  line?: ReelPoint[]
}
export type ReelKind = 'voice' | 'music' | 'effects'
export interface ReelTrack {
  key: string
  name: string
  kind: ReelKind
  gain: number
  mute?: boolean
  under?: boolean
  clips: ReelClip[]
}
export interface Reel {
  id: number
  by: string
  title: string
  tracks: ReelTrack[]
  rev: number
  state: '' | 'waiting' | 'making' | 'ready' | 'failed'
  goal: '' | 'library' | 'episode'
  progress: number
  error: string
  changed: boolean
  length: number
  media_id: number | null
  podcast_id: number | null
  episode_id: number | null
  updated_at: string
  path: string
  episode: string
  draft: boolean
  music: boolean
}
export type ReelSource = Pick<ReelClip, 'media' | 'recording' | 'sound'>

/** The finest step: what is cut in two comes together again exactly. */
export const ms = (v: number) => Math.round(v * 1000) / 1000
export const endOf = (c: ReelClip) => ms(c.at + c.length)
export const sameSource = (a: ReelSource, b: ReelSource) => (a.media ?? 0) === (b.media ?? 0) && (a.recording ?? 0) === (b.recording ?? 0) && (a.sound ?? '') === (b.sound ?? '')
export const sourceOf = (c: ReelSource) => (c.media ? `media=${c.media}` : c.recording ? `recording=${c.recording}` : `sound=${c.sound}`)
export const reelLength = (l: ReelTrack[], all = false) => Math.max(0, ...l.filter((t) => all || !t.mute).flatMap((t) => t.clips.map(endOf)))
export const findClip = (l: ReelTrack[], key?: string) => {
  for (const track of l) for (const clip of track.clips) if (clip.key === key) return { track, clip }
}
export const newTrack = (kind: ReelKind, name: string): ReelTrack => ({ key: newKey(), name, kind, gain: 0, clips: [], ...(kind === 'music' && { under: true }) })

// ---------------------------------------------------------------- how loud: the same sums as core/reel.go

export const GRID = 200 // points of the volume in a second
const EDGE = 0.005
const GAP = 1.5
const UNDER = 0.2
const DOWN = 0.4
const UP = 1.5

export function talksOf(l: ReelTrack[]): [number, number][] {
  const all = l.filter((t) => t.kind === 'voice' && !t.mute).flatMap((t) => t.clips.map((c): [number, number] => [c.at, c.at + c.length]))
  const out: [number, number][] = []
  for (const x of all.sort((a, b) => a[0] - b[0])) {
    const last = out.at(-1)
    if (last && x[0] - last[1] < GAP) last[1] = Math.max(last[1], x[1])
    else out.push(x)
  }
  return out
}
function lowered(talks: [number, number][], t: number) {
  let g = 1
  for (const [a, b] of talks) {
    if (t < a - DOWN / 2) break
    const up = Math.max(a + DOWN / 2, b - (UP * 2) / 3)
    const full = b + UP / 3
    if (t > full) continue
    if (t < a + DOWN / 2) g = Math.min(g, 1 - ((1 - UNDER) * (t - a + DOWN / 2)) / DOWN)
    else if (t > up) g = Math.min(g, UNDER + ((1 - UNDER) * (t - up)) / (full - up))
    else g = UNDER
  }
  return Math.max(UNDER, Math.min(1, g))
}
const meets = (a: number, b: number) => Math.abs(a - b) < 0.0015

/** How loud a clip is, d seconds after its beginning. */
export function shape(t: ReelTrack, c: ReelClip, talks: [number, number][]): (d: number) => number {
  const gain = 10 ** ((t.gain + (c.gain ?? 0) + c.level) / 20)
  const twins = t.clips.filter((x) => x.key !== c.key && sameSource(x, c) && (x.gain ?? 0) === (c.gain ?? 0))
  const first = c.in || (twins.some((x) => !x.out && meets(endOf(x), c.at) && meets(x.from + x.length, c.from)) ? 0 : EDGE)
  const last = c.out || (twins.some((x) => !x.in && meets(endOf(c), x.at) && meets(c.from + c.length, x.from)) ? 0 : EDGE)
  const line = c.line ?? []
  return (d) => {
    let g = gain
    if (d < first) g *= Math.sin(((Math.PI / 2) * Math.max(0, d)) / first)
    if (c.length - d < last) g *= Math.sin(((Math.PI / 2) * Math.max(0, c.length - d)) / last)
    if (line.length) g *= lineAt(line, c.from + d)
    return t.under ? g * lowered(talks, c.at + d) : g
  }
}
/** The volume line at a second of the file. */
export function lineAt(l: ReelPoint[], t: number) {
  if (!l.length) return 1
  const i = l.findIndex((p) => p.t > t)
  if (i < 0) return l.at(-1)!.v
  if (!i) return l[0].v
  const [a, b] = [l[i - 1], l[i]]
  return a.v + ((b.v - a.v) * (t - a.t)) / (b.t - a.t)
}

// ---------------------------------------------------------------- what can be done with a clip

const onTracks = (l: ReelTrack[], f: (clips: ReelClip[], t: ReelTrack) => ReelClip[]) =>
  l.map((t) => {
    const clips = f(t.clips, t)
    return clips === t.clips ? t : { ...t, clips: clips.toSorted((a, b) => a.at - b.at) }
  })
export const edit = (l: ReelTrack[], key: string, o: Partial<ReelClip>) => onTracks(l, (c) => (c.some((x) => x.key === key) ? c.map((x) => (x.key === key ? tidy({ ...x, ...o }) : x)) : c))
/** Fades that are longer than what is left are made shorter. */
function tidy(c: ReelClip): ReelClip {
  const length = Math.max(0.05, ms(c.length))
  const out = Math.min(c.out ?? 0, length)
  return { ...c, at: Math.max(0, ms(c.at)), from: Math.max(0, ms(c.from)), length, out: ms(out), in: ms(Math.min(c.in ?? 0, length - out)) }
}
export function move(l: ReelTrack[], key: string, at: number, to?: string) {
  const f = findClip(l, key)
  if (!f) return l
  const clip = tidy({ ...f.clip, at })
  if (!to || to === f.track.key) return edit(l, key, { at })
  return onTracks(l, (c, t) => (t.key === to ? [...c, clip] : t === f.track ? c.filter((x) => x.key !== key) : c))
}
/** Takes the beginning or the end of a clip to a moment of the piece. long: how much there is in the file. */
export function trim(l: ReelTrack[], key: string, side: 'from' | 'to', at: number, long: number) {
  const c = findClip(l, key)?.clip
  if (!c) return l
  if (side === 'to') return edit(l, key, { length: Math.min(Math.max(0.05, at - c.at), Math.max(c.length, long - c.from)) })
  const by = Math.max(-c.from, -c.at, Math.min(c.length - 0.05, at - c.at))
  return edit(l, key, { at: c.at + by, from: c.from + by, length: c.length - by })
}
/** Cuts in two what is under a moment: one clip, or all of them. */
export function cut(l: ReelTrack[], at: number, key?: string) {
  at = ms(at)
  return onTracks(l, (clips) => {
    const hit = clips.filter((c) => (!key || c.key === key) && at > c.at + 0.02 && at < endOf(c) - 0.02)
    if (!hit.length) return clips
    return clips.flatMap((c) => {
      if (!hit.includes(c)) return [c]
      const a = ms(at - c.at)
      return [tidy({ ...c, length: a, out: 0 }), tidy({ ...c, key: newKey(), at, from: c.from + a, length: c.length - a, in: 0 })]
    })
  })
}
/** close: what comes after it on its track takes its place. */
export function remove(l: ReelTrack[], key: string, close = false) {
  const c = findClip(l, key)?.clip
  return !c ? l : onTracks(l, (clips) => (clips.includes(c) ? clips.filter((x) => x !== c).map((x) => (close && x.at >= c.at ? { ...x, at: Math.max(0, ms(x.at - c.length)) } : x)) : clips))
}
export function copy(l: ReelTrack[], key: string): [ReelTrack[], string] {
  const f = findClip(l, key)
  const n = newKey()
  return f ? [onTracks(l, (c, t) => (t === f.track ? [...c, { ...f.clip, key: n, at: endOf(f.clip) }] : c)), n] : [l, key]
}
/** Makes room for something in the middle: everything that begins from here on moves. */
export const shift = (l: ReelTrack[], at: number, by: number) => onTracks(l, (c) => (c.some((x) => x.at >= at - 0.001) ? c.map((x) => (x.at >= at - 0.001 ? { ...x, at: Math.max(0, ms(x.at + by)) } : x)) : c))
export const place = (l: ReelTrack[], track: string, c: ReelClip) => onTracks(l, (clips, t) => (t.key === track ? [...clips, tidy(c)] : clips))
/** Where something that is added goes: here if there is room, or after the rest of the track. */
export function spot(t: ReelTrack, at: number, long: number) {
  return t.clips.some((c) => c.at < at + long - 0.01 && endOf(c) > at + 0.01) ? Math.max(0, ...t.clips.map(endOf)) : at
}
/** The moments where something begins or ends, for the magnet. */
export const edges = (l: ReelTrack[], except?: string) => [0, ...l.flatMap((t) => t.clips.filter((c) => c.key !== except).flatMap((c) => [c.at, endOf(c)]))]
export const pull = (at: number, l: number[], reach: number) => {
  const near = l.reduce((a, b) => (Math.abs(b - at) < Math.abs(a - at) ? b : a), Infinity)
  return Math.abs(near - at) <= reach ? near : at
}

/** 1:02.5, and back. People write it in more than one way. */
export function moment(s: number, digits = 1) {
  const n = Math.round(Math.max(0, s) * 10 ** digits) / 10 ** digits
  const h = Math.floor(n / 3600)
  const m = Math.floor(n / 60) % 60
  const r = (n % 60).toFixed(digits).padStart(3 + digits - (digits ? 0 : 1), '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`
}
export function seconds(text: string): number | null {
  const p = text.trim().replace(',', '.').split(':')
  if (p.length > 3 || p.some((x) => !/^\d+(\.\d+)?$/.test(x.trim()))) return null
  return p.reduce((a, x) => a * 60 + Number(x), 0)
}

// ---------------------------------------------------------------- the waves

export interface Look {
  length: number
  level: number
  from: number
  until: number
  rate: number
  peaks: Uint8Array
}
const looks = new Map<string, Promise<Look>>()
export function lookAt(base: string, c: ReelSource): Promise<Look> {
  const url = `/api${base}/look?${sourceOf(c)}`
  let l = looks.get(url)
  if (!l) {
    l = fetch(url, { headers: { 'X-OpenRegia': '1' } })
      .then(async (r) => (r.ok ? r.json() : Promise.reject(new Error((await r.json().catch(() => null))?.error))))
      .then((j) => ({ ...j, peaks: Uint8Array.from(atob(j.peaks), (x) => x.charCodeAt(0)) }))
    l.catch(() => looks.delete(url))
    looks.set(url, l)
  }
  return l
}
