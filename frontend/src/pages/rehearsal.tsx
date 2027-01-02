import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, BadgeEuro, BellRing, CircleCheck, Drama, Megaphone, Mic2, Music, RadioTower, Scissors, Sparkles, VolumeX } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { glide } from '@/lib/ease'
import { clock, dayShort, hour, hourSec, instant, wall } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Rehearsal, Rehearsed } from '@/lib/types'
import { Button, ErrorBox, Field, Input, LinkButton, Loading, Page, Panel, Select, Tag, cx } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { ScheduleTabs } from './calendar'
import { useSeasons } from './seasons'

const icons: Record<Rehearsed['kind'], ReactNode> = { track: <Music />, jingle: <BellRing />, announcement: <Megaphone />, sponsor: <BadgeEuro />, host: <Sparkles />, relay: <RadioTower />, live: <Mic2 />, shared: <RadioTower />, silence: <VolumeX /> }


/** Why it was chosen, and the page where it can be changed. */
function Why({ x, playlist }: { x: Rehearsed; playlist?: number }) {
  const s = useStation()
  const to = x.kind === 'announcement' ? 'announcements' : x.kind === 'sponsor' ? 'sponsors' : x.kind === 'live' ? 'djs' : x.kind === 'shared' ? 'shows' : playlist ? `playlists/${playlist}` : x.kind === 'silence' ? 'playlists' : ''
  return (
    <div className="grid justify-items-start gap-2 pr-5 pb-3 pl-28 text-note text-muted max-sm:pl-5">
      {x.log?.map((l, i) => <p key={i}>{l}</p>)}
      {to && (
        <LinkButton small to={s.link(to)}>
          {playlist && to.startsWith('playlists/') ? t('open_name', { name: x.playlist }) : t('change_it')}
        </LinkButton>
      )}
    </div>
  )
}

export function RehearsalPage() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const pls = usePlaylists().data
  const [sp, setSp] = useSearchParams()
  const asked = /^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(sp.get('from') ?? '') ? sp.get('from')! : ''
  const [from, setFrom] = useState(asked)
  const [hours, setHours] = useState([1, 3, 6, 12, 24].find((h) => h === Number(sp.get('hours'))) ?? 3)
  const [season, setSeason] = useState(sp.get('season') ?? '')
  const seasons = useSeasons().data?.filter((x) => x.state !== 'over') ?? []
  const [ask, setAsk] = useState<{ from: string; hours: number; season: string } | null>(null)
  const [more, setMore] = useState(false)
  const start = from || wall(new Date(), tz)
  const q = useQuery({ queryKey: [s.id, 'rehearsal', ask], enabled: !!ask, staleTime: 60_000, retry: false, queryFn: () => api.get<Rehearsal>(`${s.base}/rehearsal${qs({ from: ask!.from, hours: ask!.hours, season: ask!.season || undefined })}`) })
  const r = q.data
  // By the clock of the station. On Saturday itself, once it has begun, from now.
  const saturday = () => {
    const now = wall(new Date(), tz)
    const d = new Date(now.slice(0, 10) + 'T12:00:00Z')
    d.setUTCDate(d.getUTCDate() + ((6 - d.getUTCDay() + 7) % 7))
    const at = d.toISOString().slice(0, 10) + 'T21:00'
    return at > now ? at : now
  }
  const go = (f = start, h = hours) => {
    setAsk({ from: instant(f, tz).toISOString(), hours: h, season })
    setSp({ ...((from || f !== start) && { from: f, hours: String(h) }), ...(season && { season }) }, { replace: true })
  }
  const quick = (f: string, h: number) => {
    setFrom(f)
    setHours(h)
    go(f, h)
  }
  // It changes nothing and takes a moment: the page opens with the answer, not with a form to fill in.
  useEffect(() => {
    if (tz && !ask) go()
  }, [tz]) // eslint-disable-line
  const jump = (at: string) => document.getElementById('r' + r!.items.findLastIndex((x) => x.at <= at))?.scrollIntoView({ block: 'center', behavior: glide() })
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
          <Field label={t('how_long_to_rehearse')}>
            <Select value={hours} onChange={(e) => setHours(Number(e.target.value))}>
              {[1, 3, 6, 12, 24].map((h) => (
                <option key={h} value={h}>
                  {plural(h, 'n_hours')}
                </option>
              ))}
            </Select>
          </Field>
          {!!seasons.length && (
            <Field label={t('special_period')}>
              <Select value={season} onChange={(e) => setSeason(e.target.value)}>
                <option value="">{t('only_those_that_are_ready')}</option>
                {seasons.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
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
                {r.remarks.slice(0, more ? undefined : 4).map((x, i) => (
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
                {!more && r.remarks.length > 4 && (
                  <li className="px-5 py-2">
                    <Button small onClick={() => setMore(true)}>
                      {plural(r.remarks.length - 4, 'see_n_more')}
                    </Button>
                  </li>
                )}
              </ul>
            )}
          </Panel>
          <Panel title={`${dayShort(r.from, tz)}, ${hour(r.from, tz)} – ${hour(r.to, tz)}`} flush>
            <ol>
              {r.items.map((x, i) => (
                <li key={i} id={'r' + i} className={cx('border-b border-line/60 last:border-0', x.kind === 'silence' && 'bg-lamp-soft', x.kind !== 'track' && x.kind !== 'silence' && 'bg-brand-soft/40')}>
                  <details>
                    <summary className="flex cursor-pointer list-none items-center gap-3 px-5 py-2.5 hover:bg-brand-soft/50 max-sm:px-3 [&::-webkit-details-marker]:hidden">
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
                    </summary>
                    <Why x={x} playlist={pls?.find((p) => p.name === x.playlist)?.id} />
                  </details>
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
