import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2, ExternalLink, Info, PhoneOff, Play, Power, RefreshCw, SkipForward, XCircle } from 'lucide-react'
import { Link } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, hour, songLabel, span } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { HealthCheck } from '@/lib/types'
import { Art, Button, CopyText, Empty, Loading, Panel, Table, btn, confirm, cx, useAction } from '@/ui'
import { AreaChart, ChartPanel } from '@/ui/charts'
import { Tape, useQueue } from '@/ui/tape'
import { usePower } from '@/ui/shell'

export function Overview() {
  const s = useStation()
  const o = s.overview
  if (!o) return <Loading rows={8} />
  const st = o.station
  return (
    <>
      <OnAirBand />
      <div className="grid max-w-6xl gap-5 px-4 py-6 sm:px-8">
        <Health />
        <div className="grid items-start gap-5 xl:grid-cols-[3fr_2fr]">
          <div className="grid gap-5">
            {s.can('reports') && <LastDay />}
            <Recent />
          </div>
          <div className="grid gap-5">
            <Upcoming />
            <Panel title={t('Where to listen')}>
              <ul className="grid gap-4">
                {st.enable_public_page && (
                  <li className="grid gap-1">
                    <span className="flex items-center justify-between gap-3 text-sm font-semibold">
                      {t('Public page')}
                      <a className="inline-flex items-center gap-1.5 text-brand-ink hover:underline" href={`/${st.short_name}`} target="_blank" rel="noreferrer">
                        {t('Open')}
                        <ExternalLink className="size-3.5" />
                      </a>
                    </span>
                    <CopyText text={o.nowplaying.public_url} label={t('Copy the page address')} />
                  </li>
                )}
                {o.nowplaying.mounts.map((m) => (
                  <li key={m.kind + m.id} className="grid gap-1">
                    <span className="flex justify-between gap-3 text-sm font-semibold">
                      {m.name}
                      <span className="num font-normal text-muted">{plural(m.listeners, '{n} listening', '{n} listening')}</span>
                    </span>
                    <CopyText text={m.url} label={t('Copy the address of {name}', { name: m.name })} />
                  </li>
                ))}
              </ul>
            </Panel>
          </div>
        </div>
      </div>
    </>
  )
}

