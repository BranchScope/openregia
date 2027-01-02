import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download, LineChart, Podcast as PodcastIcon } from 'lucide-react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { country, date, day, dayShort, dec, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Podcast } from '@/lib/types'
import { Empty, Field, LinkButton, Notice, Panel, Select, Table, btn } from '@/ui'
import { AreaChart, BarList, ChartPanel, SplitBar } from '@/ui/charts'
import type { Period, PeriodWords } from '@/ui/period'
import { Body, Change, Lead, devices, unknown } from './stats'

interface Count {
  name: string
  n: number
}
interface Numbers {
  since: string | null
  level: string
  summary: { listens: number; before: number; asks: number; robots: number; short: number }
  days: { t: string; n: number; asks: number }[]
  episodes: { id: number; title: string; podcast_id: number; podcast: string; listens: number; before: number; asks: number; ever: number; share: number }[]
  countries: Count[]
  apps: Count[]
  devices: Count[]
}

/** Who listened to the podcasts, counted the way advertisers ask for, next to the plain requests. */
export function PodcastNumbers({ p, words }: { p: Period; words: PeriodWords }) {
  const s = useStation()
  const [search, setSearch] = useSearchParams()
  const podcast = search.get('podcast') ?? ''
  const pods = useQuery({ queryKey: [s.id, 'podcasts'], queryFn: () => api.get<Podcast[]>(s.base + '/podcasts') })
  const q = useQuery({ queryKey: [s.id, 'stats', 'podcasts', p, podcast], placeholderData: keepPreviousData, queryFn: () => api.get<Numbers>(`${s.base}/reports/podcasts${qs({ ...p, podcast })}`) })
  const app = (x: string) => (x === 'page' ? t('your_public_page') : unknown(x))
  const device = (x: string) => devices[x] ?? unknown(x)
  const at = (x: string) => x + 'T12:00:00'
  return (
    <Body q={q}>
      {(r) => {
        if (!r.since)
          return (
            <Panel>
              <Empty icon={<PodcastIcon />} title={t('no_podcast_listens_yet')}>
                {t('no_podcast_listens_yet_why')}
              </Empty>
            </Panel>
          )
        const n = r.summary
        const real = n.asks - n.robots
        const list = (rows: Count[], name: (x: string) => string) => rows.map((x) => ({ name: name(x.name), value: x.n }))
        const table = (rows: Count[], name: (x: string) => string) => rows.map((x) => [name(x.name), x.n])
        return (
          <>
            <div className="flex flex-wrap items-end justify-between gap-4">
              <Lead>
                {t('period_podcasts_had_n_listens', { period: words.name, listens: plural(n.listens, 'n_listens') })} <Change now={n.listens} before={n.before} />
              </Lead>
              {pods.data && pods.data.length > 1 && (
                <Field label={t('podcast')} className="w-full sm:w-64">
                  <Select value={podcast} onChange={(e) => setSearch((x) => (e.target.value ? x.set('podcast', e.target.value) : x.delete('podcast'), x), { replace: true })}>
                    <option value="">{t('all_the_podcasts')}</option>
                    {pods.data.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.title}
                      </option>
                    ))}
                  </Select>
                </Field>
              )}
            </div>
            <Notice>
              {t('a_listen_is_a_person_who', { asks: plural(n.asks, 'n_requests_for_the_files') })} {n.robots > 0 && t('n_were_robots', { n: int(n.robots) })} {real > n.listens && n.short > 0 && plural(n.short, 'n_people_took_less_than_a_minute')}
            </Notice>
            <ChartPanel
              title={t('listens_day_by_day')}
              note={t('counted_since_date', { date: day(at(r.since)) })}
              head={[t('day'), t('listens'), t('requests_for_the_file')]}
              rows={r.days.map((x) => [dayShort(at(x.t)), x.n, x.asks])}
            >
              <AreaChart peak unit={t('listens_lowercase')} format={int} points={r.days.map((x) => ({ label: date(at(x.t), { day: 'numeric', month: 'short' }), title: dayShort(at(x.t)), value: x.n, extra: plural(x.asks, 'n_requests_for_the_files') }))} />
            </ChartPanel>
            <Panel
              title={t('episodes')}
              flush
              actions={
                <a className={btn('soft', true)} href={`/api${s.base}/reports/podcasts${qs({ ...p, podcast, format: 'csv' })}`} download>
                  <Download className="size-4" />
                  CSV
                </a>
              }
            >
              {r.episodes.length ? (
                <Table head={[t('episode'), t('listens'), t('since_it_came_out'), t('requests_for_the_file'), t('heard_on_your_page'), { label: <span className="sr-only">{t('actions')}</span>, className: 'w-12' }]}>
                  {r.episodes.map((e) => (
                    <tr key={e.id}>
                      <td className="min-w-48">
                        <span className="block font-semibold break-words">{e.title}</span>
                        <span className="text-note text-muted">{e.podcast}</span>
                      </td>
                      <td className="num">
                        <span className="font-semibold">{int(e.listens)}</span> <Change now={e.listens} before={e.before} />
                      </td>
                      <td className="num">{int(e.ever)}</td>
                      <td className="num text-muted">{int(e.asks)}</td>
                      <td className="num">{e.share < 0 ? <span className="text-muted">{t('not_known')}</span> : dec(Math.min(e.share, 1) * 100, 0) + '%'}</td>
                      <td>
                        <LinkButton small variant="plain" to={s.link(`stats/moments?episode=${e.id}`)} icon={<LineChart className="size-4" />}>
                          {t('minute_by_minute')}
                        </LinkButton>
                      </td>
                    </tr>
                  ))}
                </Table>
              ) : (
                <p className="px-5 pb-5 text-sm text-muted">{t('no_data_in_this_period')}</p>
              )}
            </Panel>
            <div className="gap-5 lg:columns-2 [&>*]:mb-5 [&>*]:break-inside-avoid">
              <ChartPanel title={t('apps')} head={[t('app'), t('listens')]} rows={table(r.apps, app)}>
                <BarList rows={list(r.apps, app)} format={int} />
              </ChartPanel>
              <ChartPanel title={t('countries')} head={[t('country'), t('listens')]} rows={table(r.countries, country)}>
                <BarList rows={list(r.countries, country)} format={int} />
              </ChartPanel>
              <ChartPanel title={t('what_they_listen_with')} head={[t('device'), t('listens')]} rows={table(r.devices, device)}>
                {r.devices.length ? <SplitBar parts={r.devices.map((c, i) => ({ name: device(c.name), value: c.n, color: i < 5 && c.name && c.name !== 'other' ? `var(--c-s${i + 1})` : 'var(--c-other)' }))} /> : <p className="py-4 text-sm text-muted">{t('no_data_in_this_period')}</p>}
              </ChartPanel>
            </div>
            <p className="max-w-prose text-note text-muted">{t('podcasts_are_counted_by_the_rules')}</p>
          </>
        )
      }}
    </Body>
  )
}
