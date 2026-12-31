import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Plus } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { addDays, date, hour, hourMark, hourRange, isoDay } from '@/lib/format'
import { useScale } from '@/lib/size'
import { useNow, useStation } from '@/lib/station'
import type { CalItem, Playlist, Slot } from '@/lib/types'
import { Button, ErrorBox, Field, FormDialog, IconButton, Page, Select, Tabs, cx, useNarrow } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { PlaylistForm } from '@/ui/playlist-form'
import { ScheduleEditor, newSlot } from '@/ui/schedule-editor'

/** Day (YYYY-MM-DD) and minutes since midnight in the station's time zone. */
function local(time: string | number, tz?: string) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(time)).map((x) => [x.type, x.value]))
  return { day: `${p.year}-${p.month}-${p.day}`, min: Number(p.hour) * 60 + Number(p.minute) }
}
const monday = (d: Date) => addDays(new Date(d.getFullYear(), d.getMonth(), d.getDate()), -((d.getDay() + 6) % 7))

interface Box {
  it: CalItem
  top: number
  bottom: number
  lane: number
  lanes: number
}
/** Puts overlapping shows side by side. */
function layout(items: { it: CalItem; top: number; bottom: number }[]): Box[] {
  const out: Box[] = []
  let group: Box[] = []
  let end = -1
  const flush = () => {
    const n = Math.max(0, ...group.map((g) => g.lane + 1))
    group.forEach((g) => (g.lanes = n))
    out.push(...group)
    group = []
  }
  for (const x of [...items].sort((a, b) => a.top - b.top || b.bottom - a.bottom)) {
    if (x.top >= end) flush()
    let lane = 0
    while (group.some((g) => g.lane === lane && g.bottom > x.top)) lane++
    group.push({ ...x, lane, lanes: 1 })
    end = Math.max(end, x.bottom)
  }
  flush()
  return out
}

/** The schedule has three sides: when, what in an hour, and how it would sound. */
export function ScheduleTabs() {
  const s = useStation()
  return (
    <Tabs
      items={[
        { to: s.link('schedule'), label: t('calendar'), end: true },
        { to: s.link('schedule/clock'), label: t('clock_of_the_radio') },
        { to: s.link('schedule/rehearsal'), label: t('dress_rehearsal') },
      ]}
    />
  )
}

