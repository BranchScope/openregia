import type { CSSProperties, ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { here } from '@/lib/api'
import { shortRange, timeOfDay } from '@/lib/format'
import { cx } from '@/ui'
import { DayPicker, useDays } from '../blocks'
import { inkOn, lch, readable, toLch } from '../color'
import { onAir } from '../data'
import { Fit } from '../fit'
import { Extras, Jumps, Masthead, PlayIcon, PlayerState, Progress, Volume, Vote, Watch, titleOf, usePlay } from '../player'
import type { Hero } from '../player'
import { FONTS, partner } from '../themes'
import './poster.css'

/** The title of the track as big as the page, on two inks. */
export default function Poster({ h, video }: { h: Hero; video?: ReactNode }) {
  const now = h.np.now
  const night = h.x.dark
  const [l, c, hue] = toLch(h.x.accent)
  const two = partner(h.x.accent)
  // The first ink stays light enough on paper, and dark enough at night, for the title to be read across it.
  const first = night ? lch(Math.min(l, 0.55), c, hue) : lch(Math.max(l, 0.74), c, hue)
  const second = night ? lch(0.55, 0.16, two) : lch(0.44, 0.2, two)
  const band = night ? lch(0.34, 0.13, two) : second
  const soft = readable(lch(0.86, Math.min(c, 0.12), hue), '#ffffff', band)
  const ink = { '--second': second, color: night ? '#ffffff' : second } as CSSProperties
  const blend = night ? 'screen' : 'multiply'
  const play = usePlay(h.src)
  const f = FONTS[h.x.font]
  return (
    <div>
      <div className="poster relative overflow-hidden" style={ink}>
        <div aria-hidden className="absolute top-20 -right-14 size-72 rounded-full bg-cover bg-center @min-[48rem]:top-26 @min-[48rem]:right-[5cqw] @min-[48rem]:size-[min(37cqw,30rem)]" style={{ backgroundColor: first, mixBlendMode: blend }}>
          {h.b.background && <div className="size-full rounded-full bg-cover bg-center opacity-80 grayscale" style={{ backgroundImage: `url(${here(h.b.background)})`, mixBlendMode: night ? 'soft-light' : 'multiply' }} />}
        </div>
        <div aria-hidden className="poster-dots absolute top-54 -right-10 size-56 rounded-full @min-[48rem]:top-[22rem] @min-[48rem]:right-6 @min-[48rem]:size-[min(33cqw,26rem)]" style={{ mixBlendMode: blend }} />
        <div className="relative mx-auto grid max-w-[80rem] grid-cols-1 px-5 pt-6 pb-9 @min-[48rem]:px-12 @min-[48rem]:pt-8 @min-[48rem]:pb-11" style={{ mixBlendMode: night ? undefined : 'multiply' }}>
          <Masthead h={h} title="wide text-2xl leading-none font-extrabold" />
          <div className={cx('mt-9 grid grid-cols-1 gap-4 @min-[48rem]:mt-11', !!video && 'hidden')} aria-live="polite">
            <p className="flex items-center gap-2 font-bold">
              {h.np.online && <span className="size-2.5 animate-pulse rounded-full bg-current motion-reduce:animate-none" aria-hidden />}
              {onAir(h.np)}
            </p>
            <Fit text={titleOf(h)} stretch={f.stretch} high={(w) => Math.min(w * 0.78, 380)} className="[font-family:var(--f-head)] font-black" />
            {now?.artist && <p className="wide mt-1.5 text-[clamp(1.7rem,4cqw,2.9rem)] leading-none text-balance break-words">{now.artist}</p>}
          </div>
        </div>
        <div className="relative mx-auto grid max-w-[80rem] grid-cols-1 gap-5 px-5 pb-9 @min-[48rem]:px-12">
          {video}
          {now && !video && (
            <div className="max-w-xl">
              <Progress song={now} skew={h.skew} />
            </div>
          )}
          <div className="flex flex-wrap items-center gap-x-6 gap-y-4 font-bold">
            <button className="wide flex min-h-16 items-center justify-center gap-4 rounded-full px-7 text-[1.35rem] leading-none whitespace-nowrap transition @max-[48rem]:[font-variation-settings:'wdth'_88] @min-[48rem]:text-2xl hover:brightness-110 disabled:opacity-45 @max-[48rem]:w-full" style={{ background: night ? '#ffffff' : second, color: night ? band : inkOn(second) }} {...play.button}>
              <PlayIcon on={play.on} className="size-7" />
              {play.label}
            </button>
            <Jumps h={h} className="min-h-8 content-center underline decoration-2 underline-offset-[0.375rem]" />
            {(h.votes || h.hearts) && now?.song_id && <Vote h={h} song={now} button="grid size-11 place-items-center rounded-full border-2 border-current aria-pressed:bg-ink aria-pressed:text-bg" />}
            <Watch h={h} />
            <Volume className="@max-[48rem]:hidden" />
            <PlayerState />
          </div>
          <Extras h={h} className="font-medium" />
        </div>
      </div>
      <Today h={h} style={{ background: band, color: '#ffffff', '--mark': first, '--on-mark': inkOn(first), '--soft': soft } as CSSProperties} />
    </div>
  )
}

/** The time never ends up alone on a line: the last word goes with it. */
function Show({ title, on, time }: { title: string; on: boolean; time: string }) {
  const cut = title.trim().lastIndexOf(' ') + 1
  const mark = on ? 'rounded-lg bg-(--mark) box-decoration-clone px-2.5 text-(--on-mark)' : ''
  return (
    <>
      {cut > 0 && <span className={mark}>{title.slice(0, cut)}</span>}
      <span className="@min-[30rem]:whitespace-nowrap">
        <span className={cx(mark, on && cut > 0 && '-ml-4 rounded-l-none')}>{title.slice(cut)}</span>
        <span className="num mr-5 ml-2 inline-block align-middle text-[max(0.95rem,0.3em)] font-medium text-(--soft) [font-family:var(--f-body)] [font-variation-settings:normal]">{time}</span>
      </span>
    </>
  )
}

function Today({ h, style }: { h: Hero; style: CSSProperties }) {
  const d = useDays(h.short, h.np.station.timezone)
  if (!d.shows.length) return null
  return (
    <div style={style} className="px-5 py-9 text-center @min-[48rem]:px-12 @min-[48rem]:py-13">
      <h2 className="wide mb-5 text-2xl text-(--soft)">{d.today ? t('today_on_air') : t('schedule_public_page')}</h2>
      <p className="mx-auto max-w-[72rem] text-[clamp(2.1rem,5.2cqw,3.9rem)] leading-[1.08] font-black [font-family:var(--f-head)]" style={{ fontVariationSettings: h.x.font === 'anybody' || h.x.font === 'archivo' ? "'wdth' 66" : undefined }}>
        {d.shows.map((s, i) => (
          <span key={i}>
            <Show title={s.it.title} on={d.onNow(s)} time={d.onNow(s) ? t('until_time', { time: timeOfDay(s.b) }) : shortRange(s.a, s.b)} />{' '}
          </span>
        ))}
      </p>
      <DayPicker d={d} className="mx-auto mt-6 w-fit" button={(on) => cx('min-h-10 px-3 font-semibold whitespace-nowrap capitalize underline-offset-4', on ? 'underline decoration-2' : 'text-(--soft) hover:text-white')} />
    </div>
  )
}
