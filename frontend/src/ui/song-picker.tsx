import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, int } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Browse, Media } from '@/lib/types'
import { Album, Button, Dialog, SearchInput, toast } from '.'

export const mediaTitle = (m: Media) => m.title || m.path.split('/').pop()!

/** Searches the library and does something with the chosen track. */
export function SongPicker({ title, hint, onClose, actions, closeAfter }: { title: string; hint?: ReactNode; onClose: () => void; closeAfter?: boolean; actions: { label: string; run: (m: Media) => Promise<unknown> | void }[] }) {
  const s = useStation()
  const [text, setT] = useState('')
  const [done, setDone] = useState<Record<number, string>>({})
  const [busy, setBusy] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'media', 'pick', text], queryFn: () => api.get<Browse>(`${s.base}/media${qs({ flat: 1, q: text, limit: 40, sort: 'title' })}`), placeholderData: keepPreviousData })
  return (
    <Dialog
      open
      onClose={onClose}
      title={title}
      size="lg"
      footer={
        <>
          <span className="mr-auto text-note text-muted">{q.data && q.data.total > q.data.files.length ? t('only_the_first_are_shown', { n: q.data.files.length, total: int(q.data.total) }) : hint}</span>
          <Button onClick={onClose}>{t('close')}</Button>
        </>
      }
    >
      <SearchInput autoFocus value={text} onChange={setT} placeholder={t('search_by_title_artist_or_album')} />
      {hint && q.data && q.data.total > q.data.files.length && <p className="mt-2 text-note text-muted">{hint}</p>}
      <ul className="mt-3 min-h-64">
        {q.data?.files.map((m) => (
          <li key={m.id} className="flex flex-wrap items-center gap-3 border-b border-line/60 py-2 last:border-0">
            <div className="min-w-0 flex-1 basis-48">
              <p className="truncate text-sm font-semibold">{mediaTitle(m)}</p>
              <p className="truncate text-note text-muted">{m.artist || t('unknown_artist')}</p>
              <Album name={m.album} className="mt-0.5 sm:hidden" />
            </div>
            <div className="w-[30%] max-sm:hidden">
              <Album name={m.album} />
            </div>
            <span className="num text-note text-muted">{clock(m.length)}</span>
            <span className="flex gap-1.5">
              {actions.map((a) => (
                <Button
                  key={a.label}
                  small
                  busy={busy === m.id}
                  aria-disabled={done[m.id] === a.label}
                  onClick={async () => {
                    if (done[m.id] === a.label) return
                    setBusy(m.id)
                    try {
                      await a.run(m)
                      setDone((d) => ({ ...d, [m.id]: a.label }))
                      if (closeAfter) onClose()
                    } catch (e: any) {
                      toast(e.message, 'error')
                    } finally {
                      setBusy(0)
                    }
                  }}
                >
                  {done[m.id] === a.label ? t('done') : a.label}
                </Button>
              ))}
            </span>
          </li>
        ))}
        {q.data && !q.data.files.length && <li className="py-10 text-center text-sm text-muted">{t('no_tracks_found_sentence')}</li>}
      </ul>
    </Dialog>
  )
}
