import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { date, dec, int } from '@/lib/format'
import { plural, rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Notice, Panel, Select, Table, confirm, cx, useAction } from '@/ui'

type Kind = 'clock' | 'playlist' | 'jingle'
interface Side {
  days: number
  hours: number
  left: number
  leave: number
  people: number
}
interface Experiment {
  id: number
  name: string
  a_name: string
  b_name: string
  state: 'running' | 'done' | 'stopped'
  swap: { kind: Kind; a: number; b: number; start: string; days: number; b_first: boolean }
  answer: { says: 'wait' | 'few' | 'chance' | 'a' | 'b'; p: number; sees: number; pairs: number; needed: number; least: number; done: number; each: [Side, Side] }
}
interface Listed {
  off: boolean
  rows: Experiment[]
}
interface Thing {
  id: number
  name: string
  of?: string
  on: boolean
  hours?: number
}

const DAY = 86_400_000
/** The days of an experiment are dates without an hour: they are read in the time they are written in. */
const dayOf = (x: Experiment, n: number) => +new Date(x.swap.start + 'T12:00:00Z') + n * DAY
const written = (at: number, o: Intl.DateTimeFormatOptions = { weekday: 'long', day: 'numeric', month: 'long' }) => date(at, { ...o, timeZone: 'UTC' })
const nameA = (x: Experiment) => x.a_name || t('without_it')

/** Two versions of one thing on alternate days, and in the end which one kept more people. */
export function ExperimentsView() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [making, setMaking] = useState(false)
  const key = [s.id, 'stats', 'experiments']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Listed>(s.base + '/reports/experiments') })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const { rows, off } = q.data
  const may = s.can('playlists')
  const going = rows.some((x) => x.state === 'running')
  const put = (l: Listed) => void qc.setQueryData(key, l)
  const begin = may && !off && !going && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setMaking(true)}>
      {t('new_experiment')}
    </Button>
  )
  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-prose text-sm text-muted">{t('experiments_intro')}</p>
        {rows.length > 0 && begin}
      </div>
      {off && <Notice tone="amber">{t('an_experiment_needs_the_statistics')}</Notice>}
      {!rows.length && (
        <Panel>
          <Empty icon={<FlaskConical />} title={t('no_experiments_yet')} action={begin || undefined}>
            {t('no_experiments_yet_why')}
          </Empty>
        </Panel>
      )}
      {rows.map((x) => (
        <Panel
          key={x.id}
          title={x.name}
          actions={
            may &&
            (x.state === 'running' ? (
              <Button
                disabled={!!busy}
                onClick={async () => {
                  if (await confirm({ title: t('stop_the_experiment_question'), body: t('stop_the_experiment_text'), action: t('stop'), danger: true })) await run('stop', async () => put(await api.post<Listed>(`${s.base}/reports/experiments/${x.id}/stop`)))
                }}
              >
                {t('stop')}
              </Button>
            ) : (
              <IconButton
                label={t('delete_name_question', { name: x.name })}
                disabled={!!busy}
                onClick={async () => {
                  if (await confirm({ title: t('delete_name_question', { name: x.name }), action: t('delete'), danger: true })) await run('del', async () => put(await api.del<Listed>(`${s.base}/reports/experiments/${x.id}`)))
                }}
              >
                <Trash2 />
              </IconButton>
            ))
          }
        >
          {x.state === 'running' ? <Going x={x} tz={s.overview?.station.timezone} /> : <Said x={x} />}
        </Panel>
      ))}
      {making && <Make onClose={() => setMaking(false)} onMade={put} tz={s.overview?.station.timezone} />}
    </div>
  )
}

const Side = ({ b, children }: { b: boolean; children?: string }) => (
  <span className="inline-flex min-w-0 items-baseline gap-2">
    <span className={cx('inline-grid size-5 shrink-0 place-items-center self-center rounded-xs text-note font-semibold text-white', b ? 'bg-[#6a4ce2]' : 'bg-[#007288]')}>{b ? 'B' : 'A'}</span>
    {children && <span className="min-w-0 break-words">{children}</span>}
  </span>
)

function Going({ x, tz }: { x: Experiment; tz?: string }) {
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
  const n = Math.round((+new Date(today + 'T12:00:00Z') - dayOf(x, 0)) / DAY)
  const hasB = (i: number) => (i % 2 === 0) === x.swap.b_first
  return (
    <div className="grid gap-4">
      <ul className="grid gap-1.5 text-sm">
        <li>
          <Side b={false}>{nameA(x)}</Side>
        </li>
        <li>
          <Side b>{x.b_name}</Side>
        </li>
      </ul>
      <p className="text-sm">{n < 0 ? t('it_starts_on', { day: written(dayOf(x, 0)) }) : rich('day_n_of_total_today', { n: n + 1, total: x.swap.days, name: <strong>{hasB(n) ? x.b_name : nameA(x)}</strong> })}</p>
      <ol className="grid max-w-xl grid-cols-7 gap-1" aria-label={t('calendar_of_the_experiment')}>
        {Array.from({ length: x.swap.days }, (_, i) => (
          <li key={i} className={cx('grid justify-items-center gap-1 rounded-ctl border py-1.5 text-note', i === n ? 'border-brand font-semibold' : 'border-line', i < n && 'bg-sunken')} aria-current={i === n ? 'date' : undefined}>
            <span className="num">{written(dayOf(x, i), { day: 'numeric', month: 'numeric' })}</span>
            <Side b={hasB(i)} />
          </li>
        ))}
      </ol>
      <p className="max-w-prose text-sm text-muted">{t('the_answer_comes_at_the_end', { day: written(dayOf(x, x.swap.days)) })}</p>
    </div>
  )
}

