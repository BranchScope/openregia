import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { clock } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Browse, Media } from '@/lib/types'
import { Button, Dialog, SearchInput, toast } from '.'

export const mediaTitle = (m: Media) => m.title || m.path.split('/').pop()!

/** Cerca nella libreria e fai qualcosa con il brano scelto. */
export function SongPicker({ title, onClose, actions, closeAfter }: { title: string; onClose: () => void; closeAfter?: boolean; actions: { label: string; run: (m: Media) => Promise<unknown> | void }[] }) {
  const s = useStation()
  const [t, setT] = useState('')
  const [done, setDone] = useState<Record<number, string>>({})
  const q = useQuery({ queryKey: [s.id, 'media', 'pick', t], queryFn: () => api.get<Browse>(`${s.base}/media${qs({ flat: 1, q: t, limit: 40, sort: 'title' })}`), placeholderData: keepPreviousData })
  return (
    <Dialog open onClose={onClose} title={title} size="lg">
      <SearchInput value={t} onChange={setT} placeholder="Cerca per titolo, artista o album" />
      <ul className="mt-3 min-h-64">
        {q.data?.files.map((m) => (
          <li key={m.id} className="flex flex-wrap items-center gap-3 border-b border-line/60 py-2 last:border-0">
            <div className="min-w-0 flex-1 basis-48">
              <p className="truncate text-sm font-semibold">{mediaTitle(m)}</p>
              <p className="truncate text-[13px] text-muted">{m.artist || 'Artista sconosciuto'}</p>
            </div>
            <span className="num text-[13px] text-muted">{clock(m.length)}</span>
            <span className="flex gap-1.5">
              {actions.map((a) => (
                <Button
                  key={a.label}
                  small
                  disabled={done[m.id] === a.label}
                  onClick={async () => {
                    try {
                      await a.run(m)
                      setDone({ ...done, [m.id]: a.label })
                      if (closeAfter) onClose()
                    } catch (e: any) {
                      toast(e.message, 'error')
                    }
                  }}
                >
                  {done[m.id] === a.label ? 'Fatto' : a.label}
                </Button>
              ))}
            </span>
          </li>
        ))}
        {q.data && !q.data.files.length && <li className="py-10 text-center text-sm text-muted">Nessun brano trovato.</li>}
      </ul>
    </Dialog>
  )
}