export function CalendarPage() {
  const H = Math.round(44 * useScale()) // height of one hour
  const s = useStation()
  const nav = useNavigate()
  const tz = s.overview?.station.timezone
  const [week, setWeek] = useState(() => monday(new Date()))
  const now = useNow(30_000)
  const narrow = useNarrow() // seven columns do not fit on a phone: one day at a time, picked from the row above
  const [day, setDay] = useState((new Date().getDay() + 6) % 7)
  const days = Array.from({ length: 7 }, (_, i) => addDays(week, i))
  const q = useQuery({ queryKey: [s.id, 'calendar', isoDay(week)], queryFn: () => api.get<CalItem[]>(`${s.base}/calendar${qs({ from: isoDay(week), to: isoDay(days[6]) })}`), placeholderData: keepPreviousData })
  const pls = usePlaylists().data ?? []
  const [edit, setEdit] = useState<Playlist | null>(null)
  const [add, setAdd] = useState<Slot | null>(null)
  const can = s.can('playlists')
  const scroll = useRef<HTMLDivElement>(null)
  useEffect(() => {
    scroll.current?.scrollTo({ top: 6.5 * H })
  }, [H])

  const cols = useMemo(
    () =>
      days.map((d) => {
        const key = isoDay(d)
        const list: { it: CalItem; top: number; bottom: number }[] = []
        for (const it of q.data ?? []) {
          const a = local(it.start, tz)
          const b = local(it.end, tz)
          if (a.day > key || b.day < key || (b.day === key && b.min === 0 && a.day < key)) continue
          const top = a.day < key ? 0 : a.min
          const bottom = it.point ? top + 26 : b.day > key ? 1440 : b.min
          if (it.point && a.day !== key) continue
          list.push({ it, top, bottom: Math.max(bottom, top + 26) })
        }
        return layout(list)
      }),
    [q.data, week, tz], // eslint-disable-line
  )
  const today = local(now, tz)
  const open = (it: CalItem) => {
    if (it.kind === 'streamer') nav(s.link('djs'))
    else if (it.kind === 'shared') nav(s.link('shows'))
    else setEdit(pls.find((p) => p.id === it.id) ?? null)
  }
  return (
    <Page
      wide
      title={t('schedule')}
      intro={t('time_slots_for_playlists_and_djs')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(newSlot())}>
            {t('schedule_a_playlist')}
          </Button>
        )
      }
    >
      <ScheduleTabs />
      <div className="flex flex-wrap items-center gap-2">
        <IconButton label={t('previous_week')} onClick={() => setWeek(addDays(week, -7))}>
          <ChevronLeft className="size-5" />
        </IconButton>
        <h2 className="text-center text-base font-bold sm:min-w-52">
          {date(week, { day: 'numeric', month: week.getMonth() === days[6].getMonth() ? undefined : 'long' })} – {date(days[6], { day: 'numeric', month: 'long', year: 'numeric' })}
        </h2>
        <IconButton label={t('next_week')} onClick={() => setWeek(addDays(week, 7))}>
          <ChevronRight className="size-5" />
        </IconButton>
        <Button
          small
          onClick={() => {
            setWeek(monday(new Date()))
            setDay((new Date().getDay() + 6) % 7)
          }}
        >
          {t('today')}
        </Button>
        <span className="ml-auto text-note text-muted">{t('time_zone_zone', { zone: tz })}</span>
      </div>
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <div className="overflow-hidden rounded-panel bg-surface">
        {narrow && (
          <div role="group" aria-label={t('day')} className="grid grid-cols-7 gap-1 border-b border-line p-2">
            {days.map((d, i) => (
              <button key={+d} type="button" aria-pressed={i === day} onClick={() => setDay(i)} className={cx('grid justify-items-center gap-0.5 rounded-ctl py-1.5 text-xs font-medium', i === day ? 'bg-brand text-on-brand' : isoDay(d) === today.day ? 'text-brand-ink' : 'text-muted')}>
                {date(d, { weekday: 'short' })}
                <span className="num text-base leading-none font-bold">{d.getDate()}</span>
                <span className={cx('h-1 w-3 rounded-full', cols[i].length ? 'bg-current opacity-60' : 'bg-transparent')} />
              </button>
            ))}
          </div>
        )}
        <div ref={scroll} className="max-h-[70dvh] overflow-auto">
          <div className={cx('grid', narrow ? 'grid-cols-[3.2rem_minmax(0,1fr)]' : 'min-w-[46rem] grid-cols-[3.2rem_repeat(7,1fr)]')}>
            {!narrow && <div className="sticky top-0 left-0 z-20 border-b border-line bg-surface" />}
            {(narrow ? [] : days).map((d) => (
              <div key={+d} className={cx('sticky top-0 z-10 border-b border-l border-line bg-surface px-2 py-2.5 text-note', isoDay(d) === today.day ? 'font-bold' : 'text-muted')}>
                {date(d, { weekday: 'short' })} <span className={cx('num ml-0.5', isoDay(d) === today.day && 'rounded-full bg-brand px-1.5 py-0.5 text-on-brand')}>{d.getDate()}</span>
              </div>
            ))}
            <div className="relative" style={{ height: 24 * H }}>
              {Array.from({ length: 23 }, (_, h) => (
                <span key={h} className="num absolute right-2 -translate-y-1/2 text-xs text-muted" style={{ top: (h + 1) * H }}>
                  {hourMark(h + 1)}
                </span>
              ))}
            </div>
            {cols.map((boxes, i) => narrow && i !== day ? null : (
              <div key={i} className="relative border-l border-line" style={{ height: 24 * H, backgroundImage: `repeating-linear-gradient(to bottom, transparent 0 ${H - 1}px, color-mix(in srgb, var(--c-line) 60%, transparent) ${H - 1}px ${H}px)` }}>
                {can &&
                  Array.from({ length: 24 }, (_, h) => (
                    <button
                      key={h}
                      type="button"
                      tabIndex={-1}
                      aria-label={t('schedule_day_at_time', { day: date(days[i], { weekday: 'long' }), time: h })}
                      onClick={() => setAdd(newSlot({ start_time: h * 100, end_time: ((h + 1) % 24) * 100, days: [i + 1] }))}
                      className="group absolute inset-x-0 grid place-items-center text-muted hover:bg-brand-soft/50"
                      style={{ top: h * H, height: H - 1 }}
                    >
                      <Plus className="size-4 opacity-0 group-hover:opacity-100" />
                    </button>
                  ))}
                {boxes.map((b) => {
                  const c = b.it.kind === 'streamer' ? '#e0352b' : b.it.kind === 'shared' ? '#7a4fd0' : b.it.color || '#2f6f73'
                  return (
                    <button
                      key={b.it.kind + (b.it.item_id || b.it.id) + b.top}
                      type="button"
                      title={`${b.it.title}, ${b.it.point ? t('at_time', { time: hour(b.it.start, tz) }) : hourRange(b.it.start, b.it.end, tz)}${b.it.enabled ? '' : t('off_in_brackets')}`}
                      onClick={() => open(b.it)}
                      className={cx('absolute overflow-hidden rounded-[4px] border-t-[3px] px-1.5 py-0.5 text-left text-xs leading-tight transition hover:brightness-95 dark:hover:brightness-125', !b.it.enabled && 'opacity-45')}
                      style={{ top: (b.top / 60) * H + 1, height: ((b.bottom - b.top) / 60) * H - 2, left: `calc(${(b.lane / b.lanes) * 100}% + 2px)`, width: `calc(${100 / b.lanes}% - 4px)`, borderColor: c, background: `color-mix(in srgb, ${c} 24%, var(--c-surface))` }}
                    >
                      <span className="narrow block truncate font-bold">{b.it.title}</span>
                      {b.bottom - b.top > 50 && (
                        <span className="narrow num block truncate text-ink/75">
                          {b.it.kind === 'streamer' ? 'DJ, ' : ''}
                          {hourRange(b.it.start, b.it.end, tz)}
                        </span>
                      )}
                    </button>
                  )
                })}
                {isoDay(days[i]) === today.day && <span className="pointer-events-none absolute inset-x-0 h-0.5 bg-lamp" style={{ top: (today.min / 60) * H }} />}
              </div>
            ))}
          </div>
        </div>
      </div>
      {edit && <PlaylistForm p={edit} tab="when" onClose={() => setEdit(null)} />}
      {add && <AddSlot slot={add} pls={pls} onClose={() => setAdd(null)} />}
    </Page>
  )
}

