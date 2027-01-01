import type { CSSProperties, ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { clock, hour, timeRange } from '@/lib/format'
import { cx } from '@/ui'
import { Again, DayPicker, useDays } from '../blocks'
import { inkOn, lch, readable, toLch } from '../color'
import { onAir } from '../data'
import { HeartButton } from '../hearts'
import { Extras, Jumps, Masthead, PlayIcon, PlayerState, Volume, Vote, Watch, titleOf, useElapsed, usePlay } from '../player'
import type { Hero } from '../player'
import './cassette.css'

/** The track on air written on the label of a cassette that turns while you listen. */
export default function Cassette({ h, video }: { h: Hero; video?: ReactNode }) {
  const now = h.np.now
  const [, c, hue] = toLch(h.x.accent)
  const one = h.x.accent
  const style = {
    '--one': one,
    '--on-one': inkOn(one),
    '--two': c < 0.04 ? '#9a9da3' : lch(0.75, 0.17, hue + 28),
    '--three': c < 0.04 ? '#d3d4d2' : lch(0.63, 0.12, hue + 155),
    '--shell': h.x.dark ? lch(0.38, 0.022, 270) : lch(0.33, 0.016, 270),
    '--shade': 'color-mix(in srgb, var(--c-bg) 78%, #000)',
  } as CSSProperties
  const play = usePlay(h.src)
  return (
    <div style={style} className="mx-auto grid max-w-6xl grid-cols-1 gap-8 px-4 pt-5 pb-2 @min-[40rem]:px-8 @min-[40rem]:pt-8">
      <Masthead h={h} title="text-2xl leading-tight font-extrabold" />
      {video}
      <div className={cx('grid grid-cols-1 items-center gap-x-11 gap-y-9', !video && '@min-[56rem]:grid-cols-[minmax(0,1fr)_17rem]')}>
        <div data-on={play.playing} className={cx('tape px-3.5 pt-3.5 @min-[40rem]:px-7 @min-[40rem]:pt-6', !!video && 'hidden')}>
          <div className="tape-label px-4 pt-3 pb-4 @min-[40rem]:px-7 @min-[40rem]:pt-4 @min-[40rem]:pb-5">
            <div aria-live="polite">
              <p className="text-sm font-semibold text-[#565b66]">{onAir(h.np)}</p>
              <p className="hand mt-1 border-b-2 border-[#b9c4de] pb-1.5 text-[clamp(1.6rem,4.6cqw,3.2rem)] leading-[1.08] break-words">
                <span className={cx('line-clamp-3', titleOf(h).length > 44 && 'text-[0.76em]')}>{titleOf(h)}</span>
              </p>
              <p className="hand mt-1.5 line-clamp-2 min-h-[1.2em] text-[clamp(1.15rem,3cqw,2rem)] leading-tight font-medium">{now?.artist}</p>
            </div>
            <Reels h={h} />
          </div>
          <div className="tape-foot mx-[11%] mt-3.5 flex h-9 items-center justify-center gap-[18%] @min-[40rem]:mt-5 @min-[40rem]:h-14">
            <i className="size-3 @min-[40rem]:size-4.5" />
            <i className="size-3 @min-[40rem]:size-4.5" />
          </div>
        </div>
        <div className={cx('grid grid-cols-2 gap-x-3 gap-y-3.5', !video && '@min-[56rem]:grid-cols-1')}>
          <button className="tape-key play col-span-full text-2xl @min-[56rem]:min-h-20" {...play.button}>
            <PlayIcon on={play.on} className="size-7" />
            {play.label}
          </button>
          <Jumps h={h} className="tape-key only-of-type:col-span-full" />
          <Watch h={h} className="tape-key col-span-full" />
          {(h.votes || h.hearts) && now?.song_id && (
            <Vote h={h} song={now} className="col-span-full flex-wrap gap-3" button="tape-key flex-1" />
          )}
          <PlayerState />
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3 pt-1">
        <Volume className="@max-[40rem]:hidden" />
        <Extras h={h} />
      </div>
      <Card h={h} />
    </div>
  )
}

/** The tape moves from one side to the other as the track goes on. */
function Reels({ h }: { h: Hero }) {
  const now = h.np.now
  const at = useElapsed(now, h.skew)
  const k = at === null || !now ? 0.4 : at / now.duration
  const wound = (part: number) => Math.sqrt(26 ** 2 + part * (58 ** 2 - 26 ** 2))
  const reel = (cx: number, r: number, key: number) => (
    <g key={key}>
      <circle cx={cx} cy="60" r={r} fill="#5d4a40" />
      <circle cx={cx} cy="60" r={r - 6} fill="none" stroke="#4b3a32" strokeWidth="2" />
      {r > 42 && <circle cx={cx} cy="60" r={r - 14} fill="none" stroke="#4b3a32" strokeWidth="2" />}
      <g className="reel">
        <circle cx={cx} cy="60" r="25" fill="#fdfdfb" />
        <circle cx={cx} cy="60" r="12" fill="#24262c" />
        {[0, 60, 120, 180, 240, 300].map((a) => (
          <rect key={a} x={cx - 2.5} y="38" width="5" height="9" rx="1" fill="#24262c" transform={`rotate(${a} ${cx} 60)`} />
        ))}
      </g>
    </g>
  )
  return (
    <div className="tape-window num mx-auto mt-4 flex w-[88%] items-center overflow-hidden @min-[40rem]:mt-5 @min-[40rem]:w-[72%]">
      <svg viewBox="0 0 420 120" className="w-full" aria-hidden>
        <rect x="70" y="52" width="280" height="16" fill="#3a3d46" />
        {reel(72, wound(1 - k), 0)}
        {reel(348, wound(k), 1)}
        {at !== null && now && (
          <text x="210" y="68" textAnchor="middle" fontSize="21" fontWeight="600" fill="#ffffff" paintOrder="stroke" stroke="#24262c" strokeWidth="5">
            {clock(at)} / {clock(now.duration)}
          </text>
        )}
      </svg>
    </div>
  )
}

/** The card in the box: what was played on one side, what is on today on the other. */
function Card({ h }: { h: Hero }) {
  const d = useDays(h.short, h.np.station.timezone)
  const past = h.np.history.slice(0, 6)
  if (!past.length && !d.shows.length) return null
  const [l, c, hue] = toLch(h.x.accent)
  const strong = h.x.dark ? lch(Math.max(l, 0.78), Math.min(c, 0.14), hue) : readable(h.x.accent, '#000000', '#fdfdfb')
  const side = (letter: string, title: string, color: string, text: string) => (
    <h2 className="flex items-center gap-3 text-xl font-extrabold">
      <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-md" style={{ background: color, color: text }}>
        {letter}
      </span>
      {title}
    </h2>
  )
  const three = c < 0.04 ? '#6c7076' : lch(0.5, 0.1, hue + 155)
  return (
    <div className={cx('tape-card mt-2 grid grid-cols-1 rounded-xl', !!past.length && !!d.shows.length && '@min-[48rem]:grid-cols-2')}>
      {!!past.length && (
        <section className="min-w-0 px-5 pt-5 pb-6 @min-[40rem]:px-7">
          {side('A', t('recently_played'), three, '#ffffff')}
          <ul className="mt-2">
            {past.map((s, i) => (
              <li key={i} className="hand flex items-baseline gap-3 pt-3 pb-1 text-[1.05rem] leading-snug @min-[40rem]:text-xl">
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-2">{s.title}</span>
                  {s.artist && <span className="line-clamp-1 text-[0.8em] font-medium">{s.artist}</span>}
                </span>
                {s.play && h.again && (
                  <span className="self-center [font-family:var(--f-body)]">
                    <Again short={h.short} id={s.play} song={s} download={h.download} />
                  </span>
                )}
                {h.hearts && s.song_id && (
                  <span className="self-center">
                    <HeartButton short={h.short} song={s} />
                  </span>
                )}
                {s.started_at && <span className="num shrink-0 font-medium">{hour(s.started_at, h.np.station.timezone)}</span>}
              </li>
            ))}
          </ul>
        </section>
      )}
      {!!d.shows.length && (
        <section className={cx('min-w-0 px-5 pt-5 pb-6 @min-[40rem]:px-7', !!past.length && 'border-dashed border-line @max-[48rem]:border-t-2 @min-[48rem]:border-l-2')}>
          {side(past.length ? 'B' : 'A', t('schedule_public_page'), h.x.accent, inkOn(h.x.accent))}
          <DayPicker d={d} className="mt-2" button={(on) => cx('min-h-9 rounded-ctl px-2.5 text-sm font-semibold whitespace-nowrap capitalize', on ? 'bg-ink text-bg' : 'text-muted hover:text-ink')} />
          <ul>
            {d.shows.map((s, i) => (
              <li key={i} style={d.onNow(s) ? { color: strong } : undefined} className="hand flex items-baseline gap-3 pt-3 pb-1 text-[1.05rem] leading-snug @min-[40rem]:text-xl">
                <span className="min-w-0 flex-1">
                  {s.it.title}
                  {d.onNow(s) && <span className="ml-2 text-[0.8em] lowercase">({t('now')})</span>}
                </span>
                <span className="num shrink-0 font-medium">{timeRange(s.a, s.b)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
