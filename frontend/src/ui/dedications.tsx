import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, X } from 'lucide-react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useStation } from '@/lib/station'
import type { SongRequest } from '@/lib/types'
import { Button, Panel, useAction } from '.'
import { mediaTitle } from './song-picker'

/** What came with the requests and waits for a yes, before everybody can read it on the page and in the video. */
export function Dedications() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const on = !!s.overview?.station.dedications && s.can('broadcast')
  const q = useQuery({ queryKey: [s.id, 'requests', 'wait'], enabled: on, queryFn: () => api.get<SongRequest[]>(`${s.base}/reports/requests`) })
  const list = on ? q.data?.filter((r) => r.message && r.approved === null) : []
  if (!list?.length) return null
  const say = (r: SongRequest, approved: boolean) => run(`${r.id}${approved}`, () => api.put(`${s.base}/reports/requests/${r.id}`, { approved }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })))
  return (
    <Panel title={t('dedications_to_approve')} flush>
      <ul>
        {list.map((r) => (
          <li key={r.id} className="grid gap-2 border-b border-line/60 px-5 py-3 last:border-0">
            <p className="leading-relaxed break-words">{t('quoted_text', { text: r.message })}</p>
            <p className="text-note text-muted">
              {r.name || t('anonymous')}, {r.media && mediaTitle(r.media)}
            </p>
            <div className="flex flex-wrap gap-2">
              <Button small variant="primary" busy={busy === `${r.id}true`} icon={<Check className="size-4" />} onClick={() => void say(r, true)}>
                {t('show_it_to_everybody')}
              </Button>
              <Button small busy={busy === `${r.id}false`} icon={<X className="size-4" />} onClick={() => void say(r, false)}>
                {t('keep_it_private')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
    </Panel>
  )
}
