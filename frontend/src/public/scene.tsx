import { useLayoutEffect, useRef } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { clock } from '@/lib/format'
import type { Piece } from '@/lib/types'
import { cx } from '@/ui'
import { redOn } from './color'

/** The points a picture is laid out on. The server draws with the same ones: backend/internal/video/layout.go. */
export const CANVAS = { wide: { w: 1280, h: 720 }, tall: { w: 720, h: 1280 } }

/** A camera that takes all of a vertical video goes across it, where the cover is: how tall it is, and from where. */
export const BAND = (CANVAS.tall.w * 9) / 16
export const band = (cover?: Piece) => Math.min(Math.max(cover ? cover.y + cover.h / 2 - BAND / 2 : (CANVAS.tall.h - BAND) / 2, 0), CANVAS.tall.h - BAND)

export interface SceneData {
  station: string
  tagline: string
  address: string
  label: string
  title: string
  artist: string
  next: string
  cover: string
  logo: string
  elapsed: number
  length: number
  bars: (count: number) => ReactNode
  lyrics: (size: number) => ReactNode
}

const px = (n: number) => `calc(${n} * var(--u))`
/** Who is on air, in red and blinking, like the light outside a studio. */
export const Sign = ({ text, size }: { text: string; size: number }) => (
  <span className="on-air-sign flex min-w-0 items-center" style={{ fontSize: px(size), gap: '0.45em' }}>
    <i className="size-[0.62em] shrink-0 rounded-full bg-current" />
    <span className="truncate">{text}</span>
  </span>
)

const SIDE = { center: 'items-center text-center', right: 'items-end text-right' } as Record<string, string>

/** A text, or more than one, in a box: the letters get smaller until everything is inside. */
function Fit({ size, least = 14, align, className, children }: { size: number; least?: number; align?: string; className?: string; children: ReactNode }) {
  const el = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const e = el.current
    if (!e) return
    for (let s = size; ; s *= 0.94) {
      e.style.setProperty('--s', px(Math.max(s, least)))
      if (s <= least || (e.scrollHeight <= e.clientHeight + 2 && e.scrollWidth <= e.clientWidth + 1)) break
    }
  })
  return (
    <div ref={el} className={cx('flex size-full flex-col overflow-hidden', SIDE[align ?? ''], className)} style={{ fontSize: 'var(--s)' }}>
      {children}
    </div>
  )
}

export function PieceView({ p, d }: { p: Piece; d: SceneData }) {
  const size = p.size || 22
  const line = (text: string, className?: string) =>
    text && (
      <Fit size={size} align={p.align}>
        <p className={cx('max-w-full leading-[1.12] break-words', className)}>{text}</p>
      </Fit>
    )
  switch (p.id) {
    case 'cover':
      return <img src={d.cover} alt="" draggable={false} className="size-full object-cover" />
    case 'logo':
      return d.logo ? <img src={d.logo} alt="" draggable={false} className={cx('size-full object-contain', p.align === 'center' ? 'object-center' : p.align === 'right' ? 'object-right' : 'object-left')} /> : null
    case 'station':
      return line(d.station, 'font-bold broad')
    case 'tagline':
      return line(d.tagline, 'font-medium opacity-80')
    case 'address':
      return line(d.address, 'font-medium opacity-80')
    case 'next':
      return line(d.next, 'font-medium opacity-80')
    case 'note':
      return line(p.text ?? '', 'font-medium')
    case 'song':
      return (
        <div className="flex size-full flex-col">
          {d.label && (
            <p className={cx('flex shrink-0 font-medium', p.align === 'center' ? 'justify-center' : p.align === 'right' && 'justify-end')}>
              <Sign text={d.label} size={Math.max(size / 3, 20)} />
            </p>
          )}
          <div className="min-h-0 flex-1" style={{ marginTop: px(6) }}>
            <Fit size={size} least={20} align={p.align}>
              <p className="max-w-full broad leading-[1.08] font-bold break-words">{d.title}</p>
              {d.artist && (
                <p className="max-w-full shrink-0 truncate font-medium" style={{ fontSize: px(Math.max(size * 0.45, 20)), lineHeight: 1.5 }}>
                  {d.artist}
                </p>
              )}
            </Fit>
          </div>
        </div>
      )
    case 'progress':
      return d.length > 0 ? (
        <div className="num flex size-full items-center" style={{ fontSize: px(size), gap: px(14) }}>
          {clock(d.elapsed)}
          <span className="flex-1 overflow-hidden bg-current/28" style={{ height: px(6) }}>
            <span className="block h-full bg-current" style={{ width: `${(d.elapsed / d.length) * 100}%` }} />
          </span>
          {clock(d.length)}
        </div>
      ) : null
    case 'bars':
      return d.bars(Math.min(64, Math.max(8, Math.floor(p.w / 20))))
    case 'lyrics':
      return d.lyrics(size)
  }
}

export const spot = (p: Piece): CSSProperties => ({ position: 'absolute', left: px(p.x), top: px(p.y), width: px(p.w), height: px(p.h) })

/** What is written over the cover gets a shade behind it, or on some covers nobody could read it. */
export function overCover(p: Piece, all: Piece[]): CSSProperties | undefined {
  const c = all.find((x) => x.id === 'cover')
  if (!c || ['cover', 'logo', 'bars', 'lyrics'].includes(p.id)) return
  const w = Math.min(p.x + p.w, c.x + c.w) - Math.max(p.x, c.x)
  const h = Math.min(p.y + p.h, c.y + c.h) - Math.max(p.y, c.y)
  if (w > 0 && h > 0 && w * h > p.w * p.h * 0.3) return { color: '#fff', '--air': redOn('#000000'), background: 'rgb(0 0 0 / .6)', boxShadow: `0 0 0 ${px(12)} rgb(0 0 0 / .6)` } as CSSProperties
}

/** The picture as the station arranged it. */
export function Scene({ pieces, d }: { pieces: Piece[]; d: SceneData }) {
  return pieces.map((p) => (
    <div key={p.id} style={{ ...spot(p), ...overCover(p, pieces) }}>
      <PieceView p={p} d={d} />
    </div>
  ))
}
