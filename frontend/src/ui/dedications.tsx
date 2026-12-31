import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, X } from 'lucide-react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useStation } from '@/lib/station'
import type { SongRequest } from '@/lib/types'
import { Album, Button, Panel, useAction } from '.'
import { mediaTitle } from './song-picker'

/** The tracks that listeners asked for, next to the desk: none joins the queue without a yes. */
export function RequestsToApprove() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const on = !!s.overview?.station.enable_requests && s.can('broadcast')
  const q = useQuery({ queryKey: [s.id, 'requests', 'wait'], enabled: on, queryFn: () => api.get<SongRequest[]>(`${s.base}/reports/requests`) })
  const list = on ? q.data?.filter((r) => !r.accepted) : []
  if (!list?.length) return null
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })
  return (
    <Panel title={t('requests_to_approve')} flush>
      <ul>
        {list.map((r) => (
          <li key={r.id} className="grid gap-2 border-b border-line/60 px-5 py-3 last:border-0">
            <div>
              <p className="font-semibold break-words">{r.media ? mediaTitle(r.media) : t('deleted_track')}</p>
              {r.media?.artist && <p className="text-note text-muted">{r.media.artist}</p>}
              <Album name={r.media?.album} />
              <p className="text-note text-muted">{r.name ? t('asked_by_name', { name: r.name }) : t('anonymous')}</p>
              {r.message && <p className="text-note break-words text-muted">{t('quoted_text', { text: r.message })}</p>}
            </div>
            <div className="flex flex-wrap gap-2">
              <Button small variant="primary" busy={busy === `yes${r.id}`} icon={<Check className="size-4" />} onClick={() => void run(`yes${r.id}`, () => api.post(`${s.base}/reports/requests/${r.id}/accept`).then(again), t('request_approved'))}>
                {t('approve')}
              </Button>
              <Button small busy={busy === `no${r.id}`} icon={<X className="size-4" />} onClick={() => void run(`no${r.id}`, () => api.del(`${s.base}/reports/requests/${r.id}`).then(again), t('request_rejected'))}>
                {t('reject')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
    </Panel>
  )
}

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
