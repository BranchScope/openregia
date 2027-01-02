import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Radio, Settings2, Trophy } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { DAYS, date, fromHhmm, hhmm, hour } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { ChartConfig, ChartRow, Station } from '@/lib/types'
import { Move } from '@/public/chart'
import { Art, Button, Empty, ErrorBox, Field, FormDialog, Input, Loading, Notice, NumberInput, Page, Panel, Segmented, Select, Switch, Table, confirm, useAction, useForm } from '@/ui'
import { TrackLink } from '@/ui/track-link'
import { VoicePick, firstVoice, useVoices } from '@/ui/voice-pick'

interface Week {
  id: number
  made_at: string
  aired_at: string | null
  rows: ChartRow[]
}
interface View {
  now: ChartRow[]
  weeks: Week[]
  next: string
}

/** The tracks people liked most in the last seven days. */
export function ChartPage() {
  const s = useStation()
  const { run, busy } = useAction()
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const q = useQuery({ queryKey: [s.id, 'chart'], refetchInterval: 60_000, queryFn: () => api.get<View>(s.base + '/chart') })
  const [edit, setEdit] = useState(false)
  const [week, setWeek] = useState('now')
  const c = st?.chart
  const v = q.data
  const w = v?.weeks.find((x) => String(x.id) === week)
  const rows = w ? w.rows : (v?.now ?? [])
  const when = (x: string) => t('day_at_time', { day: date(x, { weekday: 'long', day: 'numeric', month: 'long', timeZone: st?.timezone }), time: hour(x, st?.timezone) })
  return (
    <Page
      title={t('weekly_chart')}
      intro={t('votes_requests_and_plays_of_the')}
      actions={
        <>
          {s.can('broadcast') && !!rows.length && s.overview?.status.running && (
            <Button
              busy={busy === 'air'}
              icon={<Radio className="size-4" />}
              onClick={async () => {
                if (await confirm({ title: t('broadcast_the_chart_now_question'), body: t('it_starts_after_the_track_on'), action: t('broadcast_it') })) await run('air', () => api.post(s.base + '/chart/air').then(() => q.refetch()), t('the_chart_starts_after_this_track'))
              }}
            >
              {t('broadcast_it_now')}
            </Button>
          )}
          {s.can('profile') && c && (
            <Button variant={c.enabled ? 'soft' : 'primary'} icon={<Settings2 className="size-4" />} onClick={() => setEdit(true)}>
              {c.enabled ? t('settings') : t('turn_on_the_chart')}
            </Button>
          )}
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {c?.enabled && v && (
        <Notice>
          {t('the_chart_closes_when', { when: when(v.next) })} {c.air ? (c.voice ? t('then_a_voice_presents_it_on_air') : t('then_it_goes_on_air')) : t('then_it_comes_out_on_the')}
        </Notice>
      )}
      <Panel
        title={w ? t('chart_of_day', { day: date(w.made_at, { day: 'numeric', month: 'long', timeZone: st?.timezone }) }) : t('how_it_stands_now')}
        flush
        actions={
          !!v?.weeks.length && (
            <Select className="w-auto" aria-label={t('which_chart')} value={week} onChange={(e) => setWeek(e.target.value)}>
              <option value="now">{t('how_it_stands_now')}</option>
              {v.weeks.map((x) => (
                <option key={x.id} value={x.id}>
                  {date(x.made_at, { day: 'numeric', month: 'long', timeZone: st?.timezone })}
                </option>
              ))}
            </Select>
          )
        }
      >
        {!v ? (
          <Loading />
        ) : !rows.length ? (
          <Empty title={t('the_chart_is_still_empty')} icon={<Trophy />}>
            {t('it_fills_up_as_people_vote')}
          </Empty>
        ) : (
          <Table head={['', t('track'), ...[t('compared_to_last_week'), t('votes'), t('requests_header'), t('plays')].map((label) => ({ label, className: 'max-md:hidden' })), t('points')]}>
            {rows.map((r) => (
              <tr key={r.place}>
                <td className="num w-10 text-right text-lg font-bold">{r.place}</td>
                <td>
                  <div className="flex items-center gap-3">
                    <Art src={r.art} className="size-10 rounded-ctl" />
                    <div className="min-w-0">
                      <p className="font-semibold">
                        <TrackLink of={r.song_id}>{r.title}</TrackLink>
                      </p>
                      <p className="text-note text-muted">{r.artist}</p>
                      <p className="num text-note text-muted md:hidden">
                        <Move r={r} /> {t('votes')} {r.votes}, {t('requests_header')} {r.requests}, {t('plays')} {r.plays}
                      </p>
                    </div>
                  </div>
                </td>
                <td className="max-md:hidden">
                  <Move r={r} /> <span className="text-note text-muted">{plural(r.weeks, 'n_weeks_in_the_chart')}</span>
                </td>
                <td className="num max-md:hidden">{r.votes}</td>
                <td className="num max-md:hidden">{r.requests}</td>
                <td className="num max-md:hidden">{r.plays}</td>
                <td className="num font-semibold">{r.score}</td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {edit && c && <ChartForm c={c} onClose={() => setEdit(false)} />}
    </Page>
  )
}

function ChartForm({ c, onClose }: { c: ChartConfig; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const voices = useVoices().data
  const f = useForm<ChartConfig>(c.day ? c : { ...c, enabled: true, air: false, size: 20, day: 7, time: 1800, votes: 3, requests: 3, plays: 1, voice: '', speed: 1 })
  const save = async () => {
    qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { chart: f.v }))
    await qc.invalidateQueries({ queryKey: [s.id, 'chart'] })
    onClose()
  }
  return (
    <FormDialog open title={t('weekly_chart')} onClose={onClose} onSubmit={save}>
      <Switch {...f.flag('enabled')} label={t('make_a_chart_every_week')} help={t('it_also_appears_on_the_public')} />
      {f.v.enabled && (
        <>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label={t('it_closes_on')}>
              <Select value={f.v.day} onChange={(e) => f.set('day', Number(e.target.value))}>
                {DAYS.map((d, i) => (
                  <option key={d} value={i + 1}>
                    {d}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('closes_at_time')}>
              <Input type="time" required value={hhmm(f.v.time)} onChange={(e) => f.set('time', fromHhmm(e.target.value))} />
            </Field>
            <Field label={t('how_many_tracks')}>
              <NumberInput min={3} max={40} {...f.num('size')} />
            </Field>
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-semibold">{t('how_many_points_each_is_worth')}</legend>
            <div className="grid grid-cols-3 gap-4">
              <Field label={t('a_vote')}>
                <NumberInput min={0} max={10} {...f.num('votes')} />
              </Field>
              <Field label={t('a_request')}>
                <NumberInput min={0} max={10} {...f.num('requests')} />
              </Field>
              <Field label={t('a_play')}>
                <NumberInput min={0} max={10} {...f.num('plays')} />
              </Field>
            </div>
          </fieldset>
          <Switch {...f.flag('air')} label={t('broadcast_it_as_a_show')} help={t('when_it_closes_from_the_last')} />
          {f.v.air && (
            <div className="grid gap-4 border-l-2 border-line pl-5">
              <Segmented
                label={t('who_presents_it')}
                value={f.v.voice ? 'voice' : 'none'}
                onChange={(x) => f.set('voice', x === 'none' ? '' : firstVoice(voices))}
                options={[
                  { value: 'none', label: t('only_the_tracks') },
                  { value: 'voice', label: t('a_synthetic_voice') },
                ]}
              />
              {f.v.voice && <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />}
              {f.v.voice && voices && !voices.on && <p className="text-note text-muted">{t('the_voices_are_off_on_this')}</p>}
            </div>
          )}
        </>
      )}
    </FormDialog>
  )
}
