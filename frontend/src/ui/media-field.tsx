import { useQuery } from '@tanstack/react-query'
import { Music, X } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { Button, IconButton } from '.'
import { SongPicker, mediaTitle } from './song-picker'

/** A track of the library in a form: its name, and the button to change it. */
export function MediaField({ label, help, value, onChange }: { label: string; help?: string; value: number | null | undefined; onChange: (id: number | null) => void }) {
  const s = useStation()
  const [open, setOpen] = useState(false)
  const m = useQuery({ queryKey: [s.id, 'media', 'one', value], enabled: !!value, queryFn: () => api.get<Media>(`${s.base}/media/${value}`) }).data
  return (
    <div role="group" aria-label={label} data-set={label} className="grid content-start gap-1.5">
      <span className="text-sm font-semibold">{label}</span>
      <span className="flex min-w-0 items-center gap-1.5">
        <Button className="min-w-0" icon={<Music className="size-4 shrink-0" />} onClick={() => setOpen(true)}>
          <span className="truncate">{value ? (m ? mediaTitle(m) : '…') : t('choose_a_track')}</span>
        </Button>
        {!!value && (
          <IconButton label={t('remove')} onClick={() => onChange(null)}>
            <X className="size-4" />
          </IconButton>
        )}
      </span>
      {help && <span className="text-note leading-snug text-muted">{help}</span>}
      {open && <SongPicker title={label} closeAfter onClose={() => setOpen(false)} actions={[{ label: t('choose'), run: (x) => onChange(x.id) }]} />}
    </div>
  )
}
