import { useQuery } from '@tanstack/react-query'
import { Pencil } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, date, dateTime, day, dec, int, timeOfDay } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Media, PlaylistRef } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Fold, LinkButton, Loading, Notice, Page, Panel, Table, Tag } from '@/ui'
import { AreaChart, ChartPanel, Columns } from '@/ui/charts'
import { MediaEditor } from '@/ui/media-editor'
import { TrackLink } from '@/ui/track-link'

interface Version {
  id: number
  unique_id: string
  art_updated_at: number
  title: string
  artist: string
  album: string
  year: string
  length: number
  version: string
  why: 'same' | 'artist' | 'title'
  plays: number
}
interface Numbers {
  plays: number
  first: string | null
  last: string | null
  seconds: number
  air: number
  usual: number
  months: { t: string; plays: number; seconds: number }[]
  hours: number[]
  list: { id: number; started_at: string; source: string; listeners_start: number; listeners_end: number; seconds: number; duration: number }[]
  stay: { people: number; plays: number; left: number[]; usual: number[]; joined: number; length: number } | null
  likes: number
  dislikes: number
  hearts: number
  requests: number
  chart: { made_at: string; place: number }[]
  best: number
  weeks: number
}
interface View {
  track: { song_id: string; title: string; artist: string; album: string; art: string; media: Media | null; version: string }
  words: { lines: { at: number; text: string }[]; text: string; found: boolean } | null
  versions: Version[]
  playlists: PlaylistRef[]
  numbers: Numbers | null
}

const WHY = { same: () => t('the_same_recording'), artist: () => t('the_same_song'), title: () => t('the_same_title_by_others') }

/** Everything about a track: when it played, who stayed, what people said of it, its words and its other versions. */
export function TrackPage() {
  const s = useStation()
  const { ref } = useParams()
  const [edit, setEdit] = useState(false)
  const q = useQuery({ queryKey: [s.id, 'track', ref], queryFn: () => api.get<View>(`${s.base}/tracks/${ref}`) })
  const v = q.data
  const k = v?.track
  const m = k?.media
  return (
    <Page
      title={k ? k.title || m?.path || '' : t('track')}
      intro={k && [k.artist, k.album, m?.year].filter(Boolean).join(', ')}
      actions={
        m &&
        s.can('media') && (
          <Button icon={<Pencil className="size-4" />} onClick={() => setEdit(true)}>
            {t('edit')}
          </Button>
        )
      }
    >
      {q.error && ((q.error as { status?: number }).status === 404 ? <Empty title={t('nobody_knows_this_track')} /> : <ErrorBox error={q.error} retry={q.refetch} />)}
      {q.isLoading && <Loading />}
      {v && k && (
        <>
          {!m && <Notice>{t('this_track_is_not_in_the_library')}</Notice>}
          <Facts v={v} />
          {v.numbers && <Plays n={v.numbers} />}
          {v.numbers?.stay && <Staying s={v.numbers.stay} />}
          {!!v.versions.length && <Versions rows={v.versions} />}
          {v.words && (
            <Panel title={t('lyrics')}>
              {v.words.found && <p className="mb-3 text-note text-muted">{t('these_words_were_found_on_lrclib')}</p>}
              <div className="columns-1 gap-8 text-sm leading-relaxed sm:columns-2">
                {v.words.lines.length ? (
                  v.words.lines.map((l, i) => (
                    <p key={i} className="break-inside-avoid">
                      <span className="num mr-3 text-muted">{clock(l.at)}</span>
                      {l.text || '♪'}
                    </p>
                  ))
                ) : (
                  <p className="whitespace-pre-line">{v.words.text}</p>
                )}
              </div>
            </Panel>
          )}
          {v.numbers && !!v.numbers.list.length && <Times rows={v.numbers.list} all={v.numbers.plays} />}
        </>
      )}
      {edit && m && <MediaEditor
          id={m.id}
          onClose={() => {
            setEdit(false)
            void q.refetch()
          }}
        />}
    </Page>
  )
}

