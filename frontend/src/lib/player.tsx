import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { radio } from './radio'

// Previews: one player for the whole management area, so two previews never overlap.
interface Track {
  src: string
  title: string
  live?: boolean
}
let track: Track | null = null
let playing = false
const subs = new Set<() => void>()
const emit = () => subs.forEach((f) => f())
const sub = (f: () => void) => {
  subs.add(f)
  return () => subs.delete(f)
}
let audio: HTMLAudioElement | null = null
function el() {
  if (!audio) {
    audio = new Audio()
    const now = (v: boolean) => () => {
      if (track?.live) return
      playing = v
      emit()
    }
    audio.addEventListener('play', now(true))
    audio.addEventListener('pause', now(false))
    audio.addEventListener('ended', now(false))
  }
  return audio
}
// The live stream uses the same player as the public pages: it reconnects by itself and does not build up delay.
let tuned = false
function live() {
  const r = radio()
  if (!tuned) {
    tuned = true
    r.subscribe(() => {
      if (!track?.live || playing === (r.get().state !== 'off')) return
      playing = !playing
      emit()
    })
  }
  return r
}
export const preview = {
  toggle(next: Track) {
    const a = el()
    const same = track?.src === next.src
    if (next.live) {
      if (same && playing) return live().stop()
      a.pause()
      track = next
      live().play({ id: 'control-room', url: next.src, tight: true })
      return emit()
    }
    if (track?.live) live().stop()
    if (same) return a.paused ? void a.play() : a.pause()
    track = next
    a.src = next.src
    void a.play().catch(() => {})
    emit()
  },
  stop() {
    if (track?.live) live().stop()
    audio?.pause()
    audio?.removeAttribute('src')
    track = null
    playing = false
    emit()
  },
}
export function usePreview() {
  const current = useSyncExternalStore(sub, () => track)
  const p = useSyncExternalStore(sub, () => playing)
  return { track: current, playing: p, is: (src: string) => p && current?.src === src }
}
export function usePreviewTime() {
  const [v, setV] = useState({ at: 0, length: 0 })
  const raf = useRef(0)
  useEffect(() => {
    const a = el()
    const f = () => setV({ at: a.currentTime, length: isFinite(a.duration) ? a.duration : 0 })
    a.addEventListener('timeupdate', f)
    return () => {
      a.removeEventListener('timeupdate', f)
      cancelAnimationFrame(raf.current)
    }
  }, [])
  return { ...v, seek: (s: number) => (el().currentTime = s) }
}