function Said({ x }: { x: Experiment }) {
  const a = x.answer
  const [one, two] = a.each
  const better = a.says === 'b' ? x.b_name : nameA(x)
  const [win, lose] = a.says === 'b' ? [two, one] : [one, two]
  const times = Math.max(1, Math.round(a.p * 100))
  return (
    <div className="grid gap-4">
      <div>
        <p className="font-display text-xl font-semibold text-balance">{a.says === 'few' ? t('too_little_to_tell') : a.says === 'chance' ? t('no_difference_that_can_be_told_from_chance') : t('name_kept_more_people', { name: better })}</p>
        <p className="mt-1 max-w-prose text-sm text-muted">
          {a.says === 'few'
            ? t('too_little_to_tell_why', { pairs: a.pairs, needed: a.needed, least: a.least, a: one.left, b: two.left })
            : a.says === 'chance'
              ? t('a_difference_by_chance', { times: int(a.p * 100), sees: dec(a.sees * 100, 0) })
              : t('a_real_difference', { win: dec(win.leave), lose: dec(lose.leave), times })}
        </p>
      </div>
      <Table head={[t('version_compared'), t('leave_in_an_hour_out_of_a_hundred'), t('people_who_left'), t('days'), t('hours_of_listening'), t('people_on_average')]}>
        {[one, two].map((v, i) => (
          <tr key={i}>
            <td className="font-semibold">
              <Side b={i === 1}>{i ? x.b_name : nameA(x)}</Side>
            </td>
            <td className="num font-semibold">{v.hours ? dec(v.leave) : '–'}</td>
            <td className="num">{int(v.left)}</td>
            <td className="num">{v.days}</td>
            <td className="num">{int(v.hours)}</td>
            <td className="num">{dec(v.people)}</td>
          </tr>
        ))}
      </Table>
      <p className="text-note text-muted">
        {t(x.state === 'stopped' ? 'experiment_stopped_from_to' : 'experiment_from_to', { from: written(dayOf(x, 0), { day: 'numeric', month: 'long', year: 'numeric' }), to: written(dayOf(x, Math.max((x.state === 'stopped' ? a.done : x.swap.days) - 1, 0)), { day: 'numeric', month: 'long', year: 'numeric' }), days: plural(a.done, 'n_days') })}
      </p>
    </div>
  )
}

function Make({ onClose, onMade, tz }: { onClose: () => void; onMade: (l: Listed) => void; tz?: string }) {
  const s = useStation()
  const [x, setX] = useState({ name: '', kind: 'clock' as Kind, a: '', b: '', weeks: '2' })
  const q = useQuery({ queryKey: [s.id, 'stats', 'experiment-things'], queryFn: () => api.get<Record<Kind, Thing[]>>(s.base + '/reports/experiments/things') })
  const l = q.data?.[x.kind] ?? []
  const none = x.kind === 'clock' && x.a === '0'
  const firsts = l.filter((y) => (x.kind === 'clock' ? y.on && y.hours : x.kind === 'playlist' ? y.on : true))
  const seconds = l.filter((y) => String(y.id) !== x.a && (x.kind === 'playlist' ? !y.on : none ? y.hours : true))
  const label = (y: Thing) => (y.of ? `${y.name} (${y.of})` : y.name)
  const until = date(Date.now() + (+x.weeks * 7 + 1) * DAY, { weekday: 'long', day: 'numeric', month: 'long', timeZone: tz })
  const tip = { clock: t('second_clock_tip'), playlist: t('second_playlist_tip'), jingle: t('second_jingle_tip') }[x.kind]
  return (
    <FormDialog open title={t('new_experiment')} action={t('start_the_experiment')} onClose={onClose} onSubmit={async () => onMade(await api.post<Listed>(s.base + '/reports/experiments', { name: x.name, kind: x.kind, a: +x.a, b: +x.b, weeks: +x.weeks }))}>
      <Field label={t('name')}>
        <Input required maxLength={80} value={x.name} placeholder={t('experiment_name_example')} onChange={(e) => setX({ ...x, name: e.target.value })} />
      </Field>
      <Field label={t('what_do_you_compare')}>
        <Select value={x.kind} onChange={(e) => setX({ ...x, kind: e.target.value as Kind, a: '', b: '' })}>
          <option value="clock">{t('two_clocks')}</option>
          <option value="playlist">{t('two_playlists')}</option>
          <option value="jingle">{t('two_jingles')}</option>
        </Select>
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('first_the_one_of_now')}>
          <Select required value={x.a} onChange={(e) => setX({ ...x, a: e.target.value, b: '' })}>
            <option value="">{t('choose')}</option>
            {x.kind === 'clock' && <option value="0">{t('without_any_clock')}</option>}
            {firsts.map((y) => (
              <option key={y.id} value={y.id}>
                {label(y)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('second_the_new_one')} help={tip}>
          <Select required value={x.b} disabled={!x.a} onChange={(e) => setX({ ...x, b: e.target.value })}>
            <option value="">{t('choose')}</option>
            {seconds.map((y) => (
              <option key={y.id} value={y.id}>
                {label(y)}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <Field label={t('how_long_it_lasts')} help={t('how_long_an_experiment')}>
        <Select value={x.weeks} onChange={(e) => setX({ ...x, weeks: e.target.value })}>
          {[2, 4, 6, 8].map((n) => (
            <option key={n} value={n}>
              {t('n_weeks_long', { n })}
            </option>
          ))}
        </Select>
      </Field>
      <Notice>{t('what_starting_an_experiment_does', { day: until })}</Notice>
    </FormDialog>
  )
}