const Fact = ({ name, children }: { name: string; children: ReactNode }) => (
  <div className="min-w-0">
    <dt className="text-note text-muted">{name}</dt>
    <dd className="num font-semibold">{children}</dd>
  </div>
)

function Facts({ v }: { v: View }) {
  const { track: k, numbers: n } = v
  const m = k.media
  const s = useStation()
  const people = n && n.air > 0 ? n.seconds / n.air : 0
  return (
    <Panel>
      <div className="flex flex-wrap items-start gap-5">
        <Art src={k.art} name={k.title} className="size-32 shrink-0 rounded-ctl" />
        <dl className="grid min-w-0 flex-1 grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3 lg:grid-cols-4">
          {n && <Fact name={t('times_on_air')}>{int(n.plays)}</Fact>}
          {n?.first && <Fact name={t('first_time_on_air')}>{day(n.first)}</Fact>}
          {n?.last && <Fact name={t('last_time_on_air')}>{dateTime(n.last)}</Fact>}
          {n && n.seconds > 0 && <Fact name={t('hours_listened')}>{dec(n.seconds / 3600)}</Fact>}
          {n && people > 0 && (
            <Fact name={t('people_listening_on_average')}>
              {dec(people)}
              {n.usual > 0 && <span className="block text-note font-normal text-muted">{t('usually_at_those_hours', { people: dec(n.usual) })}</span>}
            </Fact>
          )}
          {n && (n.likes > 0 || n.dislikes > 0) && (
            <Fact name={t('votes')}>
              👍 {int(n.likes)} 👎 {int(n.dislikes)}
            </Fact>
          )}
          {n && n.hearts > 0 && <Fact name={t('hearts')}>{int(n.hearts)}</Fact>}
          {n && n.requests > 0 && <Fact name={t('requests')}>{int(n.requests)}</Fact>}
          {n && n.weeks > 0 && (
            <Fact name={t('weekly_chart')}>
              {t('best_place_in_the_chart', { place: int(n.best) })}
              <span className="block text-note font-normal text-muted">{plural(n.weeks, 'n_weeks_in_the_chart')}</span>
            </Fact>
          )}
          {m && <Fact name={t('length')}>{clock(m.length)}</Fact>}
          {m && m.bpm > 0 && <Fact name={t('bpm_of_a_track')}>{int(m.bpm)}</Fact>}
          {m?.key && <Fact name={t('musical_key_of_a_track')}>{m.key}</Fact>}
        </dl>
      </div>
      {n?.plays === 0 && <p className="mt-4 text-sm text-muted">{t('it_has_never_been_on_air')}</p>}
      {m && (
        <p className="mt-4 flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted">{t('playlists')}:</span>
          {v.playlists.length
            ? v.playlists.map((p) => (
                <LinkButton key={p.id} small to={s.link(`playlists/${p.id}`)}>
                  {p.name}
                </LinkButton>
              ))
            : t('in_no_playlist')}
        </p>
      )}
    </Panel>
  )
}

function Plays({ n }: { n: Numbers }) {
  if (!n.plays) return null
  const month = (x: string, long?: boolean) => date(x, { month: long ? 'long' : 'short', year: long ? 'numeric' : undefined })
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <ChartPanel title={t('month_by_month')} head={[t('month'), t('plays'), t('hours_listened')]} rows={n.months.map((x) => [month(x.t, true), x.plays, x.seconds / 3600])}>
        <AreaChart points={n.months.map((x) => ({ label: month(x.t), title: month(x.t, true), value: x.plays, extra: x.seconds > 0 ? t('n_hours_listened', { hours: dec(x.seconds / 3600) }) : undefined }))} unit={t('plays_on_an_axis')} running />
      </ChartPanel>
      <ChartPanel title={t('at_what_time_it_plays')} head={[t('hour_of_the_day'), t('plays')]} rows={n.hours.map((x, h) => [timeOfDay(h), x])}>
        <Columns rows={n.hours.map((x, h) => ({ label: timeOfDay(h), value: x }))} format={int} note={(x) => plural(x, 'n_plays')} />
      </ChartPanel>
    </div>
  )
}

