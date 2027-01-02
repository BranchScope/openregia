import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarHeart, CalendarPlus, Drama, MoreVertical, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '@/lib/api'
import { date, hhmm, fromHhmm, hour, wall } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { RadioClock, Season, Slot, Station, Streamer } from '@/lib/types'
import { LOOKS } from '@/public/themes'
import { useElsewhere } from '@/ui/templates'
import { Button, Checkbox, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Page, Panel, Select, Switch, Tag, confirm, useAction, useForm } from '@/ui'
import { ScheduleEditor, newSlot, slotText } from '@/ui/schedule-editor'
import { usePlaylists } from '@/ui/tape'
import { ScheduleTabs } from './calendar'
import { LOOK_TEXT } from './themes'

export const useSeasons = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'seasons'], queryFn: () => api.get<Season[]>(s.base + '/seasons') })
}

interface Named {
  id: number
  name: string
  on: boolean
}
/** What a period can change, with the names. */
function useThings() {
  const s = useStation()
  const pls = usePlaylists().data
  const clocks = useQuery({ queryKey: [s.id, 'clocks'], queryFn: () => api.get<RadioClock[]>(s.base + '/clocks') }).data
  const djs = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') }).data
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const by = (a: Named, b: Named) => a.name.localeCompare(b.name)
  return {
    ready: !!(pls && clocks && djs && st),
    playlists: (pls ?? []).map((p) => ({ id: p.id, name: p.name, on: p.is_enabled })).sort(by),
    clocks: (clocks ?? []).map((c) => ({ id: c.id, name: c.name, on: c.is_enabled })).sort(by),
    djs: (djs ?? []).map((d) => ({ id: d.id, name: d.display_name || d.username, on: d.is_active })).sort(by),
    themes: [...(st?.branding.themes ?? []).map((x) => ({ id: x.id, name: x.name })), ...LOOKS.map((l) => ({ id: l as string, name: LOOK_TEXT[l].name() }))],
  }
}
type Things = ReturnType<typeof useThings>

const STATE = {
  draft: () => <Tag>{t('being_prepared')}</Tag>,
  coming: () => <Tag tone="brand">{t('it_will_begin')}</Tag>,
  on: () => <Tag tone="ok">{t('going_on_now')}</Tag>,
  over: () => <Tag>{t('period_over')}</Tag>,
}
const when = (at: string, tz?: string) => `${date(at, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: tz })}, ${hour(at, tz)}`

