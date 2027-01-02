import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CopyPlus } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { plural, t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import { ErrorBox, Field, FormDialog, Input, Loading, Notice, Select, Switch, toast } from '.'

export type TemplateKind = 'playlist' | 'clock' | 'show' | 'theme' | 'period'
export interface Piece {
  part: string
  name: string
}
interface Arrival {
  name: string
  made: Piece[]
  there: Piece[]
  tracks: number
  found: number
  notes: (Piece & { text: string })[]
}
/** Who takes care of each thing. */
export const KEEPER: Record<TemplateKind, string> = { playlist: 'playlists', clock: 'playlists', period: 'playlists', show: 'podcasts', theme: 'profile' }

const PART: Record<string, () => string> = {
  playlists: () => t('playlist'),
  announcements: () => t('one_announcement'),
  clocks: () => t('one_clock'),
  shows: () => t('one_show'),
  special_periods: () => t('special_period'),
  themes: () => t('theme'),
}
export const piece = (x: Piece) => `${PART[x.part]?.() ?? x.part} “${x.name}”`

/** What would happen in a station. Nothing happens until somebody says yes. */
function Coming({ base, what, on, setOn, theme }: { base: string; what: object; on: boolean; setOn: (v: boolean) => void; theme: boolean }) {
  const q = useQuery({ queryKey: ['coming', base, what], gcTime: 0, retry: false, queryFn: () => api.post<Arrival>(`${base}/templates/use`, what) })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={4} />
  const a = q.data
  return (
    <div className="grid gap-4 text-sm" aria-live="polite">
      <div className="grid gap-1">
        <p className="font-semibold">{t('this_arrives')}</p>
        <ul className="grid list-disc gap-1 pl-5">
          {a.made.map((x) => (
            <li key={x.part + x.name} className="break-words">
              {piece(x)}
            </li>
          ))}
        </ul>
        {a.tracks > 0 && <p>{a.found === a.tracks ? plural(a.found, 'with_its_n_tracks') : t('found_of_its_tracks_are_there', { found: a.found, all: a.tracks })}</p>}
      </div>
      {a.there.length > 0 && (
        <div className="grid gap-1">
          <p className="font-semibold">{t('this_is_there_already')}</p>
          <ul className="grid list-disc gap-1 pl-5">
            {a.there.map((x) => (
              <li key={x.part + x.name} className="break-words">
                {piece(x)}
              </li>
            ))}
          </ul>
          <p className="text-note text-muted">{t('it_stays_as_it_is_and_is_used')}</p>
        </div>
      )}
      {a.notes.length > 0 && (
        <Notice tone="amber">
          <p className="font-semibold">{t('to_look_at')}</p>
          <ul className="mt-1 grid list-disc gap-1 pl-5">
            {a.notes.slice(0, 30).map((n, i) => (
              <li key={i} className="break-words">
                {n.name ? `${piece(n)}: ` : ''}
                {n.text}
              </li>
            ))}
          </ul>
        </Notice>
      )}
      {theme ? <p className="text-note text-muted">{t('the_page_keeps_its_theme_until_you_choose')}</p> : <Switch checked={on} onChange={setOn} label={t('on_right_away')} help={t('turn_it_on_right_away_help')} />}
    </div>
  )
}

/** Something of this station goes to another one, or is kept ready. */
function Elsewhere({ kind, id, name, onClose }: { kind: TemplateKind; id: string; name: string; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const others = useMe().data!.stations.filter((x) => x.id !== s.id && x.permissions.includes(KEEPER[kind]))
  const [to, setTo] = useState(others[0]?.uuid ?? '')
  const [as, setAs] = useState(name)
  const [on, setOn] = useState(false)
  const base = `/stations/${to}`
  const what = { from: s.id, kind, id }
  return (
    <FormDialog
      open
      title={t('use_name_elsewhere', { name })}
      action={to ? t('copy_it_there') : t('keep_it_ready')}
      onClose={onClose}
      onSubmit={async () => {
        if (to) {
          const a = await api.post<Arrival>(`${base}/templates/use?apply=1`, { ...what, on })
          toast(t('name_is_now_in_station', { name: a.name, station: others.find((x) => x.uuid === to)!.name }))
        } else {
          await api.post(`${s.base}/templates`, { kind, id, name: as })
          toast(t('name_is_kept_ready', { name: as }))
        }
        void qc.invalidateQueries({ queryKey: ['templates'] })
        onClose()
      }}
    >
      <Field label={t('where')}>
        <Select value={to} onChange={(e) => setTo(e.target.value)}>
          {others.map((x) => (
            <option key={x.id} value={x.uuid}>
              {x.name}
            </option>
          ))}
          <option value="">{t('keep_it_ready_for_the_next_station')}</option>
        </Select>
      </Field>
      {to ? (
        <Coming base={base} what={what} on={on} setOn={setOn} theme={kind === 'theme'} />
      ) : (
        <Field label={t('name')} help={t('you_find_it_in_templates')}>
          <Input required maxLength={120} value={as} onChange={(e) => setAs(e.target.value)} />
        </Field>
      )}
    </FormDialog>
  )
}

/** The entry of a menu that opens it, and the window. */
export function useElsewhere(kind: TemplateKind) {
  const [x, setX] = useState<{ id: string; name: string } | null>(null)
  return {
    entry: (o: { id: number | string; name: string }) => ({ label: t('use_it_elsewhere'), icon: <CopyPlus />, onClick: () => setX({ id: String(o.id), name: o.name }) }),
    dialog: x && <Elsewhere kind={kind} {...x} onClose={() => setX(null)} />,
  }
}

/** Something that was kept ready comes to this station. */
export function UseHere({ x, onClose }: { x: { id: number; kind: TemplateKind; name: string }; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [on, setOn] = useState(false)
  return (
    <FormDialog
      open
      title={t('use_name_here', { name: x.name })}
      action={t('bring_it_here')}
      onClose={onClose}
      onSubmit={async () => {
        const a = await api.post<Arrival>(`${s.base}/templates/use?apply=1`, { template: x.id, on })
        toast(t('name_is_now_in_station', { name: a.name, station: s.overview?.station.name ?? '' }))
        void qc.invalidateQueries()
        onClose()
      }}
    >
      <Coming base={s.base} what={{ template: x.id }} on={on} setOn={setOn} theme={x.kind === 'theme'} />
    </FormDialog>
  )
}
