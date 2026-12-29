import { useEffect, useState } from 'react'
import { lch, toLch } from './color'

export interface CoverColors {
  /** The color that fills most of the cover, and the one that stands out on it. */
  hue: number
  strong: number
  accent: string
}
const seen = new Map<string, CoverColors | null>()

/** Reads the colors of a picture. Null when it is gray, or cannot be read. */
export function readCover(img: CanvasImageSource): CoverColors | null {
  const n = 40
  const c = document.createElement('canvas')
  c.width = c.height = n
  const g = c.getContext('2d', { willReadFrequently: true })
  if (!g) return null
  g.drawImage(img, 0, 0, n, n)
  const px = g.getImageData(0, 0, n, n).data
  const bins = Array.from({ length: 24 }, () => ({ area: 0, vivid: 0, x: 0, y: 0, l: 0, c: 0 }))
  let colored = 0
  for (let i = 0; i < px.length; i += 4) {
    const [l, k, h] = toLch('#' + [px[i], px[i + 1], px[i + 2]].map((v) => v.toString(16).padStart(2, '0')).join(''))
    if (k < 0.025) continue
    colored++
    const b = bins[Math.floor(h / 15) % 24]
    const w = k * (l > 0.25 ? 1 : 0.3)
    b.area += Math.min(1, k * 12)
    b.vivid += w * w
    b.x += Math.cos((h * Math.PI) / 180) * w
    b.y += Math.sin((h * Math.PI) / 180) * w
    b.l += l * w
    b.c += w
  }
  if (colored < n * n * 0.04) return null
  const hue = (b: (typeof bins)[0]) => ((Math.atan2(b.y, b.x) * 180) / Math.PI + 360) % 360
  const main = bins.reduce((a, b) => (b.area > a.area ? b : a))
  const far = (b: (typeof bins)[0]) => {
    const d = Math.abs(hue(b) - hue(main)) % 360
    return Math.min(d, 360 - d) > 45
  }
  const total = bins.reduce((s, b) => s + b.vivid, 0)
  const second = bins.filter((b) => b.c && far(b)).reduce((a, b) => (b.vivid > a.vivid ? b : a), { ...bins[0], vivid: 0 })
  const pick = second.vivid > total * 0.06 ? hue(second) : hue(main)
  return { hue: hue(main), strong: Math.min(1, colored / (n * n * 0.4)), accent: lch(0.76, 0.15, pick) }
}

/** The colors of the cover on air, for the theme that takes its own from there. */
export function useCover(url: string): CoverColors | null | undefined {
  const [at, setAt] = useState<CoverColors | null | undefined>(undefined)
  useEffect(() => {
    if (!url) return
    if (seen.has(url)) return setAt(seen.get(url))
    let gone = false
    const img = new Image()
    img.crossOrigin = 'anonymous'
    const done = (c: CoverColors | null) => {
      if (seen.size > 30) seen.clear()
      seen.set(url, c)
      if (!gone) setAt(c)
    }
    img.onload = () => {
      try {
        done(readCover(img))
      } catch {
        done(null) // a picture from another site: its pixels cannot be read
      }
    }
    img.onerror = () => done(null)
    img.src = url
    return () => void (gone = true)
  }, [url])
  return url ? at : undefined
}
