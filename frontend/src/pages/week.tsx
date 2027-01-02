import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Drama, Plus, Radio, RotateCcw, Trash2, Wand2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { glide } from '@/lib/ease'
import { DAYS, fromHhmm, hhmm, hourMark, instant, wall } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Rehearsal, Slot, SmartRules } from '@/lib/types'
import { Button, Checkbox, Choice, Empty, ErrorBox, Field, Fold, IconButton, Input, LinkButton, Loading, Page, Panel, Segmented, Select, Switch, confirm, cx, useAction } from '@/ui'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { usePlaylists } from '@/ui/tape'
import { WeekGrid } from '@/ui/week-grid'
import { ScheduleTabs } from './calendar'
import { RehearsalView } from './rehearsal'

interface Share {
  name: string
  tracks: number
  hours: number
}
interface Found {
  music: { tracks: number; hours: number; fresh: number; jingles: number; spoken: number; genres: Share[]; folders: Share[] }
  today: { id: number; name: string; show: string; keep: boolean }[]
  clocks: string[] | null
  djs: { id: number; name: string; schedule: Slot[] | null }[]
}
interface Turn {
  dj: number
  days: number[]
  from: number
  to: number
}
interface Asked {
  kind: string
  for: string
  talk: string
  new: string
  skip: string[]
  own: { field: string; value: string; every: number }
  turns: Turn[]
  keep: number[] | null // null: nobody touched it yet
}
interface Week {
  lists: { name: string; color: string; role: string; smart: SmartRules; every: number; tracks: number; hours: number }[]
  hours: number[]
  clocks: unknown[] | null
  energy: number[][] | null
  turns: Turn[] | null
  keep: number[] | null
  notes: string[]
}
interface Draft {
  asked: Asked
  week: Week | null
  energy?: number[][] | null // put aside while the switch is off
}

const START: Draft = { asked: { kind: 'company', for: 'all', talk: 'some', new: 'some', skip: [], own: { field: '', value: '', every: 3 }, turns: [], keep: null }, week: null }

/** The draft stays in this browser, one for each station, until it goes on air. */
function useDraft(id: number) {
  const key = 'openregia-week-' + id
  const [v, setV] = useState<Draft>(() => {
    try {
      const x = JSON.parse(localStorage.getItem(key) ?? 'null')
      return x?.asked ? { ...START, ...x, asked: { ...START.asked, ...x.asked } } : START
    } catch {
      return START
    }
  })
  useEffect(() => {
    try {
      if (v === START) localStorage.removeItem(key)
      else localStorage.setItem(key, JSON.stringify(v))
    } catch {
      // no room, or a private window: it lasts as long as the page
    }
  }, [v]) // eslint-disable-line
  return [v, setV] as const
}

const Question = ({ text, help, children }: { text: string; help?: string; children: ReactNode }) => (
  <fieldset className="grid gap-2">
    <legend className="mb-2 text-sm font-semibold">{text}</legend>
    {children}
    {help && <p className="text-note text-muted">{help}</p>}
  </fieldset>
)

const all = (d: number[]) => (d.length ? d : [1, 2, 3, 4, 5, 6, 7])
const round = (n: number) => (n < 10 ? Math.round(n * 10) / 10 : Math.round(n)).toLocaleString()

/** The hours of the week that some times touch. */
function touched(l: { days: number[]; from: number; to: number; name: string }[]) {
  const out = new Map<number, string>()
  for (const x of l) {
    const a = Math.floor(x.from / 100) * 60 + (x.from % 100)
    const b = Math.floor(x.to / 100) * 60 + (x.to % 100)
    const long = (b - a + 1440) % 1440
    for (const d of all(x.days)) for (let k = Math.floor(a / 60); k * 60 < a + long; k++) out.set(((d - 1) * 24 + k) % 168, x.name)
  }
  return out
}

