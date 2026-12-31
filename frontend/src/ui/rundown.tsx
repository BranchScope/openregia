import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ListPlus, Play, SkipForward, Square } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Rundown } from '@/lib/types'
import { Pace, pace } from '@/pages/prompter'
import { itemIcons } from '@/pages/rundowns'
import { Button, IconButton, Panel, Select, cx, useAction } from '.'

/** The rundown beside the mixer: what is happening, what comes next, late or early. The prompter follows it. */
export function RundownPanel() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const [pick, setPick] = useState(0)
  const now = useNow()
  const l = useQuery({ queryKey: [s.id, 'rundowns'], queryFn: () => api.get<Rundown[]>(s.base + '/rundowns') }).data ?? []
  if (!l.length) return null
  const r = l.find((x) => x.id === pick) ?? l.find((x) => x.started_at) ?? l[0]
  const go = (index: number | null) => run('go', () => api.post(`${s.base}/rundowns/${r.id}/go`, { index }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'rundowns'] })))
  const p = pace(r, now)
  return (
    <Panel
      title={t('rundown')}
      actions={
        <Link className="text-sm font-semibold underline underline-offset-4" to={s.link('rundowns/' + r.id)}>
          {t('edit')}
        </Link>
      }
      flush
    >
      <div className="flex flex-wrap items-center gap-2 px-5 pb-3">
        {l.length > 1 && (
          <Select aria-label={t('rundown')} className="min-w-32 flex-1" value={r.id} onChange={(e) => setPick(Number(e.target.value))}>
            {l.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </Select>
        )}
        {!r.started_at ? (
          <Button variant="primary" small disabled={!r.items.length} icon={<Play className="size-4" />} onClick={() => void go(0)}>
            {t('start_the_show')}
          </Button>
        ) : (
          <>
            <IconButton label={t('back')} disabled={!r.index} onClick={() => void go(r.index - 1)}>
              <ChevronLeft className="size-5" />
            </IconButton>
            <Button variant="primary" small disabled={r.index >= r.items.length - 1} icon={<SkipForward className="size-4" />} onClick={() => void go(r.index + 1)}>
              {t('next_item')}
            </Button>
            <IconButton label={t('close_the_show')} onClick={() => void go(null)}>
              <Square className="size-4.5" />
            </IconButton>
            <Pace r={r} className="ml-auto text-sm" />
          </>
        )}
      </div>
      <ol className="max-h-80 overflow-y-auto">
        {r.items.map((x, i) => {
          const on = !!r.started_at && r.index === i
          return (
            <li key={i} className={cx('flex items-center gap-3 border-t border-line/60 px-5 py-2', on && 'bg-brand-soft', r.started_at && i < r.index && 'opacity-50')}>
              <span className="shrink-0 text-muted [&>svg]:size-4">{itemIcons[x.kind]}</span>
              <button type="button" disabled={!r.started_at} onClick={() => void go(i)} className="min-w-0 flex-1 text-left">
                <span className="block truncate text-sm font-semibold">{x.title || '…'}</span>
              </button>
              {x.kind === 'track' && !!x.media_id && s.can('broadcast') && (
                <IconButton label={t('play_it_next')} onClick={() => void run('q', () => api.post(`${s.base}/media/${x.media_id}/queue?when=next`), t('itll_be_next'))}>
                  <ListPlus className="size-4.5" />
                </IconButton>
              )}
              <span className={cx('num text-note', on && p.left < 0 ? 'font-bold text-lamp' : 'text-muted')}>{on ? (p.left < 0 ? '+' : '') + clock(Math.abs(p.left)) : clock(x.took || x.seconds)}</span>
            </li>
          )
        })}
      </ol>
    </Panel>
  )
}