function OnAirBand() {
  const s = useStation()
  const o = s.overview!
  const now = useNow()
  const { run, busy } = useAction()
  const power = usePower()
  const on = o.status.running
  const cur = o.on_air
  const np = o.nowplaying.now
  const el = cur ? (now - new Date(cur.started_at).getTime()) / 1000 : 0
  const ctl = s.can('broadcast')
  return (
    <section className="bg-rail text-rail-ink">
      <div className="grid max-w-6xl gap-5 px-4 pt-3 pb-7 sm:px-8">
        <div className="flex flex-wrap items-center gap-5">
          <Art src={np?.art ?? `/api/public/${o.station.short_name}/art/default`} className={cx('size-24 rounded-ctl sm:size-28', !on && 'opacity-40')} />
          <div className="grid min-w-0 flex-1 basis-64 gap-1">
            <h1 className="wide line-clamp-2 text-2xl leading-tight font-extrabold sm:text-[32px]">{!on ? t('{name} is off', { name: o.station.name }) : cur ? cur.title || t('Untitled') : t('Waiting for the first track')}</h1>
            {on && cur && (
              <p className="text-base text-rail-ink/85">
                {cur.artist || t('Unknown artist')}
                {cur.playlist && <span className="text-rail-muted">{t(', from {playlist}', { playlist: cur.playlist })}</span>}
              </p>
            )}
            {!on && <p className="text-rail-muted">{o.status.last_error || t('Listeners who connect hear silence.')}</p>}
            {on && cur && (
              <p className="num mt-1 text-sm text-rail-muted">{cur.is_live ? t('Live for {duration}', { duration: span(el) }) : t('{elapsed} of {length}', { elapsed: clock(Math.min(el, cur.duration)), length: clock(cur.duration) })}</p>
            )}
          </div>
          {ctl && (
            <div className="flex flex-wrap gap-2">
              {on ? (
                <>
                  {o.live ? (
                    <BandButton
                      icon={<PhoneOff className="size-4" />}
                      onClick={async () => {
                        if (await confirm({ title: t('Disconnect {name}?', { name: o.live!.name }), body: t('The show ends right away and the programming starts again.'), action: t('Sign out'), danger: true })) await run('kick', () => api.post(s.base + '/kick-dj'), t('DJ disconnected'))
                      }}
                    >
                      {t('End the show')}
                    </BandButton>
                  ) : (
                    <BandButton icon={<SkipForward className="size-4" />} disabled={busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/skip'))}>
                      {t('Skip track')}
                    </BandButton>
                  )}
                  <BandButton icon={<RefreshCw className="size-4" />} disabled={!!busy} onClick={() => run('restart', () => api.post(s.base + '/restart'), t('Station restarted'))}>
                    {t('Restart')}
                  </BandButton>
                  <BandButton icon={<Power className="size-4" />} disabled={!!power.busy} onClick={power.stop}>
                    {t('Stop')}
                  </BandButton>
                </>
              ) : (
                <Button variant="primary" className="bg-white! text-[#10343a]!" busy={!!power.busy} icon={<Play className="size-4" />} onClick={power.start}>
                  {t('Go on air')}
                </Button>
              )}
            </div>
          )}
        </div>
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

const levels = {
  error: { icon: <XCircle className="size-5 text-lamp" />, label: t('Problem') },
  warning: { icon: <AlertTriangle className="size-5 text-amber" />, label: t('Warning') },
  info: { icon: <Info className="size-5 text-brand-ink" />, label: t('Tip') },
  ok: { icon: <CheckCircle2 className="size-5 text-ok" />, label: t('All good') },
}
function Health() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'health'], queryFn: () => api.get<HealthCheck[]>(s.base + '/health'), refetchInterval: 60_000 })
  const todo = q.data?.filter((c) => c.level !== 'ok') ?? []
  if (!q.data) return null
  if (!todo.length)
    return (
      <p className="flex items-center gap-2.5 text-sm">
        {levels.ok.icon}
        <span>
          <strong>{t('Everything is fine.')}</strong> <span className="text-muted">{t('Music, programming and broadcasting have no problems.')}</span>
        </span>
      </p>
    )
  return (
    <Panel title={t('Needs attention')} flush>
      <ul className="divide-y divide-line/60 px-5">
        {todo.map((c) => (
          <li key={c.title} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
            <span role="img" aria-label={levels[c.level].label} title={levels[c.level].label}>
              {levels[c.level].icon}
            </span>
            <div className="min-w-0 flex-1 basis-60">
              <p className="text-sm font-semibold">{c.title}</p>
              {c.detail && <p className="text-[13px] leading-snug text-muted">{c.detail}</p>}
            </div>
            {c.link && (
              <Link to={c.link.startsWith('/') ? c.link : s.link(c.link)} className={btn('soft', true)}>
                {c.link_text || t('Open')}
              </Link>
            )}
          </li>
        ))}
      </ul>
    </Panel>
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
  const pts = (q.data?.series ?? []).map((p) => ({ label: hour(p.t, tz), title: t('From {start} to {end}|times', { start: hour(p.t, tz), end: hour(new Date(p.t).getTime() + 3600_000, tz) }), value: Math.round(p.avg * 10) / 10, extra: t('Peak {max}', { max: p.max }) }))
  return (
    <ChartPanel title={t('Listeners in the last 24 hours')} head={[t('Time'), t('Average'), t('Peak')]} rows={(q.data?.series ?? []).map((p) => [hour(p.t, tz), p.avg, p.max])}>
      {q.isLoading ? <Loading /> : <AreaChart points={pts} unit={t('listeners')} />}
    </ChartPanel>
  )
}

function Recent() {
  const s = useStation()
  const h = s.overview!.nowplaying.history
  const tz = s.overview!.station.timezone
  return (
    <Panel
      title={t('Just played')}
      flush
      actions={
        s.can('reports') && (
          <Link to={s.link('history')} className="text-sm font-semibold text-brand-ink hover:underline">
            {t('Full history')}
          </Link>
        )
      }
    >
      {h.length ? (
        <Table head={[t('Time'), t('Track'), t('Playlist')]}>
          {h.map((x) => (
            <tr key={x.started_at}>
              <td className="num text-muted">{hour(x.started_at!, tz)}</td>
              <td className="font-medium">{songLabel(x)}</td>
              <td className="text-muted">{x.is_request ? t('Request') : x.playlist}</td>
            </tr>
          ))}
        </Table>
      ) : (
        <p className="px-5 pb-4 text-sm text-muted">{t('Tracks show up here as they go on air.')}</p>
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
      title={t('Coming up')}
      flush
      actions={
        <Link to={s.link('queue')} className="text-sm font-semibold text-brand-ink hover:underline">
          {t('Manage the queue')}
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
        <Empty title={t('Nothing in the queue')}>{t("The queue fills up automatically when the station is on air and there's music in a playlist.")}</Empty>
      )}
    </Panel>
  )
}
