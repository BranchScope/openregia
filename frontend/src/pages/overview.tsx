import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2, ExternalLink, Headphones, Info, Pause, PhoneOff, Play, Power, RefreshCw, SkipForward, Stethoscope, XCircle } from 'lucide-react'
import { Suspense } from 'react'
import type { ComponentType } from 'react'
import { Link } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, hour, songLabel, span } from '@/lib/format'
import { later } from '@/lib/later'
import { useHome } from '@/lib/panel'
import { preview, usePreview } from '@/lib/player'
import { useNow, useStation } from '@/lib/station'
import type { HealthCheck } from '@/lib/types'
import { Art, Button, CopyText, Empty, Loading, Panel, Table, btn, confirm, cx, useAction, useTitle } from '@/ui'
import { AreaChart, ChartPanel } from '@/ui/charts'
import { TourOffer } from '@/ui/guide'
import { ChooseLink } from '@/ui/my-panel'
import { PanelSafety } from '@/ui/safety'
import { Tape, useQueue } from '@/ui/tape'
import { usePower } from '@/ui/shell'

export function Overview() {
  const s = useStation()
  const o = s.overview
  const { home } = useHome()
  if (!o) return <Loading rows={8} />
  return (
    <>
      <Title />
      <OnAirBand />
      <div className="grid mx-auto w-full max-w-[120rem] gap-5 px-4 py-6 sm:px-8">
        <TourOffer />
        {home.wide.map(draw)}
        {(home.left.length > 0 || home.right.length > 0) && (
          <div className={cx('grid items-start gap-5', home.left.length > 0 && home.right.length > 0 && 'xl:grid-cols-[3fr_2fr]')}>
            {[home.left, home.right].map((l, i) => l.length > 0 && <div key={i} className="grid gap-5">{l.map(draw)}</div>)}
          </div>
        )}
        <ChooseLink className="justify-self-start text-muted hover:text-ink" />
      </div>
    </>
  )
}

const more = () => import('@/ui/home')
/** What draws each block of lib/panel.ts. */
const DRAWN: Record<string, ComponentType> = { health: Health, 'last-day': LastDay, recent: Recent, upcoming: Upcoming, where: Where, next: later(more, 'NextBlock'), messages: later(more, 'MessagesBlock'), board: later(more, 'BoardBlock') }
const draw = (id: string) => {
  const Block = DRAWN[id]
  return (
    <Suspense key={id} fallback={<Loading />}>
      <Block />
    </Suspense>
  )
}

function Where() {
  const o = useStation().overview!
  const st = o.station
  return (
    <Panel title={t('where_to_listen')}>
      <ul className="grid gap-4">
        {st.enable_public_page && (
          <li className="grid gap-1">
            <span className="flex items-center justify-between gap-3 text-sm font-semibold">
              {t('public_page')}
              <a className="-my-1 inline-flex items-center gap-1.5 py-1 text-brand-ink hover:underline" href={`/${st.short_name}`} target="_blank" rel="noreferrer">
                {t('open')}
                <ExternalLink className="size-3.5" />
              </a>
            </span>
            <CopyText text={o.nowplaying.public_url} label={t('copy_the_page_address')} />
          </li>
        )}
        {o.nowplaying.mounts.map((m) => (
          <li key={m.kind + m.id} className="grid gap-1">
            <span className="flex justify-between gap-3 text-sm font-semibold">
              {m.name}
              <span className="num font-normal text-muted">{plural(m.listeners, 'n_listening')}</span>
            </span>
            <CopyText text={m.url} label={t('copy_the_address_of_name', { name: m.name })} />
          </li>
        ))}
        {o.elsewhere.map((x, i) => (
          <li key={'e' + i} className="flex justify-between gap-3 text-sm font-semibold">
            {x.name}
            <span className="num font-normal text-muted">{x.viewers == null ? t('on_air') : plural(x.viewers, 'n_people_now')}</span>
          </li>
        ))}
      </ul>
    </Panel>
  )
}

const Title = () => (useTitle(t('overview')), null)

