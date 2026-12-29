import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2, ExternalLink, Info, PhoneOff, Play, Power, RefreshCw, SkipForward, XCircle } from 'lucide-react'
import { Link } from 'react-router'
import { api, qs } from '@/lib/api'
import { clock, hour, plural, songLabel, span } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { HealthCheck } from '@/lib/types'
import { Art, Button, CopyText, Empty, Loading, Panel, Table, btn, confirm, cx, useAction } from '@/ui'
import { AreaChart, ChartPanel } from '@/ui/charts'
import { Nastro, useQueue } from '@/ui/nastro'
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
            <Panel title="Dove si ascolta">
              <ul className="grid gap-4">
                {st.enable_public_page && (
                  <li className="grid gap-1">
                    <span className="flex items-center justify-between gap-3 text-sm font-semibold">
                      Pagina pubblica
                      <a className="inline-flex items-center gap-1.5 text-brand hover:underline" href={`/${st.short_name}`} target="_blank" rel="noreferrer">
                        Apri
                        <ExternalLink className="size-3.5" />
                      </a>
                    </span>
                    <CopyText text={o.nowplaying.public_url} label="Copia l'indirizzo della pagina" />
                  </li>
                )}
                {o.nowplaying.mounts.map((m) => (
                  <li key={m.kind + m.id} className="grid gap-1">
                    <span className="flex justify-between gap-3 text-sm font-semibold">
                      {m.name}
                      <span className="num font-normal text-muted">{plural(m.listeners, 'in ascolto', 'in ascolto')}</span>
                    </span>
                    <CopyText text={m.url} label={`Copia l'indirizzo di ${m.name}`} />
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
            <h1 className="wide line-clamp-2 text-2xl leading-tight font-extrabold sm:text-[32px]">{!on ? `${o.station.name} è spenta` : cur ? cur.title || 'Senza titolo' : 'In attesa del primo brano'}</h1>
            {on && cur && (
              <p className="text-base text-rail-ink/85">
                {cur.artist || 'Artista sconosciuto'}
                {cur.playlist && <span className="text-rail-muted">, da {cur.playlist}</span>}
              </p>
            )}
            {!on && <p className="text-rail-muted">{o.status.last_error || 'Gli ascoltatori che si collegano sentono silenzio.'}</p>}
            {on && cur && (
              <p className="num mt-1 text-sm text-rail-muted">{cur.is_live ? `In diretta da ${span(el)}` : `${clock(Math.min(el, cur.duration))} di ${clock(cur.duration)}`}</p>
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
                        if (await confirm({ title: `Scollegare ${o.live!.name}?`, body: 'La diretta finisce subito e riparte la programmazione.', action: 'Scollega', danger: true })) await run('kick', () => api.post(s.base + '/kick-dj'), 'DJ scollegato')
                      }}
                    >
                      Chiudi la diretta
                    </BandButton>
                  ) : (
                    <BandButton icon={<SkipForward className="size-4" />} disabled={busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/skip'))}>
                      Salta il brano
                    </BandButton>
                  )}
                  <BandButton icon={<RefreshCw className="size-4" />} disabled={!!busy} onClick={() => run('restart', () => api.post(s.base + '/restart'), 'Stazione riavviata')}>
                    Riavvia
                  </BandButton>
                  <BandButton icon={<Power className="size-4" />} disabled={!!power.busy} onClick={power.stop}>
                    Ferma
                  </BandButton>
                </>
              ) : (
                <Button variant="primary" className="bg-white! text-[#10343a]!" busy={!!power.busy} icon={<Play className="size-4" />} onClick={power.start}>
                  Vai in onda
                </Button>
              )}
            </div>
          )}
        </div>
        <Nastro tall />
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
  error: { icon: <XCircle className="size-5 text-lamp" />, label: 'Problema' },
  warning: { icon: <AlertTriangle className="size-5 text-amber" />, label: 'Attenzione' },
  info: { icon: <Info className="size-5 text-brand" />, label: 'Consiglio' },
  ok: { icon: <CheckCircle2 className="size-5 text-ok" />, label: 'A posto' },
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
          <strong>Tutto in ordine.</strong> <span className="text-muted">Musica, programmazione e trasmissione non hanno problemi.</span>
        </span>
      </p>
    )
  return (
    <Panel title="Da controllare" flush>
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
                {c.link_text || 'Apri'}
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
  const pts = (q.data?.series ?? []).map((p) => ({ label: hour(p.t, tz), title: `Dalle ${hour(p.t, tz)} alle ${hour(new Date(p.t).getTime() + 3600_000, tz)}`, value: Math.round(p.avg * 10) / 10, extra: `Massimo ${p.max}` }))
  return (
    <ChartPanel title="Ascoltatori nelle ultime 24 ore" head={['Ora', 'Media', 'Massimo']} rows={(q.data?.series ?? []).map((p) => [hour(p.t, tz), p.avg, p.max])}>
      {q.isLoading ? <Loading /> : <AreaChart points={pts} unit="ascoltatori" />}
    </ChartPanel>
  )
}

function Recent() {
  const s = useStation()
  const h = s.overview!.nowplaying.history
  const tz = s.overview!.station.timezone
  return (
    <Panel
      title="Appena trasmessi"
      flush
      actions={
        s.can('reports') && (
          <Link to={s.link('storico')} className="text-sm font-semibold text-brand hover:underline">
            Tutto lo storico
          </Link>
        )
      }
    >
      {h.length ? (
        <Table head={['Ora', 'Brano', 'Playlist']}>
          {h.map((x) => (
            <tr key={x.started_at}>
              <td className="num text-muted">{hour(x.started_at!, tz)}</td>
              <td className="font-medium">{songLabel(x)}</td>
              <td className="text-muted">{x.is_request ? 'Richiesta' : x.playlist}</td>
            </tr>
          ))}
        </Table>
      ) : (
        <p className="px-5 pb-4 text-sm text-muted">Qui compaiono i brani man mano che vanno in onda.</p>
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
      title="Tra poco"
      flush
      actions={
        <Link to={s.link('coda')} className="text-sm font-semibold text-brand hover:underline">
          Gestisci la coda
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
        <Empty title="Niente in coda">La coda si riempie da sola quando la stazione è in onda e c'è musica in una playlist.</Empty>
      )}
    </Panel>
  )
}
