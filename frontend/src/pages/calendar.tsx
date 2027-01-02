import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Drama, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { resting } from '@/lib/breaks'
import { addDays, date, dateOf, hour, hourMark, hourRange, isoDay, timeOfDay, timeRange } from '@/lib/format'
import { useScale } from '@/lib/size'
import { useNow, useStation } from '@/lib/station'
import type { CalItem, Playlist, Slot } from '@/lib/types'
import { Button, ErrorBox, Field, FormDialog, IconButton, LinkButton, Notice, Page, Select, Tabs, Tag, cx, useNarrow } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { PlaylistForm, allDay, named } from '@/ui/playlist-form'
import { ScheduleEditor, newSlot } from '@/ui/schedule-editor'
import { SeasonNote } from '@/ui/season-note'

/** Day (YYYY-MM-DD) and minutes since midnight in the station's time zone. */
function local(time: string | number, tz?: string) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(new Date(time)).map((x) => [x.type, x.value]))
  return { day: `${p.year}-${p.month}-${p.day}`, min: Number(p.hour) * 60 + Number(p.minute) }
}
const monday = (d: Date) => addDays(new Date(d.getFullYear(), d.getMonth(), d.getDate()), -((d.getDay() + 6) % 7))
const atMin = (m: number) => Math.floor(m / 60) * 100 + (m % 60)
/** What to propose in an empty stretch: its first two hours, or the evening if the whole day is empty. */
const twoHours = (from: number, to: number) => {
  const at = to - from === 1440 ? 1200 : from
  return { start_time: atMin(at), end_time: atMin(Math.min(at + 120, to)) % 2400 }
}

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
        { to: s.link('schedule/seasons'), label: t('special_periods') },
        { to: s.link('schedule/test'), label: t('test_channel') },
        { to: s.link('schedule/rotation'), label: t('the_rotation_tab') },
        { to: s.link('schedule/energy'), label: t('the_energy_of_the_day') },
        { to: s.link('schedule/transitions'), label: t('the_transitions_tab') },
        { to: s.link('schedule/week'), label: t('a_week_in_ten_minutes') },
      ]}
    />
  )
}

/** A day on a phone: what is planned, and what plays in between. */
function Day({ boxes, free, now, open, add }: { boxes: Box[]; free: string; now: number; open: (it: CalItem) => void; add?: (from: number, to: number) => void }) {
  const rows: { from: number; to: number; it?: CalItem }[] = []
  let at = 0
  for (const b of [...boxes].sort((x, y) => x.top - y.top)) {
    if (b.top > at) rows.push({ from: at, to: b.top })
    rows.push({ from: b.top, to: b.it.point ? b.top : b.bottom, it: b.it })
    at = Math.max(at, b.it.point ? b.top : b.bottom)
  }
  if (at < 1440) rows.push({ from: at, to: 1440 })
  return (
    <ul>
      {rows.map(({ from, to, it }, i) => {
        const time = from === to ? timeOfDay(from / 60) : to - from === 1440 ? t('all_day_long') : timeRange(from / 60, to / 60)
        const inside = now >= from && now < to
        const what = (
          <>
            <span className={cx('w-1.5 shrink-0 self-stretch rounded-full', !it && 'bg-sunken')} style={it && { background: colorOf(it) }} />
            <span className={cx('min-w-0 flex-1', it && !it.enabled && it.kind !== 'break' && 'opacity-60')}>
              <span className={cx('block truncate text-sm', it ? 'font-semibold' : 'text-muted')}>{it ? it.title : free || t('silence')}</span>
              <span className="num block text-note text-muted">
                {time}
                {it?.kind === 'streamer' && ', DJ'}
                {it && !it.enabled && it.kind !== 'break' && t('off_in_brackets')}
              </span>
            </span>
            {inside && <Tag tone="brand">{t('now')}</Tag>}
            {!it && add && (
              <>
                <Plus className="size-4 shrink-0 text-muted" />
                <span className="sr-only">{t('schedule_something_here')}</span>
              </>
            )}
          </>
        )
        const look = 'flex w-full items-center gap-3 px-4 py-2.5 text-left'
        return (
          <li key={i} className="border-b border-line/60 last:border-0">
            {it || add ? (
              <button type="button" className={cx(look, 'hover:bg-brand-soft/50')} onClick={() => (it ? open(it) : add!(from, to))}>
                {what}
              </button>
            ) : (
              <div className={look}>{what}</div>
            )}
          </li>
        )
      })}
    </ul>
  )
}
const colorOf = (it: CalItem) => (it.kind === 'break' ? '#6b7280' : it.kind === 'streamer' ? '#e0352b' : it.kind === 'shared' ? '#7a4fd0' : it.kind === 'event' ? '#c2410c' : it.color || '#2f6f73')

