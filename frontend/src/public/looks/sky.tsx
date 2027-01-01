import type { CSSProperties, ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { here } from '@/lib/api'
import { shortRange, timeOfDay, timeRange } from '@/lib/format'
import { cx } from '@/ui'
import { useDays } from '../blocks'
import { inkOn, mix } from '../color'
import { onAir } from '../data'
import { Extras, Masthead, PlayIcon, PlayerState, Progress, Volume, Vote, Watch, titleOf, usePlay } from '../player'
import type { Hero } from '../player'
import './sky.css'

/** The sky through the day: five colors from the top down, then the sun. */
const HOURS: [number, string[]][] = [
  [0, ['#070b26', '#111842', '#22265a', '#33316a', '#43407a', '#f1f3ff']],
  [4.5, ['#0a1030', '#1a2355', '#353572', '#5c4a86', '#8a6594', '#f1f3ff']],
  [6.3, ['#22336f', '#54579a', '#a0709f', '#e59a8c', '#ffd3a0', '#fff0c9']],
  [8.5, ['#1f5796', '#3473b0', '#6ea6d2', '#b5d3e4', '#f3e7cf', '#fff3cf']],
  [13, ['#17559a', '#2a72b4', '#5a9fd4', '#9ccbe8', '#dceff3', '#fff6d6']],
  [16.5, ['#1f4f8f', '#4470a8', '#8a92bc', '#e0ab94', '#ffd59a', '#ffedbd']],
  [18.6, ['#1f2a63', '#4a3f86', '#a8558a', '#f0855f', '#ffc67d', '#ffe9b8']],
  [20.5, ['#121a48', '#2f2d6c', '#6a3f7c', '#b0607a', '#d98f7c', '#f4e9ee']],
  [22, ['#0a0f30', '#181e4e', '#2f2e68', '#483b74', '#5f4a80', '#f1f3ff']],
  [24, ['#070b26', '#111842', '#22265a', '#33316a', '#43407a', '#f1f3ff']],
]
function skyAt(hour: number) {
  const i = Math.max(1, HOURS.findIndex(([h]) => h >= hour))
  const [[a, from], [b, to]] = [HOURS[i - 1], HOURS[i]]
  return from.map((c, k) => mix(c, to[k], (hour - a) / (b - a)))
}
const [RISE, SET] = [6, 20]

/** The shows of the day along the path of the sun. */
export default function Sky({ h, video }: { h: Hero; video?: ReactNode }) {
  const now = h.np.now
  const d = useDays(h.short, h.np.station.timezone)
  const day = d.hour >= RISE && d.hour < SET
  const c = skyAt(d.hour)
  const night = Math.max(0, Math.min(1, d.hour < 12 ? (6.6 - d.hour) / 1.6 : (d.hour - 18.2) / 2.3))
  const hills = [mix(mix(c[3], '#1a1030', 0.62), h.x.accent, 0.14), mix(mix(c[2], '#120a26', 0.8), h.x.accent, 0.1)]
  const style = { ...Object.fromEntries(c.slice(0, 5).map((x, i) => ['--s' + i, x])), '--sun': c[5], '--sun-ink': mix(h.x.accent, '#2b1030', 0.35) } as CSSProperties
  // Where an hour is along the arc: from 0 on the left to 1 on the right.
  const along = (v: number) => (day ? (v - RISE) / (SET - RISE) : ((v - SET + 24) % 24) / (24 - SET + RISE))
  const at = (k: number) => {
    const a = Math.PI * (1 - k)
    return [50 + 37 * Math.cos(a), 84 - 58 * Math.sin(a)]
  }
  const sun = along(d.hour)
  const [sx, sy] = at(sun)
  const play = usePlay(h.src)
  const show = d.todays.find((s) => d.hour >= s.a && d.hour < s.b)
  let last = -1
  const stops = d.todays
    .filter((s) => s !== show && (day ? s.b > RISE && s.a < SET : d.hour >= SET ? s.b > SET : s.a < RISE))
    .map((s) => ({ s, k: along(Math.max(day ? RISE : 0, Math.min(day ? SET : 23.99, (s.a + s.b) / 2))) }))
    .filter(({ k }) => k >= 0 && k <= 1)
    .sort((a, b) => a.k - b.k)
    .map((x) => {
      const room = Math.abs(x.k - sun) > 0.17 && x.k - last > 0.16
      if (room) last = x.k
      return { ...x, room }
    })
  return (
    <div className="sky" style={style}>
      <div aria-hidden className="absolute inset-0 -z-10" style={{ opacity: night }}>
        {Array.from({ length: 64 }, (_, i) => {
          const [x, y] = [((i * 137) % 100) + (i % 7) / 9, ((i * 53) % 240) / 4.4]
          return x > 16 && x < 84 && y > 10 && y < 36 ? null : <i key={i} className="sky-star" style={{ left: `${x}%`, top: `${y}%`, opacity: 0.25 + (i % 5) * 0.15 }} />
        })}
      </div>
      <div className="mx-auto max-w-6xl px-5 pt-5 @min-[40rem]:px-8 @min-[40rem]:pt-8">
        <Masthead h={h} title="wide text-3xl leading-none" />
      </div>
      {video && <div className="mx-auto max-w-4xl px-5 pt-8 pb-60 @min-[40rem]:px-8">{video}</div>}
      <div className={cx('mx-auto max-w-5xl px-5 pt-10 text-center @min-[48rem]:pt-14', !!video && 'hidden')} aria-live="polite">
        <p className="font-semibold">{onAir(h.np)}</p>
        <p className="wide mt-1 text-[clamp(2.4rem,7cqw,5.2rem)] leading-[1.05] text-balance break-words">{titleOf(h)}</p>
        {now?.artist && <p className="mt-2 text-xl font-semibold @min-[48rem]:text-2xl">{now.artist}</p>}
        {now && (
          <div className="mx-auto mt-4 max-w-72">
            <Progress song={now} skew={h.skew} />
          </div>
        )}
      </div>
      <div className={cx('relative mx-auto h-[25rem] max-w-7xl @min-[48rem]:h-[30rem]', !!video && 'hidden')}>
        <svg aria-hidden viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute inset-0 size-full">
          <path d={'M' + Array.from({ length: 61 }, (_, i) => at(i / 60).map((v) => v.toFixed(2)).join(' ')).join('L')} fill="none" stroke="#fff" strokeOpacity=".55" strokeWidth="1.5" strokeDasharray="2 7" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
        </svg>
        {stops.map(({ s, k, room }, i) => {
          const [x, y] = at(k)
          return (
            <div key={i} className="absolute" style={{ left: `${x}%`, top: `${y}%` }} title={`${s.it.title}, ${timeRange(s.a, s.b)}`}>
              <span className="absolute size-2.5 -translate-1/2 rounded-full bg-white" />
              {room && (
                <p className={cx('absolute w-40 -translate-x-1/2 text-center text-sm leading-tight @max-[48rem]:hidden', k > 0.2 && k < 0.8 ? 'top-4' : 'bottom-4')}>
                  <strong className="line-clamp-2 text-base leading-tight font-bold">{s.it.title}</strong>
                  <span className="num">{shortRange(s.a, s.b)}</span>
                </p>
              )}
            </div>
          )
        })}
        <button data-on={play.on} data-moon={!day} className="sky-sun size-31 disabled:opacity-70 @min-[48rem]:size-38" style={{ left: `${sx}%`, top: `${sy}%` }} {...play.button}>
          <PlayIcon on={play.on} className="size-13 @min-[48rem]:size-16" />
        </button>
        {show && (
          <p className="absolute mt-[4.6rem] w-44 -translate-x-1/2 text-center leading-tight @min-[48rem]:mt-[5.6rem]" style={{ left: `clamp(6rem, ${sx}%, 100% - 6rem)`, top: `${sy}%` }}>
            <strong className="line-clamp-2 text-lg leading-tight font-bold">{show.it.title}</strong>
            {t('until_time', { time: timeOfDay(show.b) })}
          </p>
        )}
      </div>
      <div className="absolute inset-x-0 bottom-0 -z-10 h-96 @min-[48rem]:h-72">
        {/* The mast stands away from the sun, or it would cross the name of the show. */}
        <Hills box="1280 288" className="@max-[48rem]:hidden" far="M0 128C160 68 300 88 430 128S700 198 860 128s300-60 420-10v170H0z" near="M0 190c200-60 360-20 560 10s480 20 720-30v118H0z" mast={sun < 0.3 ? [976, 90] : [296, 126]} colors={hills} on={h.np.online} />
        <Hills box="400 300" className="@min-[48rem]:hidden" far="M0 110C60 60 130 78 200 104S330 120 400 62v238H0z" near="M0 206c90-44 170-10 250 2s100 0 150-24v116H0z" mast={sun < 0.52 ? [300, 114] : [96, 80]} colors={hills} on={h.np.online} />
        {h.b.background && <div className="sky-photo absolute inset-0 bg-cover bg-center opacity-60" style={{ backgroundImage: `url(${here(h.b.background)})` }} />}
      </div>
      <div className="grid justify-items-center gap-4 px-4 pb-8 text-center">
        <div className="flex flex-wrap items-center justify-center gap-3">
          {h.jumps.map((j, i) => (
            <a key={j.id} href={'#' + j.id} className="sky-pill" style={i ? undefined : { background: h.x.accent, borderColor: h.x.accent, color: inkOn(h.x.accent) }}>
              {j.label}
            </a>
          ))}
          <Watch h={h} className="sky-pill" />
          {(h.votes || h.hearts) && now?.song_id && <Vote h={h} song={now} button="grid size-12 place-items-center rounded-full border-[1.5px] border-white/65 transition hover:bg-white hover:text-[#2c1745] aria-pressed:bg-white aria-pressed:text-[#2c1745]" />}
        </div>
        <PlayerState />
        <div className="flex max-w-full flex-wrap items-center justify-center gap-x-6 gap-y-2">
          <Volume className="@max-[48rem]:hidden" />
          <Extras h={h} className="justify-center" select="min-h-9 max-w-full rounded-ctl border border-white/60 bg-black/25 pl-2 font-semibold text-white [&>option]:text-black" />
        </div>
      </div>
    </div>
  )
}

/** Two hills, and the mast of the station with its light. */
const Hills = ({ box, className, far, near, mast: [x, y], colors, on }: { box: string; className: string; far: string; near: string; mast: [number, number]; colors: string[]; on: boolean }) => (
  <svg aria-hidden className={cx('absolute inset-0 size-full overflow-visible', className)} viewBox={'0 0 ' + box} preserveAspectRatio="xMidYMax slice">
    <path d={far} fill={colors[0]} />
    <path d={`M${x} ${y}v-114M${x - 14} ${y}l14-84 14 84M${x - 7} ${y - 42}h14`} stroke={colors[1]} strokeWidth="5" fill="none" />
    <circle cx={x} cy={y - 116} r="6" fill={on ? '#ff5a4a' : '#8a8596'} />
    <path d={near} fill={colors[1]} />
  </svg>
)