function OnAirBand() {
  const s = useStation()
  const o = s.overview!
  const now = useNow()
  const { run, busy } = useAction()
  const power = usePower()
  const pv = usePreview()
  const url = o.nowplaying.listen_url
  const src = url.startsWith('http') ? new URL(url).pathname : url
  const on = o.status.running
  const cur = o.on_air
  const np = o.nowplaying.now
  const el = cur ? (now - new Date(cur.started_at).getTime()) / 1000 : 0
  const ctl = s.can('broadcast')
  return (
    <section className="bg-rail text-rail-ink">
      <div className="grid mx-auto w-full max-w-[120rem] gap-5 px-4 pt-3 pb-7 sm:px-8">
        <div className="flex flex-wrap items-center gap-5">
          <Art src={np?.art ?? `/api/public/${o.station.short_name}/art/default`} className={cx('size-24 rounded-ctl sm:size-28', !on && 'opacity-40')} />
          <div className="grid min-w-0 flex-1 basis-64 gap-1">
            <h1 className="wide line-clamp-2 text-2xl leading-tight font-extrabold sm:text-[2rem]">{!on ? t('name_is_off', { name: o.station.name }) : cur ? cur.title || t('untitled') : t('waiting_for_the_first_track')}</h1>
            {on && cur && (
              <p className="text-base text-rail-ink/85">
                {cur.artist || t('unknown_artist')}
                {cur.playlist && <span className="text-rail-muted">{t('from_playlist', { playlist: cur.playlist })}</span>}
              </p>
            )}
            {!on && <p className="text-rail-muted">{o.status.last_error || t('listeners_who_connect_hear_silence')}</p>}
            {o.status.asleep && <p className="text-sm text-rail-muted">{t('nobody_listens_the_station_sleeps')}</p>}
            {on && cur && (
              <p className="num mt-1 text-sm text-rail-muted">{cur.is_live ? t('live_for_duration', { duration: span(el) }) : t('elapsed_of_length', { elapsed: clock(Math.min(el, cur.duration)), length: clock(cur.duration) })}</p>
            )}
          </div>
          {(on || ctl) && (
            <div className="flex flex-wrap gap-2">
              {on && (
                <BandButton icon={pv.is(src) ? <Pause className="size-4" /> : <Headphones className="size-4" />} onClick={() => preview.toggle({ src, title: t('name_live', { name: o.station.name }), live: true })}>
                  {pv.is(src) ? t('stop_listening') : t('listen')}
                </BandButton>
              )}
              {!ctl ? null : on ? (
                <>
                  {o.live ? (
                    <BandButton
                      icon={<PhoneOff className="size-4" />}
                      onClick={async () => {
                        if (await confirm({ title: t('disconnect_name', { name: o.live!.name }), body: t('the_show_ends_right_away'), action: t('disconnect'), danger: true })) await run('kick', () => api.post(s.base + '/kick-dj'), t('dj_disconnected'))
                      }}
                    >
                      {t('end_the_show')}
                    </BandButton>
                  ) : (
                    <BandButton icon={<SkipForward className="size-4" />} disabled={busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/skip'), t('the_next_track_starts'))}>
                      {t('skip_track')}
                    </BandButton>
                  )}
                  <BandButton icon={<RefreshCw className="size-4" />} disabled={!!busy} onClick={async () => (await confirm({ title: t('restart_the_station_question'), body: t('the_sound_stops_for_a_few_seconds'), action: t('restart') })) && run('restart', () => api.post(s.base + '/restart'), t('station_restarted'))}>
                    {t('restart')}
                  </BandButton>
                  <BandButton icon={<Power className="size-4" />} disabled={!!power.busy} onClick={power.stop}>
                    {t('stop')}
                  </BandButton>
                </>
              ) : (
                <Button variant="primary" className="bg-white! text-[#10343a]!" busy={!!power.busy} icon={<Play className="size-4" />} onClick={power.start}>
                  {t('go_on_air')}
                </Button>
              )}
            </div>
          )}
        </div>
        <PanelSafety />
        <Tape tall />
      </div>
    </section>
  )
}
const BandButton = ({ icon, children, ...p }: { icon: React.ReactNode; children: React.ReactNode; disabled?: boolean; onClick: () => void }) => (
  <button type="button" {...p} className="inline-flex min-h-10 items-center gap-2 rounded-ctl border border-white/25 px-3.5 text-sm font-semibold transition hover:bg-white/12 disabled:opacity-50">
    {icon}
    {children}
  </button>
)

export const levels = {
  error: { icon: <XCircle className="size-5 text-lamp" />, label: t('problem') },
  warning: { icon: <AlertTriangle className="size-5 text-amber" />, label: t('warning') },
  info: { icon: <Info className="size-5 text-brand-ink" />, label: t('tip') },
  ok: { icon: <CheckCircle2 className="size-5 text-ok" />, label: t('all_good') },
}
function Health() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'health'], queryFn: () => api.get<HealthCheck[]>(s.base + '/health'), refetchInterval: 60_000 })
  const todo = q.data?.filter((c) => c.level !== 'ok') ?? []
  if (!q.data) return null
  if (!todo.length)
    return (
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm">
        <p className="flex items-center gap-2.5">
          {levels.ok.icon}
          <span>
            <strong>{t('everything_is_fine')}</strong> <span className="text-muted">{t('music_programming_and_broadcasting_have_no')}</span>
          </span>
        </p>
        {s.can('broadcast') && <TryEverything />}
      </div>
    )
  return (
    <Panel title={t('needs_attention')} flush actions={s.can('broadcast') && <TryEverything />}>
      <Checks list={todo} />
    </Panel>
  )
}

