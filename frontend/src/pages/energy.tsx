import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, Pause, Play, Save } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { api, qs } from '@/lib/api'
import { DAYS, dayShort, hourMark, hourRange, hourTick, songLabel, wall } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { EnergyState, PlayedEnergy } from '@/lib/types'
import { Button, Empty, ErrorBox, IconButton, LinkButton, Loading, Page, Panel, Segmented, Switch, useAction, useNarrow } from '@/ui'
import { ScheduleTabs } from './calendar'
import { Measuring } from './rotation'

const clamp = (n: number, a: number, b: number) => Math.max(a, Math.min(b, n))
/** Quiet at night and early in the morning, more in the afternoon; Friday and Saturday nights are loud. */
const ready = () =>
  Array.from({ length: 7 }, (_, d) => {
    const loud = d === 4 || d === 5
    const late = d === 5 || d === 6 // the night before goes on after midnight
    return [late ? 80 : 30, late ? 65 : 20, late ? 45 : 15, 15, 15, 20, 30, 40, 50, 55, 55, 60, 60, 55, 50, 55, 60, 65, loud ? 75 : 70, loud ? 80 : 65, loud ? 85 : 60, loud ? 95 : 50, loud ? 95 : 40, loud ? 90 : 35]
  })
const words = (n: number) => t(n < 20 ? 'energy_very_calm' : n < 40 ? 'energy_calm' : n < 60 ? 'energy_in_between' : n < 80 ? 'energy_lively' : 'energy_charged')

/** The curve of a day: a finger draws it, and with the keyboard each hour is a slider. */
function Curve({ hours, played, hour, onHour, onChange, disabled, day }: { hours: number[]; played: { from: number; to: number; energy: number; name: string }[]; hour: number; onHour: (h: number) => void; onChange: (h: number[]) => void; disabled: boolean; day: string }) {
  const box = useRef<HTMLDivElement>(null)
  const last = useRef<{ h: number; n: number } | null>(null)
  const now = useRef(hours)
  now.current = hours
  const narrow = useNarrow()
  const draw = (e: PointerEvent) => {
    const b = box.current!.getBoundingClientRect()
    const h = clamp(Math.floor(((e.clientX - b.left) / b.width) * 24), 0, 23)
    const n = Math.round(clamp(100 - ((e.clientY - b.top) / b.height) * 100, 0, 100))
    const from = last.current ?? { h, n }
    const next = [...now.current]
    // A quick finger jumps over some hours: they take the line between the two it touched.
    const step = h >= from.h ? 1 : -1
    for (let i = from.h; i !== h + step; i += step) next[i] = i === h ? n : Math.round(from.n + ((n - from.n) * (i - from.h)) / (h - from.h))
    last.current = { h, n }
    now.current = next
    onHour(h)
    onChange(next)
  }
  const key = (e: KeyboardEvent, h: number) => {
    const go: Record<string, number> = { ArrowLeft: h - 1, ArrowRight: h + 1, Home: 0, End: 23 }
    const by: Record<string, number> = { ArrowUp: 5, ArrowDown: -5, PageUp: 20, PageDown: -20 }
    if (e.key in go) {
      e.preventDefault()
      box.current?.querySelector<HTMLElement>(`[data-h="${clamp(go[e.key], 0, 23)}"]`)?.focus()
    } else if (e.key in by && !disabled) {
      e.preventDefault()
      onChange(hours.map((n, i) => (i === h ? clamp(n + by[e.key], 0, 100) : n)))
    }
  }
  const x = (h: number) => (h / 24) * 240
  const line = hours.map((n, h) => `${h ? 'L' : 'M'}${x(h + 0.5)} ${100 - n}`).join('')
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2">
      <div className="flex flex-col justify-between py-1 text-right text-xs text-muted">
        <span>{t('energy_charged')}</span>
        <span>{t('energy_calm')}</span>
      </div>
      <div
        ref={box}
        role="group"
        aria-label={t('the_energy_of_day', { day })}
        className={`relative h-56 touch-none rounded-ctl bg-sunken select-none sm:h-72 ${disabled ? '' : 'cursor-crosshair'}`}
        onPointerDown={(e) => {
          if (disabled || e.button > 0) return
          e.currentTarget.setPointerCapture(e.pointerId)
          last.current = null
          draw(e)
        }}
        onPointerMove={(e) => e.currentTarget.hasPointerCapture(e.pointerId) && draw(e)}
        onLostPointerCapture={() => (last.current = null)}
      >
        <svg viewBox="0 0 240 100" preserveAspectRatio="none" aria-hidden className="absolute inset-0 size-full overflow-visible">
          {[25, 50, 75].map((n) => (
            <line key={n} x1={0} x2={240} y1={n} y2={n} stroke="var(--c-line)" strokeWidth={1} vectorEffect="non-scaling-stroke" />
          ))}
          <path d={`M0 ${100 - hours[0]}${line.replace('M', 'L')}L240 ${100 - hours[23]}L240 100L0 100Z`} fill="var(--c-brand)" fillOpacity={0.16} />
          {played.map((p, i) => (
            <line key={i} x1={x(p.from)} x2={Math.max(x(p.from) + 0.6, x(p.to) - 0.2)} y1={100 - p.energy} y2={100 - p.energy} stroke="var(--c-amber)" strokeWidth={4} vectorEffect="non-scaling-stroke">
              <title>{p.name}</title>
            </line>
          ))}
          <path d={`M0 ${100 - hours[0]}${line.replace('M', 'L')}L240 ${100 - hours[23]}`} fill="none" stroke="var(--c-brand)" strokeWidth={3} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
        </svg>
        {hours.map((n, h) => (
          <span
            key={h}
            data-h={h}
            role="slider"
            tabIndex={h === hour ? 0 : -1}
            aria-label={hourMark(h)}
            aria-orientation="vertical"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={n}
            aria-valuetext={`${n}, ${words(n)}`}
            aria-disabled={disabled || undefined}
            onFocus={() => onHour(h)}
            onKeyDown={(e) => key(e, h)}
            className={`pointer-events-none absolute -translate-x-1/2 translate-y-1/2 rounded-full border-2 border-surface ${h === hour ? 'size-4 bg-ink' : 'size-2.5 bg-brand'}`}
            style={{ left: `${((h + 0.5) / 24) * 100}%`, bottom: `${n}%` }}
          />
        ))}
      </div>
      <span />
      <div aria-hidden className="relative mt-1 h-5 text-xs text-muted">
        {Array.from({ length: 24 }, (_, h) => h % (narrow ? 6 : 3) === 0 && (
          <span key={h} className="num absolute -translate-x-1/2" style={{ left: `${((h + 0.5) / 24) * 100}%` }}>
            {hourTick(h)}
          </span>
        ))}
      </div>
    </div>
  )
}