export function CalendarPage() {
  const H = Math.round(36 * useScale()) // height of one hour: the day is about as tall as a screen
  const s = useStation()
  const nav = useNavigate()
  const tz = s.overview?.station.timezone
  const now = useNow(30_000)
  const today = local(now, tz)
  const narrow = useNarrow() // seven columns do not fit on a phone: one day at a time, picked from the row above
  // The day is in the address: coming back from a playlist, the same week is there.
  const [sp, setSp] = useSearchParams()
  const chosen = /^\d{4}-\d\d-\d\d$/.test(sp.get('day') ?? '') ? sp.get('day')! : today.day
  const week = useMemo(() => monday(dateOf(chosen)), [chosen])
  const day = (dateOf(chosen).getDay() + 6) % 7
  const go = (d: Date | null) => setSp(d && isoDay(d) !== today.day ? { day: isoDay(d) } : {}, { replace: true })
  const days = Array.from({ length: 7 }, (_, i) => addDays(week, i))
  const q = useQuery({ queryKey: [s.id, 'calendar', isoDay(week)], queryFn: () => api.get<CalItem[]>(`${s.base}/calendar${qs({ from: isoDay(week), to: isoDay(days[6]) })}`).then((l) => l.map((it) => resting(it, tz))), placeholderData: keepPreviousData })
  const pls = usePlaylists().data ?? []
  const [edit, setEdit] = useState<Playlist | null>(null)
  const [add, setAdd] = useState<Slot | null>(null)
  const can = s.can('playlists')
  const rest = allDay(pls)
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
          list.push({ it, top, bottom: narrow ? bottom : Math.max(bottom, top + 26) })
        }
        return layout(list)
      }),
    [q.data, week, tz, narrow], // eslint-disable-line
  )
  // From today to two weeks: further than that the rehearsal does not go.
  const ahead = (d: string) => d >= today.day && d < isoDay(addDays(dateOf(today.day), 14))
  const rehearse = (d: string) => s.link('schedule/rehearsal') + (d === today.day ? '' : `?from=${d}T18:00&hours=6`)
  const open = (it: CalItem) => {
    if (it.season) nav(s.link('schedule/seasons'))
    else if (it.kind === 'streamer') nav(s.link('djs'))
    else if (it.kind === 'break') nav(s.link('shows'))
    else if (it.kind === 'shared') nav(s.link('shows'))
    else if (it.kind === 'event') nav(s.link('events'))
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
        <IconButton label={t('previous_week')} onClick={() => go(addDays(dateOf(chosen), -7))}>
          <ChevronLeft className="size-5" />
        </IconButton>
        <h2 className="text-center text-base font-bold sm:min-w-52">
          {date(week, { day: 'numeric', month: week.getMonth() === days[6].getMonth() ? undefined : 'long' })} – {date(days[6], { day: 'numeric', month: 'long', year: 'numeric' })}
        </h2>
        <IconButton label={t('next_week')} onClick={() => go(addDays(dateOf(chosen), 7))}>
          <ChevronRight className="size-5" />
        </IconButton>
        <Button small onClick={() => go(null)}>
          {t('today')}
        </Button>
        {ahead(chosen) && (
          <LinkButton small to={rehearse(chosen)} icon={<Drama className="size-4" />}>
            {t('see_it_track_by_track')}
          </LinkButton>
        )}
        <span className="ml-auto text-note text-muted">{t('time_zone_zone', { zone: tz })}</span>
      </div>
      <SeasonNote part="playlists" />
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {pls.length > 0 && !narrow && (rest.length ? <p className="-my-2 text-sm text-muted">{t('in_the_empty_hours', { names: named(rest) })}</p> : null)}
      {pls.length > 0 && !rest.length && <Notice tone="amber">{t('no_playlist_plays_all_day')}</Notice>}
      <div className="overflow-clip rounded-panel bg-surface">
        {narrow && (
          <div role="group" aria-label={t('day')} className="grid grid-cols-7 gap-1 border-b border-line p-2">
            {days.map((d, i) => (
              <button key={+d} type="button" aria-pressed={i === day} onClick={() => go(d)} className={cx('grid justify-items-center gap-0.5 rounded-ctl py-1.5 text-xs font-medium', i === day ? 'bg-brand text-on-brand' : isoDay(d) === today.day ? 'text-brand-ink' : 'text-muted')}>
                {date(d, { weekday: 'short' })}
                <span className="num text-base leading-none font-bold">{d.getDate()}</span>
                <span className={cx('h-1 w-3 rounded-full', cols[i].length ? 'bg-current opacity-60' : 'bg-transparent')} />
              </button>
            ))}
          </div>
        )}
        {narrow ? (
          <Day boxes={cols[day]} free={named(rest)} now={chosen === today.day ? today.min : -1} open={open} add={can ? (from, to) => setAdd(newSlot({ ...twoHours(from, to), days: [day + 1] })) : undefined} />
        ) : (
          <div className="grid grid-cols-[3.2rem_repeat(7,minmax(0,1fr))]">
            <div className="sticky top-14 z-10 border-b border-line bg-surface" />
            {days.map((d) => {
              const name = (
                <>
                  {date(d, { weekday: 'short' })} <span className={cx('num ml-0.5', isoDay(d) === today.day && 'rounded-full bg-brand px-1.5 py-0.5 text-on-brand')}>{d.getDate()}</span>
                </>
              )
              const look = cx('sticky top-14 z-10 border-b border-l border-line bg-surface px-2 py-2.5 text-note', isoDay(d) === today.day ? 'font-bold' : 'text-muted')
              return ahead(isoDay(d)) ? (
                <Link key={+d} to={rehearse(isoDay(d))} title={t('see_it_track_by_track')} className={cx(look, 'hover:text-ink hover:underline')}>
                  {name}
                </Link>
              ) : (
                <div key={+d} className={look}>
                  {name}
                </div>
              )
            })}
            <div className="relative" style={{ height: 24 * H }}>
              {Array.from({ length: 23 }, (_, h) => (
                <span key={h} className="num absolute right-2 -translate-y-1/2 text-xs text-muted" style={{ top: (h + 1) * H }}>
                  {hourMark(h + 1)}
                </span>
              ))}
            </div>
            {cols.map((boxes, i) => (
              <div key={i} className="relative border-l border-line" style={{ height: 24 * H, backgroundImage: `repeating-linear-gradient(to bottom, transparent 0 ${H - 1}px, color-mix(in srgb, var(--c-line) 60%, transparent) ${H - 1}px ${H}px)` }}>
                {can &&
                  Array.from({ length: 24 }, (_, h) => (
                    <button
                      key={h}
                      type="button"
                      tabIndex={-1}
                      aria-label={t('schedule_day_at_time', { day: date(days[i], { weekday: 'long' }), time: hourMark(h) })}
                      onClick={() => setAdd(newSlot({ start_time: h * 100, end_time: ((h + 1) % 24) * 100, days: [i + 1] }))}
                      className="group absolute inset-x-0 grid place-items-center text-muted hover:bg-brand-soft/50"
                      style={{ top: h * H, height: H - 1 }}
                    >
                      <Plus className="size-4 opacity-0 group-hover:opacity-100" />
                    </button>
                  ))}
                {boxes.map((b) => {
                  const c = colorOf(b.it)
                  return (
                    <button
                      key={b.it.kind + (b.it.item_id || b.it.id) + b.top}
                      type="button"
                      title={`${b.it.title}, ${b.it.point ? t('at_time', { time: hour(b.it.start, tz) }) : hourRange(b.it.start, b.it.end, tz)}${b.it.enabled || b.it.kind === 'break' ? '' : t('off_in_brackets')}`}
                      onClick={() => open(b.it)}
                      className={cx('absolute overflow-hidden rounded-[4px] border-t-[3px] px-1.5 py-0.5 text-left text-xs leading-tight transition hover:brightness-95 dark:hover:brightness-125', !b.it.enabled && (b.it.kind === 'break' ? 'border-dashed' : 'opacity-45'))}
                      style={{ top: (b.top / 60) * H + 1, height: ((b.bottom - b.top) / 60) * H - 2, left: `calc(${(b.lane / b.lanes) * 100}% + 2px)`, width: `calc(${100 / b.lanes}% - 4px)`, borderColor: c, background: `color-mix(in srgb, ${c} 24%, var(--c-surface))` }}
                    >
                      <span className="narrow block truncate font-bold">{b.it.title}</span>
                      {((b.bottom - b.top) / 60) * H > 34 && (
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
        )}
      </div>
      {edit && <PlaylistForm p={edit} tab="when" onClose={() => setEdit(null)} />}
      {add && <AddSlot slot={add} pls={pls} onClose={() => setAdd(null)} />}
    </Page>
  )
}

function AddSlot({ slot, pls, onClose }: { slot: Slot; pls: Playlist[]; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const [v, setV] = useState([slot])
  const [id, setId] = useState(0)
  const [create, setCreate] = useState(false)
  if (create) return <PlaylistForm p={{ schedule: v }} onClose={onClose} onSaved={(id) => void nav(s.link(`playlists/${id}`))} /> // empty for now: there is the button to fill it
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
        await api.put(`${s.base}/playlists/${id}`, { schedule: [...cur.schedule, ...v], _base: { schedule: cur.schedule } })
        for (const k of ['playlists', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        onClose()
      }}
    >
      <Field label={t('playlist')} help={cur?.schedule.length ? t('it_already_has_count_this_one', { count: plural(cur.schedule.length, 'n_time_slots') }) : cur?.type === 'default' ? t('its_now_in_rotation_all_day') : undefined}>
        <Select value={id} onChange={(e) => setId(Number(e.target.value))} autoFocus>
          <option value={0}>{t('choose')}</option>
          {pls.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      </Field>
      {cur && !cur.schedule.length && cur.type === 'default' && !allDay(pls, cur.id).length && <Notice tone="amber">{t('nothing_the_rest_of_the_time')}</Notice>}
      <ScheduleEditor keep value={v} onChange={setV} />
    </FormDialog>
  )
}
