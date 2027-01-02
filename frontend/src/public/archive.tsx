import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, Search } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { api, here, qs } from '@/lib/api'
import { clock, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import { cx } from '@/ui'
import { pastDay } from '@/ui/past-day'
import { Preferences } from '@/ui/preferences'
import { FileButton } from './blocks'
import { say, useExtras, usePub } from './data'
import { Missing } from './page'
import { Bar } from './player'
import { dress, useFont } from './themes'

interface Piece {
  id: number
  title: string
  day: string
  length: number
  left_out: number
  people: { name: string; page: number }[]
  art: string
  audio: string
  story?: string
  pictures?: { id: string; caption: string }[]
}
interface Found {
  pieces: number[]
  total: number
  hits: { id: number; from: number; text: string[]; before: string[]; after: string[] }[]
}
const field = 'min-h-11 w-full rounded-ctl border border-line bg-surface px-3 font-normal text-ink'
const button = 'inline-flex min-h-11 items-center gap-2 justify-self-start rounded-ctl bg-brand px-5 font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'

function Frame({ short, title, head, children, to }: { short: string; title: string; head: ReactNode; children: ReactNode; to?: string }) {
  const pub = usePub(short)
  const [r] = useRadio()
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  const name = pub.data?.nowplaying.station.name ?? ''
  useEffect(() => void (name && (document.title = `${title} – ${name}`)), [title, name])
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl grid-cols-[minmax(0,1fr)] gap-4 px-5 py-8 sm:px-8">
          <Link to={to ? `/${short}/${to}` : `/${short}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {to ? t('the_archive_of_station', { station: name }) : name}
          </Link>
          <h1 className="wide text-[clamp(1.8rem,5vw,3rem)] leading-tight font-extrabold break-words">{title}</h1>
          {head}
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl grid-cols-[minmax(0,1fr)] gap-10 px-5 py-8 sm:px-8">
        {children}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

/** Plays a piece in the bar at the bottom, as the episodes do. */
function usePlay() {
  const [r, p] = useRadio()
  return (x: Piece, name: string) => {
    const url = here(x.audio)
    const play = (from?: number) => p.playFile({ url, title: x.title, artist: name, art: x.art ? here(x.art) : '' }, from)
    return { on: r.file?.url === url && r.state === 'on', play }
  }
}

/** The past of a station, year by year: only what it has chosen. */
export function PublicArchive() {
  const short = useParams().station!
  const pub = usePub(short)
  const [text, setText] = useState('')
  const [find, setFind] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setFind(text.trim()), 350)
    return () => clearTimeout(timer)
  }, [text])
  const q = useQuery({ queryKey: ['pub', short, 'archive'], retry: 1, staleTime: 60_000, queryFn: () => api.get<{ intro: string; music: boolean; rows: Piece[] }>(`/public/${short}/archive`) })
  const f = useQuery({ queryKey: ['pub', short, 'archive', 'find', find], enabled: find.length > 1, placeholderData: keepPreviousData, staleTime: 60_000, queryFn: () => api.get<Found>(`/public/${short}/archive/search${qs({ q: find })}`) })
  if ((q.error && !q.data) || (pub.error && !pub.data)) return <Missing why={q.error ?? pub.error} />
  if (!q.data || !pub.data) return <div className="min-h-dvh" aria-busy />
  const name = pub.data.nowplaying.station.name
  const searching = find.length > 1
  const rows = searching ? (f.data ? q.data.rows.filter((x) => f.data!.pieces.includes(x.id)) : []) : q.data.rows
  const years = [...new Set(rows.map((x) => x.day.slice(0, 4)))]
  return (
    <Frame
      short={short}
      title={t('the_archive_of_station', { station: name })}
      head={
        <>
          {q.data.intro && <p className="max-w-[62ch] text-lg whitespace-pre-line">{q.data.intro}</p>}
          {!!q.data.rows.length && (
            <label className="relative block max-w-md">
              <span className="sr-only">{t('a_word_a_name_or_a_year')}</span>
              <Search className="pointer-events-none absolute top-3 left-3 size-5 text-muted" aria-hidden />
              <input type="search" maxLength={100} value={text} onChange={(e) => setText(e.target.value)} placeholder={t('a_word_a_name_or_a_year')} className={cx(field, 'pl-10')} />
            </label>
          )}
        </>
      }
    >
      {searching && (
        <p role="status" className="font-semibold empty:hidden">
          {f.error ? say(f.error) : f.data && !f.isPlaceholderData ? (rows.length + f.data.total ? plural(rows.length + f.data.total, 'n_places_found') : t('nothing_about_this')) : ''}
        </p>
      )}
      {searching && !!f.data?.hits.length && <Hits short={short} name={name} all={q.data.rows} f={f.data} />}
      {!q.data.rows.length && <p className="text-lg">{t('the_archive_is_being_prepared')}</p>}
      {!searching && years.length > 2 && (
        <nav aria-label={t('years')} className="flex flex-wrap gap-2">
          {years.map((y) => (
            <a key={y} href={`#y${y}`} className="num inline-flex min-h-10 items-center rounded-full border border-line px-4 font-semibold hover:bg-sunken">
              {y}
            </a>
          ))}
        </nav>
      )}
      {years.map((y) => (
        <section key={y} id={'y' + y} aria-labelledby={'h' + y} className="grid scroll-mt-4 gap-3">
          <h2 id={'h' + y} className="wide num text-3xl font-extrabold">
            {y}
          </h2>
          <ul className="grid">
            {rows
              .filter((x) => x.day.startsWith(y))
              .map((x) => (
                <Row key={x.id} x={x} short={short} name={name} />
              ))}
          </ul>
        </section>
      ))}
      {q.data.music && <p className="max-w-[68ch] text-sm text-muted">{t('why_there_is_no_music')}</p>}
    </Frame>
  )
}

