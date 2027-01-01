import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Square, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { bytes, dateTime, dec, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Button, Field, Meter, Notice, NumberInput, Panel, Select, Table, useAction } from '@/ui'

interface Way {
  top: number
  stop: '' | 'cpu' | 'memory' | 'sound' | 'places'
  cpu: number
  bytes: number
  first: number
  disk: number
  doubt: boolean
}
interface Verdict {
  name: string
  kbps: number
  auto: boolean
  people: number
  limit: 'cpu' | 'memory' | 'network' | 'places' | 'sound' | 'tried'
  cpu: number
  memory: number
  network: number
}
interface Crowd {
  line: number
  run: { at: string; seconds: number; station: string; direct: Way; auto: Way | null } | null
  verdicts: Verdict[]
  work: { step: 'looking' | 'direct' | 'auto' | 'stopped'; people: number; target: number; cpu: number; error: string } | null
}

/** Two figures are as many as an estimate deserves. */
const about = (n: number) => {
  const p = 10 ** Math.max(0, Math.floor(Math.log10(Math.max(n, 1))) - 1)
  return int(Math.floor(n / p) * p)
}
/** What gives in: in a table, and in a sentence. */
const LIMITS = {
  cpu: [t('processor'), t('first_to_give_in_cpu')],
  memory: [t('memory'), t('first_to_give_in_memory')],
  network: [t('network'), t('first_to_give_in_network')],
  places: [t('open_connections'), t('first_to_give_in_places')],
  sound: [t('the_sound_was_late'), t('first_to_give_in_sound')],
  tried: [t('more_was_not_tried'), t('first_to_give_in_tried')],
}

/** How many people the server can take: pretend listeners climb until something is about to give in. */
export function CrowdPanel({ stations, change }: { stations: { id: number; name: string }[]; change: boolean }) {
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: ['crowd'],
    queryFn: () => api.get<Crowd>('/system/crowd'),
    refetchInterval: (x) => (x.state.data?.work && x.state.data.work.step !== 'stopped' ? 1000 : 30_000),
  })
  const [station, setStation] = useState(0)
  const [line, setLine] = useState<number | null>(null)
  const saved = q.data?.line ?? 0
  useEffect(() => setLine(saved || null), [saved])
  const again = () => qc.invalidateQueries({ queryKey: ['crowd'] })
  const keep = async () => {
    if ((line ?? 0) !== saved) await api.put('/system/crowd', { line: Math.round(line ?? 0) })
  }
  if (!q.data) return null
  const { work, run: last, verdicts } = q.data
  const going = !!work && work.step !== 'stopped'
  const first = verdicts[0]
  const chosen = stations.some((x) => x.id === station) ? station : stations[0]?.id
  const ways = last ? ([[t('one_connection_each'), last.direct], [t('automatic_quality_hls'), last.auto]] as const).filter((x): x is [(typeof x)[0], Way] => !!x[1]?.top) : []
  const disk = Math.max(0, ...ways.map(([, w]) => w.disk))
  return (
    <Panel title={t('how_many_listeners_it_can_take')}>
      <div className="grid gap-4">
        <p className="-mt-1 max-w-[68ch] text-sm text-muted">{t('crowd_intro')}</p>
        {change && !going && (
          <form
            className="grid max-w-2xl gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              void run('go', () => keep().then(() => api.post('/system/crowd', { station: chosen })).then(again))
            }}
          >
            <div className="grid items-start gap-4 sm:grid-cols-2">
              {stations.length > 1 && (
                <Field label={t('station')}>
                  <Select value={chosen} onChange={(e) => setStation(+e.target.value)}>
                    {stations.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                  </Select>
                </Field>
              )}
              <Field label={t('how_fast_the_server_sends')} help={t('how_fast_the_server_sends_help')}>
                <NumberInput value={line} onValue={setLine} unit="Mbit/s" />
              </Field>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button type="submit" busy={busy === 'go'} disabled={!stations.length} icon={<Users className="size-4" />}>
                {t(last ? 'try_again' : 'try_it')}
              </Button>
              {last && (line ?? 0) !== saved && (
                <Button busy={busy === 'line'} onClick={() => run('line', () => keep().then(again))}>
                  {t('only_work_it_out_again')}
                </Button>
              )}
            </div>
            {!stations.length && <p className="text-sm text-muted">{t('a_station_has_to_be_on_air')}</p>}
          </form>
        )}
        <div className="grid gap-3 text-sm" aria-live="polite">
          {going ? (
            <>
              <p>{work.step === 'looking' ? t('looking_at_the_server_at_rest') : t(work.step === 'auto' ? 'pretend_listeners_automatic' : 'pretend_listeners_there', { n: int(work.people), target: int(work.target), percent: work.cpu })}</p>
              <Meter value={work.people} max={work.target || 1} label={t('pretend_listeners')} progress />
              {change && (
                <Button className="justify-self-start" busy={busy === 'stop'} icon={<Square className="size-4" />} onClick={() => run('stop', () => api.del('/system/crowd').then(again))}>
                  {t('stop')}
                </Button>
              )}
            </>
          ) : (
            work && <Notice tone="amber">{t('the_test_did_not_end', { error: work.error })}</Notice>
          )}
        </div>
        {!going && last && first && (
          <>
            <p className="max-w-[68ch] text-lg font-semibold text-balance">
              {t('about_n_people_at_kbit', { n: about(first.people), kbps: int(first.kbps) })} {LIMITS[first.limit][1]}
            </p>
            <Table head={[t('quality'), { label: t('people'), className: 'text-right' }, t('what_gives_in_first'), ...(['processor', 'memory', 'network'] as const).map((x) => ({ label: t(x), className: 'text-right max-md:hidden' }))]}>
              {verdicts.map((v) => (
                <tr key={v.auto ? '' : v.name}>
                  <td>
                    {v.auto ? t('automatic_quality_hls') : v.name} <span className="num block text-note text-muted">{int(v.kbps)} kbit/s</span>
                  </td>
                  <td className="num text-right font-semibold">{about(v.people)}</td>
                  <td>{LIMITS[v.limit][0]}</td>
                  <td className="num text-right max-md:hidden">{about(v.cpu)}</td>
                  <td className="num text-right max-md:hidden">{about(v.memory)}</td>
                  <td className="num text-right max-md:hidden">{v.network ? about(v.network) : '–'}</td>
                </tr>
              ))}
            </Table>
            {!saved && <Notice tone="amber">{t('without_the_speed_the_network_is_missing')}</Notice>}
            <div className="grid max-w-[68ch] gap-1 text-sm text-muted">
              <p>{t('crowd_tried_on', { when: dateTime(last.at), station: last.station })}</p>
              {ways.map(([name, w]) => (
                <p key={name}>
                  {name}: {plural(w.top, 'n_pretend_listeners_together')} {t('a_thousand_take', { cores: dec(w.cpu * 1000, 2), memory: bytes(w.bytes * 1000), time: int(w.first) })}
                </p>
              ))}
              <p>{disk > 1000 ? t('a_thousand_make_the_disk_read', { speed: bytes(disk * 1000) }) : t('the_disk_is_not_read_for_them')}</p>
              {ways.some(([, w]) => w.doubt) && <p>{t('the_server_had_other_things_to_do')}</p>}
              <p>{t('why_it_is_an_estimate')}</p>
            </div>
          </>
        )}
      </div>
    </Panel>
  )
}
