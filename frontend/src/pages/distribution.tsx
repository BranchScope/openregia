import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Send, Star, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { HlsStream, Mount, Relay, Webhook, WebhookType } from '@/lib/types'
import { Button, Checkbox, CopyText, Dialog, Empty, Field, FilePick, FormDialog, Input, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'

const FORMATS: [string, string][] = [
  ['mp3', t('MP3: works everywhere')],
  ['aac', t('AAC: sounds better at the same bandwidth')],
  ['aacplus', t('AAC+: for slow connections (up to 64 kbps)')],
  ['opus', t('Opus: the best at low bitrates, but not for every app')],
  ['ogg', 'Ogg Vorbis'],
  ['flac', t('FLAC: lossless, uses a lot of bandwidth')],
]
const fmt = (f: string, b: number) => (f === 'flac' ? 'FLAC' : `${{ mp3: 'MP3', aac: 'AAC', aacplus: 'AAC+', opus: 'Opus', ogg: 'Ogg Vorbis' }[f] ?? f} ${b} kbps`)

export function OutputsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const st = s.overview?.station
  const mounts = useQuery({ queryKey: [s.id, 'mounts'], queryFn: () => api.get<Mount[]>(s.base + '/mounts') })
  const hls = useQuery({ queryKey: [s.id, 'hls'], queryFn: () => api.get<HlsStream[]>(s.base + '/hls') })
  const relays = useQuery({ queryKey: [s.id, 'relays'], queryFn: () => api.get<Relay[]>(s.base + '/relays'), refetchInterval: 30_000 })
  const [m, setM] = useState<Partial<Mount> | null>(null)
  const [h, setH] = useState<Partial<HlsStream> | null>(null)
  const [r, setR] = useState<Partial<Relay> | null>(null)
  const again = () => {
    for (const k of ['mounts', 'hls', 'relays', 'overview']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const np = s.overview?.nowplaying
  const can = s.can('mounts')
  const del = async (path: string, name: string, body?: string) => {
    if (await confirm({ title: t('Delete {name}?', { name }), body, action: t('Delete'), danger: true })) await run('d', () => api.del(s.base + path).then(again), t('Deleted'))
  }
  return (
    <Page title={t('Streams')} intro={t('The addresses people listen on. One in MP3 is almost always enough; add others to offer different qualities.')}>
      <Panel
        title={t('Your streams')}
        flush
        actions={
          can && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setM({})}>
              {t('Add a stream')}
            </Button>
          )
        }
      >
        {!mounts.data ? (
          <Loading />
        ) : (
          <Table head={[t('Name'), { label: t('Format'), className: 'max-sm:hidden' }, { label: t('Listening'), className: 'text-right' }, t('Address'), '']}>
            {mounts.data.map((x) => {
              const live = np?.mounts.find((y) => y.id === x.id && y.kind !== 'relay')
              return (
                <tr key={x.id} className="row-hover">
                  <td>
                    <span className="font-semibold">{x.display_name || x.name}</span>
                    <span className="flex flex-wrap gap-1.5">
                      {x.is_default && <Tag tone="brand">{t('Main')}</Tag>}
                      {!x.is_visible && <Tag>{t('Hidden')}</Tag>}
                      {x.relay_url && <Tag>{t('Rebroadcast')}</Tag>}
                    </span>
                  </td>
                  <td className="whitespace-nowrap max-sm:hidden">{fmt(x.format, x.bitrate)}</td>
                  <td className="num text-right">{live?.listeners ?? 0}</td>
                  <td className="max-w-80">
                    <CopyText text={x.custom_url || `${location.origin}/listen/${st?.short_name}/${x.name}`} label={t('Copy the address of {name}', { name: x.name })} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('Actions for {name}', { name: x.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('Edit'), icon: <Pencil />, onClick: () => setM(x) },
                          !x.is_default && { label: t('Make it the main one'), icon: <Star />, onClick: () => void run('p', () => api.put(`${s.base}/mounts/${x.id}`, { ...x, is_default: true }).then(again)) },
                          { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/mounts/${x.id}`, x.name, t('Anyone listening to it is disconnected, and shared links stop working.')) },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Panel>

      <Panel
        title="HLS"
        flush
        actions={
          can && st?.enable_hls && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setH({})}>
              {t('Add a quality')}
            </Button>
          )
        }
      >
        <p className="px-5 pb-2 text-sm text-muted">{t('Recommended for phones: it copes with network changes and adapts the quality automatically. It adds a few seconds of delay.')}</p>
        {!st?.enable_hls ? (
          <p className="px-5 pb-4 text-sm">{t('HLS is off. You can turn it on in the station settings.')}</p>
        ) : (
          <>
            <div className="px-5 pb-3">
              <CopyText text={`${location.origin}/hls/${st.short_name}/live.m3u8`} label={t('Copy the HLS address')} />
            </div>
            <Table head={[t('Quality'), t('Format'), '']}>
              {hls.data?.map((x) => (
                <tr key={x.id} className="row-hover">
                  <td className="font-semibold">{x.name}</td>
                  <td>{fmt(x.format, x.bitrate)}</td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('Actions for {name}', { name: x.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('Edit'), icon: <Pencil />, onClick: () => setH(x) },
                          { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/hls/${x.id}`, x.name) },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              ))}
            </Table>
          </>
        )}
      </Panel>

      <Panel
        title={t('External servers')}
        flush
        actions={
          s.can('relays') && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
              {t('Add a server')}
            </Button>
          )
        }
      >
        <p className="px-5 pb-2 text-sm text-muted">{t('If you have Icecast or Shoutcast hosting, OpenRegia can broadcast there too and add its listeners to yours.')}</p>
        {relays.data?.length ? (
          <Table head={[t('Server'), t('Type'), { label: t('Listening'), className: 'text-right' }, t('Status'), '']}>
            {relays.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td>
                  <p className="font-semibold">{x.display_name || x.url}</p>
                  <p className="text-[13px] text-muted">{x.url}</p>
                </td>
                <td>{{ icecast: 'Icecast', shoutcast1: 'Shoutcast 1', shoutcast2: 'Shoutcast 2' }[x.type]}</td>
                <td className="num text-right">{x.listeners_total}</td>
                <td>{x.last_error ? <Tag tone="lamp" title={x.last_error}>{t('Not responding')}</Tag> : <Tag tone="ok">{t('Connected')}</Tag>}</td>
                <td className="text-right">
                  {s.can('relays') && (
                    <Menu
                      label={t('Actions for {url}', { url: x.display_name || x.url })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('Edit'), icon: <Pencil />, onClick: () => setR(x) },
                        { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/relays/${x.id}`, x.display_name || x.url) },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        ) : (
          <p className="px-5 pb-4 text-sm">{t('No external servers.')}</p>
        )}
      </Panel>
      {m && <MountForm m={m} onClose={() => setM(null)} again={again} />}
      {h && <HlsForm h={h} onClose={() => setH(null)} again={again} />}
      {r && <RelayForm r={r} onClose={() => setR(null)} again={again} />}
    </Page>
  )
}

const bitrates = [32, 48, 64, 96, 128, 160, 192, 256, 320]
const Bitrate = ({ value, onChange, ...p }: { value: number; onChange: (v: number) => void }) => (
  <Select {...p} value={value} onChange={(e) => onChange(Number(e.target.value))}>
    {[...new Set([...bitrates, value])]
      .sort((a, b) => a - b)
      .map((b) => (
        <option key={b} value={b}>
          {b} kbps
        </option>
      ))}
  </Select>
)

function MountForm({ m, onClose, again }: { m: Partial<Mount>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Mount>>({ name: '', display_name: '', format: 'mp3', bitrate: 128, is_visible: true, is_default: false, relay_url: '', custom_url: '', max_listener_hours: 0, ...m })
  const [intro, setIntro] = useState<File | null>(null)
  const [drop, setDrop] = useState(false)
  return (
    <FormDialog
      open
      size="lg"
      title={m.id ? t('Edit {name}', { name: m.name }) : t('New stream')}
      onClose={onClose}
      onSubmit={async () => {
        const r = m.id ? await api.put(`${s.base}/mounts/${m.id}`, f.v) : await api.post(s.base + '/mounts', f.v)
        if (intro) await api.upload(`${s.base}/mounts/${r.id}/intro`, intro)
        else if (drop) await api.del(`${s.base}/mounts/${r.id}/intro`)
        again()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('Name in the address')} help={t('It becomes {host}/listen/…/{name}', { host: location.host, name: f.v.name || 'nome' })}>
          <Input autoFocus required placeholder="high.mp3" {...f.text('name')} />
        </Field>
        <Field label={t('Name for listeners')}>
          <Input placeholder={t('High quality')} {...f.text('display_name')} />
        </Field>
        <Field label={t('Format')}>
          <Select {...f.text('format')}>
            {FORMATS.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        {f.v.format !== 'flac' && (
          <Field label={t('Bitrate')}>
            <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
          </Field>
        )}
      </div>
      <Switch {...f.flag('is_visible')} label={t('Show it on the public page')} />
      <Switch {...f.flag('is_default')} label={t("It's the main stream")} help={t('The one that starts when you press play.')} />
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('Intro')}</p>
        <p className="text-[13px] text-muted">{t('A file every listener hears when they connect, before the station.')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <FilePick accept="audio/*" onFiles={(x) => setIntro(x[0])}>
            <Upload className="size-4" />
            {intro ? intro.name : m.intro_path && !drop ? t('Replace') : t('Choose a file')}
          </FilePick>
          {m.intro_path && !drop && !intro && (
            <Button variant="danger" onClick={() => setDrop(true)}>
              {t('Remove')}
            </Button>
          )}
        </div>
      </div>
      <details className="grid gap-4">
        <summary className="text-sm font-semibold">{t('Advanced options')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <Field label={t('Disconnect after')} help={t('0 = never. Useful for people who leave the radio on for days.')}>
            <NumberInput unit={t('hours')} {...f.num('max_listener_hours')} />
          </Field>
          <Field label={t('Different public address')} help={t('If the stream goes through a CDN.')}>
            <Input type="url" placeholder="https://" {...f.text('custom_url')} />
          </Field>
          <Field label={t('Rebroadcast another stream')} help={t('In place of your own programming. If it drops, yours comes back.')} className="sm:col-span-2">
            <Input type="url" placeholder="https://" {...f.text('relay_url')} />
          </Field>
        </div>
      </details>
    </FormDialog>
  )
}

function HlsForm({ h, onClose, again }: { h: Partial<HlsStream>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<HlsStream>>({ name: '', bitrate: 128, ...h })
  return (
    <FormDialog open size="sm" title={h.id ? t('Edit {name}', { name: h.name }) : t('New HLS quality')} onClose={onClose} onSubmit={() => (h.id ? api.put(`${s.base}/hls/${h.id}`, f.v) : api.post(s.base + '/hls', f.v)).then(again).then(onClose)}>
      <Field label={t('Name')} help={t('For example aac_high.')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label={t('Bitrate (AAC)')}>
        <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
      </Field>
    </FormDialog>
  )
}

function RelayForm({ r, onClose, again }: { r: Partial<Relay>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Relay>>({ display_name: '', type: 'icecast', url: '', mount: '', admin_user: 'admin', admin_password: '', is_visible: true, enable_autodj: false, source_host: '', source_port: 8000, source_mount: '', source_user: 'source', source_password: '', format: 'mp3', bitrate: 128, is_public: false, ...r })
  return (
    <FormDialog open size="lg" title={r.id ? t('Edit {url}', { url: r.display_name || r.url }) : t('New external server')} onClose={onClose} onSubmit={() => (r.id ? api.put(`${s.base}/relays/${r.id}`, f.v) : api.post(s.base + '/relays', f.v)).then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('Name')}>
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label={t('Type')}>
          <Select {...f.text('type')}>
            <option value="icecast">Icecast</option>
            <option value="shoutcast2">Shoutcast 2</option>
            <option value="shoutcast1">Shoutcast 1</option>
          </Select>
        </Field>
        <Field label={t('Server address')}>
          <Input type="url" required placeholder="https://radio.example.com:8000" {...f.text('url')} />
        </Field>
        <Field label={f.v.type === 'icecast' ? t('Mount') : t('Stream number (SID)')}>
          <Input placeholder={f.v.type === 'icecast' ? '/stream' : '1'} {...f.text('mount')} />
        </Field>
        <Field label={t('Admin user')} help={t('To read unique listeners. Optional.')}>
          <Input autoComplete="off" {...f.text('admin_user')} />
        </Field>
        <Field label={t('Admin password')}>
          <Input type="password" autoComplete="new-password" {...f.text('admin_password')} />
        </Field>
      </div>
      <Switch {...f.flag('is_visible')} label={t('Show it on the public page')} />
      <Switch {...f.flag('enable_autodj')} label={t('Broadcast on this server')} help={t("OpenRegia sends it the same audio as the station. If it's off, it only reads the listeners.")} />
      {f.v.enable_autodj && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Source address')}>
            <Input placeholder="radio.example.com" {...f.text('source_host')} />
          </Field>
          <Field label={t('Source port')}>
            <NumberInput {...f.num('source_port')} />
          </Field>
          <Field label={t('Source mount')}>
            <Input placeholder="/stream" {...f.text('source_mount')} />
          </Field>
          <Field label={t('Source user')}>
            <Input autoComplete="off" {...f.text('source_user')} />
          </Field>
          <Field label={t('Source password')}>
            <Input type="password" autoComplete="new-password" {...f.text('source_password')} />
          </Field>
          <Field label={t('Format')}>
            <Select {...f.text('format')}>
              {FORMATS.map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('Bitrate')}>
            <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
          </Field>
          <Switch {...f.flag('is_public')} label={t("List it in the server's directory")} />
        </div>
      )}
    </FormDialog>
  )
}

// ---------------------------------------------------------------- integrations

export function IntegrationsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const types = useQuery({ queryKey: ['webhook-types'], staleTime: Infinity, queryFn: () => api.get<{ types: WebhookType[]; triggers: [string, string][] }>('/webhook-types') }).data
  const q = useQuery({ queryKey: [s.id, 'webhooks'], queryFn: () => api.get<Webhook[]>(s.base + '/webhooks') })
  const [edit, setEdit] = useState<Partial<Webhook> | null>(null)
  const [pick, setPick] = useState(false)
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'webhooks'] })
  const can = s.can('webhooks')
  const type = (name: string) => types?.types.find((x) => x.type === name)
  return (
    <Page
      title={t('Integrations')}
      intro={t('Tell other services when something happens on air: a new track, a DJ going live, a silence.')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
            {t('New integration')}
          </Button>
        )
      }
    >
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('No integrations')} icon={<Send />}>
            {t("One that's useful right away: a notification on your phone when the station goes silent. Choose ntfy, Telegram or email and the “Long silence on air” event.")}
          </Empty>
        ) : (
          <Table head={[t('Integration'), { label: t('When'), className: 'max-md:hidden' }, t('Last sent'), t('On'), '']}>
            {q.data.map((w) => {
              const kind = type(w.type)
              return (
                <tr key={w.id} className="row-hover">
                  <td>
                    <p className="font-semibold">{w.name}</p>
                    <p className="text-[13px] text-muted">{kind?.name}</p>
                  </td>
                  <td className="max-w-72 text-muted max-md:hidden">
                    {kind?.triggers?.length ? (kind.triggers[0] === 'periodic' ? t('Every minute') : t('On every track')) : (w.triggers ?? []).map((x) => types?.triggers.find((y) => y[0] === x)?.[1]).join(', ') || t('Never: choose an event')}
                  </td>
                  <td>{w.last_error ? <Tag tone="lamp" title={w.last_error}>{t('Error')}</Tag> : w.last_sent ? ago(w.last_sent) : <span className="text-muted">{t('never')}</span>}</td>
                  <td>
                    <Switch label={<span className="sr-only">{t('{name} active', { name: w.name })}</span>} checked={w.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/webhooks/${w.id}`, { ...w, is_enabled: v }).then(again))} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('Actions for {name}', { name: w.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('Edit'), icon: <Pencil />, onClick: () => setEdit(w) },
                          { label: t('Try it now'), icon: <Send />, disabled: busy === 'test', onClick: () => void run('test', () => api.post(`${s.base}/webhooks/${w.id}/test`).finally(again), t('Sent')) },
                          {
                            label: t('Delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('Delete {name}?', { name: w.name }), action: t('Delete'), danger: true })) await run('d', () => api.del(`${s.base}/webhooks/${w.id}`).then(again), t('Integration deleted'))
                            },
                          },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Panel>
      {q.data?.some((w) => w.last_error) && (
        <Notice tone="lamp">
          {q.data
            .filter((w) => w.last_error)
            .map((w) => (
              <p key={w.id}>
                <strong>{w.name}:</strong> {w.last_error}
              </p>
            ))}
        </Notice>
      )}
      <Dialog open={pick} onClose={() => setPick(false)} title={t('Where do you want to send the notifications?')} size="lg">
        <ul className="grid gap-2 sm:grid-cols-2">
          {types?.types.map((kind) => (
            <li key={kind.type}>
              <button
                className="grid size-full content-start gap-0.5 rounded-ctl border border-line p-3 text-left transition hover:border-brand hover:bg-brand-soft/50"
                onClick={() => {
                  setPick(false)
                  setEdit({ type: kind.type, name: kind.name })
                }}
              >
                <span className="text-sm font-semibold">{kind.name}</span>
                <span className="text-[13px] leading-snug text-muted">{kind.description}</span>
              </button>
            </li>
          ))}
        </ul>
      </Dialog>
      {edit && types && <WebhookForm w={edit} kind={type(edit.type!)!} triggers={types.triggers} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function WebhookForm({ w, kind, triggers, onClose, again }: { w: Partial<Webhook>; kind: WebhookType; triggers: [string, string][]; onClose: () => void; again: () => void }) {
  const s = useStation()
  const [name, setName] = useState(w.name ?? kind.name)
  const [on, setOn] = useState<string[]>(w.triggers ?? ['song_changed'])
  const [cfg, setCfg] = useState<Record<string, string>>(() => Object.fromEntries(kind.fields.map((x) => [x.key, w.config?.[x.key] ?? (w.id ? '' : (x.default ?? ''))])))
  const fixed = !!kind.triggers?.length
  return (
    <FormDialog
      open
      size="lg"
      title={w.id ? t('Edit {name}', { name: w.name }) : kind.name}
      onClose={onClose}
      onSubmit={async () => {
        if (!fixed && !on.length) throw new Error(t('Choose at least one event'))
        const b = { name, type: kind.type, is_enabled: w.is_enabled ?? true, config: cfg, triggers: fixed ? [] : on }
        if (w.id) await api.put(`${s.base}/webhooks/${w.id}`, b)
        else await api.post(s.base + '/webhooks', b)
        toast(t('Integration saved'))
        again()
        onClose()
      }}
    >
      <Field label={t('Name')}>
        <Input value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {!fixed && (
        <fieldset className="grid gap-2 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold">{t('When to notify')}</legend>
          {triggers.map(([k, l]) => (
            <Checkbox key={k} label={l} checked={on.includes(k)} onChange={(v) => setOn(v ? [...on, k] : on.filter((x) => x !== k))} />
          ))}
        </fieldset>
      )}
      {kind.fields.map((x) => (
        <Field key={x.key} label={x.label} help={x.help}>
          {x.type === 'textarea' ? (
            <Textarea required={x.required} value={cfg[x.key]} onChange={(e) => setCfg({ ...cfg, [x.key]: e.target.value })} />
          ) : (
            <Input type={x.type === 'password' ? 'password' : x.type === 'url' ? 'url' : 'text'} autoComplete="off" required={x.required} value={cfg[x.key]} onChange={(e) => setCfg({ ...cfg, [x.key]: e.target.value })} />
          )}
        </Field>
      ))}
    </FormDialog>
  )
}