function Staying({ s }: { s: NonNullable<Numbers['stay']> }) {
  const at = (i: number) => clock((s.length * i) / (s.left.length - 1))
  const pct = (x: number) => Math.round(x * 100)
  const end = s.left.at(-1)!
  const usual = s.usual.at(-1)
  const gap = usual === undefined ? 0 : end - usual
  return (
    <ChartPanel
      title={t('who_stays_and_who_leaves')}
      note={plural(s.people, 'n_people_when_it_began', { plays: plural(s.plays, 'n_plays') })}
      head={usual === undefined ? [t('moment_of_the_track'), t('people_still_there')] : [t('moment_of_the_track'), t('people_still_there'), t('the_other_tracks')]}
      rows={s.left.map((x, i) => (usual === undefined ? [at(i), pct(x) + '%'] : [at(i), pct(x) + '%', pct(s.usual[i]) + '%']))}
    >
      <AreaChart points={s.left.map((x, i) => ({ label: at(i), title: at(i), value: pct(x) }))} before={usual === undefined ? undefined : s.usual.map(pct)} beforeLabel={t('the_other_tracks')} unit="%" format={(x) => int(x) + '%'} />
      <p className="px-5 pb-5 text-sm">
        {t('n_percent_are_still_there_at_the_end', { percent: int(pct(end)) })}{' '}
        {usual !== undefined && (Math.abs(gap) < 0.02 ? t('as_with_the_other_tracks') : t(gap > 0 ? 'more_than_with_the_other_tracks' : 'fewer_than_with_the_other_tracks', { percent: int(pct(usual)) }))}
        {s.joined > 0 && ' ' + plural(s.joined, 'n_people_arrived_meanwhile')}
      </p>
    </ChartPanel>
  )
}

function Versions({ rows }: { rows: Version[] }) {
  return (
    <Panel flush title={t('other_versions_you_have')}>
      <Table head={[t('title'), t('which_version'), { label: t('length'), className: 'text-right' }, { label: t('plays'), className: 'text-right' }]}>
        {rows.map((x) => (
          <tr key={x.id}>
            <td className="min-w-0">
              <TrackLink of={x.id} className="font-semibold">
                {x.title}
              </TrackLink>
              <span className="block text-note text-muted">{[x.artist, x.album, x.year].filter(Boolean).join(', ')}</span>
            </td>
            <td>
              <span className="flex flex-wrap gap-1.5">
                {x.version && <Tag>{x.version}</Tag>}
                <Tag tone={x.why === 'same' ? 'amber' : 'neutral'}>{WHY[x.why]()}</Tag>
              </span>
            </td>
            <td className="num text-right">{clock(x.length)}</td>
            <td className="num text-right">{int(x.plays)}</td>
          </tr>
        ))}
      </Table>
    </Panel>
  )
}

function Times({ rows, all }: { rows: Numbers['list']; all: number }) {
  return (
    <Fold title={t('when_it_was_on_air')} note={all > rows.length ? t('the_latest_n', { n: int(rows.length) }) : undefined} open={rows.length <= 10}>
      <Table head={[t('when'), t('from'), { label: t('listeners'), className: 'text-right' }]}>
        {rows.map((x) => (
          <tr key={x.id}>
            <td className="num whitespace-nowrap">{dateTime(x.started_at)}</td>
            <td>{x.source}</td>
            <td className="num text-right whitespace-nowrap">{x.listeners_end === x.listeners_start ? int(x.listeners_start) : `${int(x.listeners_start)} → ${int(x.listeners_end)}`}</td>
          </tr>
        ))}
      </Table>
    </Fold>
  )
}
