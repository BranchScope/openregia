import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Disc3, Download, Pause, Play } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qs } from '@/lib/api'
import { addDays, bytes, date, day as dayName, hourMark, hourSec, isoDay, span, wall } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { TextId } from '@/lib/i18n'
import { preview, usePreview, usePreviewTime } from '@/lib/player'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, IconButton, Input, Loading, Notice, NumberInput, Page, Panel, Select, Switch, cx, toast, useAction } from '@/ui'

interface Part {
  id: number
  begins: string
  ends: string
  size: number
}
interface Day {
  settings: { on: boolean; format: 'opus' | 'mp3'; kbps: number; days: number; storage_id: number }
  changes: boolean
  now: { state: '' | 'on' | 'waiting' | 'full' | 'failing'; first: string | null; size: number; late: number }
  from: string
  to: string
  parts: Part[]
  holes: { from: string; to: string }[]
  stores: { id: number; name: string; free: number | null }[]
  kbps: number[]
}

const STATE: Record<string, TextId> = { on: 'everything_on_air_is_recorded', waiting: 'nothing_is_going_on_air_now', full: 'the_disk_is_nearly_full_so_it_stopped', failing: 'the_file_cannot_be_written' }
const ms = (x: string) => new Date(x).getTime()

/** Everything that went on air, hour by hour. Only who has the permission for it gets here. */
export function OnAirPage() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const today = wall(new Date(), tz).slice(0, 10)
  const [picked, pick] = useState('')
  const on = picked || today
  const q = useQuery({ queryKey: [s.id, 'air', on], queryFn: () => api.get<Day>(s.base + '/air' + qs({ day: on })), placeholderData: keepPreviousData, refetchInterval: on === today && 30_000 })
  const d = q.data
  return (
    <Page title={t('record_of_the_air')} intro={t('record_of_the_air_intro')}>
      {q.error && !d ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !d ? (
        <Loading />
      ) : (
        <>
          {d.now.state && d.now.state !== 'on' && <Notice tone={d.now.state === 'waiting' ? 'brand' : 'lamp'}>{t(STATE[d.now.state])}</Notice>}
          {d.now.late > 0 && <Notice tone="amber">{plural(d.now.late, 'n_hours_wait_for_the_storage')}</Notice>}
          {d.now.first ? (
            <Listen key={on} d={d} on={on} today={today} tz={tz} pick={pick} />
          ) : (
            <Panel>
              <Empty icon={<Disc3 />} title={t('nothing_recorded_on_air_yet')}>
                {t(d.settings.on ? 'the_first_minutes_will_be_here_soon' : 'turn_it_on_below')}
              </Empty>
            </Panel>
          )}
          {d.changes && <Setup key={JSON.stringify(d.settings)} d={d} />}
        </>
      )}
    </Page>
  )
}

