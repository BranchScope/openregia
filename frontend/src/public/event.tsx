import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarPlus, Check, ChevronLeft, MapPin, Ticket, UserPlus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { span, wall } from '@/lib/format'
import { remember, useRadio } from '@/lib/radio'
import { useNow } from '@/lib/station'
import { useDark } from '@/lib/theme'
import { Art, cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { AlertButton } from './alerts'
import { say, usePub } from './data'
import { eventTime } from './events'
import type { EventView } from './events'
import { Missing } from './page'
import { Bar } from './player'
import { dress, useFont } from './themes'

const pill = 'flex min-h-11 items-center gap-2 rounded-full border-2 border-current px-5 font-bold transition disabled:opacity-60'

/** The page of an event: when, where, the tickets, who will be there, the calendar and the reminder. */
export function EventPage() {
  const { station, id } = useParams()
  const [r] = useRadio()
  const pub = usePub(station!)
  const now = useNow(30_000)
  const q = useQuery({ queryKey: ['pub', station, 'event', id], refetchInterval: 60_000, queryFn: () => api.get<EventView>(`/public/${station}/agenda/${id}`) })
  const x = q.data
  useEffect(() => void (x && (document.title = x.title)), [x?.title]) // eslint-disable-line
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  if (q.error && !x) return <Missing why={q.error} />
  if (!x || !pub.data) return <div className="min-h-dvh" aria-busy />
  const st = pub.data.nowplaying.station
  const open = !x.canceled && !x.over
  const live = open && x.on_air && Date.parse(x.starts_at) <= now
  const away = x.on_air && open && wall(new Date(x.starts_at), st.timezone) !== wall(new Date(x.starts_at))
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          <div className="flex flex-wrap items-end gap-6">
            <Art src={x.art} className="size-44 rounded-panel shadow-xl" />
            <div className="grid min-w-0 flex-1 basis-64 gap-2">
              <h1 className={cx('wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold break-words', x.canceled && 'line-through')}>{x.title}</h1>
              <p className="text-lg font-bold first-letter:uppercase">
                <time dateTime={x.starts_at}>{eventTime(x, st.timezone)}</time>
              </p>
              {away && <p className="text-sm font-medium">{t('where_you_are_it_is', { when: eventTime(x) })}</p>}
              {(x.place || x.address) && (
                <p className="font-medium">
                  {[x.place, x.address].filter(Boolean).join(', ')}
                  {x.address && (
                    <a href={`https://www.openstreetmap.org/search?query=${encodeURIComponent(x.address)}`} target="_blank" rel="noreferrer" className="flex min-h-9 items-center gap-1.5 text-sm font-semibold underline underline-offset-4">
                      <MapPin className="size-4" />
                      {t('see_it_on_the_map')}
                    </a>
                  )}
                </p>
              )}
              {x.on_air && open && (
                <Link to={`/${station}`} className="justify-self-start font-bold underline underline-offset-4">
                  {live ? t('on_air_now_listen') : t('live_on_station', { station: st.name })}
                </Link>
              )}
            </div>
          </div>
          {open ? (
            <div className="grid gap-4">
              <div className="flex flex-wrap items-start gap-3">
                {x.tickets && (
                  <a href={x.tickets} target="_blank" rel="noreferrer" className={cx(pill, 'bg-(--c-on-brand) text-brand')}>
                    <Ticket className="size-5" />
                    {t('event_tickets')}
                  </a>
                )}
                {x.counted && <GoingButton short={station!} x={x} />}
                <a href={here(`/api/public/${station}/agenda/${x.id}/event.ics`)} className={pill}>
                  <CalendarPlus className="size-5" />
                  {t('add_to_the_calendar')}
                </a>
                <AlertButton short={station!} event={x.id} late={!x.remind} />
              </div>
              {x.remind > 0 && <p className="text-sm font-medium">{t('a_notification_this_long_before', { time: span(x.remind * 60) })}</p>}
            </div>
          ) : (
            <p className="text-lg font-bold">{x.canceled ? t('this_event_was_canceled') : t('this_event_has_ended')}</p>
          )}
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl gap-8 px-5 py-8 sm:px-8">
        {x.counted && x.going > 0 && !x.canceled && <p className="text-lg font-bold">{x.over ? plural(x.going, 'n_were_coming') : plural(x.going, 'n_will_be_there')}</p>}
        {x.text && <p className="max-w-[68ch] text-lg leading-relaxed break-words whitespace-pre-line">{x.text}</p>}
        {x.picture && <img src={here(x.art)} alt="" className="w-full rounded-panel" />}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

const KEYS = 'openregia-going'
/** The keys of the events this browser will be at: with its key, a yes can be taken back. */
const keys = (): Record<string, string> => {
  try {
    return JSON.parse(remember.read(KEYS, '{}'))
  } catch {
    return {}
  }
}

function GoingButton({ short, x }: { short: string; x: EventView }) {
  const qc = useQueryClient()
  const me = `${short}/${x.id}`
  const [key, setKey] = useState(() => keys()[me] ?? '')
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const press = async () => {
    setBusy(true)
    setNote('')
    try {
      const r = await api.post<{ key: string; on: boolean; going: number }>(`/public/${short}/agenda/${x.id}/going`, { key, on: !key })
      const { [me]: _, ...rest } = keys()
      remember.write(KEYS, JSON.stringify(r.on ? { ...Object.fromEntries(Object.entries(rest).slice(-49)), [me]: r.key } : rest))
      setKey(r.on ? r.key : '')
      qc.setQueryData<EventView>(['pub', short, 'event', String(x.id)], (o) => o && { ...o, going: r.going })
      void qc.invalidateQueries({ queryKey: ['pub', short, 'events'] })
    } catch (e: any) {
      setNote(say(e))
    }
    setBusy(false)
  }
  return (
    <div className="grid justify-items-start gap-2">
      <button aria-pressed={!!key} disabled={busy} onClick={press} className={cx(pill, key && 'bg-(--c-on-brand) text-brand')}>
        {key ? <Check className="size-5" /> : <UserPlus className="size-5" />}
        {key ? t('youll_be_there') : t('ill_be_there')}
      </button>
      {note && (
        <p role="status" className="max-w-[46ch] text-sm font-medium">
          {note}
        </p>
      )}
    </div>
  )
}