export function EnergyPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const on = usePreview()
  const can = s.can('playlists')
  const tz = s.overview?.station.timezone
  const today = wall(new Date(), tz)
  const weekday = (new Date(today.slice(0, 10) + 'T12:00:00Z').getUTCDay() + 6) % 7
  const q = useQuery({ queryKey: [s.id, 'energy'], queryFn: () => api.get<EnergyState>(s.base + '/energy'), refetchInterval: (x) => (x.state.data?.enabled && x.state.data.measured.done < x.state.data.measured.total ? 15_000 : false) })
  const [v, setV] = useState<{ enabled: boolean; days: number[][] } | null>(null)
  const [dirty, setDirty] = useState(false)
  const [day, setDay] = useState(weekday)
  const [hour, setHour] = useState(Number(today.slice(11, 13)))
  useEffect(() => {
    if (q.data && !dirty) setV({ enabled: q.data.enabled, days: q.data.saved ? q.data.days : ready() })
  }, [q.data]) // eslint-disable-line
  useLeave(dirty)
  // The last time it was that day of the week: today counts, as far as it has got.
  const date = new Date(Date.parse(today.slice(0, 10) + 'T12:00:00Z') - ((weekday - day + 7) % 7) * 86_400_000).toISOString().slice(0, 10)
  const heard = useQuery({ queryKey: [s.id, 'energy-played', date], queryFn: () => api.get<PlayedEnergy[]>(`${s.base}/energy/played${qs({ day: date })}`) }).data ?? []
  const set = (o: Partial<{ enabled: boolean; days: number[][] }>) => {
    setV((x) => ({ ...x!, ...o }))
    setDirty(true)
  }
  const put = (hours: number[]) => setV((x) => (setDirty(true), { ...x!, days: x!.days.map((h, d) => (d === day ? hours : h)) }))
  const save = () =>
    run('save', async () => {
      const r = await api.put<EnergyState>(s.base + '/energy', v)
      setDirty(false)
      qc.setQueryData([s.id, 'energy'], r)
      for (const k of ['queue', 'overview', 'rehearsal', 'joints']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    }, t('saved'))
  const clockOf = (at: string) => {
    const w = wall(new Date(at), tz)
    return Number(w.slice(11, 13)) + Number(w.slice(14, 16)) / 60
  }
  const marks = heard.filter((x) => x.energy >= 0).map((x) => ({ from: clockOf(x.at), to: Math.min(24, clockOf(x.at) + x.seconds / 3600), energy: x.energy, name: songLabel(x) }))
  const then = marks.filter((x) => Math.floor(x.from) === hour)
  const wanted = v?.days[day]
  return (
    <Page title={t('schedule')} intro={t('draw_how_the_day_should_go')}>
      <ScheduleTabs />
      {q.error ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !v || !q.data || !wanted ? (
        <Loading />
      ) : !q.data.measured.total ? (
        <Panel>
          <Empty icon={<Activity />} title={t('no_playlist_with_tracks_yet')} action={<LinkButton variant="primary" to={s.link('playlists')}>{t('open_the_playlists')}</LinkButton>}>
            {t('the_curve_chooses_among_the_tracks_of_the_playlists')}
          </Empty>
        </Panel>
      ) : (
        <>
          <Panel>
            <div className="grid gap-5">
              <Switch checked={v.enabled} disabled={!can} onChange={(b) => set({ enabled: b })} label={t('the_music_follows_the_curve')} help={t('the_music_follows_the_curve_help')} />
              <Segmented label={t('day')} value={String(day)} onChange={(d) => setDay(Number(d))} options={DAYS.map((d, i) => ({ value: String(i), label: <><span aria-hidden className="sm:hidden">{d.slice(0, 3)}</span><span className="max-sm:sr-only">{d}</span></> }))} />
              <Curve hours={wanted} played={marks} hour={hour} onHour={setHour} onChange={put} disabled={!can} day={DAYS[day]} />
              <div className="grid gap-1 text-sm" aria-live="polite">
                <p>
                  <strong>{hourRange(Date.UTC(2024, 0, 1, hour), Date.UTC(2024, 0, 1, hour + 1), 'UTC')}</strong>: {t('you_ask_for_n', { n: wanted[hour], word: words(wanted[hour]) })}{' '}
                  {!!then.length && t('it_played_n', { day: dayShort(date + 'T12:00:00Z', 'UTC'), n: Math.round(then.reduce((a, x) => a + x.energy, 0) / then.length), songs: then.slice(0, 3).map((x) => x.name).join('; ') })}
                </p>
                <p className="text-note text-muted">
                  {t(can ? 'draw_with_a_finger' : 'only_to_look_at')} {t(marks.length ? 'the_short_lines_are_what_played' : heard.length ? 'what_played_is_not_measured_yet' : 'nothing_played_that_day', { day: dayShort(date + 'T12:00:00Z', 'UTC') })}
                </p>
              </div>
              {can && (
                <div className="flex flex-wrap items-center gap-2">
                  <Button variant="primary" icon={<Save className="size-4" />} disabled={!dirty || busy === 'save'} onClick={() => void save()}>
                    {t('save')}
                  </Button>
                  <Button onClick={() => set({ days: v.days.map(() => [...wanted]) })}>{t('the_same_every_day')}</Button>
                  <Button onClick={() => set({ days: v.days.map((h, d) => (d < 5 ? [...wanted] : h)) })}>{t('the_same_monday_to_friday')}</Button>
                  <Button onClick={() => set({ days: ready() })}>{t('the_ready_made_week')}</Button>
                </div>
              )}
              {q.data.enabled && <Measuring m={q.data.measured} />}
            </div>
          </Panel>
          {!!q.data.samples.length && (
            <Panel title={t('what_calm_and_charged_mean_here')}>
              <p className="mb-4 max-w-[68ch] text-sm text-muted">{t('what_calm_and_charged_mean_help')}</p>
              <div className="grid gap-6 md:grid-cols-3">
                {q.data.samples.map((l, i) => (
                  <div key={i}>
                    <h3 className="mb-1 text-sm font-bold">{t(i === 0 ? 'the_calmest' : i === 1 ? 'in_the_middle' : 'the_most_charged')}</h3>
                    <ul>
                      {l.map((x) => {
                        const src = `/api${s.base}/media/${x.media_id}/audio`
                        return (
                          <li key={x.media_id} className="flex items-center gap-2 border-b border-line/60 py-1.5 last:border-0">
                            <IconButton label={t(on.is(src) ? 'pause_name' : 'listen_to_name', { name: x.title })} onClick={() => preview.toggle({ src, title: songLabel(x) })}>
                              {on.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />}
                            </IconButton>
                            <span className="min-w-0 flex-1">
                              <span className="block truncate text-sm font-semibold">{x.title}</span>
                              <span className="block truncate text-note text-muted">{x.artist || t('unknown_artist')}</span>
                            </span>
                            <span className="num text-note text-muted">{Math.round(x.energy)}</span>
                          </li>
                        )
                      })}
                    </ul>
                  </div>
                ))}
              </div>
            </Panel>
          )}
        </>
      )}
    </Page>
  )
}