function AddSlot({ slot, pls, onClose }: { slot: Slot; pls: Playlist[]; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [v, setV] = useState([slot])
  const [id, setId] = useState(0)
  const [create, setCreate] = useState(false)
  if (create) return <PlaylistForm p={{ schedule: v }} onClose={onClose} />
  const cur = pls.find((p) => p.id === id)
  return (
    <FormDialog
      open
      title={t('schedule_a_playlist')}
      action={t('add_to_the_schedule')}
      onClose={onClose}
      extra={<Button onClick={() => setCreate(true)}>{t('create_a_new_one')}</Button>}
      onSubmit={async () => {
        if (!cur) throw new Error(t('choose_the_playlist'))
        await api.put(`${s.base}/playlists/${id}`, { ...cur, schedule: [...cur.schedule, ...v] })
        for (const k of ['playlists', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        onClose()
      }}
    >
      <Field label={t('playlist')} help={cur?.schedule.length ? t('it_already_has_count_this_one', { count: plural(cur.schedule.length, 'n_time_slots') }) : cur ? t('its_now_in_rotation_all_day') : undefined}>
        <Select value={id} onChange={(e) => setId(Number(e.target.value))} autoFocus>
          <option value={0}>{t('choose')}</option>
          {pls.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      </Field>
      <ScheduleEditor value={v} onChange={setV} />
    </FormDialog>
  )
}