function Row({ x, short, name }: { x: Piece; short: string; name: string }) {
  const p = usePlay()(x, name)
  return (
    <li className="flex items-start gap-4 border-t border-line py-5">
      <FileButton playing={p.on} label={x.title} onClick={() => p.play()} />
      <div className="grid min-w-0 flex-1 gap-1">
        <h3 className="text-lg leading-snug font-bold">
          <Link to={`/${short}/archive/${x.id}`} className="break-words underline-offset-4 hover:underline">
            {x.title}
          </Link>
        </h3>
        <p className="num text-sm text-muted">{[x.day.length > 4 && pastDay(x.day), span(x.length)].filter(Boolean).join(' · ')}</p>
        {!!x.people.length && <p className="text-sm break-words">{t('with_names', { names: x.people.map((y) => y.name).join(', ') })}</p>}
      </div>
      {x.art && <img src={here(x.art)} alt="" loading="lazy" className="size-20 shrink-0 rounded-ctl object-cover sm:size-28" />}
    </li>
  )
}

const said = (l: string[], other = false) => l.map((x, i) => (i % 2 && !other ? <mark key={i}>{x}</mark> : x))

function Hits({ short, name, all, f }: { short: string; name: string; all: Piece[]; f: Found }) {
  const play = usePlay()
  return (
    <section aria-labelledby="said" className="grid gap-3">
      <h2 id="said" className="wide text-2xl font-extrabold">
        {t('somebody_said_it')}
      </h2>
      <ul className="grid">
        {f.hits.map((h) => {
          const x = all.find((y) => y.id === h.id)
          if (!x) return null
          return (
            <li key={`${h.id} ${h.from}`} className="grid gap-1 border-t border-line py-4">
              <p className="max-w-[72ch] leading-relaxed break-words">
                <span className="text-muted">{said(h.before, true)} </span>
                {said(h.text)}
                <span className="text-muted"> {said(h.after, true)}</span>
              </p>
              <p className="flex flex-wrap items-center gap-x-4 text-sm">
                <button type="button" className="num min-h-9 font-semibold underline underline-offset-4" onClick={() => play(x, name).play(h.from)}>
                  {t('listen_from_time', { time: clock(h.from) })}
                </button>
                <Link to={`/${short}/archive/${x.id}`} className="inline-flex min-h-9 items-center break-words underline underline-offset-4">
                  {x.title}, {pastDay(x.day)}
                </Link>
              </p>
            </li>
          )
        })}
      </ul>
      {f.total > f.hits.length && <p className="text-sm text-muted">{t('only_the_first_n_are_here', { n: f.hits.length })}</p>}
    </section>
  )
}

