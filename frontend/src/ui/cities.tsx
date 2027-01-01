import { useQuery } from '@tanstack/react-query'
import { MapPin, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qs } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Place } from '@/lib/types'
import { Button, IconButton, Input } from '@/ui'

/** Some cities: each can be changed or taken away, and others added. */
export function Cities({ title, note, most = 5, value, onChange }: { title: string; note?: string; most?: number; value: Place[]; onChange: (l: Place[]) => void }) {
  const [at, setAt] = useState<number | null>(null) // the one being changed. After the last: a new one
  const open = at ?? (value.length ? null : 0)
  const find = (i: number) => (
    <FindCity
      label={value[i] ? t('in_place_of_city', { city: value[i].name }) : t('type_the_name_of_the_city')}
      onPick={(p) => {
        onChange(value[i] ? value.map((o, k) => (k === i ? p : o)) : [...value, p])
        setAt(null)
      }}
      onClose={value.length ? () => setAt(null) : undefined}
    />
  )
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{title}</p>
      {!!value.length && (
        <ul className="rounded-ctl border border-line">
          {value.map((p, i) => (
            <li key={`${p.lat},${p.lon}`} className="border-b border-line/60 last:border-0">
              {open === i ? (
                <div className="p-2">{find(i)}</div>
              ) : (
                <div className="flex min-h-12 items-center gap-2 py-1 pr-1.5 pl-3">
                  <MapPin className="size-4 shrink-0 text-muted" />
                  <span className="min-w-0 flex-1 truncate text-sm font-semibold" title={p.full || undefined}>
                    {p.name}
                  </span>
                  <IconButton label={t('edit') + ': ' + p.name} onClick={() => setAt(i)}>
                    <Pencil className="size-4" />
                  </IconButton>
                  <IconButton label={t('remove') + ': ' + p.name} onClick={() => (onChange(value.filter((_, k) => k !== i)), setAt(null))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {open === value.length ? (
        find(value.length)
      ) : (
        value.length < most && (
          <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setAt(value.length)}>
            {t('add_a_city')}
          </Button>
        )
      )}
      {note && value.length > 1 && <p className="text-note text-muted">{note}</p>}
    </div>
  )
}

function FindCity({ label, onPick, onClose }: { label: string; onPick: (p: Place) => void; onClose?: () => void }) {
  const s = useStation()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const id = setTimeout(() => setQ(text.trim()), 500)
    return () => clearTimeout(id)
  }, [text])
  const r = useQuery({ queryKey: ['places', q], enabled: q.length > 1, staleTime: Infinity, retry: false, queryFn: () => api.get<Place[]>(`${s.base}/places${qs({ q })}`) })
  return (
    <div className="grid gap-2">
      <div className="flex items-start gap-2">
        <div className="grid min-w-0 flex-1 gap-1.5">
          <Input type="search" autoFocus={!!onClose} aria-label={label} placeholder={label} value={text} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()} />
          {r.error && <p className="text-note text-bad">{r.error.message}</p>}
        </div>
        {onClose && <Button onClick={onClose}>{t('cancel')}</Button>}
      </div>
      {q.length > 1 && r.data && (
        <ul className="rounded-ctl border border-line">
          {r.data.map((p) => (
            <li key={`${p.lat},${p.lon}`} className="border-b border-line/60 last:border-0">
              <button
                type="button"
                className="flex w-full items-center gap-2 px-3 py-2.5 text-left text-sm hover:bg-sunken"
                onClick={() => {
                  onPick(p)
                  setText('')
                }}
              >
                <MapPin className="size-4 shrink-0 text-muted" />
                {p.full}
              </button>
            </li>
          ))}
          {!r.data.length && <li className="px-3 py-2.5 text-sm text-muted">{t('no_city_with_this_name')}</li>}
        </ul>
      )}
    </div>
  )
}
