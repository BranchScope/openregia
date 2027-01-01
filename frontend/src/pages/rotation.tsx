import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Flame, Plus, Save, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { api } from '@/lib/api'
import { dayShort, dec, int } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Measured, Rotation, RotationGroup, RotationReport } from '@/lib/types'
import { Button, Choice, Empty, ErrorBox, Field, Fold, IconButton, Input, LinkButton, Loading, Meter, Notice, NumberInput, Page, Panel, Select, Table, Tag, useAction } from '@/ui'
import { SongPicker } from '@/ui/song-picker'
import { ScheduleTabs } from './calendar'

type State = Rotation & { styles: Rotation[]; report: RotationReport }

/** How many tracks have been listened to: what follows from it gets better as it goes on. */
export function Measuring({ m }: { m: Measured }) {
  if (!m.total || m.done >= m.total) return null
  return (
    <div className="grid gap-2">
      <p className="text-note text-muted">
        {t('the_server_is_listening_to_your_tracks', { n: int(m.done), total: int(m.total) })} {m.left > 0 && plural(Math.max(1, Math.round(m.left / 60)), 'about_n_minutes_left')}
      </p>
      <Meter progress value={m.done} max={m.total} label={t('tracks_measured')} />
    </div>
  )
}

const nameOf = (l: RotationGroup[], i: number) => l[i]?.name || (i >= l.length ? t('rotation_classics') : i ? t('rotation_less_often') : t('rotation_new'))
const inWords = (r: Rotation) => [...r.groups.map((g) => `${plural(g.weeks, 'for_n_weeks')} ${plural(g.per_day, 'n_times_a_day').toLowerCase()}`), t('rotation_classics').toLowerCase()].join(' → ')

