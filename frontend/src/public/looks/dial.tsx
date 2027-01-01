import { useEffect, useRef } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { hourTick, shortRange, timeRange } from '@/lib/format'
import { Art, cx } from '@/ui'
import { DayPicker, useDays } from '../blocks'
import { lch, toLch } from '../color'
import { onAir } from '../data'
import { Alarm } from '../alarm'
import { Jumps, Masthead, Next, PlayIcon, PlayerState, Progress, Quality, SendTo, Sleep, Volume, Vote, Watch, artOf, qualities, titleOf, usePlay, WithOthers } from '../player'
import { GoBack } from '../past'
import type { Hero } from '../player'
import { inside } from '../themes'
import './dial.css'

/** The day of the station on the scale of an old receiver: the needle is the time. */
export default function Dial({ h, video }: { h: Hero; video?: ReactNode }) {
  const now = h.np.now
  const [, chroma, hue] = toLch(h.x.accent)
  const warm = chroma < 0.04 ? 75 : hue
  const far = Math.min(Math.abs(warm - 29), 360 - Math.abs(warm - 29))
  const glass = {
    ...inside(lch(0.165, 0.022, warm), lch(0.84, 0.13, warm)),
    '--glow': lch(0.38, 0.085, warm),
    '--needle': far < 38 ? lch(0.9, 0.17, 100) : '#ff3b22',
    '--rim': h.x.dark ? '#3d4243' : '#a3a8a5',
    '--rim-edge': h.x.dark ? '#0b0d0e' : '#6f7573',
  } as CSSProperties
  const play = usePlay(h.src)
  const list = qualities(h.np)
  const keys = list.length < 5 && list.every((q) => q.name.length < 18)
  return (
    <div style={{ '--needle': (glass as any)['--needle'] } as CSSProperties} className="mx-auto grid max-w-6xl grid-cols-1 gap-7 px-4 pt-6 pb-4 @min-[40rem]:px-8 @min-[40rem]:pt-9">
      <Masthead h={h} title="wide text-3xl leading-none font-semibold" />
      <div style={glass} className="dial-glass grid grid-cols-1 gap-7 px-5 pt-6 pb-4 text-ink @min-[48rem]:px-9 @min-[48rem]:pt-8">
        {video}
        <div className={cx('grid grid-cols-[5.5rem_minmax(0,1fr)] items-center gap-x-4 gap-y-4 @min-[48rem]:grid-cols-[8.5rem_minmax(0,1fr)] @min-[48rem]:gap-x-7', !!video && 'hidden')}>
          <Art src={artOf(h)} className="aspect-square w-full rounded opacity-95" />
          <div className="min-w-0" aria-live="polite">
            <p className="text-brand-ink">{onAir(h.np)}</p>
            <p className="wide dial-lit mt-1 text-[clamp(1.75rem,5cqw,3.6rem)] leading-[1.02] text-balance break-words">{titleOf(h)}</p>
            {now?.artist && <p className="mt-1.5 text-lg @min-[48rem]:text-2xl">{now.artist}</p>}
          </div>
          <div className="col-span-2 grid gap-2 text-brand-ink @min-[48rem]:col-start-2">
            {now && <Progress song={now} skew={h.skew} />}
            <Next h={h} className="text-sm" />
          </div>
        </div>
        <Scale h={h} />
      </div>
      <div className="grid grid-cols-1 items-center justify-items-center gap-x-12 gap-y-9 pt-5 @min-[48rem]:grid-cols-[auto_1fr] @min-[48rem]:justify-items-start">
        <button data-on={play.on} className="dial-knob relative grid size-38 place-items-center rounded-full disabled:opacity-60 @min-[48rem]:size-44" {...play.button}>
          <PlayIcon on={play.on} className="size-14" />
        </button>
        <div className="grid min-w-0 gap-6">
          <div className="flex flex-wrap items-center gap-x-8 gap-y-5 @max-[48rem]:justify-center">
            {(h.votes || h.hearts) && now?.song_id && <Vote h={h} song={now} button="dial-key" className="flex-wrap" />}
            {!!h.jumps.length && (
              <div className="dial-keys justify-center">
                <Jumps h={h} className="dial-key" />
              </div>
            )}
            <Watch h={h} className="dial-key" />
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-x-8 gap-y-5 text-sm @max-[48rem]:justify-center">
            {h.many && keys ? (
              <div className="dial-keys justify-center" role="group" aria-label={t('quality')}>
                {list.map((q) => (
                  <button key={q.id} aria-pressed={q.id === h.src?.id} className="dial-key text-base" onClick={() => h.pick(q.id)}>
                    {q.name}
                  </button>
                ))}
              </div>
            ) : (
              <Quality h={h} select="ctl w-auto max-w-56 min-h-10" />
            )}
            <Volume className="@max-[48rem]:hidden" />
            <SendTo />
            <Sleep select="ctl w-auto min-h-10" />
            <Alarm short={h.short} name={h.name} />
            <WithOthers h={h} />
            <GoBack h={h} />
            <PlayerState />
          </div>
        </div>
      </div>
    </div>
  )
}