/** Programming that begins on a date and goes away by itself. */
export function SeasonsPage() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const q = useSeasons()
  const things = useThings()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [edit, setEdit] = useState<Partial<Season> | null>(null)
  const other = useElsewhere('period')
  const may = s.can('playlists')
  const again = () => ['seasons', 'calendar', 'overview', 'rehearsal'].forEach((k) => void qc.invalidateQueries({ queryKey: [s.id, k] }))
  const order = { on: 0, coming: 1, draft: 2, over: 3 }
  const rows = [...(q.data ?? [])].sort((a, b) => order[a.state] - order[b.state] || (a.state === 'over' ? b.from.localeCompare(a.from) : a.from.localeCompare(b.from)))
  const add = may && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
      {t('prepare_a_period')}
    </Button>
  )
  return (
    <Page title={t('schedule')} intro={t('special_periods_intro')} actions={!!rows.length && add}>
      <ScheduleTabs />
      {other.dialog}
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : !q.data ? <Loading rows={6} /> : null}
      {q.data && !rows.length && (
        <Panel>
          <Empty icon={<CalendarHeart />} title={t('no_special_periods_yet')} action={add || undefined}>
            {t('no_special_periods_yet_why')}
          </Empty>
        </Panel>
      )}
      {rows.map((x) => (
        <Panel
          key={x.id}
          title={
            <span className="inline-flex flex-wrap items-center gap-2.5">
              <span className="size-3 rounded-full" style={{ background: x.color || '#c2410c' }} />
              {x.name}
              {STATE[x.state]()}
            </span>
          }
          actions={
            <>
              {x.state !== 'over' && (
                <LinkButton small icon={<Drama className="size-4" />} to={`${s.link('schedule/rehearsal')}?season=${x.id}&from=${wall(new Date(Math.max(+new Date(x.from), Date.now())), tz)}&hours=3`}>
                  {t('see_it_track_by_track')}
                </LinkButton>
              )}
              {may && (
                <Menu
                  label={t('more_actions_for_name', { name: x.name })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                    { label: t('use_it_again_next_year'), icon: <CalendarPlus />, onClick: () => setEdit(nextYear(x)) },
                    other.entry(x),
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.name }), body: x.state === 'on' ? t('stop_the_period_text') : undefined, action: t('delete'), danger: true })) await run('del', () => api.del(`${s.base}/seasons/${x.id}`), t('deleted'))
                        again()
                      },
                    },
                  ]}
                />
              )}
            </>
          }
        >
          <div className="grid gap-4">
            <p className="text-sm">{t('from_moment_to_moment', { from: when(x.from, tz), to: when(x.to, tz) })}</p>
            <Changes x={x} things={things} />
            {may && x.state === 'draft' && (
              <div className="flex flex-wrap items-center gap-3">
                <Button variant="primary" busy={busy === 'on' + x.id} onClick={() => void run('on' + x.id, () => api.put(`${s.base}/seasons/${x.id}`, { is_enabled: true }), t('it_begins_by_itself')).then(again)}>
                  {t('it_is_ready')}
                </Button>
                <p className="text-note text-muted">{t('until_it_is_ready_nothing_happens')}</p>
              </div>
            )}
            {may && x.state === 'on' && (
              <Button
                className="justify-self-start"
                busy={busy === 'off' + x.id}
                onClick={async () => {
                  if (!(await confirm({ title: t('stop_the_period_question', { name: x.name }), body: t('stop_the_period_text'), action: t('stop'), danger: true }))) return
                  await run('off' + x.id, () => api.put(`${s.base}/seasons/${x.id}`, { is_enabled: false }), t('everything_is_as_before'))
                  again()
                }}
              >
                {t('stop_it_now')}
              </Button>
            )}
          </div>
        </Panel>
      ))}
      {edit && things.ready && <Edit x={edit} things={things} onClose={() => setEdit(null)} onSaved={again} />}
    </Page>
  )
}

/** The same days of the year after. The copy waits for somebody to look at it. */
function nextYear(x: Season): Partial<Season> {
  const later = (d: string) => {
    const at = new Date(d + 'T12:00:00Z')
    const day = at.getUTCDate()
    at.setUTCFullYear(at.getUTCFullYear() + 1)
    if (at.getUTCDate() !== day) at.setUTCDate(0) // February 29
    return at.toISOString().slice(0, 10)
  }
  const { id: _, ...rest } = x
  return { ...rest, start_date: later(x.start_date), end_date: later(x.end_date), is_enabled: false }
}

function Changes({ x, things }: { x: Season; things: Things }) {
  const list = (all: Named[], ids: number[]) =>
    ids
      .map((id) => all.find((y) => y.id === id)?.name)
      .filter(Boolean)
      .join(', ')
  const rows: [string, ReactNode][] = [
    [t('turned_on'), list(things.playlists, x.playlists.filter((p) => p.on && !p.own).map((p) => p.playlist_id))],
    [t('at_its_own_times'), x.playlists.filter((p) => p.on && p.own).map((p) => <Timed key={p.playlist_id} name={list(things.playlists, [p.playlist_id])} times={p.times} always={t('all_day_long')} />)],
    [t('playlists_turned_off'), [x.quiet && t('the_usual_music'), list(things.playlists, x.playlists.filter((p) => !p.on).map((p) => p.playlist_id))].filter(Boolean).join(', ')],
    [t('clocks_turned_on'), list(things.clocks, x.clocks.filter((c) => c.on).map((c) => c.clock_id))],
    [t('clocks_turned_off'), list(things.clocks, x.clocks.filter((c) => !c.on).map((c) => c.clock_id))],
    [t('turns_of_the_djs'), x.djs.map((d) => <Timed key={d.streamer_id} name={list(things.djs, [d.streamer_id])} times={d.times} always={t('no_turns')} />)],
    [t('theme_of_the_page'), x.theme && (things.themes.find((y) => y.id === x.theme)?.name ?? '')],
  ]
  const some = rows.filter(([, v]) => (Array.isArray(v) ? v.length : v))
  if (!some.length) return <p className="text-sm text-muted">{t('this_period_changes_nothing_yet')}</p>
  return (
    <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
      {some.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="min-w-0 break-words max-sm:mb-1.5">{v}</dd>
        </div>
      ))}
    </dl>
  )
}
const Timed = ({ name, times, always }: { name: string; times: Slot[]; always: string }) => (name ? <span className="block">{`${name}: ${times.length ? times.map(slotText).join('; ') : always}`}</span> : null)