/** On a phone the bar at the top has no room for it. */
const TryEverything = () => {
  const s = useStation()
  return (
    <Link to={s.link('checkup')} className={cx(btn('soft', true), 'md:hidden')}>
      <Stethoscope className="size-4" />
      {t('check_up')}
    </Link>
  )
}

export function Checks({ list }: { list: HealthCheck[] }) {
  const s = useStation()
  return (
    <ul className="divide-y divide-line/60 px-5">
      {list.map((c) => (
        <li key={c.title} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
          <span role="img" aria-label={levels[c.level].label} title={levels[c.level].label}>
            {levels[c.level].icon}
          </span>
          <div className="min-w-0 flex-1 basis-60">
            <p className="text-sm font-semibold">{c.title}</p>
            {c.detail && <p className="text-note leading-snug text-muted">{c.detail}</p>}
          </div>
          {c.link && (
            <Link to={c.link.startsWith('/') ? c.link : s.link(c.link)} className={btn('soft', true)}>
              {c.link_text || t('open')}
            </Link>
          )}
        </li>
      ))}
    </ul>
  )
}

interface Series {
  series: { t: string; avg: number; max: number; unique: number }[]
}
function LastDay() {
  const s = useStation()
  const tz = s.overview!.station.timezone
  const q = useQuery({
    queryKey: [s.id, 'lastday'],
    refetchInterval: 300_000,
    queryFn: () => {
      const to = new Date(Math.ceil(Date.now() / 3600_000) * 3600_000)
      return api.get<Series>(`${s.base}/reports/overview${qs({ from: new Date(to.getTime() - 86400_000).toISOString(), to: to.toISOString() })}`)
    },
  })
  const pts = (q.data?.series ?? []).map((p) => ({ label: hour(p.t, tz), title: t('from_start_to_end_times', { start: hour(p.t, tz), end: hour(new Date(p.t).getTime() + 3600_000, tz) }), value: Math.round(p.avg * 10) / 10, extra: t('peak_max', { max: p.max }) }))
  return (
    <ChartPanel title={t('listeners_in_the_last_24_hours')} head={[t('time'), t('average'), t('peak')]} rows={(q.data?.series ?? []).map((p) => [hour(p.t, tz), p.avg, p.max])}>
      {q.isLoading ? <Loading /> : <AreaChart points={pts} unit={t('listeners_lowercase')} />}
    </ChartPanel>
  )
}

function Recent() {
  const s = useStation()
  const h = s.overview!.nowplaying.history
  const tz = s.overview!.station.timezone
  return (
    <Panel
      title={t('just_played')}
      flush
      actions={
        s.can('reports') && (
          <Link to={s.link('history')} className="py-1 text-sm font-semibold text-brand-ink hover:underline">
            {t('full_history')}
          </Link>
        )
      }
    >
      {h.length ? (
        <Table head={[t('time'), t('track'), t('playlist')]}>
          {h.map((x) => (
            <tr key={x.started_at}>
              <td className="num text-muted">{hour(x.started_at!, tz)}</td>
              <td className="font-medium">{songLabel(x)}</td>
              <td className="text-muted">{x.is_request ? t('request') : x.playlist}</td>
            </tr>
          ))}
        </Table>
      ) : (
        <p className="px-5 pb-4 text-sm text-muted">{t('tracks_show_up_here_as_they')}</p>
      )}
    </Panel>
  )
}

function Upcoming() {
  const s = useStation()
  const q = useQueue()
  const tz = s.overview!.station.timezone
  return (
    <Panel
      title={t('coming_up')}
      flush
      actions={
        <Link to={s.link('queue')} className="py-1 text-sm font-semibold text-brand-ink hover:underline">
          {t('manage_the_queue')}
        </Link>
      }
    >
      {q.data?.length ? (
        <ul className="px-5">
          {q.data.slice(0, 5).map((x) => (
            <li key={x.id} className="flex items-baseline gap-3 border-b border-line/60 py-2.5 text-sm last:border-0">
              <span className="num shrink-0 text-muted">{hour(x.play_at, tz)}</span>
              <span className="min-w-0 flex-1 truncate font-medium">{songLabel(x)}</span>
              <span className="num shrink-0 text-muted">{clock(x.duration)}</span>
            </li>
          ))}
        </ul>
      ) : (
        <Empty title={t('nothing_in_the_queue')}>{t('the_queue_fills_up_automatically')}</Empty>
      )}
    </Panel>
  )
}