function Scale({ h }: { h: Hero }) {
  const d = useDays(h.short, h.np.station.timezone)
  const box = useRef<HTMLDivElement>(null)
  const from = Math.max(0, Math.min(6, Math.floor(d.hour), ...d.shows.map((s) => Math.floor(s.a))))
  const span = 24 - from
  const x = (v: number) => `${((v - from) / span) * 100}%`
  const lanes = Math.max(1, ...d.shows.map((s) => s.lane + 1))
  const day = d.days.find((v) => v.on)?.id
  useEffect(() => {
    const e = box.current
    if (e) e.scrollLeft = (((d.today || !d.shows.length ? d.hour : (d.shows[0]?.a ?? from) + 3) - from) / span) * e.scrollWidth - e.clientWidth / 2
  }, [day, d.today, span]) // eslint-disable-line
  return (
    <div className="grid min-w-0 grid-cols-1 gap-3">
      <DayPicker d={d} className="justify-self-end" button={(on) => cx('min-h-9 px-2.5 text-sm font-semibold whitespace-nowrap capitalize underline-offset-4', on ? 'underline decoration-2' : 'text-muted hover:text-ink')} />
      <div ref={box} tabIndex={0} role="region" aria-label={t('schedule_public_page')} className="-mx-4 overflow-x-auto overflow-y-hidden [scrollbar-width:none]">
        <div className="w-full min-w-[62rem] px-4">
        <div className="relative" style={{ height: lanes * 64 + 78, '--ticks': span * 4 } as CSSProperties}>
          {d.shows.map((s, i) => {
            const on = d.onNow(s)
            return (
              <div key={i} title={`${s.it.title}, ${timeRange(s.a, s.b)}`} className={cx('absolute overflow-hidden border-l-2 border-brand pl-2 leading-tight', on && 'bg-linear-to-r from-brand/30 to-transparent')} style={{ left: x(s.a), width: `calc(${((s.b - s.a) / span) * 100}% - 6px)`, top: s.lane * 64, height: 58 }}>
                <p className={cx('wide line-clamp-2 text-[1.05rem] leading-[1.05] font-semibold', on && 'dial-lit')}>{s.it.title}</p>
                <p className="num narrow mt-0.5 text-[0.82rem] whitespace-nowrap text-brand-ink">{shortRange(s.a, s.b)}</p>
              </div>
            )
          })}
          <div className="absolute inset-x-0 bottom-11 h-3.5 opacity-80">
            <div className="dial-ticks size-full" />
          </div>
          {Array.from({ length: span + 1 }, (_, i) => from + i).map((v) => (
            <div key={v} className="absolute bottom-2" style={{ left: x(v) }}>
              <div className="absolute bottom-9 h-6 w-[2.5px] bg-ink" />
              {v % 2 === 0 && <p className={cx('wide num text-xl leading-none font-semibold whitespace-nowrap', '-translate-x-1/2')}>{hourTick(v)}</p>}
            </div>
          ))}
          {(d.today || !d.shows.length) && <div className="dial-needle absolute bottom-0" style={{ left: x(d.hour), height: 76 }} />}
        </div>
        </div>
      </div>
    </div>
  )
}
