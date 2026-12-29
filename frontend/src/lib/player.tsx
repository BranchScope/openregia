import { useEffect, useRef, useState, useSyncExternalStore } from 'react'

// Preascolto: un solo lettore per tutto il gestionale, così due anteprime non si sovrappongono.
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
    audio.addEventListener('play', () => ((playing = true), emit()))
    audio.addEventListener('pause', () => ((playing = false), emit()))
    audio.addEventListener('ended', () => ((playing = false), emit()))
  }
  return audio
}
export const preview = {
  toggle(t: Track) {
    const a = el()
    if (track?.src === t.src) {
      if (!a.paused) {
        a.pause()
        if (t.live) a.removeAttribute('src') // una diretta in pausa non deve restare collegata
        return
      }
      if (!t.live) {
        void a.play()
        return
      }
    }
    track = t
    a.src = t.live ? `${t.src}${t.src.includes('?') ? '&' : '?'}t=${Date.now()}` : t.src
    void a.play().catch(() => {})
    emit()
  },
  stop() {
    audio?.pause()
    if (audio) audio.removeAttribute('src')
    track = null
    emit()
  },
}
export function usePreview() {
  const t = useSyncExternalStore(sub, () => track)
  const p = useSyncExternalStore(sub, () => playing)
  return { track: t, playing: p, is: (src: string) => p && t?.src === src }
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
