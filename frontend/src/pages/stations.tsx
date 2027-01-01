import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, ExternalLink, Gift, Headphones, MoreVertical, Plus, Radio, Star, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { songLabel } from '@/lib/format'
import { useMe, useStatus } from '@/lib/station'
import type { NowPlaying, Station } from '@/lib/types'
import { Art, Button, Checkbox, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, SearchInput, Tag, Textarea, btn, confirm, toast, useForm } from '@/ui'
import { Give } from './limits'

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
  const q = useQuery({ queryKey: ['stations'], queryFn: () => api.get<Row[]>('/stations'), refetchInterval: (x) => ((x.state.data?.length ?? 0) > 20 ? 30_000 : 10_000) })
  const [create, setCreate] = useState(false)
  const [clone, setClone] = useState<Row | null>(null)
  const admin = me.global.includes('stations')
  const [give, setGive] = useState<Row | null>(null)
  const settings = me.global.includes('settings')
  const main = useStatus().data?.main_station
  const setMain = (id: number) => api.put('/settings', { main_station_id: id }).then(() => qc.invalidateQueries({ queryKey: ['status'] }))
  const [sp, setSp] = useSearchParams()
  const find = sp.get('q') ?? ''
  const list = (q.data ?? []).filter((s) => s.name.toLowerCase().includes(find.trim().toLowerCase()))
  const rooms = me.stations.filter((s) => !s.permissions.includes('view')) // all they can do there is keep order
  const total = q.data?.reduce((a, s) => a + s.nowplaying.listeners.total, 0) ?? 0
  const remove = async (s: Row) => {
    const files = { v: false }
    if (
      !(await confirm({
        title: t('delete_name_question', { name: s.name }),
        body: (
          <div className="grid gap-3">
            <p>{t('playlists_schedule_djs_history_and_statistics')}</p>
            <Files onChange={(v) => (files.v = v)} />
          </div>
        ),
        action: t('delete_the_station'),
        danger: true,
        match: s.short_name,
      }))
    )
      return
    try {
      await api.del(`/stations/${s.id}?confirm=${s.short_name}${files.v ? '&files=1' : ''}`)
      toast(t('name_deleted', { name: s.name }))
      await qc.invalidateQueries()
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  if (rooms.length === 1 && me.stations.length === 1 && !admin) return <Navigate to={`/station/${rooms[0].uuid}/keep-order`} replace />
  return (
    <Page
      title={t('my_stations')}
      intro={q.data?.length ? t('count_right_now', { count: plural(total, 'n_people_are_listening') }) : undefined}
      actions={
        admin && (
          <>
            {me.user.is_admin && (
              <Link className={btn('soft')} to="/stations/azuracast">
                {t('move_from_azuracast')}
              </Link>
            )}
            <button className={btn('primary')} onClick={() => setCreate(true)}>
              <Plus className="size-4" />
              {t('new_station')}
            </button>
          </>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {rooms.length > 0 && (
        <Panel title={t('rooms_to_keep_in_order')}>
          <ul className="grid gap-1">
            {rooms.map((s) => (
              <li key={s.id}>
                <Link to={`/station/${s.uuid}/keep-order`} className="flex min-h-11 items-center gap-3 font-semibold text-brand-ink hover:underline">
                  {s.name}
                </Link>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {q.isLoading ? (
        <Loading />
      ) : !q.data?.length && rooms.length ? null : !q.data?.length ? (
        <Panel>
          <Empty
            title={t('no_stations')}
            icon={<Radio />}
            action={
              admin && (
                <Button variant="primary" onClick={() => setCreate(true)}>
                  {t('new_station')}
                </Button>
              )
            }
          >
            {admin ? t('create_the_first_one_all') : t('your_account_doesnt_have_access')}
          </Empty>
        </Panel>
      ) : (
        <>
          {q.data.length > 12 && <SearchInput className="max-w-sm" placeholder={t('search_a_station')} value={find} onChange={(v) => setSp(v ? { q: v } : {}, { replace: true })} />}
          {!list.length && <Empty title={t('nothing_found')} />}
          <ul className="grid gap-3">
            {list.map((s) => {
              const n = s.nowplaying
              return (
                <li key={s.id} className="relative flex flex-wrap items-center gap-x-5 gap-y-3 rounded-panel bg-surface p-4 transition hover:bg-brand-soft/40 sm:flex-nowrap">
                  <Art src={n.online && n.now ? n.now.art : `/api/public/${s.short_name}/branding/logo?v=${s.branding.logo}`} className="size-16 rounded-ctl" />
                  <div className="min-w-0 flex-1 max-sm:basis-[calc(100%-6rem)]">
                    <div className="flex items-center gap-2.5">
                      <span className="lamp h-3 w-4.5 shrink-0 rounded-[2px]" data-on={n.online} data-live={n.live.active} />
                      <Link to={`/station/${s.uuid}`} className="truncate text-lg font-bold after:absolute after:inset-0">
                        {s.name}
                      </Link>
                      {main === s.id && <Tag tone="brand">{t('main_station')}</Tag>}
                    </div>
                    <p className="truncate text-sm text-muted">{!s.is_enabled ? t('disabled') : !n.online ? t('off_station_state') : n.live.active ? t('live_streamer', { streamer: n.live.streamer }) : n.now ? songLabel(n.now) : t('on_air')}</p>
                  </div>
                  <span className="num flex items-center gap-1.5 text-sm font-semibold" title={t('listeners')}>
                    <Headphones className="size-4 text-muted" />
                    {n.listeners.total}
                  </span>
                  <div className="relative z-10 flex items-center gap-1 max-sm:ml-auto">
                    {s.enable_public_page && (
                      <a href={`/${s.short_name}`} target="_blank" rel="noreferrer" className={btn('plain', true)}>
                        <ExternalLink className="size-4" />
                        {t('public_page')}
                      </a>
                    )}
                    {admin && (
                      <Menu
                        label={t('more_actions_for_name', { name: s.name })}
                        icon={<MoreVertical className="size-5" />}
                        items={[
                          ...(settings ? [{ label: main === s.id ? t('no_longer_the_main_station') : t('make_it_the_main_station'), icon: <Star />, onClick: () => void setMain(main === s.id ? 0 : s.id) }] : []),
                          { label: t('duplicate'), icon: <Copy />, onClick: () => setClone(s) },
                          me.global.includes('users') && { label: t('give_it_to_somebody'), icon: <Gift />, onClick: () => setGive(s) },
                          { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void remove(s) },
                        ]}
                      />
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        </>
      )}
      {create && <Create onClose={() => setCreate(false)} />}
      {clone && <Clone s={clone} onClose={() => setClone(null)} />}
      {give && <Give id={give.id} name={give.name} onClose={() => setGive(null)} />}
    </Page>
  )
}
function Files({ onChange }: { onChange: (v: boolean) => void }) {
  const [v, setV] = useState(false)
  return <Checkbox checked={v} onChange={(x) => (setV(x), onChange(x))} label={t('also_delete_the_files_music_recordings')} />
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
      title={t('new_station')}
      action={t('create_the_station')}
      onSubmit={async () => {
        const r = await api.post('/stations', { ...f.v, short_name: short })
        await qc.invalidateQueries()
        nav(`/station/${r.uuid}`)
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label={t('page_address')} help={t('listeners_will_find_it_at_host', { host: location.host, name: short || (!own && f.v.name.trim() ? 'radio' : '…') })}>
        <Input value={short} onChange={(e) => (setOwn(true), f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : '')))} />
      </Field>
      <Field label={t('description')} help={t('shown_on_the_public_page')}>
        <Textarea {...f.text('description')} />
      </Field>
      <Field label={t('genre')}>
        <Input placeholder={t('rock_talk_electronic')} {...f.text('genre')} />
      </Field>
    </FormDialog>
  )
}

const PARTS = [
  ['media', t('use_the_same_music_the_library')],
  ['playlists', t('playlists_and_schedule')],
  ['mounts', t('streams')],
  ['streamers', 'DJ'],
  ['webhooks', t('integrations')],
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
      title={t('duplicate_name', { name: s.name })}
      action={t('duplicate')}
      onSubmit={async () => {
        const r = await api.post(`/stations/${s.id}/clone`, { name: f.v.name, short_name: slug(f.v.name), parts })
        await qc.invalidateQueries()
        nav(`/station/${r.uuid}`)
      }}
    >
      <Field label={t('name_of_the_new_station')} help={t('address_host_slug', { host: location.host, slug: slug(f.v.name) || 'radio' })}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <fieldset className="grid gap-2.5">
        <legend className="mb-1 text-sm font-semibold">{t('what_to_copy')}</legend>
        {PARTS.map(([k, l]) => (
          <Checkbox key={k} label={l} checked={!!parts[k]} onChange={(v) => setParts({ ...parts, [k]: v, ...(k === 'media' && !v ? { playlists: false } : {}) })} disabled={k === 'playlists' && !parts.media} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
