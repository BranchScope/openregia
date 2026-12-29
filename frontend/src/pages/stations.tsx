import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, ExternalLink, Headphones, MoreVertical, Plus, Radio, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api } from '@/lib/api'
import { plural, songLabel } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { NowPlaying, Station } from '@/lib/types'
import { Art, Checkbox, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, Textarea, btn, confirm, toast, useForm } from '@/ui'

type Row = Station & { nowplaying: NowPlaying }
export const slug = (s: string) =>
  s
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')

export function Stations() {
  const me = useMe().data!
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['stations'], queryFn: () => api.get<Row[]>('/stations'), refetchInterval: 10_000 })
  const [create, setCreate] = useState(false)
  const [clone, setClone] = useState<Row | null>(null)
  const admin = me.global.includes('stations')
  const total = q.data?.reduce((a, s) => a + s.nowplaying.listeners.total, 0) ?? 0
  const remove = async (s: Row) => {
    const files = { v: false }
    if (
      !(await confirm({
        title: `Eliminare ${s.name}?`,
        body: (
          <div className="grid gap-3">
            <p>Spariscono playlist, palinsesto, DJ, storico e statistiche. Non si può annullare.</p>
            <Files onChange={(v) => (files.v = v)} />
          </div>
        ),
        action: 'Elimina la stazione',
        danger: true,
        match: s.short_name,
      }))
    )
      return
    try {
      await api.del(`/stations/${s.id}?confirm=${s.short_name}${files.v ? '&files=1' : ''}`)
      toast(`${s.name} eliminata`)
      await qc.invalidateQueries()
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  return (
    <Page
      title="Le mie stazioni"
      intro={q.data?.length ? `${plural(total, 'persona sta ascoltando', 'persone stanno ascoltando')} adesso.` : undefined}
      actions={
        admin && (
          <button className={btn('primary')} onClick={() => setCreate(true)}>
            <Plus className="size-4" />
            Nuova stazione
          </button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {q.isLoading ? (
        <Loading />
      ) : !q.data?.length ? (
        <Panel>
          <Empty title="Nessuna stazione" icon={<Radio />}>
            {admin ? 'Crea la prima: bastano un nome e qualche brano.' : 'Il tuo account non ha ancora accesso a nessuna stazione. Chiedi a un amministratore.'}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-3">
          {q.data.map((s) => {
            const n = s.nowplaying
            return (
              <li key={s.id} className="relative flex flex-wrap items-center gap-x-5 gap-y-3 rounded-panel bg-surface p-4 transition hover:bg-brand-soft/40 sm:flex-nowrap">
                <Art src={n.online && n.now ? n.now.art : `/api/public/${s.short_name}/branding/logo?v=${s.branding.logo}`} className="size-16 rounded-ctl" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2.5">
                    <span className="lamp h-3 w-4.5 shrink-0 rounded-[2px]" data-on={n.online} data-live={n.live.active} />
                    <Link to={`/stazione/${s.id}`} className="truncate text-lg font-bold after:absolute after:inset-0">
                      {s.name}
                    </Link>
                  </div>
                  <p className="truncate text-sm text-muted">{!s.is_enabled ? 'Disattivata' : !n.online ? 'Spenta' : n.live.active ? `In diretta: ${n.live.streamer}` : n.now ? songLabel(n.now) : 'In onda'}</p>
                </div>
                <span className="num flex items-center gap-1.5 text-sm font-semibold" title="Ascoltatori">
                  <Headphones className="size-4 text-muted" />
                  {n.listeners.total}
                </span>
                <div className="relative z-10 flex items-center gap-1">
                  {s.enable_public_page && (
                    <a href={`/${s.short_name}`} target="_blank" rel="noreferrer" className={btn('plain', true)}>
                      <ExternalLink className="size-4" />
                      Pagina pubblica
                    </a>
                  )}
                  {admin && (
                    <Menu
                      label={`Altre azioni per ${s.name}`}
                      icon={<MoreVertical className="size-5" />}
                      items={[
                        { label: 'Duplica', icon: <Copy />, onClick: () => setClone(s) },
                        { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void remove(s) },
                      ]}
                    />
                  )}
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {create && <Create onClose={() => setCreate(false)} />}
      {clone && <Clone s={clone} onClose={() => setClone(null)} />}
    </Page>
  )
}
function Files({ onChange }: { onChange: (v: boolean) => void }) {
  const [v, setV] = useState(false)
  return <Checkbox checked={v} onChange={(x) => (setV(x), onChange(x))} label="Elimina anche i file: musica, registrazioni e podcast" />
}

function Create({ onClose }: { onClose: () => void }) {
  const nav = useNavigate()
  const qc = useQueryClient()
  const f = useForm({ name: '', short_name: '', description: '', genre: '', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
  const [own, setOwn] = useState(false)
  const short = own ? f.v.short_name : slug(f.v.name)
  return (
    <FormDialog
      open
      onClose={onClose}
      title="Nuova stazione"
      action="Crea la stazione"
      onSubmit={async () => {
        const r = await api.post('/stations', { ...f.v, short_name: short })
        await qc.invalidateQueries()
        nav(`/stazione/${r.id}`)
      }}
    >
      <Field label="Nome">
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label="Indirizzo della pagina" help={`Gli ascoltatori la troveranno su ${location.host}/${short || '…'}`}>
        <Input value={short} onChange={(e) => (setOwn(true), f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : '')))} />
      </Field>
      <Field label="Descrizione" help="Compare nella pagina pubblica e nelle anteprime dei link.">
        <Textarea {...f.text('description')} />
      </Field>
      <Field label="Genere">
        <Input placeholder="Rock, talk, elettronica…" {...f.text('genre')} />
      </Field>
    </FormDialog>
  )
}

const PARTS = [
  ['media', 'Usa la stessa musica (l’archivio è condiviso, non copiato)'],
  ['playlists', 'Playlist e palinsesto'],
  ['mounts', 'Punti di ascolto'],
  ['streamers', 'DJ'],
  ['webhooks', 'Integrazioni'],
] as const
function Clone({ s, onClose }: { s: Row; onClose: () => void }) {
  const nav = useNavigate()
  const qc = useQueryClient()
  const f = useForm({ name: `${s.name} 2` })
  const [parts, setParts] = useState<Record<string, boolean>>({ media: true, playlists: true, mounts: true })
  return (
    <FormDialog
      open
      onClose={onClose}
      title={`Duplica ${s.name}`}
      action="Duplica"
      onSubmit={async () => {
        const r = await api.post(`/stations/${s.id}/clone`, { name: f.v.name, short_name: slug(f.v.name), parts })
        await qc.invalidateQueries()
        nav(`/stazione/${r.id}`)
      }}
    >
      <Field label="Nome della nuova stazione" help={`Indirizzo: ${location.host}/${slug(f.v.name)}`}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <fieldset className="grid gap-2.5">
        <legend className="mb-1 text-sm font-semibold">Cosa copiare</legend>
        {PARTS.map(([k, l]) => (
          <Checkbox key={k} label={l} checked={!!parts[k]} onChange={(v) => setParts({ ...parts, [k]: v, ...(k === 'media' && !v ? { playlists: false } : {}) })} disabled={k === 'playlists' && !parts.media} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
