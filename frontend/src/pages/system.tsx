import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, Download, MapPin, MoreVertical, Pencil, Plus, Send, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { ApiError, api, qs } from '@/lib/api'
import { ago, bytes, dateTime, day, dec, fromHhmm, hhmm, int, plural } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { CustomField, StorageLocation } from '@/lib/types'
import { Button, Checkbox, Choice, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, Input, Loading, Menu, Meter, Notice, NumberInput, Page, Pager, Panel, SearchInput, Section, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'
import { LogText, SaveBar } from './settings'

export interface Settings {
  instance_name: string
  base_url: string
  public_home: boolean
  trust_proxy: boolean
  https_domain: string
  force_https: boolean
  analytics_level: 'full' | 'anonymous' | 'none'
  history_days: number
  listener_days: number
  sync_minutes: number
  geo_auto: boolean
  custom_css: string
  smtp_host: string
  smtp_port: number
  smtp_secure: boolean
  smtp_user: string
  smtp_password?: string
  has_smtp_password: boolean
  smtp_from: string
  smtp_from_name: string
  backup_enabled: boolean
  backup_time: number
  backup_media: boolean
  backup_keep: number
  backup_storage_id: number
  backup_last: string | null
  backup_last_error: string
  geo: { installed: boolean; type?: string; built_at?: string }
  cert: { domain: string; expires: string | null; error: string } | null
  ports: { stream: string; shoutcast: string; sftp: string }
}

function useSettings() {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['settings'], queryFn: () => api.get<Settings>('/settings'), refetchOnWindowFocus: false })
  const f = useForm<Settings>({} as Settings)
  const saved = useRef('')
  useEffect(() => {
    if (q.data) {
      f.setV(q.data)
      saved.current = JSON.stringify(q.data)
    }
  }, [q.data]) // eslint-disable-line
  const ready = !!f.v.ports
  const save = async () => {
    const { geo, ports, cert, ...b } = f.v
    await api.put('/settings', b)
    toast('Impostazioni salvate')
    await qc.invalidateQueries({ queryKey: ['settings'] })
    void qc.invalidateQueries({ queryKey: ['status'] })
  }
  return { ...f, ready, error: q.error, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => q.data && f.setV(q.data)} /> }
}

/** Il certificato si procura da solo: qui si vede a che punto è, senza dover ricaricare. */
function Certificate({ domain }: { domain: string }) {
  const c = useQuery({ queryKey: ['cert'], queryFn: () => api.get<Settings>('/settings').then((x) => ({ domain: x.https_domain, cert: x.cert })), refetchInterval: 5000 }).data
  if (!domain || !c || c.domain !== domain) return null // non ancora salvato
  if (!c.cert) return <Notice tone="neutral">Sto chiedendo il certificato a Let's Encrypt: di solito basta mezzo minuto.</Notice>
  if (c.cert.error) return <Notice tone="amber">{c.cert.error}. Riprovo da solo: non devi fare altro qui.</Notice>
  return (
    <Notice tone="ok">
      Certificato attivo: la radio è su{' '}
      <a className="font-semibold underline" href={`https://${domain}`}>
        https://{domain}
      </a>
      . Si rinnova da solo prima del {day(c.cert.expires!)}.
    </Notice>
  )
}

