import { useQuery } from '@tanstack/react-query'
import { LineChart, TrendingDown, TrendingUp } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { clock, dayShort, dec, hour, hourRange, instant, int, songLabel } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, Input, Loading, Notice, Panel, Segmented, Select, cx } from '@/ui'
import { ChartPanel } from '@/ui/charts'
import { FlowChart } from '@/ui/flow-chart'
import type { Mark } from '@/ui/flow-chart'

interface Choice {
  kind: 'live' | 'show' | 'episode'
  id: number
  title: string
  of: string
  from: string
  to: string
  listens: number
}
interface Curve {
  kind: 'air' | 'episode'
  title: string
  from: string | null
  length: number
  here: number[]
  in: number[]
  out: number[]
  all: number[]
  apps: number[] | null
  people: number
  pieces: number
  whole: number
  few: boolean
  needed: number
  marks: Mark[]
  talk: [number, number][]
  words: string[] | null
  words_at: { recording?: number; podcast?: number; episode?: number } | null
  moments: { minute: number; lost: boolean; n: number; usual: number }[]
}

/** Minute by minute who comes in and who leaves, next to what was on and to the words. */
export function CurveView() {
  const s = useStation()
  const [at, setAt] = useSearchParams()
  const [asking, setAsking] = useState(false)
  const tz = s.overview?.station.timezone
  const list = useQuery({ queryKey: [s.id, 'stats', 'curves'], queryFn: () => api.get<{ off: boolean; rows: Choice[] }>(s.base + '/reports/curves') })
  const episode = at.get('episode')
  const kind = episode || at.get('what') === 'episodes' ? 'episodes' : 'air'
  const rows = (list.data?.rows ?? []).filter((x) => (x.kind === 'episode') === (kind === 'episodes'))
  const from = at.get('from')
  const to = at.get('to')
  const key = (x: Choice) => `${x.from}|${x.to}`
  const own = !!from && !rows.some((x) => key(x) === `${from}|${to}`)
  // Without a choice, the last one.
  const pick = kind === 'episodes' ? { episode: episode ?? (rows[0] && String(rows[0].id)) } : from && to ? { from, to } : rows[0] ? { from: rows[0].from, to: rows[0].to } : null
  const ready = !!pick && Object.values(pick).every(Boolean)
  const q = useQuery({ queryKey: [s.id, 'stats', 'curve', pick], enabled: ready, queryFn: () => api.get<Curve>(`${s.base}/reports/curve${qs(pick!)}`) })
  if (list.error) return <ErrorBox error={list.error} retry={list.refetch} />
  if (!list.data) return <Loading rows={10} />
  if (list.data.off && kind === 'air')
    return (
      <Panel>
        <Empty title={t('advice_needs_the_statistics')} icon={<LineChart />}>
          {t('advice_statistics_are_off')}
        </Empty>
      </Panel>
    )
  const name = (x: Choice) => `${x.title}, ${dayShort(x.from, tz)}, ${hourRange(x.from, x.to, tz)}${x.of ? ` (${x.of})` : ''}`
  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-end gap-3">
        <Segmented
          label={t('curve_of_what')}
          value={kind}
          onChange={(x) => setAt(x === 'episodes' ? { what: 'episodes' } : {}, { replace: true })}
          options={[
            { value: 'air', label: t('on_air_shows') },
            { value: 'episodes', label: t('episodes') },
          ]}
        />
        {(rows.length > 0 || own) && (
          <Field label={kind === 'air' ? t('show_or_live') : t('episode')} className="w-full min-w-0 sm:w-auto sm:max-w-xl sm:flex-1">
            <Select value={kind === 'air' ? `${pick?.from}|${pick?.to}` : (pick?.episode ?? '')} onChange={(e) => setAt(kind === 'air' ? { from: e.target.value.split('|')[0], to: e.target.value.split('|')[1] } : { episode: e.target.value }, { replace: true })}>
              {own && from && to && (
                <option value={`${from}|${to}`}>
                  {dayShort(from, tz)}, {hourRange(from, to, tz)}
                </option>
              )}
              {rows.map((x) =>
                x.kind === 'episode' ? (
                  <option key={x.id} value={x.id}>
                    {x.title} ({x.of}): {plural(x.listens, 'n_listens')}
                  </option>
                ) : (
                  <option key={x.kind + x.id + x.from} value={key(x)}>
                    {name(x)}
                  </option>
                ),
              )}
            </Select>
          </Field>
        )}
        {kind === 'air' && <Button onClick={() => setAsking(true)}>{t('choose_day_and_hours')}</Button>}
      </div>
      {!ready ? (
        <Panel>
          <Empty title={kind === 'air' ? t('no_show_to_look_at') : t('no_episode_to_look_at')} icon={<LineChart />}>
            {kind === 'air' ? t('no_show_to_look_at_why') : t('no_podcast_listens_yet_why')}
          </Empty>
        </Panel>
      ) : q.error ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !q.data ? (
        <Loading rows={10} />
      ) : (
        <Drawn c={q.data} tz={tz} />
      )}
      {asking && <Hours tz={tz} onClose={() => setAsking(false)} onPick={(from, to) => setAt({ from, to }, { replace: true })} />}
    </div>
  )
}