/** One piece of the past: to hear it, to look at the pictures, and to read who was there. */
export function PublicArchivePiece() {
  const { station, id } = useParams()
  const short = station!
  const pub = usePub(short)
  const play = usePlay()
  const q = useQuery({ queryKey: ['pub', short, 'archive', 'one', id], retry: 1, staleTime: 60_000, queryFn: () => api.get<Piece>(`/public/${short}/archive/${Number(id)}`) })
  const x = q.data
  if ((q.error && !x) || (pub.error && !pub.data)) return <Missing why={q.error ?? pub.error} />
  if (!x || !pub.data) return <div className="min-h-dvh" aria-busy />
  const p = play(x, pub.data.nowplaying.station.name)
  return (
    <Frame
      short={short}
      to="archive"
      title={x.title}
      head={
        <>
          <p className="num text-lg font-semibold">{[pastDay(x.day), span(x.length)].join(' · ')}</p>
          <button type="button" onClick={() => p.play()} className="min-h-12 justify-self-start rounded-full bg-(--c-on-brand) px-7 text-lg font-bold text-brand">
            {t(p.on ? 'pause' : 'listen')}
          </button>
        </>
      }
    >
      {!!x.people.length && (
        <p className="text-lg">
          <span className="font-semibold">{t('who_was_there')}: </span>
          {x.people.map((y, i) => (
            <span key={y.name}>
              {i > 0 && ', '}
              {y.page ? (
                <Link to={`/${short}/person/${y.page}`} className="underline underline-offset-4">
                  {y.name}
                </Link>
              ) : (
                y.name
              )}
            </span>
          ))}
        </p>
      )}
      {x.story && <p className="max-w-[68ch] text-lg leading-relaxed break-words whitespace-pre-line">{x.story}</p>}
      {!!x.pictures?.length && (
        <ul className={cx('grid gap-6', x.pictures.length > 1 && 'sm:grid-cols-2')}>
          {x.pictures.map((y) => (
            <li key={y.id}>
              <figure className="grid gap-2">
                <img src={here(`/api/public/${short}/archive/${x.id}/pictures/${y.id}.jpg?v=1`)} alt={y.caption ? '' : t('a_picture_of_then')} loading="lazy" className="w-full rounded-panel" />
                {y.caption && <figcaption className="text-sm break-words text-muted">{y.caption}</figcaption>}
              </figure>
            </li>
          ))}
        </ul>
      )}
      {x.left_out >= 1 && <p className="max-w-[68ch] text-sm text-muted">{t('time_of_music_left_out_here', { time: span(x.left_out) })}</p>}
      <MyVoice short={short} x={x} />
    </Frame>
  )
}

/** Who recognizes themselves writes to the station, which decides. */
function MyVoice({ short, x }: { short: string; x: Piece }) {
  const [v, setV] = useState({ name: '', contact: '', text: '' })
  const [note, setNote] = useState('')
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const set = (o: Partial<typeof v>) => setV({ ...v, ...o })
  const send = async () => {
    setBusy(true)
    setNote('')
    await api.post(`/public/${short}/archive/${x.id}/ask`, v).then(
      () => setDone(true),
      (e) => setNote(say(e)),
    )
    setBusy(false)
  }
  return (
    <details className="rounded-panel border border-line px-5 py-3">
      <summary className="min-h-9 cursor-pointer content-center font-semibold">{t('do_you_recognize_your_voice')}</summary>
      <p role="status" className="py-2 font-medium empty:hidden">
        {done ? t('the_station_has_your_request') : note}
      </p>
      {!done && (
        <form
          className="grid max-w-xl gap-4 py-2"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          <p>{t('do_you_recognize_your_voice_help')}</p>
          <label className="grid gap-1 font-semibold">
            {t('what_do_you_want_to_say')}
            <textarea required rows={4} maxLength={2000} value={v.text} onChange={(e) => set({ text: e.target.value })} className={cx(field, 'py-2')} />
          </label>
          <label className="grid gap-1 font-semibold">
            {t('your_name')}
            <input maxLength={80} autoComplete="name" value={v.name} onChange={(e) => set({ name: e.target.value })} className={field} />
          </label>
          <label className="grid gap-1 font-semibold">
            {t('how_to_answer_you')}
            <input maxLength={200} value={v.contact} onChange={(e) => set({ contact: e.target.value })} className={field} />
          </label>
          <button disabled={busy} className={button}>
            {t('send')}
          </button>
        </form>
      )}
    </details>
  )
}