export function RotationPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const can = s.can('playlists')
  const key = [s.id, 'rotation']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<State>(s.base + '/rotation'), refetchInterval: (x) => (x.state.data?.enabled && x.state.data.report.measured.done < x.state.data.report.measured.total ? 15_000 : false) })
  const [v, setV] = useState<Rotation | null>(null)
  const [dirty, setDirty] = useState(false)
  const [pick, setPick] = useState(false)
  useEffect(() => {
    if (q.data && !dirty) setV({ enabled: q.data.enabled, style: q.data.style, groups: q.data.groups, from: q.data.from })
  }, [q.data]) // eslint-disable-line
  useLeave(dirty)
  const numbers = v && v.enabled && v.groups.every((g) => g.weeks > 0 && g.per_day > 0) ? { groups: v.groups, from: v.from } : null
  // What the choice would do, before it is made.
  const would = useQuery({ queryKey: [...key, 'try', numbers], enabled: dirty && !!numbers, queryFn: () => api.post<RotationReport>(s.base + '/rotation/try', { enabled: true, ...numbers }), placeholderData: (x) => x })
  const set = (o: Partial<Rotation>) => {
    setV((x) => ({ ...x!, ...o }))
    setDirty(true)
  }
  const choose = async (style: string) => {
    if (style === 'off') return set({ enabled: false })
    const groups = q.data!.styles.find((x) => x.style === style)?.groups ?? v!.groups
    if (v!.enabled || q.data!.groups.length) return set({ enabled: true, style, groups })
    // The first time: if much of the library has just arrived it is not new music, it is a library that was filled in one go.
    await run('style', async () => {
      const r = await api.post<RotationReport>(s.base + '/rotation/try', { enabled: true, groups })
      set({ enabled: true, style, groups, from: r.total - r.classics > r.total / 3 ? new Date().toISOString() : null })
    })
  }
  const save = () =>
    run('save', async () => {
      const r = await api.put<State>(s.base + '/rotation', v)
      setDirty(false)
      qc.setQueryData(key, r)
      for (const k of ['queue', 'overview', 'rehearsal', 'joints']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    }, t('saved'))
  const move = (media_ids: number[], group: number) => run('move', async () => qc.setQueryData(key, await api.post<State>(s.base + '/rotation/move', { media_ids, group })), t('saved'))
  const group = (i: number, o: Partial<RotationGroup>) => set({ style: '', groups: v!.groups.map((g, k) => (k === i ? { ...g, ...o } : g)) })
  const own = !!v && v.enabled && !v.style
  const report = dirty ? (v?.enabled ? would.data : undefined) : q.data?.report
  const live = !dirty && !!q.data?.enabled
  return (
    <Page title={t('schedule')} intro={t('new_music_plays_often_then_less')}>
      <ScheduleTabs />
      {q.error ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !v || !q.data ? (
        <Loading />
      ) : !q.data.report.total ? (
        <Panel>
          <Empty icon={<Flame />} title={t('no_playlist_with_tracks_yet')} action={<LinkButton variant="primary" to={s.link('playlists')}>{t('open_the_playlists')}</LinkButton>}>
            {t('the_rotation_works_on_the_tracks_of_the_playlists')}
          </Empty>
        </Panel>
      ) : (
        <>
          <Panel title={t('how_much_new_music')}>
            <div className="grid gap-5">
              <fieldset disabled={!can || busy === 'style'} className="contents">
                <Choice
                  columns={2}
                  value={!v.enabled ? 'off' : v.style || 'own'}
                  onChange={(x) => void choose(x)}
                  options={[
                    { value: 'off', label: t('rotation_is_off'), help: t('rotation_off_help') },
                    ...q.data.styles.map((x) => ({ value: x.style, label: t(x.style === 'calm' ? 'a_little_new_music' : x.style === 'big' ? 'like_a_big_station' : 'a_station_of_hits'), help: inWords(x) })),
                    ...(own ? [{ value: 'own', label: t('your_own_numbers'), help: inWords(v) }] : []),
                  ]}
                />
                {v.enabled && (
                  <>
                    <Field label={t('the_tracks_you_already_have')} help={v.from ? t('they_are_classics_help', { day: dayShort(v.from, s.overview?.station.timezone) }) : t('they_count_from_arrival_help')}>
                      <Select className="max-w-md" value={v.from ? 'classics' : 'arrival'} onChange={(e) => set({ from: e.target.value === 'classics' ? (q.data!.from ?? new Date().toISOString()) : null })}>
                        <option value="classics">{t('they_are_all_classics')}</option>
                        <option value="arrival">{t('they_count_from_the_day_they_arrived')}</option>
                      </Select>
                    </Field>
                    <Fold title={t('change_the_numbers')} open={own}>
                      <ol className="grid gap-4">
                        {v.groups.map((g, i) => (
                          <li key={i} className="flex flex-wrap items-end gap-3">
                            <Field label={t('group_n', { n: i + 1 })} className="min-w-40 flex-1">
                              <Input maxLength={40} value={g.name} placeholder={nameOf([{ ...g, name: '' }, { ...g, name: '' }], Math.min(i, 1))} onChange={(e) => group(i, { name: e.target.value })} />
                            </Field>
                            <Field label={t('for_how_many_weeks')} className="w-32">
                              <NumberInput min={1} max={104} value={g.weeks || null} onValue={(n) => group(i, { weeks: n ?? 0 })} />
                            </Field>
                            <Field label={t('plays_a_day_of_each')} className="w-40">
                              <NumberInput min={1} max={24} value={g.per_day || null} onValue={(n) => group(i, { per_day: n ?? 0 })} />
                            </Field>
                            <IconButton label={t('remove_name', { name: nameOf(v.groups, i) })} disabled={v.groups.length < 2} onClick={() => set({ style: '', groups: v.groups.filter((_, k) => k !== i) })}>
                              <Trash2 className="size-4" />
                            </IconButton>
                          </li>
                        ))}
                      </ol>
                      {v.groups.length < 6 && (
                        <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => set({ style: '', groups: [...v.groups, { name: '', weeks: 8, per_day: 1 }] })}>
                          {t('add_a_group')}
                        </Button>
                      )}
                      <p className="text-note text-muted">{t('after_the_last_group_a_track_is_a_classic')}</p>
                    </Fold>
                    <p className="text-note text-muted">{t('never_the_same_artist_twice')}</p>
                  </>
                )}
              </fieldset>
              {can && (
                <Button variant="primary" className="justify-self-start" icon={<Save className="size-4" />} disabled={!dirty || busy === 'save'} onClick={() => void save()}>
                  {t('save')}
                </Button>
              )}
            </div>
          </Panel>
          {v.enabled && report && (
            <Panel title={live ? t('where_your_music_is') : t('where_your_music_would_be')}>
              <div className="grid gap-4">
                <Table head={[t('group'), { label: t('tracks'), className: 'text-right' }, { label: t('plays_a_day_asked'), className: 'text-right' }, ...(live ? [{ label: t('plays_in_the_last_day'), className: 'text-right' }] : [])]}>
                  {[...v.groups, null].map((g, i) => (
                    <tr key={i} className="border-b border-line/60 last:border-0">
                      <td className="py-2.5 pr-3 pl-4 font-semibold sm:pl-5">{nameOf(v.groups, i)}</td>
                      <td className="num px-3 text-right">{int(g ? (report.groups[i]?.tracks ?? 0) : report.classics)}</td>
                      <td className="num px-3 text-right">{g ? g.per_day || '–' : t('the_time_that_is_left')}</td>
                      {live && <td className="num px-3 text-right">{g && report.groups[i]?.tracks ? t('n_each', { n: dec(report.groups[i].played) }) : '–'}</td>}
                    </tr>
                  ))}
                </Table>
                {report.slower > 1.05 && <Notice tone="amber">{t('there_is_too_much_new_music', { n: dec(report.slower) })}</Notice>}
                {!report.classics && !!report.tracks.length && <Notice tone="neutral">{t('there_are_no_classics')}</Notice>}
                {!report.tracks.length && <p className="text-sm text-muted">{t('no_new_music_yet')}</p>}
                {live && <Measuring m={report.measured} />}
              </div>
            </Panel>
          )}
          {live && (
            <Panel
              title={t('new_music_track_by_track')}
              actions={
                can && (
                  <Button small icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
                    {t('move_a_track')}
                  </Button>
                )
              }
              flush
            >
              {!report?.tracks.length ? (
                <p className="px-5 py-4 text-sm text-muted">{t('what_you_add_from_now_on_shows_here')}</p>
              ) : (
                <ul>
                  {report.tracks.map((x) => (
                    <li key={x.media_id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line/60 px-5 py-2.5 last:border-0">
                      <div className="min-w-0 flex-1 basis-52">
                        <p className="truncate text-sm font-semibold">{x.title}</p>
                        <p className="truncate text-note text-muted">{x.artist || t('unknown_artist')}</p>
                      </div>
                      <span className="text-note text-muted">{t('until_day_then_next', { day: dayShort(x.until, s.overview?.station.timezone), group: nameOf(v.groups, x.group + 1) })}</span>
                      <Tag>{plural(x.played, 'n_plays_in_the_last_day')}</Tag>
                      <Select className="w-44!" aria-label={t('group_of_name', { name: x.title })} disabled={!can || busy === 'move'} value={x.group} onChange={(e) => void move([x.media_id], Number(e.target.value))}>
                        {v.groups.map((_, i) => (
                          <option key={i} value={i}>
                            {nameOf(v.groups, i)}
                          </option>
                        ))}
                        <option value={v.groups.length}>{t('rotation_classics')}</option>
                        {x.by_hand && <option value={-1}>{t('by_the_day_it_arrived')}</option>}
                      </Select>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
          )}
          {pick && (
            <SongPicker
              title={t('move_a_track')}
              hint={t('from_there_it_goes_on_by_itself')}
              onClose={() => setPick(false)}
              actions={[
                { label: t('make_it_new'), run: (m) => move([m.id], 0) },
                { label: t('make_it_a_classic'), run: (m) => move([m.id], v.groups.length) },
              ]}
            />
          )}
        </>
      )}
    </Page>
  )
}
