import { useState } from 'react'
import { feature } from 'topojson-client'
import land from 'world-atlas/land-110m.json'
import { plural, t } from '@/lib/i18n'
import { country } from '@/lib/format'

export interface Place {
  lat: number
  lon: number
  city: string
  country: string
  n: number
}
const W = 960
const TOP = 84 // the poles are cut off: nobody listens to the radio in Antarctica
const H = ((TOP + 58) / 360) * W
const x = (lon: number) => ((lon + 180) / 360) * W
const y = (lat: number) => ((TOP - lat) / 360) * W

const shape = (() => {
  const f = feature(land as any, (land as any).objects.land) as any
  const polys: number[][][][] = (f.features ?? [f]).flatMap((g: any) => (g.geometry.type === 'Polygon' ? [g.geometry.coordinates] : g.geometry.coordinates))
  // Outlines crossing the 180° meridian are unrolled and drawn again on the opposite side, otherwise they leave streaks.
  const line = (r: number[][], off: number) => 'M' + r.map(([a, b]) => `${x(a + off).toFixed(1)},${y(b).toFixed(1)}`).join('L') + 'Z'
  let d = ''
  for (const p of polys)
    for (const ring of p) {
      if (ring.some(([, b]) => b < -60)) continue
      let off = 0
      const r = ring.map(([a, b], i) => {
        if (i) {
          const jump = a - ring[i - 1][0]
          if (jump > 180) off -= 360
          else if (jump < -180) off += 360
        }
        return [a + off, b]
      })
      d += line(r, 0)
      if (r.some(([a]) => a > 180)) d += line(r, -360)
      if (r.some(([a]) => a < -180)) d += line(r, 360)
    }
  return d
})()

/** Map drawn in-house: no external service learns who is listening. */
export default function WorldMap({ places }: { places: Place[] }) {
  const [at, setAt] = useState<Place | null>(null)
  const max = Math.max(1, ...places.map((p) => p.n))
  return (
    <div className="grid gap-2">
      <svg viewBox={`0 0 ${W} ${H}`} className="w-full rounded-ctl bg-sunken" role="img" aria-label={t('Map of listeners')}>
        <path d={shape} fill="var(--c-line)" />
        {[...places]
          .sort((a, b) => b.n - a.n)
          .map((p, i) => (
            <circle key={i} cx={x(p.lon)} cy={y(p.lat)} r={5 + 13 * Math.sqrt(p.n / max)} fill="var(--c-brand)" fillOpacity={0.75} stroke="var(--c-surface)" strokeWidth={2} onMouseEnter={() => setAt(p)} onMouseLeave={() => setAt(null)} />
          ))}
      </svg>
      <p className="min-h-5 text-[13px] text-muted">{at ? `${[at.city, country(at.country)].filter(Boolean).join(', ')}: ${plural(at.n, '{n} listener', '{n} listeners')}` : t('Hover over a dot for details. The position is approximate.')}</p>
    </div>
  )
}