function Listen({ d, on, today, tz, pick }: { d: Day; on: string; today: string; tz?: string; pick: (d: string) => void }) {
  const s = useStation()
  const { busy, run } = useAction()
  const pv = usePreview()
  const { at } = usePreviewTime()
  const [from, setFrom] = useState(() => (d.parts.length ? wall(new Date(Math.max(ms(d.parts[0].begins), ms(d.from))), tz).slice(11) : '12:00') + ':00')
  const [to, setTo] = useState('')
  const src = (id: number) => `/api${s.base}/air/${id}/sound`
  const heard = d.parts.find((p) => pv.track?.src === src(p.id))
  const first = wall(new Date(d.now.first!), tz).slice(0, 10)
  const length = ms(d.to) - ms(d.from)
  const place = (x: number) => `${Math.min(Math.max((x - ms(d.from)) / length, 0), 1) * 100}%`
  const play = (p: Pick<Part, 'id' | 'begins'>, offset = 0) => {
    const next = d.parts[d.parts.findIndex((x) => x.id === p.id) + 1]
    preview.stop()
    preview.toggle({ src: src(p.id), title: `${dayName(p.begins, tz)}, ${hourSec(p.begins, tz)}`, from: offset, onEnd: () => next && play(next), onFail: () => toast(t('this_browser_cannot_play_it'), 'error') })
  }
  const listen = (clock: string) =>
    run('listen', async () => {
      if (!document.createElement('audio').canPlayType('audio/ogg; codecs=opus') && d.settings.format === 'opus') {
        preview.stop()
        const end = new Date(Date.parse(`1970-01-01T${clock.padEnd(8, ':00')}Z`) + 3600_000).toISOString().slice(11, 19)
        return preview.toggle({ src: `/api${s.base}/air/piece${qs({ day: on, from: clock, to: end, listen: 1 })}`, title: `${dayName(d.from, tz)}, ${clock}` })
      }
      const m = await api.get<{ id: number; begins: string; offset: number }>(s.base + '/air/moment' + qs({ day: on, at: clock }))
      play(m, m.offset)
    })
  const move = (n: number) => pick(isoDay(addDays(new Date(on + 'T12:00'), n)))
  return (
    <Panel
      title={date(d.from, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: tz })}
      actions={
        <div className="flex items-center gap-1">
          <IconButton label={t('the_day_before')} disabled={on <= first} onClick={() => move(-1)}>
            <ChevronLeft className="size-4" />
          </IconButton>
          <Input type="date" aria-label={t('day')} className="w-auto" min={first} max={today} value={on} onChange={(e) => e.target.value && pick(e.target.value)} />
          <IconButton label={t('the_day_after')} disabled={on >= today} onClick={() => move(1)}>
            <ChevronRight className="size-4" />
          </IconButton>
        </div>
      }
    >
      <div className="grid gap-6">
        <div>
          <div
            className="relative h-10 cursor-pointer overflow-hidden rounded-ctl bg-sunken"
            aria-hidden
            onClick={(e) => {
              const box = e.currentTarget.getBoundingClientRect()
              const clock = new Date(ms(d.from) + ((e.clientX - box.left) / box.width) * length).toLocaleTimeString('en-GB', { timeZone: tz })
              setFrom(clock)
              void listen(clock)
            }}
          >
            {d.parts.map((p) => (
              <span key={p.id} className={cx('absolute inset-y-0 border-l border-surface', p === heard ? 'bg-brand' : 'bg-brand/45')} style={{ left: place(ms(p.begins)), width: `calc(${place(ms(p.ends))} - ${place(ms(p.begins))})` }} />
            ))}
            {d.holes.map((h) => (
              <span key={h.from} className="absolute inset-y-0 min-w-0.5 bg-lamp" style={{ left: place(ms(h.from)), width: `calc(${place(ms(h.to))} - ${place(ms(h.from))})` }} />
            ))}
            {heard && <span className="absolute inset-y-0 w-0.5 bg-ink" style={{ left: place(ms(heard.begins) + at * 1000) }} />}
          </div>
          <div className="mt-1 flex justify-between text-note text-muted" aria-hidden>
            {[0, 6, 12, 18, 24].map((h) => (
              <span key={h}>{hourMark(h % 24)}</span>
            ))}
          </div>
          <p className="mt-2 text-sm" role="status">
            {heard ? t('you_are_hearing_time', { time: hourSec(ms(heard.begins) + at * 1000, tz) }) : d.parts.length ? t('click_a_point_or_write_the_time') : t('nothing_was_recorded_that_day')}
          </p>
        </div>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (pv.playing && heard) preview.stop()
            else void listen(from)
          }}
        >
          <Field label={t('from_the_time')}>
            <Input type="time" step={1} required value={from} onChange={(e) => setFrom(e.target.value)} className="w-auto" />
          </Field>
          <Button type="submit" variant="primary" busy={busy === 'listen'} disabled={!d.parts.length} icon={pv.playing && heard ? <Pause className="size-4" /> : <Play className="size-4" />}>
            {t(pv.playing && heard ? 'stop_listening' : 'listen_from_here')}
          </Button>
          <Field label={t('to_the_time')}>
            <Input type="time" step={1} value={to} onChange={(e) => setTo(e.target.value)} className="w-auto" />
          </Field>
          <Button
            type="button"
            disabled={!to || !d.parts.length}
            busy={busy === 'piece'}
            icon={<Download className="size-4" />}
            onClick={() =>
              void run('piece', async () => {
                const url = `/api${s.base}/air/piece${qs({ day: on, from, to })}`
                const r = await fetch(url, { method: 'HEAD' })
                if (!r.ok) await api.get(url.slice(4)) // for the words of the error
                location.href = url
              })
            }
          >
            {t('download_the_piece')}
          </Button>
        </form>
        <p className="text-note text-muted">{t('a_piece_is_an_mp3')}</p>
        {d.holes.length > 0 && (
          <div>
            <h3 className="mb-2 text-sm font-semibold">{t('times_not_recorded')}</h3>
            <ul className="grid gap-1 text-sm sm:grid-cols-2">
              {d.holes.map((h) => (
                <li key={h.from} className="num">
                  {hourSec(h.from, tz)} – {hourSec(h.to, tz)} <span className="text-muted">({span((ms(h.to) - ms(h.from)) / 1000)})</span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </Panel>
  )
}

function Setup({ d }: { d: Day }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [v, set] = useState(d.settings)
  const store = d.stores.find((x) => x.id === v.storage_id)
  const needs = (v.kbps * 1000 * 86400 * v.days) / 8
  const room = (store?.free ?? Infinity) + d.now.size
  useEffect(() => set(d.settings), [d.settings])
  return (
    <Panel title={t('how_it_is_recorded')}>
      <form
        className="grid max-w-3xl gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          void run('save', () => api.put(s.base + '/air', v).then(() => Promise.all([qc.invalidateQueries({ queryKey: [s.id, 'air'] }), qc.invalidateQueries({ queryKey: [s.id, 'sleep'] })])), t('saved'))
        }}
      >
        <Switch checked={v.on} onChange={(on) => set({ ...v, on })} label={t('record_everything_on_air')} help={t('a_file_an_hour_day_and_night')} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('format')}>
            <Select value={v.format} onChange={(e) => set({ ...v, format: e.target.value as 'opus' })}>
              <option value="opus">{t('opus_sounds_better')}</option>
              <option value="mp3">{t('mp3_opens_everywhere')}</option>
            </Select>
          </Field>
          <Field label={t('quality')}>
            <Select value={v.kbps} onChange={(e) => set({ ...v, kbps: Number(e.target.value) })}>
              {d.kbps.map((k) => (
                <option key={k} value={k}>
                  {k} kbps
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('keep_it_for')} help={t('older_hours_are_deleted')}>
            <NumberInput min={1} max={3660} value={v.days} unit={t('days_lowercase')} onValue={(n) => set({ ...v, days: n ?? 1 })} />
          </Field>
          <Field label={t('where_it_is_kept')}>
            <Select value={v.storage_id} onChange={(e) => set({ ...v, storage_id: Number(e.target.value) })}>
              {d.stores.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <div className="grid gap-1 text-sm">
          <p>
            {t('it_takes_size_a_day', { day: bytes(needs / v.days), all: bytes(needs) })} {store && (store.free != null ? t('the_disk_has_free', { free: bytes(store.free) }) : t('that_storage_is_elsewhere'))}
          </p>
          {needs > room * 0.9 && <p className="font-semibold text-lamp">{t('there_is_not_enough_room_for_it')}</p>}
          {d.now.size > 0 && <p className="text-muted">{t('recorded_so_far', { size: bytes(d.now.size) })}</p>}
        </div>
        <div>
          <Button type="submit" variant="primary" busy={busy === 'save'} disabled={JSON.stringify(v) === JSON.stringify(d.settings)}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Panel>
  )
}
