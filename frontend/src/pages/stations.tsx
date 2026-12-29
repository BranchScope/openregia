import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, ExternalLink, Headphones, MoreVertical, Plus, Radio, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { songLabel } from '@/lib/format'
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
        title: t('Delete {name}?', { name: s.name }),
        body: (
          <div className="grid gap-3">
            <p>{t("Playlists, schedule, DJs, history and statistics go away. This can't be undone.")}</p>
            <Files onChange={(v) => (files.v = v)} />
          </div>
        ),
        action: t('Delete the station'),
        danger: true,
        match: s.short_name,
      }))
    )
      return
    try {
      await api.del(`/stations/${s.id}?confirm=${s.short_name}${files.v ? '&files=1' : ''}`)
      toast(t('{name} deleted', { name: s.name }))
      await qc.invalidateQueries()
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  return (
    <Page
      title={t('My stations')}
      intro={q.data?.length ? t('{count} right now.', { count: plural(total, '{n} person is listening', '{n} people are listening') }) : undefined}
      actions={
        admin && (
          <button className={btn('primary')} onClick={() => setCreate(true)}>
            <Plus className="size-4" />
                {t('New station')}
          </button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {q.isLoading ? (
        <Loading />
      ) : !q.data?.length ? (
        <Panel>
          <Empty title={t('No stations')} icon={<Radio />}>
            {admin ? t('Create the first one: all it takes is a name and a few tracks.') : t("Your account doesn't have access to any station yet. Ask an administrator.")}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-3">
          {q.data.map((s) => {
            const n = s.nowplaying
            return (
              <li key={s.id} className="relative flex flex-wrap items-center gap-x-5 gap-y-3 rounded-panel bg-surface p-4 transition hover:bg-brand-soft/40 sm:flex-nowrap">
                <Art src={n.online && n.now ? n.now.art : `/api/public/${s.short_name}/branding/logo?v=${s.branding.logo}`} className="size-16 rounded-ctl" />
                <div className="min-w-0 flex-1 max-sm:basis-[calc(100%-6rem)]">
                  <div className="flex items-center gap-2.5">
                    <span className="lamp h-3 w-4.5 shrink-0 rounded-[2px]" data-on={n.online} data-live={n.live.active} />
                    <Link to={`/station/${s.id}`} className="truncate text-lg font-bold after:absolute after:inset-0">
                      {s.name}
                    </Link>
                  </div>
                  <p className="truncate text-sm text-muted">{!s.is_enabled ? t('Disabled') : !n.online ? t('Off|station state') : n.live.active ? t('Live: {streamer}', { streamer: n.live.streamer }) : n.now ? songLabel(n.now) : t('On air')}</p>
                </div>
                <span className="num flex items-center gap-1.5 text-sm font-semibold" title={t('Listeners')}>
                  <Headphones className="size-4 text-muted" />
                  {n.listeners.total}
                </span>
                <div className="relative z-10 flex items-center gap-1 max-sm:ml-auto">
                  {s.enable_public_page && (
                    <a href={`/${s.short_name}`} target="_blank" rel="noreferrer" className={btn('plain', true)}>
                      <ExternalLink className="size-4" />
                      {t('Public page')}
                    </a>
                  )}
                  {admin && (
                    <Menu
                      label={t('More actions for {name}', { name: s.name })}
                      icon={<MoreVertical className="size-5" />}
                      items={[
                        { label: t('Duplicate'), icon: <Copy />, onClick: () => setClone(s) },
                        { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => void remove(s) },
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
  return <Checkbox checked={v} onChange={(x) => (setV(x), onChange(x))} label={t('Also delete the files: music, recordings and podcasts')} />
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
      title={t('New station')}
      action={t('Create the station')}
      onSubmit={async () => {
        const r = await api.post('/stations', { ...f.v, short_name: short })
        await qc.invalidateQueries()
        nav(`/station/${r.id}`)
      }}
    >
      <Field label={t('Name')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label={t('Page address')} help={t('Listeners will find it at {host}/{name}', { host: location.host, name: short || '…' })}>
        <Input value={short} onChange={(e) => (setOwn(true), f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : '')))} />
      </Field>
      <Field label={t('Description')} help={t('Shown on the public page and in link previews.')}>
        <Textarea {...f.text('description')} />
      </Field>
      <Field label={t('Genre')}>
        <Input placeholder={t('Rock, talk, electronic…')} {...f.text('genre')} />
      </Field>
    </FormDialog>
  )
}

const PARTS = [
  ['media', t('Use the same music (the library is shared, not copied)')],
  ['playlists', t('Playlists and schedule')],
  ['mounts', t('Streams')],
  ['streamers', 'DJ'],
  ['webhooks', t('Integrations')],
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
      title={t('Duplicate {name}', { name: s.name })}
      action={t('Duplicate')}
      onSubmit={async () => {
        const r = await api.post(`/stations/${s.id}/clone`, { name: f.v.name, short_name: slug(f.v.name), parts })
        await qc.invalidateQueries()
        nav(`/station/${r.id}`)
      }}
    >
      <Field label={t('Name of the new station')} help={t('Address: {host}/{slug}', { host: location.host, slug: slug(f.v.name) })}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <fieldset className="grid gap-2.5">
        <legend className="mb-1 text-sm font-semibold">{t('What to copy')}</legend>
        {PARTS.map(([k, l]) => (
          <Checkbox key={k} label={l} checked={!!parts[k]} onChange={(v) => setParts({ ...parts, [k]: v, ...(k === 'media' && !v ? { playlists: false } : {}) })} disabled={k === 'playlists' && !parts.media} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
