import { t } from '@/lib/i18n'
import { int } from '@/lib/format'
import { useMe } from '@/lib/station'
import { Panel, Table } from '@/ui'

/** What each feature wants from the server: megabytes of memory and hundredths of a core. Measured on a small server; the processor, on one of the last years. */
const COSTS = {
  station: { name: () => t('cost_station'), memory: 240, cpu: 8 },
  another: { name: () => t('cost_another'), memory: 100, cpu: 5 },
  mp3: { name: () => t('cost_mp3'), memory: 12, cpu: 1 },
  aac: { name: () => t('cost_aac'), memory: 48, cpu: 1 },
  hls: { name: () => t('cost_hls'), memory: 30, cpu: 2 },
  hundred: { name: () => t('cost_hundred'), memory: 10, cpu: 6 },
  video: { name: () => t('cost_video_720'), memory: 95, cpu: 12 },
  video1080: { name: () => t('cost_video_1080'), memory: 235, cpu: 22 },
  words: { name: () => t('cost_words'), memory: 220, cpu: 100 },
  voices: { name: () => t('cost_voices'), memory: 1000, cpu: 150 },
} as const

export type Costly = keyof typeof COSTS
const size = (mb: number) => int(mb) + ' MB'

/** Before something is turned on, on a server with little memory: what it takes. Elsewhere nothing. */
export function Cost({ of }: { of: Costly }) {
  const small = useMe().data?.small
  const c = COSTS[of]
  if (!small) return null
  return <p className="text-note text-muted">{t('on_this_small_server_it_takes', { memory: size(c.memory), percent: int(c.cpu) })}</p>
}

export function CostsPanel() {
  const small = useMe().data?.small
  return (
    <Panel flush title={t('what_each_feature_costs')}>
      <p className="max-w-[80ch] px-5 pb-3 text-sm text-muted">{small ? t('this_is_a_small_server') : t('measured_on_a_server_with_one_gb')}</p>
      <Table head={[t('feature'), { label: t('memory'), className: 'text-right' }, { label: t('processor'), className: 'text-right' }]}>
        {Object.entries(COSTS).map(([k, c]) => (
          <tr key={k}>
            <td>{c.name()}</td>
            <td className="num text-right whitespace-nowrap">{size(c.memory)}</td>
            <td className="num text-right whitespace-nowrap">{t('percent_of_a_core', { percent: int(c.cpu) })}</td>
          </tr>
        ))}
      </Table>
    </Panel>
  )
}