/** What a list is made of, in a few words. */
function made(x: Week['lists'][number]) {
  const r = x.smart.rules ?? []
  if (x.role === 'jingles') return t('the_jingles_you_have')
  if (x.role === 'own') return t('one_track_in_n', { n: x.every + 1 })
  if (x.role === 'new') return t('arrived_in_the_last_two_months')
  if (x.smart.any) return r.map((y) => y.value).join(', ')
  const year = r.filter((y) => y.field === 'year').map((y) => y.value)
  const not = r.filter((y) => y.op === 'is_not').map((y) => y.value)
  return [year.length === 2 ? year.join('–') : year[0] && t('until_year', { year: year[0] }), not.length && t('without_these', { names: not.join(', ') })].filter(Boolean).join('. ') || t('everything_in_your_music')
}

export function WeekPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const can = s.can('playlists')
  const [draft, setDraft] = useDraft(s.id)
  const { asked: q, week: w } = draft
  const found = useQuery({ queryKey: [s.id, 'week'], enabled: can, queryFn: () => api.get<Found>(s.base + '/week') })
  const pls = usePlaylists().data
  const [brush, setBrush] = useState(0)
  const today = wall(new Date(), tz)
  const weekday = (new Date(today.slice(0, 10) + 'T12:00:00Z').getUTCDay() + 6) % 7
  const [when, setWhen] = useState({ day: weekday, hour: Number(today.slice(11, 13)) })
  const [done, setDone] = useState(false)
  const mine = useRef<HTMLElement>(null)
  const ask = (o: Partial<Asked>) => setDraft((x) => ({ ...x, asked: { ...x.asked, ...o } }))
  const change = (o: Partial<Week>) => setDraft((x) => ({ ...x, week: { ...x.week!, ...o } }))
  const d = found.data
  const keep = q.keep ?? d?.today.filter((x) => x.keep).map((x) => x.id) ?? []
  const turns = q.turns.map((x) => ({ ...x, days: all(x.days) }))
  const sent = () => ({ ...w!, turns, keep })
  const trial = useMutation({
    mutationFn: () => {
      let ahead = (when.day - weekday + 7) % 7
      if (!ahead && when.hour < Number(today.slice(11, 13))) ahead = 7
      const date = new Date(Date.parse(today.slice(0, 10) + 'T12:00:00Z') + ahead * 86_400_000).toISOString().slice(0, 10)
      return api.post<Rehearsal>(s.base + '/week/rehearsal', { week: sent(), from: instant(`${date}T${String(when.hour).padStart(2, '0')}:00`, tz).toISOString() })
    },
  })
  const prepare = () =>
    run('plan', async () => {
      const week = await api.post<Week>(s.base + '/week/plan', { ...q, turns, keep })
      setDraft((x) => ({ asked: x.asked, week }))
      setBrush(Math.min(1, week.lists.length - 1))
      trial.reset()
      setDone(false)
      setTimeout(() => mine.current?.scrollIntoView({ behavior: glide(), block: 'start' }))
    })
  const off = d?.today.filter((x) => !keep.includes(x.id) && (w?.lists.some((l) => l.role === 'jingles') || !pls?.find((p) => p.id === x.id)?.is_jingle)) ?? []
  const air = async () => {
    const gone = [...off.map((x) => x.name), ...(d?.clocks ?? [])]
    if (!(await confirm({ title: t('put_this_week_on_air_question'), body: gone.length ? t('these_are_switched_off_not_deleted', { names: gone.join(', ') }) : t('the_week_begins_with_the_next_track'), action: t('put_it_on_air') }))) return
    await run(
      'air',
      async () => {
        await api.post(s.base + '/week/air', sent())
        setDraft(START)
        setDone(true)
        for (const k of ['week', 'playlists', 'clocks', 'calendar', 'queue', 'overview', 'energy', 'rotation', 'streamers', 'rehearsal']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        scrollTo({ top: 0, behavior: glide() })
      },
      t('your_week_is_on_air'),
    )
  }
  const live = touched([...turns.map((x) => ({ ...x, name: d?.djs.find((y) => y.id === x.dj)?.name ?? '' })), ...(d?.djs.flatMap((y) => (y.schedule ?? []).filter((z) => z.start_time !== z.end_time).map((z) => ({ days: z.days ?? [], from: z.start_time, to: z.end_time, name: y.name }))) ?? [])])
  const stays = touched((pls ?? []).filter((p) => keep.includes(p.id) && p.type === 'default' && !p.is_jingle).flatMap((p) => (p.schedule ?? []).filter((z) => z.start_time !== z.end_time).map((z) => ({ days: z.days ?? [], from: z.start_time, to: z.end_time, name: p.name }))))
  const brushes = w?.lists.map((x, i) => ({ ...x, i })).filter((x) => ['base', 'part', 'new'].includes(x.role)) ?? []
  const weekly = (i: number) => w!.hours.filter((x) => x === i).length
  const shell = (body: ReactNode) => (
    <Page title={t('schedule')} intro={t('a_week_in_ten_minutes_intro')}>
      <ScheduleTabs />
      {body}
    </Page>
  )
  if (!can) return shell(<Empty title={t('a_week_in_ten_minutes')}>{t('only_who_changes_the_playlists_prepares_a_week')}</Empty>)
  if (found.error) return shell(<ErrorBox error={found.error} retry={found.refetch} />)
  if (!d) return shell(<Loading />)
  if (!d.music.tracks)
    return shell(
      <Empty title={t('first_some_music')} action={<LinkButton to={s.link('music')}>{t('music')}</LinkButton>}>
        {t('a_week_is_made_with_the_music_you_have')}
      </Empty>,
    )
  const places = [...d.music.folders.map((x) => ({ ...x, field: 'folder' })), ...d.music.genres.map((x) => ({ ...x, field: 'genre' }))]
  return shell(
    <>
      {done && (
        <Panel title={t('your_week_is_on_air')}>
          <p className="mb-3 text-sm">{t('from_here_on_each_thing_has_its_page')}</p>
          <div className="flex flex-wrap gap-2">
            <LinkButton to={s.link('schedule')}>{t('calendar')}</LinkButton>
            <LinkButton to={s.link('playlists')}>{t('playlists')}</LinkButton>
            <LinkButton to={s.link('schedule/clock')}>{t('clock_of_the_radio')}</LinkButton>
          </div>
        </Panel>
      )}
      <Panel title={t('the_music_you_have')}>
        <p className="text-sm">
          {t('n_tracks_and_hours', { tracks: plural(d.music.tracks, 'n_tracks'), hours: round(d.music.hours) })}
          {!!d.music.genres.length && ` ${t('above_all_these', { names: d.music.genres.slice(0, 5).map((x) => x.name).join(', ') })}`}
        </p>
      </Panel>
      <Panel title={t('a_few_questions')}>
        <form
          className="grid gap-6"
          onSubmit={async (e) => {
            e.preventDefault()
            if (!w || (await confirm({ title: t('prepare_it_again_question'), body: t('what_you_changed_in_the_week_is_lost'), action: t('prepare_it_again') }))) void prepare()
          }}
        >
          <Question text={t('what_kind_of_station')}>
            <Choice columns={3} value={q.kind} onChange={(kind) => ask({ kind })} options={[{ value: 'company', label: t('week_company'), help: t('week_company_help') }, { value: 'energy', label: t('week_energy'), help: t('week_energy_help') }, { value: 'relax', label: t('week_relax'), help: t('week_relax_help') }, { value: 'past', label: t('week_past'), help: t('week_past_help') }, { value: 'words', label: t('week_words'), help: t('week_words_help') }]} />
          </Question>
          <Question text={t('who_listens_above_all')}>
            <Choice columns={2} value={q.for} onChange={(v) => ask({ for: v })} options={[{ value: 'all', label: t('week_for_all'), help: t('week_for_all_help') }, { value: 'work', label: t('week_for_work'), help: t('week_for_work_help') }, { value: 'travel', label: t('week_for_travel'), help: t('week_for_travel_help') }, { value: 'night', label: t('week_for_night'), help: t('week_for_night_help') }]} />
          </Question>
          <div className="grid gap-6 sm:grid-cols-2">
            <Question text={t('how_much_talking')} help={t('how_much_talking_help')}>
              <Segmented label={t('how_much_talking')} value={q.talk} onChange={(talk) => ask({ talk })} options={[{ value: 'little', label: t('a_little') }, { value: 'some', label: t('the_usual') }, { value: 'lot', label: t('a_lot') }]} />
            </Question>
            <Question text={t('how_many_new_songs')} help={t('how_many_new_songs_help')}>
              <Segmented label={t('how_many_new_songs')} value={q.new} onChange={(v) => ask({ new: v })} options={[{ value: 'few', label: t('week_few') }, { value: 'some', label: t('the_usual') }, { value: 'many', label: t('week_many') }]} />
            </Question>
          </div>
          <div className="grid gap-2">
            {d.music.genres.length > 1 && (
              <Fold title={t('genres_that_never_play')} note={q.skip.join(', ')}>
                <div role="group" aria-label={t('genres_that_never_play')} className="flex flex-wrap gap-1.5">
                  {d.music.genres.slice(0, 40).map((x) => {
                    const on = q.skip.includes(x.name)
                    return (
                      <button key={x.name} type="button" aria-pressed={on} onClick={() => ask({ skip: on ? q.skip.filter((y) => y !== x.name) : [...q.skip, x.name] })} className={cx('min-h-8 rounded-ctl px-2.5 text-note font-semibold', on ? 'bg-brand text-on-brand' : 'bg-sunken text-ink')}>
                        {x.name} ({x.tracks.toLocaleString()})
                      </button>
                    )
                  })}
                </div>
              </Fold>
            )}
            <Fold title={t('songs_in_our_language')} note={q.own.value}>
              <p className="text-note text-muted">{t('songs_in_our_language_help')}</p>
              <div className="grid max-w-xl gap-4 sm:grid-cols-2">
                <Field label={t('where_they_are')}>
                  <Select
                    value={q.own.value ? q.own.field + ':' + q.own.value : ''}
                    onChange={(e) => {
                      const [field, ...v] = e.target.value.split(':')
                      ask({ own: { ...q.own, field, value: v.join(':') } })
                    }}
                  >
                    <option value="">{t('it_does_not_matter')}</option>
                    {places.map((x) => (
                      <option key={x.field + x.name} value={x.field + ':' + x.name}>
                        {t(x.field === 'folder' ? 'folder_name_with_tracks' : 'genre_name_with_tracks', { name: x.name, tracks: plural(x.tracks, 'n_tracks') })}
                      </option>
                    ))}
                  </Select>
                </Field>
                {!!q.own.value && (
                  <Field label={t('how_often')}>
                    <Select value={q.own.every} onChange={(e) => ask({ own: { ...q.own, every: Number(e.target.value) } })}>
                      {[2, 3, 4, 6, 10].map((n) => (
                        <option key={n} value={n}>
                          {t('one_track_in_n', { n })}
                        </option>
                      ))}
                    </Select>
                  </Field>
                )}
              </div>
            </Fold>
            {s.can('streamers') && (
              <Fold title={t('who_goes_live_and_when')} note={turns.length ? plural(turns.length, 'n_live_shows') : ''}>
                <p className="text-note text-muted">{t('who_goes_live_and_when_help')}</p>
                {d.djs.filter((x) => x.schedule?.length).map((x) => (
                  <p key={x.id} className="text-sm">
                    <strong>{x.name}</strong> {x.schedule!.map(slotText).join('; ')}
                  </p>
                ))}
                {q.turns.map((x, i) => {
                  const put = (o: Partial<Turn>) => ask({ turns: q.turns.map((y, k) => (k === i ? { ...y, ...o } : y)) })
                  return (
                    <fieldset key={i} className="grid gap-3 rounded-ctl border border-line p-3">
                      <legend className="sr-only">{t('live_show_n', { n: i + 1 })}</legend>
                      <div className="flex flex-wrap items-end gap-3">
                        <Field label={t('who_goes_live')}>
                          <Select value={x.dj} onChange={(e) => put({ dj: Number(e.target.value) })}>
                            {d.djs.map((y) => (
                              <option key={y.id} value={y.id}>
                                {y.name}
                              </option>
                            ))}
                          </Select>
                        </Field>
                        <Field label={t('from_time')}>
                          <Input type="time" required value={hhmm(x.from)} onChange={(e) => put({ from: fromHhmm(e.target.value) })} />
                        </Field>
                        <Field label={t('to_time')}>
                          <Input type="time" required value={hhmm(x.to)} onChange={(e) => put({ to: fromHhmm(e.target.value) })} />
                        </Field>
                        <IconButton label={t('remove_this_live_show')} onClick={() => ask({ turns: q.turns.filter((_, k) => k !== i) })}>
                          <Trash2 className="size-4" />
                        </IconButton>
                      </div>
                      <DayButtons days={x.days} onChange={(days) => put({ days })} />
                    </fieldset>
                  )
                })}
                {d.djs.length ? (
                  <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => ask({ turns: [...q.turns, { dj: d.djs[0].id, days: [1, 2, 3, 4, 5], from: 1800, to: 2000 }] })}>
                    {t('add_a_live_show')}
                  </Button>
                ) : (
                  <p className="text-sm">
                    {t('there_are_no_djs_yet')}{' '}
                    <Link className="font-semibold underline" to={s.link('djs')}>
                      {t('djs_and_recordings')}
                    </Link>
                  </p>
                )}
              </Fold>
            )}
            {(!!d.today.length || !!d.clocks?.length) && (
              <Fold title={t('what_you_have_already')} note={plural(keep.length, 'n_stay')}>
                <p className="text-note text-muted">{t('what_you_have_already_help')}</p>
                <div className="grid gap-1 sm:grid-cols-2">
                  {d.today.map((x) => (
                    <Checkbox key={x.id} checked={keep.includes(x.id)} onChange={(on) => ask({ keep: on ? [...keep, x.id] : keep.filter((y) => y !== x.id) })} label={x.show && x.show !== x.name ? `${x.name} (${x.show})` : x.name} />
                  ))}
                </div>
                {!!d.clocks?.length && <p className="text-note text-muted">{t('the_clocks_go_off', { names: d.clocks.join(', ') })}</p>}
              </Fold>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" variant={w ? undefined : 'primary'} icon={<Wand2 className="size-4" />} busy={busy === 'plan'}>
              {w ? t('prepare_it_again') : t('prepare_the_week')}
            </Button>
            <p className="text-note text-muted">{t('nothing_goes_on_air_yet')}</p>
          </div>
        </form>
      </Panel>
      {w && (
        <>
          <section ref={mine} className="scroll-mt-4">
            <Panel title={t('your_week')}>
              <div className="grid gap-5">
                {!!w.notes.length && (
                  <ul className="grid gap-2">
                    {w.notes.map((x) => (
                      <li key={x} className="flex gap-2 text-sm">
                        <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber" />
                        <span>{x}</span>
                      </li>
                    ))}
                  </ul>
                )}
                {brushes.length > 1 ? (
                  <>
                    <Question text={t('choose_some_music_then_paint_the_hours')} help={t('paint_the_hours_help')}>
                      <div role="radiogroup" aria-label={t('choose_some_music_then_paint_the_hours')} className="flex flex-wrap gap-2">
                        {brushes.map((x) => (
                          <label key={x.i} className={cx('flex min-h-9 cursor-pointer items-center gap-2 rounded-ctl border px-3 text-sm font-semibold has-focus-visible:outline-2 has-focus-visible:outline-brand', brush === x.i ? 'border-brand bg-brand-soft/50' : 'border-line')}>
                            <input type="radio" name="brush" className="sr-only" checked={brush === x.i} onChange={() => setBrush(x.i)} />
                            <i className="size-3.5 rounded-[3px]" style={{ background: x.color }} />
                            {x.name}
                          </label>
                        ))}
                      </div>
                    </Question>
                    <WeekGrid hours={w.hours} lists={w.lists} brush={Math.min(brush, w.lists.length - 1)} stays={stays} live={live} onChange={(hours) => (change({ hours }), trial.reset())} />
                  </>
                ) : (
                  <p className="text-sm">{t('the_same_music_all_week')}</p>
                )}
                <Fold title={t('the_playlists_of_this_week')} note={plural(w.lists.length, 'n_playlists_made')}>
                  <ul className="grid gap-4">
                    {w.lists.map((x, i) => (
                      <li key={i} className="grid items-end gap-x-4 gap-y-1 sm:grid-cols-[14rem_minmax(0,1fr)]">
                        <Field label={t('name_of_the_playlist_n', { n: i + 1 })}>
                          <Input required maxLength={80} value={x.name} onChange={(e) => change({ lists: w.lists.map((y, k) => (k === i ? { ...y, name: e.target.value } : y)) })} />
                        </Field>
                        <p className="text-sm wrap-anywhere">
                          {made(x)}
                          <span className="block text-note text-muted">
                            {plural(x.tracks, 'n_tracks')}
                            {x.hours > 0 && `, ${t('n_hours_of_music', { n: round(x.hours) })}`}
                            {['part', 'new'].includes(x.role) && `. ${plural(weekly(i), 'on_air_n_hours_a_week')}`}
                          </span>
                        </p>
                      </li>
                    ))}
                  </ul>
                </Fold>
                {(w.energy || draft.energy) && <Switch checked={!!w.energy} onChange={(on) => setDraft((x) => ({ ...x, week: { ...x.week!, energy: on ? x.energy! : null }, energy: on ? null : x.week!.energy }))} label={t('calm_at_night_lively_by_day')} help={t('calm_at_night_lively_by_day_help')} />}
              </div>
            </Panel>
          </section>
          <Panel title={t('try_it_track_by_track')}>
            <form
              className="flex flex-wrap items-end gap-3"
              onSubmit={(e) => {
                e.preventDefault()
                trial.mutate()
              }}
            >
              <Field label={t('day')}>
                <Select value={when.day} onChange={(e) => setWhen({ ...when, day: Number(e.target.value) })}>
                  {DAYS.map((x, i) => (
                    <option key={x} value={i}>
                      {x}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('from_time')}>
                <Select value={when.hour} onChange={(e) => setWhen({ ...when, hour: Number(e.target.value) })}>
                  {Array.from({ length: 24 }, (_, h) => (
                    <option key={h} value={h}>
                      {hourMark(h)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Button type="submit" icon={<Drama className="size-4" />} busy={trial.isPending}>
                {t('see_three_hours')}
              </Button>
            </form>
          </Panel>
          {trial.error ? <ErrorBox error={trial.error} retry={() => trial.mutate()} /> : null}
          {trial.data && <RehearsalView r={trial.data} />}
          <Panel title={t('put_it_on_air')}>
            <p className="mb-3 text-sm">{t('put_it_on_air_help')}</p>
            <div className="flex flex-wrap gap-2">
              <Button variant="primary" icon={<Radio className="size-4" />} busy={busy === 'air'} disabled={w.lists.some((x) => !x.name.trim())} onClick={() => void air()}>
                {t('put_it_on_air')}
              </Button>
              <Button
                icon={<RotateCcw className="size-4" />}
                onClick={async () => {
                  if (await confirm({ title: t('throw_this_week_away_question'), action: t('throw_it_away'), danger: true })) {
                    setDraft(START)
                    trial.reset()
                    scrollTo({ top: 0, behavior: glide() })
                  }
                }}
              >
                {t('throw_it_away')}
              </Button>
            </div>
          </Panel>
        </>
      )}
    </>,
  )
}