export function SystemPage() {
  const f = useSettings()
  const me = useMe().data!
  const { run, busy } = useAction()
  const [to, setTo] = useState(me.user.email)
  if (f.error) return <ErrorBox error={f.error} />
  if (!f.ready) return <Loading rows={10} />
  return (
    <Page title="Impostazioni di sistema" intro="Valgono per tutte le stazioni.">
      <Section title="Generale">
        <Field label="Nome del gestionale">
          <Input {...f.text('instance_name')} />
        </Field>
        <Field label="Indirizzo pubblico" help="Quello con cui gli ascoltatori raggiungono la radio. Si usa nei feed dei podcast, nelle email e nei link condivisi.">
          <Input type="url" placeholder="https://radio.esempio.it" {...f.text('base_url')} />
        </Field>
        <Switch {...f.flag('public_home')} label="Mostra l'elenco delle radio a chi apre l'indirizzo principale" help="Altrimenti si apre direttamente la pagina di accesso." />
      </Section>
      <Section title="HTTPS" intro="Serve per usare il microfono dal browser, le passkey e i lettori sui siti sicuri.">
        <Field label="Dominio" help="Compra il dominio dove preferisci e aggiungi un record DNS di tipo A con l'indirizzo di questo server: il certificato arriva e si rinnova da solo. Lascia vuoto se all'HTTPS pensa già un altro servizio, come Cloudflare.">
          <Input placeholder="radio.esempio.it" {...f.text('https_domain')} />
        </Field>
        <Certificate domain={f.v.https_domain} />
        <Switch {...f.flag('force_https')} label="Porta sempre i visitatori su HTTPS" help="Comincia solo quando il certificato è pronto: prima il gestionale resta raggiungibile come adesso." />
        <Switch {...f.flag('trust_proxy')} label="Davanti a questo server c'è un altro proxy, per esempio Cloudflare" help="Prende l'indirizzo degli ascoltatori da quello che dichiara il proxy. L'nginx installato con OpenRegia non conta: è già riconosciuto. Attivalo solo se il proxy c'è davvero, altrimenti chiunque potrebbe falsificarlo." />
      </Section>
      <Section title="Statistiche e privacy">
        <Choice
          value={f.v.analytics_level}
          onChange={(x) => f.set('analytics_level', x)}
          options={[
            { value: 'full', label: 'Complete', help: 'Si conserva anche l’indirizzo IP di chi ascolta.' },
            { value: 'anonymous', label: 'Anonime', help: 'Niente indirizzi IP: restano paese, programma usato e durata.' },
            { value: 'none', label: 'Solo il conteggio', help: 'Quante persone ascoltano, e basta.' },
          ]}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Conserva gli ascolti per" help="0 = per sempre.">
            <NumberInput unit="giorni" {...f.num('listener_days')} />
          </Field>
          <Field label="Conserva i brani trasmessi per" help="0 = per sempre. Controlla quanto li richiede la tua licenza.">
            <NumberInput unit="giorni" {...f.num('history_days')} />
          </Field>
        </div>
      </Section>
      <Section title="Paesi e città degli ascoltatori" intro="Il calcolo avviene su questo server: gli indirizzi IP non vengono inviati a nessuno.">
        <div className="flex flex-wrap items-center gap-3">
          <MapPin className="size-5 text-muted" />
          <span className="text-sm">{f.v.geo.installed ? `Database installato, aggiornato al ${day(f.v.geo.built_at!)}` : 'Nessun database: paesi e città restano sconosciuti.'}</span>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button busy={busy === 'geo'} icon={<Download className="size-4" />} onClick={() => run('geo', () => api.post('/settings/geo').then(() => f.refresh()), 'Database installato')}>
            {f.v.geo.installed ? 'Aggiorna' : 'Scarica da DB-IP (gratuito)'}
          </Button>
          <FilePick accept=".mmdb,.gz" onFiles={(x) => void run('geo', () => api.upload('/settings/geo', x[0]).then(() => f.refresh()), 'Database installato')}>
            <Upload className="size-4" />
            Carica un file .mmdb
          </FilePick>
          {f.v.geo.installed && (
            <Button variant="danger" onClick={() => run('geo', () => api.del('/settings/geo').then(() => f.refresh()))}>
              Rimuovi
            </Button>
          )}
        </div>
        <Switch {...f.flag('geo_auto')} label="Aggiornalo ogni mese" />
      </Section>
      <Section title="Email" intro="Per il recupero della password e gli avvisi.">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Server SMTP">
            <Input placeholder="smtp.esempio.it" {...f.text('smtp_host')} />
          </Field>
          <Field label="Porta" help="587 di solito, 465 con TLS.">
            <NumberInput {...f.num('smtp_port')} />
          </Field>
          <Field label="Utente">
            <Input autoComplete="off" {...f.text('smtp_user')} />
          </Field>
          <Field label="Password">
            <Input type="password" autoComplete="new-password" placeholder={f.v.has_smtp_password ? 'Già impostata' : ''} {...f.text('smtp_password')} />
          </Field>
          <Field label="Indirizzo del mittente">
            <Input type="email" {...f.text('smtp_from')} />
          </Field>
          <Field label="Nome del mittente">
            <Input {...f.text('smtp_from_name')} />
          </Field>
        </div>
        <Switch {...f.flag('smtp_secure')} label="Connessione TLS dall'inizio (porta 465)" />
        {f.v.smtp_host && (
          <div className="flex flex-wrap items-end gap-2">
            <Field label="Invia una prova a" className="flex-1 basis-56">
              <Input type="email" value={to} onChange={(e) => setTo(e.target.value)} />
            </Field>
            <Button icon={<Send className="size-4" />} busy={busy === 'mail'} onClick={() => run('mail', () => api.post('/settings/test-email', { to }), 'Email inviata')}>
              Invia
            </Button>
          </div>
        )}
      </Section>
      <Section title="Avanzate">
        <Field label="Cerca nuovi file negli archivi ogni" help="I caricamenti dal gestionale e via SFTP compaiono subito." className="max-w-64">
          <NumberInput unit="min" {...f.num('sync_minutes')} />
        </Field>
        <Field label="CSS aggiuntivo del gestionale">
          <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...f.text('custom_css')} />
        </Field>
      </Section>
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- archivi

const kinds = { media: 'Musica', recordings: 'Registrazioni', podcasts: 'Podcast', backup: 'Backup' }
const where = (l: StorageLocation) => (l.adapter === 'local' ? 'Su questo server' : l.adapter === 's3' ? `S3, ${l.s3_bucket}` : `SFTP, ${l.sftp_host}`)

export function StoragePage() {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['storage'], queryFn: () => api.get<StorageLocation[]>('/storage') })
  const [edit, setEdit] = useState<Partial<StorageLocation> | null>(null)
  const again = () => qc.invalidateQueries({ queryKey: ['storage'] })
  return (
    <Page
      title="Archivi"
      intro="Dove stanno i file: su questo server, su uno spazio compatibile S3 oppure su un altro computer via SFTP."
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
          Nuovo archivio
        </Button>
      }
    >
      {q.error && <ErrorBox error={q.error} />}
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : (
          <Table head={['Archivio', 'Contiene', { label: 'Dove', className: 'max-md:hidden' }, 'Spazio', '']}>
            {q.data.map((l) => (
              <tr key={l.id} className="row-hover">
                <td>
                  <p className="font-semibold">{l.name}</p>
                  <p className="text-[13px] text-muted">{l.type === 'backup' ? '' : l.stations ? plural(l.stations, 'stazione', 'stazioni') : 'Non usato'}</p>
                </td>
                <td>{kinds[l.type]}</td>
                <td className="max-md:hidden">
                  {where(l)}
                  <span className="block text-[13px] text-muted">{l.path}</span>
                </td>
                <td className="min-w-32">
                  <span className="num text-sm">
                    {bytes(l.used_bytes)}
                    {l.quota_bytes > 0 && ` di ${bytes(l.quota_bytes)}`}
                  </span>
                  {l.quota_bytes > 0 && <Meter value={l.used_bytes} max={l.quota_bytes} label={`Spazio usato in ${l.name}`} />}
                </td>
                <td className="text-right">
                  <Menu
                    label={`Azioni per ${l.name}`}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: 'Modifica', icon: <Pencil />, onClick: () => setEdit(l) },
                      {
                        label: 'Elimina',
                        icon: <Trash2 />,
                        danger: true,
                        disabled: l.stations > 0,
                        onClick: async () => {
                          if (await confirm({ title: `Eliminare l'archivio ${l.name}?`, body: 'OpenRegia se ne dimentica, ma i file restano dove sono.', action: 'Elimina', danger: true })) await run('d', () => api.del(`/storage/${l.id}`).then(again), 'Archivio eliminato')
                        },
                      },
                    ]}
                  />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {edit && <StorageForm l={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function StorageForm({ l, onClose, again }: { l: Partial<StorageLocation>; onClose: () => void; again: () => void }) {
  const f = useForm<Partial<StorageLocation> & { secret_key?: string; password?: string }>({ type: 'media', name: '', adapter: 'local', path: '', quota_bytes: 0, s3_endpoint: '', s3_region: '', s3_bucket: '', s3_access_key: '', s3_path_style: false, sftp_host: '', sftp_port: 22, sftp_user: '', ...l })
  const a = f.v.adapter
  const save = async (key?: string): Promise<unknown> => {
    const v = key ? { ...f.v, sftp_host_key: key } : f.v
    try {
      return await (l.id ? api.put(`/storage/${l.id}`, v) : api.post('/storage', v))
    } catch (e) {
      if (!(e instanceof ApiError) || !e.code.startsWith('host_key:')) throw e
      const fp = e.code.slice(9)
      const changed = !!l.sftp_host_key && l.sftp_host === f.v.sftp_host
      if (
        await confirm({
          title: changed ? 'Il server ha cambiato identità' : 'È il server giusto?',
          body: `${changed ? "L'impronta è diversa da quella ricordata: succede se il server è stato reinstallato, ma anche se qualcuno si è messo in mezzo. " : 'È la prima volta che OpenRegia si collega. '}Il server si presenta con questa impronta: ${fp}. Confrontala con quella che ti ha dato chi lo gestisce.`,
          action: 'Fidati e salva',
          danger: changed,
        })
      )
        return save(fp)
      throw e
    }
  }
  return (
    <FormDialog open size="lg" title={l.id ? `Modifica ${l.name}` : 'Nuovo archivio'} action={l.id ? 'Prova e salva' : 'Prova e crea'} onClose={onClose} onSubmit={() => save().then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Nome">
          <Input autoFocus required {...f.text('name')} />
        </Field>
        <Field label="Contiene">
          <Select disabled={!!l.id} {...f.text('type')}>
            {Object.entries(kinds).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Dove">
          <Select {...f.text('adapter')}>
            <option value="local">Su questo server</option>
            <option value="s3">Spazio compatibile S3 (AWS, Wasabi, Backblaze, MinIO…)</option>
            <option value="sftp">Altro computer via SFTP</option>
          </Select>
        </Field>
        <Field label="Spazio massimo" help="0 = nessun limite.">
          <NumberInput unit="GB" value={Math.round((f.v.quota_bytes ?? 0) / 1e9)} onValue={(v) => f.set('quota_bytes', (v ?? 0) * 1e9)} />
        </Field>
        <Field label={a === 'local' ? 'Cartella' : 'Cartella nell’archivio'} help={a === 'local' ? 'Dentro /var/openregia. Vuota: la scelgo io.' : 'Facoltativa.'} className="sm:col-span-2">
          <Input {...f.text('path')} />
        </Field>
        {a === 's3' && (
          <>
            <Field label="Bucket">
              <Input required {...f.text('s3_bucket')} />
            </Field>
            <Field label="Regione">
              <Input placeholder="eu-south-1" {...f.text('s3_region')} />
            </Field>
            <Field label="Indirizzo del servizio" help="Vuoto per AWS." className="sm:col-span-2">
              <Input type="url" placeholder="https://" {...f.text('s3_endpoint')} />
            </Field>
            <Field label="Access key">
              <Input required autoComplete="off" {...f.text('s3_access_key')} />
            </Field>
            <Field label="Secret key" help={l.id ? 'Vuota: resta quella di prima.' : undefined}>
              <Input type="password" autoComplete="new-password" required={!l.id} {...f.text('secret_key')} />
            </Field>
            <div className="sm:col-span-2">
              <Switch {...f.flag('s3_path_style')} label="Bucket nel percorso" help="Serve a MinIO e ad alcuni servizi compatibili." />
            </div>
          </>
        )}
        {a === 'sftp' && (
          <>
            <Field label="Server">
              <Input required {...f.text('sftp_host')} />
            </Field>
            <Field label="Porta">
              <NumberInput {...f.num('sftp_port')} />
            </Field>
            <Field label="Utente">
              <Input required autoComplete="off" {...f.text('sftp_user')} />
            </Field>
            <Field label="Password o chiave privata" help={l.id ? 'Vuota: resta quella di prima.' : 'Puoi incollare una chiave SSH.'} className="sm:col-span-2">
              <Textarea rows={2} autoComplete="off" spellCheck={false} {...f.text('password')} />
            </Field>
            {l.sftp_host_key && <p className="text-[13px] break-all text-muted sm:col-span-2">Impronta del server ricordata: {l.sftp_host_key}</p>}
          </>
        )}
      </div>
      <p className="text-[13px] text-muted">Prima di salvare scrivo e cancello un piccolo file di prova.</p>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- backup

interface BackupFile {
  storage_id: number
  storage: string
  path: string
  size: number
  created_at: string
}
export function BackupPage() {
  const qc = useQueryClient()
  const me = useMe().data!
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['backups'], queryFn: () => api.get<BackupFile[] | null>('/backups') })
  const stores = useQuery({ queryKey: ['storage'], enabled: me.global.includes('storage'), queryFn: () => api.get<StorageLocation[]>('/storage') })
  const canSet = me.global.includes('settings')
  const [make, setMake] = useState(false)
  const again = () => qc.invalidateQueries({ queryKey: ['backups'] })
  return (
    <Page
      title="Backup"
      intro="Una copia di impostazioni, playlist, palinsesto, statistiche e copertine. Se vuoi, anche della musica."
      actions={
        <Button variant="primary" icon={<Archive className="size-4" />} onClick={() => setMake(true)}>
          Fai un backup adesso
        </Button>
      }
    >
      {canSet && <BackupSettings stores={stores.data ?? []} />}
      <Panel flush title="Copie disponibili">
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title="Ancora nessun backup" icon={<Archive />} />
        ) : (
          <Table head={['Quando', { label: 'File', className: 'max-md:hidden' }, 'Archivio', 'Dimensione', '']}>
            {q.data.map((b) => (
              <tr key={b.storage_id + b.path} className="row-hover">
                <td className="num whitespace-nowrap">{dateTime(b.created_at)}</td>
                <td className="text-muted max-md:hidden">{b.path}</td>
                <td>{b.storage}</td>
                <td className="num">{bytes(b.size)}</td>
                <td className="text-right">
                  <Menu
                    label={`Azioni per ${b.path}`}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      me.user.is_admin && { label: 'Scarica', icon: <Download />, onClick: () => window.open(`/api/backups/download${qs({ storage: b.storage_id, path: b.path })}`) },
                      {
                        label: 'Elimina',
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: 'Eliminare questo backup?', body: b.path, action: 'Elimina', danger: true })) await run('d', () => api.del(`/backups${qs({ storage: b.storage_id, path: b.path })}`).then(again), 'Backup eliminato')
                        },
                      },
                    ]}
                  />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      <Section title="Ripristinare" intro="Il ripristino sostituisce tutto ciò che c'è adesso, quindi si fa dal terminale e non con un clic.">
        <p className="text-sm">Apri un terminale nella cartella di OpenRegia, sul computer dove gira, e lancia questi comandi uno alla volta:</p>
        <CopyText text="docker compose stop openregia" />
        <CopyText text={`docker compose run --rm openregia restore /var/openregia/backups/${q.data?.[0]?.path ?? 'NOME-DEL-FILE.tar.gz'}`} />
        <CopyText text="docker compose up -d" />
      </Section>
      {make && (
        <FormBackup
          stores={(stores.data ?? []).filter((s) => s.type === 'backup')}
          busy={busy}
          onClose={() => setMake(false)}
          go={async (b) => {
            await api.post('/backups', b)
            toast('Backup creato')
            again()
            setMake(false)
          }}
        />
      )}
    </Page>
  )
}
function FormBackup({ stores, onClose, go }: { stores: StorageLocation[]; busy: string | null; onClose: () => void; go: (b: { storage_id: number; media: boolean }) => Promise<void> }) {
  const [media, setMedia] = useState(false)
  const [id, setId] = useState(0)
  return (
    <FormDialog open size="sm" title="Fai un backup" action="Crea il backup" onClose={onClose} onSubmit={() => go({ storage_id: id, media })}>
      <Checkbox checked={media} onChange={setMedia} label="Includi anche la musica (molto più grande)" />
      {stores.length > 1 && (
        <Field label="Salvalo in">
          <Select value={id} onChange={(e) => setId(Number(e.target.value))}>
            {stores.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
    </FormDialog>
  )
}
function BackupSettings({ stores }: { stores: StorageLocation[] }) {
  const f = useSettings()
  if (!f.ready) return <Loading rows={3} />
  return (
    <>
      {f.v.backup_last_error && <Notice tone="lamp">L'ultimo backup automatico non è riuscito: {f.v.backup_last_error}</Notice>}
      <Section title="Backup automatico" intro={f.v.backup_last ? `Ultimo backup: ${ago(f.v.backup_last)}.` : 'Non è ancora stato fatto.'}>
        <Switch {...f.flag('backup_enabled')} label="Fai un backup ogni giorno" />
        {f.v.backup_enabled && (
          <>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="A che ora">
                <Input type="time" value={hhmm(f.v.backup_time)} onChange={(e) => e.target.value && f.set('backup_time', fromHhmm(e.target.value))} />
              </Field>
              <Field label="Quanti tenerne" help="I più vecchi si cancellano da soli.">
                <NumberInput {...f.num('backup_keep')} />
              </Field>
              {stores.some((s) => s.type === 'backup') && (
                <Field label="Dove" help="Meglio fuori da questo computer." className="sm:col-span-2">
                  <Select value={f.v.backup_storage_id} onChange={(e) => f.set('backup_storage_id', Number(e.target.value))}>
                    <option value={0}>Archivio predefinito</option>
                    {stores
                      .filter((s) => s.type === 'backup')
                      .map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.name}
                        </option>
                      ))}
                  </Select>
                </Field>
              )}
            </div>
            <Switch {...f.flag('backup_media')} label="Includi anche la musica" />
          </>
        )}
      </Section>
      {f.bar}
    </>
  )
}

// ---------------------------------------------------------------- campi personalizzati

export function FieldsPage() {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['custom-fields'], queryFn: () => api.get<CustomField[]>('/custom-fields') })
  const [edit, setEdit] = useState<Partial<CustomField> | null>(null)
  const again = () => qc.invalidateQueries({ queryKey: ['custom-fields'] })
  return (
    <Page
      title="Campi personalizzati"
      intro="Informazioni in più da scrivere su ogni brano, per esempio il mood o chi l'ha proposto. Compaiono nella scheda del brano e nelle API."
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
          Nuovo campo
        </Button>
      }
    >
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title="Nessun campo personalizzato" />
        ) : (
          <Table head={['Nome', 'Nome nelle API', 'Si compila da', '']}>
            {q.data.map((f) => (
              <tr key={f.id} className="row-hover">
                <td className="font-semibold">{f.name}</td>
                <td className="text-muted">{f.short_name}</td>
                <td>{f.auto_tag || 'A mano'}</td>
                <td className="text-right">
                  <Menu
                    label={`Azioni per ${f.name}`}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: 'Modifica', icon: <Pencil />, onClick: () => setEdit(f) },
                      {
                        label: 'Elimina',
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: `Eliminare il campo ${f.name}?`, body: 'Si perde quello che hai scritto in questo campo su tutti i brani.', action: 'Elimina', danger: true })) await run('d', () => api.del(`/custom-fields/${f.id}`).then(again), 'Campo eliminato')
                        },
                      },
                    ]}
                  />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {edit && <FieldForm f={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}
function FieldForm({ f: x, onClose, again }: { f: Partial<CustomField>; onClose: () => void; again: () => void }) {
  const f = useForm<Partial<CustomField>>({ name: '', auto_tag: '', ...x })
  return (
    <FormDialog open size="sm" title={x.id ? `Modifica ${x.name}` : 'Nuovo campo'} onClose={onClose} onSubmit={() => (x.id ? api.put(`/custom-fields/${x.id}`, f.v) : api.post('/custom-fields', f.v)).then(again).then(onClose)}>
      <Field label="Nome">
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label="Compilalo da un'etichetta del file" help="Facoltativo. Il nome del tag, per esempio mood, bpm o language.">
        <Input {...f.text('auto_tag')} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- stato e registro

interface Sys {
  version: string
  cpu: number
  cpus: number
  mem_used: number
  mem_total: number
  disk_used: number
  disk_total: number
  disk_free: number
  load: number
  net_in: number
  net_out: number
  analysis_pending: number
  started_at: string
  stations: { id: number; name: string; listeners: number; status: { running: boolean; wanted: boolean; started_at: string | null; restarts: number; last_error: string } }[]
}
export function StatusPage() {
  const me = useMe().data!
  const q = useQuery({ queryKey: ['system'], queryFn: () => api.get<Sys>('/system'), refetchInterval: 5000 })
  const log = useQuery({ queryKey: ['system-log'], enabled: me.global.includes('logs'), queryFn: () => api.get<{ text: string }>('/system/logs'), refetchInterval: 15_000 })
  const s = q.data
  if (q.error) return <ErrorBox error={q.error} />
  if (!s) return <Loading rows={8} />
  return (
    <Page title="Stato del server" intro={<>OpenRegia {s.version}, acceso da {ago(s.started_at).replace(' fa', '')}. Software libero con licenza AGPL: <a className="font-semibold text-brand hover:underline" href="https://github.com/BranchScope/openregia" target="_blank" rel="noreferrer">codice e novità</a>.</>}>
      <div className="grid gap-x-8 gap-y-5 border-y border-line py-5 sm:grid-cols-3">
        {(
          [
            ['Processore', s.cpu, 100, `${dec(s.cpu)}% di ${plural(s.cpus, 'core', 'core')}`],
            ['Memoria', s.mem_used, s.mem_total, `${bytes(s.mem_used)} di ${bytes(s.mem_total)}`],
            ['Disco', s.disk_used, s.disk_total, `${bytes(s.disk_free)} liberi`],
          ] as const
        ).map(([l, v, m, t]) => (
          <div key={l} className="grid gap-2">
            <p className="flex justify-between text-sm">
              <span className="font-semibold">{l}</span>
              <span className="num text-muted">{t}</span>
            </p>
            <Meter value={v} max={m} label={l} />
          </div>
        ))}
        <p className="text-sm text-muted sm:col-span-3">
          Rete: {bytes(s.net_out)}/s in uscita, {bytes(s.net_in)}/s in entrata.
          {s.analysis_pending > 0 && ` Sto misurando il volume di ${plural(s.analysis_pending, 'brano', 'brani')}.`}
        </p>
      </div>
      <Panel flush title="Stazioni">
        <Table head={['Stazione', 'Stato', { label: 'Ascoltatori', className: 'text-right' }, 'In onda da']}>
          {s.stations.map((x) => (
            <tr key={x.id} className="row-hover">
              <td>
                <Link className="font-semibold hover:underline" to={`/stazione/${x.id}`}>
                  {x.name}
                </Link>
                {x.status.last_error && <p className="text-[13px] text-lamp">{x.status.last_error}</p>}
              </td>
              <td>{x.status.running ? <Tag tone="ok">In onda</Tag> : x.status.wanted ? <Tag tone="amber">Si riavvia</Tag> : <Tag>Spenta</Tag>}</td>
              <td className="num text-right">{int(x.listeners)}</td>
              <td className="num">
                {x.status.running && x.status.started_at ? ago(x.status.started_at).replace(' fa', '') : '–'}
                {x.status.restarts > 0 && <span className="block text-[13px] text-muted">{plural(x.status.restarts, 'riavvio', 'riavvii')}</span>}
              </td>
            </tr>
          ))}
        </Table>
      </Panel>
      {log.data && (
        <Panel flush title="Log del gestionale">
          <LogText text={log.data.text} follow />
        </Panel>
      )}
    </Page>
  )
}

interface Audit {
  id: number
  created_at: string
  user_name: string
  operation: string
  class: string
  target: string
  changes: Record<string, any> | null
}
const ops: Record<string, string> = { create: 'ha creato', update: 'ha modificato', delete: 'ha eliminato', action: 'ha eseguito' }
const show = (v: any): string => (v === null || v === undefined || v === '' ? 'vuoto' : v === true ? 'sì' : v === false ? 'no' : typeof v === 'object' ? JSON.stringify(v).slice(0, 160) : String(v).slice(0, 160))
export function AuditPage() {
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: ['audit', text, offset], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Audit[] }>(`/audit${qs({ q: text, offset, limit: 50 })}`) })
  return (
    <Page title="Registro attività" intro="Chi ha cambiato cosa, e quando.">
      <SearchInput className="max-w-sm" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder="Persona, oggetto o tipo" />
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title="Nessuna attività" />
        ) : (
          <ul>
            {q.data.rows.map((a) => {
              const ch = Object.entries(a.changes ?? {})
              const line = (
                <>
                  <span className="num w-36 shrink-0 text-muted">{dateTime(a.created_at)}</span>
                  <span className="min-w-0 flex-1">
                    <strong>{a.user_name || 'Sistema'}</strong> {ops[a.operation] ?? a.operation} {a.class.charAt(1) === a.class.charAt(1).toUpperCase() ? a.class : a.class.charAt(0).toLowerCase() + a.class.slice(1)} <strong className="font-semibold">{a.target}</strong>
                  </span>
                </>
              )
              return (
                <li key={a.id} className="border-b border-line/60 text-sm last:border-0">
                  {ch.length ? (
                    <details>
                      <summary className="flex cursor-pointer flex-wrap gap-x-4 px-5 py-2.5 hover:bg-brand-soft/40">{line}</summary>
                      <dl className="grid gap-1 px-5 pb-3 text-[13px] sm:pl-46">
                        {ch.map(([k, v]) => (
                          <div key={k} className="flex flex-wrap gap-x-2">
                            <dt className="text-muted">{k}:</dt>
                            <dd className="break-all">{Array.isArray(v) && v.length === 2 ? `da ${show(v[0])} a ${show(v[1])}` : show(v)}</dd>
                          </div>
                        ))}
                      </dl>
                    </details>
                  ) : (
                    <div className="flex flex-wrap gap-x-4 px-5 py-2.5">{line}</div>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {q.data && <Pager total={q.data.total} limit={50} offset={offset} onChange={setOffset} />}
      </Panel>
    </Page>
  )
}
