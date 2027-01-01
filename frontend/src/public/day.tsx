import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Search } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { date, hour, timeOfDay } from '@/lib/format'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import type { Song } from '@/lib/types'
import { when } from '@/lib/when'
import { Art, Input, cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { Again } from './blocks'
import { useExtras, usePub } from './data'
import { HeartButton } from './hearts'
import { Missing } from './page'
import { Bar } from './player'
import { dress, useFont } from './themes'

interface Day {
  date: string
  today: string
  first: string
  rows: Song[]
}
const noon = (day: string) => new Date(day + 'T12:00:00Z')
const longDay = (day: string) => date(noon(day), { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' })
const moved = (day: string, n: number) => new Date(noon(day).getTime() + n * 864e5).toISOString().slice(0, 10)
/** The day and the minutes from midnight of a moment, at the station. */
const local = (x: string | number, tz: string) => {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(x)).map((y) => [y.type, y.value]))
  return { day: `${p.year}-${p.month}-${p.day}`, at: Number(p.hour) * 60 + Number(p.minute) }
}

/** "What song was that?": everything that went on air, day by day. One can write "yesterday around three". */
export function PublicDay() {
  const station = useParams().station!
  const pub = usePub(station)
  const [r] = useRadio()
  const [sp, setSp] = useSearchParams()
  const [text, setText] = useState('')
  const [or, setOr] = useState<{ day: string; at: number }>()
  const [title, setTitle] = useState('') // what was taken for a moment, and may have been a title
  const day = sp.get('day') ?? ''
  const find = sp.get('find') ?? ''
  const at = sp.has('at') ? Number(sp.get('at')) : undefined
  const q = useQuery({ queryKey: ['pub', station, 'day', day, find], placeholderData: keepPreviousData, queryFn: () => api.get<Day>(`/public/${station}/day${qs(find ? { find } : { date: day })}`), refetchInterval: day || find ? false : 60_000 })
  const st = pub.data?.nowplaying.station
  const tz = st?.timezone ?? 'UTC'
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  useEffect(() => void (st && (document.title = `${t('what_song_was_that')} – ${st.name}`)), [st?.name]) // eslint-disable-line
  const latest = !find && at === undefined && q.data?.date === q.data?.today // today begins from what has just been played
  const rows = useMemo(() => {
    const l = (q.data?.rows ?? []).map((s) => ({ s, ...local(s.started_at!, tz) }))
    return latest ? l.reverse() : l
  }, [q.data, tz, latest])
  // The one that was playing at that moment, and those around it.
  const hit = at === undefined || find || !rows.length ? -1 : Math.max(0, rows.findLastIndex((x) => x.at <= at))
  const target = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (hit >= 0 && !q.isPlaceholderData) target.current?.scrollIntoView({ block: 'center' })
  }, [hit, q.data?.date, q.isPlaceholderData])
  if ((q.error && !q.data) || (pub.error && !pub.data) || (pub.data && !pub.data.days)) return <Missing why={q.error ?? pub.error} />
  if (!pub.data || !st || !q.data) return <div className="min-h-dvh" aria-busy />
  const d = q.data
  const go = (x: { day?: string; at?: number; find?: string }) => {
    setSp(Object.fromEntries(Object.entries(x).flatMap(([k, v]) => (v === undefined || v === '' ? [] : [[k, String(v)]]))))
  }
  const search = () => {
    const w = when(text, local(Date.now(), tz))
    setOr(w?.or)
    setTitle(w ? text.trim() : '')
    if (w) go({ day: w.day, at: w.at })
    else if (text.trim()) go({ find: text.trim() })
    else go({})
  }
  const shown = d.date ?? ''
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-3xl gap-5 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          <h1 className="wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold">{t('what_song_was_that')}</h1>
          <form
            role="search"
            className="flex gap-2 text-ink"
            onSubmit={(e) => {
              e.preventDefault()
              search()
            }}
          >
            <Input type="search" className="min-h-12 flex-1 text-base" aria-label={t('when_did_you_hear_it')} placeholder={t('when_did_you_hear_it_example')} value={text} onChange={(e) => setText(e.target.value)} />
            <button className="grid min-h-12 w-14 shrink-0 place-items-center rounded-ctl bg-surface" aria-label={t('search')}>
              <Search className="size-5" />
            </button>
          </form>
        </div>
      </header>
      <main className="mx-auto grid max-w-3xl gap-5 px-5 py-8 sm:px-8">
        {find ? (
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <h2 className="wide text-xl font-extrabold">{t('results_for_text', { text: find })}</h2>
            <button className="min-h-9 text-sm font-semibold underline underline-offset-4" onClick={() => (setText(''), go({}))}>
              {t('back_to_today')}
            </button>
          </div>
        ) : (
          <nav aria-label={t('choose_the_day')} className="flex flex-wrap items-center gap-2">
            <button className="grid size-10 place-items-center rounded-full hover:bg-sunken disabled:opacity-30" aria-label={t('the_day_before')} disabled={shown <= d.first} onClick={() => go({ day: moved(shown, -1) })}>
              <ChevronLeft className="size-5" />
            </button>
            <h2 className="wide order-first min-w-0 basis-full text-xl font-extrabold text-balance first-letter:uppercase sm:order-none sm:flex-1 sm:basis-0 sm:text-center">{longDay(shown)}</h2>
            <button className="grid size-10 place-items-center rounded-full hover:bg-sunken disabled:opacity-30" aria-label={t('the_day_after')} disabled={shown >= d.today} onClick={() => go({ day: moved(shown, 1) })}>
              <ChevronRight className="size-5" />
            </button>
            <Input type="date" className="order-1 w-auto" aria-label={t('choose_the_day')} min={d.first} max={d.today} value={shown} onChange={(e) => e.target.value && go({ day: e.target.value })} />
          </nav>
        )}
        {(hit >= 0 || (title && !find)) && (
          <p className="flex flex-wrap items-baseline gap-x-4 gap-y-1 text-sm text-muted">
            {hit >= 0 && t('around_time', { time: timeOfDay(at! / 60) })}
            {hit >= 0 && or && (
              <button className="font-semibold text-ink underline underline-offset-4" onClick={() => (setOr({ day: shown, at: at! }), go(or))}>
                {t('i_meant_time', { time: timeOfDay(or.at / 60) })}
              </button>
            )}
            {title && (
              <button className="font-semibold text-ink underline underline-offset-4" onClick={() => (setTitle(''), go({ find: title }))}>
                {t('look_for_it_in_the_titles')}
              </button>
            )}
          </p>
        )}
        {!rows.length ? (
          <p className="text-muted">{find ? t('no_songs_found') : t('nothing_went_on_air_that_day')}</p>
        ) : (
          <ol className={cx('grid', q.isPlaceholderData && 'opacity-50')}>
            {rows.map(({ s, day }, i) => (
              <li key={s.started_at! + i} ref={i === hit ? target : undefined} aria-current={i === hit || undefined} className={cx('flex items-center gap-3 border-t border-line py-2.5', i === hit && '-mx-3 rounded-ctl border-transparent bg-brand-soft px-3', hit >= 0 && Math.abs(i - hit) > 3 && 'opacity-60')}>
                <span className="num w-17 shrink-0 text-sm whitespace-nowrap text-muted">
                  {find && <span className="block">{date(noon(day), { day: 'numeric', month: 'short', timeZone: 'UTC' })}</span>}
                  {hour(s.started_at!, tz)}
                </span>
                <Art src={s.art} className="size-11 rounded-ctl" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-semibold">{s.title}</span>
                  <span className="block truncate text-sm text-muted">{s.artist}</span>
                </span>
                {s.play && <Again short={station} id={s.play} song={s} download={pub.data!.on_demand_download} />}
                {pub.data!.hearts && s.song_id && <HeartButton short={station} song={s} />}
              </li>
            ))}
          </ol>
        )}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}