interface Draft {
  name: string
  start_date: string
  start_time: number
  end_date: string
  end_time: number
  is_enabled: boolean
  quiet: boolean
  theme: string
  playlists: Season['playlists']
  clocks: Season['clocks']
  djs: Season['djs']
}

function Edit({ x, things, onClose, onSaved }: { x: Partial<Season>; things: Things; onClose: () => void; onSaved: () => void }) {
  const s = useStation()
  const f = useForm<Draft>({
    name: x.name ?? '',
    start_date: x.start_date ?? '',
    start_time: x.start_time ?? 0,
    end_date: x.end_date ?? '',
    end_time: x.end_time ?? 0,
    is_enabled: x.is_enabled ?? true,
    quiet: x.quiet ?? false,
    theme: x.theme ?? '',
    playlists: x.playlists ?? [],
    clocks: x.clocks ?? [],
    djs: x.djs ?? [],
  })
  const { v, set } = f
  const save = async () => {
    await (x.id ? api.put(`${s.base}/seasons/${x.id}`, v) : api.post(s.base + '/seasons', { ...v, color: x.color || '#c2410c' }))
    onSaved()
    onClose()
  }
  return (
    <FormDialog open onClose={onClose} onSubmit={save} size="lg" title={x.id ? t('edit_name', { name: x.name ?? '' }) : t('prepare_a_period')}>
      <Field label={t('name')}>
        <Input required maxLength={80} placeholder={t('christmas_for_example')} {...f.text('name')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <When label={t('it_begins')} day={v.start_date} time={v.start_time} onDay={(d) => set('start_date', d)} onTime={(n) => set('start_time', n)} />
        <When label={t('last_day')} day={v.end_date} time={v.end_time} min={v.start_date} onDay={(d) => set('end_date', d)} onTime={(n) => set('end_time', n)} help={v.end_time ? undefined : t('midnight_is_when_the_day_is_over')} />
      </div>
      <Part title={t('playlists')} intro={t('playlists_of_the_period')}>
        <Checkbox checked={v.quiet} onChange={(q) => set('quiet', q)} label={t('the_usual_music_stops')} />
        <List
          add={t('change_a_playlist')}
          all={things.playlists}
          ids={v.playlists.map((p) => p.playlist_id)}
          onAdd={(p) => set('playlists', [...v.playlists, { playlist_id: p.id, on: v.quiet || !p.on, own: false, times: [] }])}
          onRemove={(i) => set('playlists', v.playlists.filter((_, j) => j !== i))}
          row={(i, name) => {
            const p = v.playlists[i]
            const put = (o: Partial<typeof p>) => set('playlists', v.playlists.map((y, j) => (j === i ? { ...y, ...o } : y)))
            return [
              <Select key="how" aria-label={name} className="max-w-64" value={!p.on ? 'off' : p.own ? 'own' : 'on'} onChange={(e) => put({ on: e.target.value !== 'off', own: e.target.value === 'own', times: e.target.value === 'own' ? (p.times.length ? p.times : [newSlot()]) : [] })}>
                <option value="on">{t('on_at_the_usual_times')}</option>
                <option value="own">{t('on_at_its_own_times')}</option>
                <option value="off">{t('playlist_off')}</option>
              </Select>,
              p.on && p.own && <ScheduleEditor key="times" value={p.times} onChange={(l) => put({ times: l })} />,
            ]
          }}
        />
      </Part>
      <Part title={t('clocks')} intro={t('clocks_of_the_period')}>
        <List
          add={t('change_a_clock')}
          all={things.clocks}
          ids={v.clocks.map((c) => c.clock_id)}
          onAdd={(c) => set('clocks', [...v.clocks, { clock_id: c.id, on: !c.on }])}
          onRemove={(i) => set('clocks', v.clocks.filter((_, j) => j !== i))}
          row={(i, name) => [
            <Select key="how" aria-label={name} className="max-w-64" value={v.clocks[i].on ? 'on' : 'off'} onChange={(e) => set('clocks', v.clocks.map((y, j) => (j === i ? { ...y, on: e.target.value === 'on' } : y)))}>
              <option value="on">{t('clock_on')}</option>
              <option value="off">{t('clock_off')}</option>
            </Select>,
          ]}
        />
      </Part>
      {!!things.djs.length && (
        <Part title={'DJ'} intro={t('djs_of_the_period')}>
          <List
            add={t('change_the_turns_of_a_dj')}
            all={things.djs}
            ids={v.djs.map((d) => d.streamer_id)}
            onAdd={(d) => set('djs', [...v.djs, { streamer_id: d.id, on: true, times: [newSlot()] }])}
            onRemove={(i) => set('djs', v.djs.filter((_, j) => j !== i))}
            row={(i, name) => {
              const d = v.djs[i]
              const put = (o: Partial<typeof d>) => set('djs', v.djs.map((y, j) => (j === i ? { ...y, ...o } : y)))
              return [
                <Select key="how" aria-label={name} className="max-w-64" value={d.on ? 'on' : 'off'} onChange={(e) => put(e.target.value === 'on' ? { on: true, times: [newSlot()] } : { on: false, times: [] })}>
                  <option value="on">{t('at_these_times')}</option>
                  <option value="off">{t('no_turns')}</option>
                </Select>,
                d.on && <ScheduleEditor key="times" dj keep value={d.times} onChange={(l) => put({ times: l })} />,
              ]
            }}
          />
        </Part>
      )}
      <Part title={t('public_page')}>
        <Field label={t('theme_of_the_page')}>
          <Select {...f.text('theme')}>
            <option value="">{t('as_usual')}</option>
            {things.themes.map((y) => (
              <option key={y.id} value={y.id}>
                {y.name}
              </option>
            ))}
          </Select>
        </Field>
      </Part>
      <Switch {...f.flag('is_enabled')} label={t('it_is_ready')} help={v.is_enabled ? t('it_begins_by_itself') : t('until_it_is_ready_nothing_happens')} />
    </FormDialog>
  )
}

const When = ({ label, day, time, min, help, onDay, onTime }: { label: string; day: string; time: number; min?: string; help?: string; onDay: (d: string) => void; onTime: (n: number) => void }) => (
  <fieldset className="grid content-start gap-1.5">
    <legend className="mb-1.5 text-sm font-semibold">{label}</legend>
    <div className="grid grid-cols-[minmax(0,1fr)_8rem] gap-2">
      <Input type="date" required aria-label={label} min={min || undefined} value={day} onChange={(e) => onDay(e.target.value)} />
      <Input type="time" required aria-label={`${label}, ${t('time')}`} value={hhmm(time)} onChange={(e) => onTime(fromHhmm(e.target.value))} />
    </div>
    {help && <p className="text-note text-muted">{help}</p>}
  </fieldset>
)

const Part = ({ title, intro, children }: { title: string; intro?: string; children: ReactNode }) => (
  <section className="grid gap-3 border-t border-line pt-5">
    <div className="grid gap-1">
      <h3 className="text-sm font-bold">{title}</h3>
      {intro && <p className="text-note text-muted">{intro}</p>}
    </div>
    {children}
  </section>
)

/** The things that the period changes, one under the other, and one more to choose. */
function List({ all, ids, add, onAdd, onRemove, row }: { all: Named[]; ids: number[]; add: string; onAdd: (x: Named) => void; onRemove: (i: number) => void; row: (i: number, name: string) => ReactNode[] }) {
  const left = all.filter((x) => !ids.includes(x.id))
  return (
    <div className="grid gap-3">
      {ids.map((id, i) => {
        const x = all.find((y) => y.id === id)
        if (!x) return null // it was deleted: saving lets it go
        const [how, more] = row(i, x.name)
        return (
          <div key={id} className="grid gap-3 rounded-ctl bg-sunken/60 p-3">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
              <span className="min-w-32 flex-1 text-sm font-semibold break-words">{x.name}</span>
              {how}
              <IconButton label={t('leave_name_as_usual', { name: x.name })} onClick={() => onRemove(i)}>
                <X className="size-4" />
              </IconButton>
            </div>
            {more}
          </div>
        )
      })}
      {!!left.length && (
        <Select
          aria-label={add}
          value=""
          onChange={(e) => {
            const x = left.find((y) => y.id === Number(e.target.value))
            if (x) onAdd(x)
          }}
        >
          <option value="">{add}</option>
          {left.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
              {x.on ? '' : t('off_in_brackets')}
            </option>
          ))}
        </Select>
      )}
    </div>
  )
}