function Hours({ tz, onClose, onPick }: { tz?: string; onClose: () => void; onPick: (from: string, to: string) => void }) {
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const pick = async () => {
    const a = instant(from, tz)
    const b = instant(to, tz)
    if (!(+new Date(b) - +new Date(a) >= 60_000 && +new Date(b) - +new Date(a) <= 12 * 3600_000)) throw new Error(t('choose_from_a_minute_to_twelve_hours'))
    onPick(new Date(a).toISOString(), new Date(b).toISOString())
  }
  return (
    <FormDialog open size="sm" title={t('choose_day_and_hours')} action={t('show_the_curve')} onClose={onClose} onSubmit={pick}>
      <Field label={t('from_date')}>
        <Input type="datetime-local" required value={from} onChange={(e) => setFrom(e.target.value)} />
      </Field>
      <Field label={t('to_date')} help={t('twelve_hours_at_most')}>
        <Input type="datetime-local" required value={to} onChange={(e) => setTo(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

function Drawn({ c, tz }: { c: Curve; tz?: string }) {
  const s = useStation()
  const air = c.kind === 'air'
  const when = (m: number) => (air ? hour(+new Date(c.from!) + m * 60_000, tz) : clock(m * 60))
  const on = (m: number) => c.marks.filter((x) => x.kind !== 'live' && x.at < (m + 1) * 60 && x.at + x.seconds > m * 60)
  /** What was on for the longest part of that minute. */
  const main = (m: number) => on(m).sort((a, b) => over(b, m) - over(a, m))[0]
  const over = (x: Mark, m: number) => Math.min(x.at + x.seconds, (m + 1) * 60) - Math.max(x.at, m * 60)
  const what = (x?: Mark) => (x ? (x.kind === 'track' ? songLabel({ title: x.title, artist: x.artist ?? '' }) : x.title) : '')
  const said = (m: number) => c.words?.[m] ?? ''
  /** People leave because of what they have just heard. */
  const before = (m: number) => [m > 0 && said(m - 1), said(m)].filter(Boolean).join(' ')
  const people = Math.max(...c.here, 0)
  const w = c.words_at
  const words = w && (w.recording ? `shows/recordings/${w.recording}/words` : `podcasts/${w.podcast}/episodes/${w.episode}`)
  const empty = !people && !c.apps?.some(Boolean)
  return (
    <>
      {!air && (
        <Notice>
          {t('what_is_known_of_an_episode', { page: plural(c.people, 'n_people'), pieces: plural(c.pieces, 'n_people'), whole: plural(c.whole, 'n_people') })}
        </Notice>
      )}
      {empty ? (
        <Panel>
          <Empty icon={<LineChart />} title={air ? t('nobody_was_listening') : t('nobody_heard_it_on_your_page')}>
            {air ? t('no_listening_in_this_period') : t('nobody_heard_it_on_your_page_why')}
          </Empty>
        </Panel>
      ) : (
        <>
          <ChartPanel
            title={t('who_listens_minute_by_minute')}
            note={air ? t('n_different_people_at_most_n_together', { people: plural(c.people, 'n_people'), n: int(people) }) : t('the_line_is_your_page')}
            head={[t('time'), t('people'), t('came_in'), t('left_word'), t('on_air')]}
            rows={c.here.map((v, m) => [when(m), Math.round(v), c.in[m], c.out[m], what(main(m))])}
          >
            <FlowChart here={c.here} may={c.apps ?? undefined} came={c.in} left={c.out} all={c.all} marks={c.marks} talk={c.talk} label={when} title={when} note={(m) => [what(main(m)), said(m) && `“${said(m)}”`].filter(Boolean).join(' · ') || undefined} />
            <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-note text-muted">
              <Key color="var(--c-ok)" text={t('came_in')} />
              <Key color="var(--c-lamp)" text={t('left_word')} />
              {c.marks.some((x) => x.kind === 'track') && <Key color="var(--c-s1)" text={t('tracks')} />}
              {c.marks.some((x) => x.kind === 'chapter') && <Key color="var(--c-s1)" text={t('chapters')} />}
              {c.marks.some((x) => x.kind === 'sponsor') && <Key color="var(--c-s2)" text={t('sponsors')} />}
              {c.marks.some((x) => ['jingle', 'announcement', 'host'].includes(x.kind)) && <Key color="var(--c-other)" text={t('jingles_and_voices')} />}
              {c.talk.length > 0 && <Key color="var(--c-s3)" text={t('somebody_is_talking')} />}
            </ul>
          </ChartPanel>
          <Panel title={t('the_minutes_that_matter')}>
            {c.few ? (
              <p className="text-sm text-muted">{t('too_few_to_say_which_minutes', { people: plural(c.people, 'n_people'), needed: c.needed })}</p>
            ) : !c.moments.length ? (
              <p className="text-sm text-muted">{t('no_minute_stands_out')}</p>
            ) : (
              <ul>
                {c.moments.map((x) => (
                  <li key={x.minute + String(x.lost)} className="grid grid-cols-[auto_1fr] gap-x-3 border-b border-line/60 py-4 first:pt-0 last:border-0">
                    <span className={cx('mt-0.5 grid size-9 place-items-center rounded-full [&>svg]:size-4.5', x.lost ? 'bg-lamp-soft text-lamp' : 'bg-ok-soft text-ok')} aria-hidden>
                      {x.lost ? <TrendingDown /> : <TrendingUp />}
                    </span>
                    <div className="min-w-0 text-sm">
                      <p className="text-base font-semibold">{t(x.lost ? 'at_time_n_left' : 'at_time_n_came', { time: when(x.minute), n: int(x.n) })}</p>
                      <p className="text-muted">{t('usually_in_a_minute', { n: dec(x.usual, x.usual < 10 ? 1 : 0) })}</p>
                      {main(x.minute) && <p className="mt-1 break-words">{t('on_air_was', { what: what(main(x.minute)) })}</p>}
                      {before(x.minute) && <p className="mt-1 max-w-prose break-words text-muted">“{before(x.minute)}”</p>}
                    </div>
                  </li>
                ))}
              </ul>
            )}
            {c.all.length > 0 && <p className="mt-3 text-sm text-muted">{t('everybody_left_together', { times: c.all.slice(0, 5).map(when).join(', ') })}</p>}
            {!c.words && words && (s.can('streamers') || s.can('podcasts')) && (
              <p className="mt-3 text-sm">
                <Link className="font-semibold underline underline-offset-2" to={s.link(words)}>
                  {t('write_down_the_words_to_see_them_here')}
                </Link>
              </p>
            )}
          </Panel>
          <p className="max-w-prose text-note text-muted">{air ? t('how_to_read_the_curve') : t('how_to_read_the_curve_of_an_episode')}</p>
        </>
      )}
    </>
  )
}

const Key = ({ color, text }: { color: string; text: string }) => (
  <li className="flex items-center gap-1.5">
    <span className="size-2.5 rounded-xs" style={{ background: color }} aria-hidden />
    {text}
  </li>
)
