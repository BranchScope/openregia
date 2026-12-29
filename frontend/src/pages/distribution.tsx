import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Send, Star, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { HlsStream, Mount, Relay, Webhook, WebhookType } from '@/lib/types'
import { Button, Checkbox, CopyText, Dialog, Empty, Field, FilePick, FormDialog, Input, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'

const FORMATS: [string, string][] = [
  ['mp3', 'MP3: funziona ovunque'],
  ['aac', 'AAC: suona meglio a parità di banda'],
  ['aacplus', 'AAC+: per connessioni lente (fino a 64 kbps)'],
  ['opus', 'Opus: il migliore a basso bitrate, non per tutte le app'],
  ['ogg', 'Ogg Vorbis'],
  ['flac', 'FLAC: senza perdita, molta banda'],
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
    if (await confirm({ title: `Eliminare ${name}?`, body, action: 'Elimina', danger: true })) await run('d', () => api.del(s.base + path).then(again), 'Eliminato')
  }
  return (
    <Page title="Punti di ascolto" intro="Gli indirizzi da cui si ascolta la radio. Uno in MP3 basta quasi sempre; aggiungine altri per offrire qualità diverse.">
      <Panel
        title="Flussi"
        flush
        actions={
          can && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setM({})}>
              Aggiungi un flusso
            </Button>
          )
        }
      >
        {!mounts.data ? (
          <Loading />
        ) : (
          <Table head={['Nome', { label: 'Formato', className: 'max-sm:hidden' }, { label: 'In ascolto', className: 'text-right' }, 'Indirizzo', '']}>
            {mounts.data.map((x) => {
              const live = np?.mounts.find((y) => y.id === x.id && y.kind !== 'relay')
              return (
                <tr key={x.id} className="row-hover">
                  <td>
                    <span className="font-semibold">{x.display_name || x.name}</span>
                    <span className="flex flex-wrap gap-1.5">
                      {x.is_default && <Tag tone="brand">Principale</Tag>}
                      {!x.is_visible && <Tag>Nascosto</Tag>}
                      {x.relay_url && <Tag>Ritrasmesso</Tag>}
                    </span>
                  </td>
                  <td className="whitespace-nowrap max-sm:hidden">{fmt(x.format, x.bitrate)}</td>
                  <td className="num text-right">{live?.listeners ?? 0}</td>
                  <td className="max-w-80">
                    <CopyText text={x.custom_url || `${location.origin}/listen/${st?.short_name}/${x.name}`} label={`Copia l'indirizzo di ${x.name}`} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={`Azioni per ${x.name}`}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: 'Modifica', icon: <Pencil />, onClick: () => setM(x) },
                          !x.is_default && { label: 'Rendi principale', icon: <Star />, onClick: () => void run('p', () => api.put(`${s.base}/mounts/${x.id}`, { ...x, is_default: true }).then(again)) },
                          { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void del(`/mounts/${x.id}`, x.name, 'Chi lo sta ascoltando viene scollegato, e i link condivisi smettono di funzionare.') },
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
              Aggiungi una qualità
            </Button>
          )
        }
      >
        <p className="px-5 pb-2 text-sm text-muted">Consigliato per i telefoni: regge i cambi di rete e adatta la qualità da solo. Ha qualche secondo di ritardo in più.</p>
        {!st?.enable_hls ? (
          <p className="px-5 pb-4 text-sm">HLS è disattivato. Si accende nelle impostazioni della stazione.</p>
        ) : (
          <>
            <div className="px-5 pb-3">
              <CopyText text={`${location.origin}/hls/${st.short_name}/live.m3u8`} label="Copia l'indirizzo HLS" />
            </div>
            <Table head={['Qualità', 'Formato', '']}>
              {hls.data?.map((x) => (
                <tr key={x.id} className="row-hover">
                  <td className="font-semibold">{x.name}</td>
                  <td>{fmt(x.format, x.bitrate)}</td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={`Azioni per ${x.name}`}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: 'Modifica', icon: <Pencil />, onClick: () => setH(x) },
                          { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void del(`/hls/${x.id}`, x.name) },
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
        title="Server esterni"
        flush
        actions={
          s.can('relays') && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
              Aggiungi un server
            </Button>
          )
        }
      >
        <p className="px-5 pb-2 text-sm text-muted">Se hai un hosting Icecast o Shoutcast, OpenRegia può trasmettere anche lì e sommare i suoi ascoltatori ai tuoi.</p>
        {relays.data?.length ? (
          <Table head={['Server', 'Tipo', { label: 'In ascolto', className: 'text-right' }, 'Stato', '']}>
            {relays.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td>
                  <p className="font-semibold">{x.display_name || x.url}</p>
                  <p className="text-[13px] text-muted">{x.url}</p>
                </td>
                <td>{{ icecast: 'Icecast', shoutcast1: 'Shoutcast 1', shoutcast2: 'Shoutcast 2' }[x.type]}</td>
                <td className="num text-right">{x.listeners_total}</td>
                <td>{x.last_error ? <Tag tone="lamp" title={x.last_error}>Non risponde</Tag> : <Tag tone="ok">Collegato</Tag>}</td>
                <td className="text-right">
                  {s.can('relays') && (
                    <Menu
                      label={`Azioni per ${x.display_name || x.url}`}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: 'Modifica', icon: <Pencil />, onClick: () => setR(x) },
                        { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void del(`/relays/${x.id}`, x.display_name || x.url) },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        ) : (
          <p className="px-5 pb-4 text-sm">Nessun server esterno.</p>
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
      title={m.id ? `Modifica ${m.name}` : 'Nuovo flusso'}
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
        <Field label="Nome nell'indirizzo" help={`Diventa ${location.host}/listen/…/${f.v.name || 'nome'}`}>
          <Input autoFocus required placeholder="alta.mp3" {...f.text('name')} />
        </Field>
        <Field label="Nome per gli ascoltatori">
          <Input placeholder="Alta qualità" {...f.text('display_name')} />
        </Field>
        <Field label="Formato">
          <Select {...f.text('format')}>
            {FORMATS.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        {f.v.format !== 'flac' && (
          <Field label="Bitrate">
            <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
          </Field>
        )}
      </div>
      <Switch {...f.flag('is_visible')} label="Mostralo nella pagina pubblica" />
      <Switch {...f.flag('is_default')} label="È il flusso principale" help="Quello che parte premendo play." />
      <div className="grid gap-2">
        <p className="text-sm font-semibold">Introduzione</p>
        <p className="text-[13px] text-muted">Un file che ogni ascoltatore sente appena si collega, prima della radio.</p>
        <div className="flex flex-wrap items-center gap-2">
          <FilePick accept="audio/*" onFiles={(x) => setIntro(x[0])}>
            <Upload className="size-4" />
            {intro ? intro.name : m.intro_path && !drop ? 'Sostituisci' : 'Scegli il file'}
          </FilePick>
          {m.intro_path && !drop && !intro && (
            <Button variant="danger" onClick={() => setDrop(true)}>
              Rimuovi
            </Button>
          )}
        </div>
      </div>
      <details className="grid gap-4">
        <summary className="text-sm font-semibold">Opzioni avanzate</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <Field label="Scollega dopo" help="0 = mai. Utile per chi lascia la radio accesa per giorni.">
            <NumberInput unit="ore" {...f.num('max_listener_hours')} />
          </Field>
          <Field label="Indirizzo pubblico diverso" help="Se il flusso passa da una CDN.">
            <Input type="url" placeholder="https://" {...f.text('custom_url')} />
          </Field>
          <Field label="Ritrasmetti un altro flusso" help="Al posto della tua programmazione. Se cade, torna la tua." className="sm:col-span-2">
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
    <FormDialog open size="sm" title={h.id ? `Modifica ${h.name}` : 'Nuova qualità HLS'} onClose={onClose} onSubmit={() => (h.id ? api.put(`${s.base}/hls/${h.id}`, f.v) : api.post(s.base + '/hls', f.v)).then(again).then(onClose)}>
      <Field label="Nome" help="Per esempio aac_alta.">
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label="Bitrate (AAC)">
        <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
      </Field>
    </FormDialog>
  )
}

function RelayForm({ r, onClose, again }: { r: Partial<Relay>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Relay>>({ display_name: '', type: 'icecast', url: '', mount: '', admin_user: 'admin', admin_password: '', is_visible: true, enable_autodj: false, source_host: '', source_port: 8000, source_mount: '', source_user: 'source', source_password: '', format: 'mp3', bitrate: 128, is_public: false, ...r })
  return (
    <FormDialog open size="lg" title={r.id ? `Modifica ${r.display_name || r.url}` : 'Nuovo server esterno'} onClose={onClose} onSubmit={() => (r.id ? api.put(`${s.base}/relays/${r.id}`, f.v) : api.post(s.base + '/relays', f.v)).then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Nome">
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label="Tipo">
          <Select {...f.text('type')}>
            <option value="icecast">Icecast</option>
            <option value="shoutcast2">Shoutcast 2</option>
            <option value="shoutcast1">Shoutcast 1</option>
          </Select>
        </Field>
        <Field label="Indirizzo del server">
          <Input type="url" required placeholder="https://radio.esempio.it:8000" {...f.text('url')} />
        </Field>
        <Field label={f.v.type === 'icecast' ? 'Mount' : 'Numero di stream (SID)'}>
          <Input placeholder={f.v.type === 'icecast' ? '/stream' : '1'} {...f.text('mount')} />
        </Field>
        <Field label="Utente amministratore" help="Per leggere gli ascoltatori unici. Facoltativo.">
          <Input autoComplete="off" {...f.text('admin_user')} />
        </Field>
        <Field label="Password amministratore">
          <Input type="password" autoComplete="new-password" {...f.text('admin_password')} />
        </Field>
      </div>
      <Switch {...f.flag('is_visible')} label="Mostralo nella pagina pubblica" />
      <Switch {...f.flag('enable_autodj')} label="Trasmetti su questo server" help="OpenRegia manda lì lo stesso audio della stazione. Se è spento, legge solo gli ascoltatori." />
      {f.v.enable_autodj && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Indirizzo della sorgente">
            <Input placeholder="radio.esempio.it" {...f.text('source_host')} />
          </Field>
          <Field label="Porta della sorgente">
            <NumberInput {...f.num('source_port')} />
          </Field>
          <Field label="Mount della sorgente">
            <Input placeholder="/stream" {...f.text('source_mount')} />
          </Field>
          <Field label="Utente della sorgente">
            <Input autoComplete="off" {...f.text('source_user')} />
          </Field>
          <Field label="Password della sorgente">
            <Input type="password" autoComplete="new-password" {...f.text('source_password')} />
          </Field>
          <Field label="Formato">
            <Select {...f.text('format')}>
              {FORMATS.map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Bitrate">
            <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
          </Field>
          <Switch {...f.flag('is_public')} label="Elencalo nella directory del server" />
        </div>
      )}
    </FormDialog>
  )
}

// ---------------------------------------------------------------- integrazioni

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
  const type = (t: string) => types?.types.find((x) => x.type === t)
  return (
    <Page
      title="Integrazioni"
      intro="Avvisa altri servizi quando succede qualcosa in onda: un nuovo brano, un DJ in diretta, un silenzio."
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
            Nuova integrazione
          </Button>
        )
      }
    >
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title="Nessuna integrazione" icon={<Send />}>
            Una utile da subito: una notifica sul telefono quando la radio resta in silenzio. Scegli ntfy, Telegram o email e l'evento «Silenzio prolungato in onda».
          </Empty>
        ) : (
          <Table head={['Integrazione', { label: 'Quando', className: 'max-md:hidden' }, 'Ultimo invio', 'Attiva', '']}>
            {q.data.map((w) => {
              const t = type(w.type)
              return (
                <tr key={w.id} className="row-hover">
                  <td>
                    <p className="font-semibold">{w.name}</p>
                    <p className="text-[13px] text-muted">{t?.name}</p>
                  </td>
                  <td className="max-w-72 text-muted max-md:hidden">
                    {t?.triggers?.length ? (t.triggers[0] === 'periodic' ? 'Ogni minuto' : 'A ogni brano') : (w.triggers ?? []).map((x) => types?.triggers.find((y) => y[0] === x)?.[1]).join(', ') || 'Mai: scegli un evento'}
                  </td>
                  <td>{w.last_error ? <Tag tone="lamp" title={w.last_error}>Errore</Tag> : w.last_sent ? ago(w.last_sent) : <span className="text-muted">mai</span>}</td>
                  <td>
                    <Switch label={<span className="sr-only">{w.name} attiva</span>} checked={w.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/webhooks/${w.id}`, { ...w, is_enabled: v }).then(again))} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={`Azioni per ${w.name}`}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: 'Modifica', icon: <Pencil />, onClick: () => setEdit(w) },
                          { label: 'Prova adesso', icon: <Send />, disabled: busy === 'test', onClick: () => void run('test', () => api.post(`${s.base}/webhooks/${w.id}/test`).finally(again), 'Inviato') },
                          {
                            label: 'Elimina',
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: `Eliminare ${w.name}?`, action: 'Elimina', danger: true })) await run('d', () => api.del(`${s.base}/webhooks/${w.id}`).then(again), 'Integrazione eliminata')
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
      <Dialog open={pick} onClose={() => setPick(false)} title="Dove vuoi inviare gli avvisi" size="lg">
        <ul className="grid gap-2 sm:grid-cols-2">
          {types?.types.map((t) => (
            <li key={t.type}>
              <button
                className="grid size-full content-start gap-0.5 rounded-ctl border border-line p-3 text-left transition hover:border-brand hover:bg-brand-soft/50"
                onClick={() => {
                  setPick(false)
                  setEdit({ type: t.type, name: t.name })
                }}
              >
                <span className="text-sm font-semibold">{t.name}</span>
                <span className="text-[13px] leading-snug text-muted">{t.description}</span>
              </button>
            </li>
          ))}
        </ul>
      </Dialog>
      {edit && types && <WebhookForm w={edit} t={type(edit.type!)!} triggers={types.triggers} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function WebhookForm({ w, t, triggers, onClose, again }: { w: Partial<Webhook>; t: WebhookType; triggers: [string, string][]; onClose: () => void; again: () => void }) {
  const s = useStation()
  const [name, setName] = useState(w.name ?? t.name)
  const [on, setOn] = useState<string[]>(w.triggers ?? ['song_changed'])
  const [cfg, setCfg] = useState<Record<string, string>>(() => Object.fromEntries(t.fields.map((x) => [x.key, w.config?.[x.key] ?? (w.id ? '' : (x.default ?? ''))])))
  const fixed = !!t.triggers?.length
  return (
    <FormDialog
      open
      size="lg"
      title={w.id ? `Modifica ${w.name}` : t.name}
      onClose={onClose}
      onSubmit={async () => {
        if (!fixed && !on.length) throw new Error('Scegli almeno un evento')
        const b = { name, type: t.type, is_enabled: w.is_enabled ?? true, config: cfg, triggers: fixed ? [] : on }
        if (w.id) await api.put(`${s.base}/webhooks/${w.id}`, b)
        else await api.post(s.base + '/webhooks', b)
        toast('Integrazione salvata')
        again()
        onClose()
      }}
    >
      <Field label="Nome">
        <Input value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {!fixed && (
        <fieldset className="grid gap-2 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold">Quando avvisare</legend>
          {triggers.map(([k, l]) => (
            <Checkbox key={k} label={l} checked={on.includes(k)} onChange={(v) => setOn(v ? [...on, k] : on.filter((x) => x !== k))} />
          ))}
        </fieldset>
      )}
      {t.fields.map((x) => (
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
