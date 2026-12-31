import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, BadgeEuro, BellRing, CircleCheck, Drama, Megaphone, Mic2, Music, RadioTower, Scissors, Sparkles, VolumeX } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, dayShort, hour, hourSec } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Rehearsal, Rehearsed } from '@/lib/types'
import { Button, ErrorBox, Field, Input, Loading, Page, Panel, Select, Tag, cx } from '@/ui'
import { ScheduleTabs } from './calendar'

const icons: Record<Rehearsed['kind'], ReactNode> = { track: <Music />, jingle: <BellRing />, announcement: <Megaphone />, sponsor: <BadgeEuro />, host: <Sparkles />, relay: <RadioTower />, live: <Mic2 />, shared: <RadioTower />, silence: <VolumeX /> }
const pad = (n: number) => String(n).padStart(2, '0')

/** The wall clock of the station as the field wants it, and back. */
function wall(at: Date, tz?: string) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(at).map((x) => [x.type, x.value]))
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`
}
function instant(s: string, tz?: string) {
  const guess = new Date(s + ':00Z')
  const seen = new Date(wall(guess, tz) + ':00Z')
  return new Date(+guess - (+seen - +guess))
}

export function RehearsalPage() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const [from, setFrom] = useState('')
  const [hours, setHours] = useState(3)
  const [ask, setAsk] = useState<{ from: string; hours: number } | null>(null)
  const start = from || wall(new Date(), tz)
  const q = useQuery({ queryKey: [s.id, 'rehearsal', ask], enabled: !!ask, staleTime: 60_000, retry: false, queryFn: () => api.get<Rehearsal>(`${s.base}/rehearsal${qs({ from: ask!.from, hours: ask!.hours })}`) })
  const r = q.data
  const saturday = () => {
    const d = new Date()
    d.setDate(d.getDate() + ((6 - d.getDay() + 7) % 7))
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T21:00`
  }
  const go = (f = start, h = hours) => setAsk({ from: instant(f, tz).toISOString(), hours: h })
  const quick = (f: string, h: number) => {
    setFrom(f)
    setHours(h)
    go(f, h)
  }
  const jump = (at: string) => document.getElementById('r' + r!.items.findLastIndex((x) => x.at <= at))?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  return (
    <Page title={t('schedule')} intro={t('see_what_would_go_on_air')}>
      <ScheduleTabs />
      <Panel>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            go()
          }}
        >
          <Field label={t('from')}>
            <Input type="datetime-local" value={start} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={t('for_how_long')}>
            <Select value={hours} onChange={(e) => setHours(Number(e.target.value))}>
              {[1, 3, 6, 12, 24].map((h) => (
                <option key={h} value={h}>
                  {plural(h, 'n_hours')}
                </option>
              ))}
            </Select>
          </Field>
          <Button type="submit" variant="primary" icon={<Drama className="size-4" />} disabled={q.isFetching}>
            {t('start_the_rehearsal')}
          </Button>
          <span className="flex flex-wrap gap-2">
            <Button onClick={() => quick(wall(new Date(), tz), 3)}>{t('the_next_hours')}</Button>
            <Button onClick={() => quick(saturday(), 6)}>{t('saturday_night')}</Button>
          </span>
        </form>
        <p className="mt-3 text-note text-muted">{t('nothing_changes_on_air')}</p>
      </Panel>
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : null}
      {q.isFetching && <Loading />}
      {r && !q.isFetching && (
        <>
          <Panel title={t('what_to_look_at')} flush>
            {!r.remarks.length ? (
              <p className="flex items-center gap-2 px-5 py-4 text-sm">
                <CircleCheck className="size-5 text-ok" /> {t('everything_is_fine_here')}
              </p>
            ) : (
              <ul>
                {r.remarks.map((x, i) => (
                  <li key={i} className="border-b border-line/60 last:border-0">
                    <button type="button" onClick={() => jump(x.at)} className="flex w-full items-start gap-3 px-5 py-3 text-left hover:bg-brand-soft/50">
                      <AlertTriangle className={cx('mt-0.5 size-4.5 shrink-0', ['silence', 'lost', 'empty', 'overlap'].includes(x.kind) ? 'text-lamp' : 'text-muted')} />
                      <span className="min-w-0 flex-1 text-sm">
                        {x.text}
                        {x.count > 1 && <span className="text-muted"> {plural(x.count, 'n_times_in_brackets')}</span>}
                      </span>
                      <span className="num text-note text-muted">{hour(x.at, tz)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
          <Panel title={`${dayShort(r.from, tz)}, ${hour(r.from, tz)} – ${hour(r.to, tz)}`} flush>
            <ol>
              {r.items.map((x, i) => (
                <li key={i} id={'r' + i} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0', x.kind === 'silence' && 'bg-lamp-soft', x.kind !== 'track' && x.kind !== 'silence' && 'bg-brand-soft/40')}>
                  <span className="num w-16 shrink-0 text-note text-muted">{hourSec(x.at, tz)}</span>
                  <span className="shrink-0 text-muted [&>svg]:size-4.5">{icons[x.kind]}</span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-semibold">{x.kind === 'silence' ? t('silence') : x.title}</span>
                    <span className="block truncate text-note text-muted">{[x.artist, x.playlist !== x.title && x.playlist].filter(Boolean).join(' · ')}</span>
                  </span>
                  {x.cut && (
                    <Tag tone="lamp" title={t('something_on_the_dot_stops_it')}>
                      <Scissors className="inline size-3.5" /> {t('cut')}
                    </Tag>
                  )}
                  <span className="num text-note text-muted">{clock(x.seconds)}</span>
                </li>
              ))}
            </ol>
          </Panel>
          <p className="text-note text-muted">{t('it_is_an_example')}</p>
        </>
      )}
    </Page>
  )
}
