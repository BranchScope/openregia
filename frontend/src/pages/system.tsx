import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, Download, MapPin, MoreVertical, Pencil, Plus, Send, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { LANGUAGES, plural, rich, t } from '@/lib/i18n'
import { ApiError, api, qs } from '@/lib/api'
import { ago, bytes, dateTime, day, dec, fromHhmm, hhmm, int, span } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { CustomField, StorageLocation } from '@/lib/types'
import { Button, Checkbox, Choice, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, Input, Loading, Menu, Meter, Notice, NumberInput, Page, Pager, Panel, SearchInput, Section, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'
import { LogText, SaveBar } from './settings'

export interface Settings {
  instance_name: string
  base_url: string
  public_home: boolean
  locale: string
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
    toast(t('Settings saved'))
    await qc.invalidateQueries({ queryKey: ['settings'] })
    void qc.invalidateQueries({ queryKey: ['status'] })
  }
  return { ...f, ready, error: q.error, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => q.data && f.setV(q.data)} /> }
}

/** The certificate is obtained automatically: this shows how it is going, without reloading. */
function Certificate({ domain }: { domain: string }) {
  const c = useQuery({ queryKey: ['cert'], queryFn: () => api.get<Settings>('/settings').then((x) => ({ domain: x.https_domain, cert: x.cert })), refetchInterval: 5000 }).data
  if (!domain || !c || c.domain !== domain) return null // not saved yet
  if (!c.cert) return <Notice tone="neutral">{t("Asking Let's Encrypt for the certificate: it usually takes half a minute.")}</Notice>
  if (c.cert.error) return <Notice tone="amber">{c.cert.error}. {t("It will be retried automatically: there's nothing else to do here.")}</Notice>
  return (
    <Notice tone="ok">
      {rich('Certificate active: the station is at {address}. It renews automatically before {date}.', {
        address: (
          <a className="font-semibold underline" href={`https://${domain}`}>
            https://{domain}
          </a>
        ),
        date: day(c.cert.expires!),
      })}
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
    <Page title={t('System settings')} intro={t('They apply to every station.')}>
      <Section title={t('General')}>
        <Field label={t('Name of this installation')}>
          <Input {...f.text('instance_name')} />
        </Field>
        <Field label={t('Public address')} help={t("The one listeners use to reach the station. It's used in podcast feeds, emails and shared links.")}>
          <Input type="url" placeholder="https://radio.example.com" {...f.text('base_url')} />
        </Field>
        <Field label={t('Language')} help={t("Used for emails and for the names OpenRegia creates automatically. Everyone chooses their own language for the pages.")}>
          <Select {...f.text('locale')}>
            {LANGUAGES.map((l) => (
              <option key={l.code} value={l.code} lang={l.code}>
                {l.name}
              </option>
            ))}
          </Select>
        </Field>
        <Switch {...f.flag('public_home')} label={t('Show the list of stations to people who open the main address')} help={t('Otherwise the sign-in page opens directly.')} />
      </Section>
      <Section title="HTTPS" intro={t('Needed to use the microphone from the browser, passkeys and players on secure websites.')}>
        <Field label={t('Domain')} help={t("Buy the domain wherever you like and add an A record with this server's address: the certificate arrives and renews automatically. Leave it empty if another service, such as Cloudflare, already takes care of HTTPS.")}>
          <Input placeholder="radio.example.com" {...f.text('https_domain')} />
        </Field>
        <Certificate domain={f.v.https_domain} />
        <Switch {...f.flag('force_https')} label={t('Always send visitors to HTTPS')} help={t('It only starts when the certificate is ready: until then OpenRegia stays reachable as it is now.')} />
        <Switch {...f.flag('trust_proxy')} label={t("There's another proxy in front of this server")} help={t("Takes listeners' addresses from what the proxy declares. Cloudflare and the nginx installed with OpenRegia don't count: they're recognized automatically. Only turn it on if the proxy is really there, otherwise anyone could fake their address.")} />
      </Section>
      <Section title={t('Statistics and privacy')}>
        <Choice
          value={f.v.analytics_level}
          onChange={(x) => f.set('analytics_level', x)}
          options={[
            { value: 'full', label: t('Full'), help: t("Listeners' IP addresses are kept too.") },
            { value: 'anonymous', label: t('Anonymous|statistics'), help: t('No IP addresses: only country, program used and length are kept.') },
            { value: 'none', label: t('Count only'), help: t("How many people listen, and that's it.") },
          ]}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Keep listens for')} help={t('0 = forever.')}>
            <NumberInput unit={t('days')} {...f.num('listener_days')} />
          </Field>
          <Field label={t('Keep played tracks for')} help={t('0 = forever. Check how long your license requires them.')}>
            <NumberInput unit={t('days')} {...f.num('history_days')} />
          </Field>
        </div>
      </Section>
      <Section title={t("Listeners' countries and cities")} intro={t("It's worked out on this server: IP addresses aren't sent to anyone.")}>
        <div className="flex flex-wrap items-center gap-3">
          <MapPin className="size-5 text-muted" />
          <span className="text-sm">{f.v.geo.installed ? t('Database installed, updated on {date}', { date: day(f.v.geo.built_at!) }) : t('No database: countries and cities stay unknown.')}</span>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button busy={busy === 'geo'} icon={<Download className="size-4" />} onClick={() => run('geo', () => api.post('/settings/geo').then(() => f.refresh()), t('Database installed'))}>
            {f.v.geo.installed ? t('Update') : t('Download from DB-IP (free)')}
          </Button>
          <FilePick accept=".mmdb,.gz" onFiles={(x) => void run('geo', () => api.upload('/settings/geo', x[0]).then(() => f.refresh()), t('Database installed'))}>
            <Upload className="size-4" />
                {t('Upload an .mmdb file')}
          </FilePick>
          {f.v.geo.installed && (
            <Button variant="danger" onClick={() => run('geo', () => api.del('/settings/geo').then(() => f.refresh()))}>
              {t('Remove')}
            </Button>
          )}
        </div>
        <Switch {...f.flag('geo_auto')} label={t('Update it every month')} />
      </Section>
      <Section title={t('Email')} intro={t('For password recovery and alerts.')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('SMTP server')}>
            <Input placeholder="smtp.example.com" {...f.text('smtp_host')} />
          </Field>
          <Field label={t('Port')} help={t('Usually 587, or 465 with TLS.')}>
            <NumberInput {...f.num('smtp_port')} />
          </Field>
          <Field label={t('User')}>
            <Input autoComplete="off" {...f.text('smtp_user')} />
          </Field>
          <Field label={t('Password')}>
            <Input type="password" autoComplete="new-password" placeholder={f.v.has_smtp_password ? t('Already set') : ''} {...f.text('smtp_password')} />
          </Field>
          <Field label={t('Sender address')}>
            <Input type="email" {...f.text('smtp_from')} />
          </Field>
          <Field label={t('Sender name')}>
            <Input {...f.text('smtp_from_name')} />
          </Field>
        </div>
        <Switch {...f.flag('smtp_secure')} label={t('TLS connection from the start (port 465)')} />
        {f.v.smtp_host && (
          <div className="flex flex-wrap items-end gap-2">
            <Field label={t('Send a test to')} className="flex-1 basis-56">
              <Input type="email" value={to} onChange={(e) => setTo(e.target.value)} />
            </Field>
            <Button icon={<Send className="size-4" />} busy={busy === 'mail'} onClick={() => run('mail', () => api.post('/settings/test-email', { to }), t('Email sent'))}>
              {t('Send')}
            </Button>
          </div>
        )}
      </Section>
      <Section title={t('Advanced')}>
        <Field label={t('Look for new files in the storage every')} help={t('Uploads from OpenRegia and over SFTP show up right away.')} className="max-w-64">
          <NumberInput unit="min" {...f.num('sync_minutes')} />
        </Field>
        <Field label={t('Extra CSS for the management pages')}>
          <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...f.text('custom_css')} />
        </Field>
      </Section>
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- storage

const kinds = { media: t('Music'), recordings: t('Recordings'), podcasts: t('Podcasts'), backup: t('Backup') }
const where = (l: StorageLocation) => (l.adapter === 'local' ? t('On this server') : l.adapter === 's3' ? `S3, ${l.s3_bucket}` : `SFTP, ${l.sftp_host}`)

export function StoragePage() {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['storage'], queryFn: () => api.get<StorageLocation[]>('/storage') })
  const [edit, setEdit] = useState<Partial<StorageLocation> | null>(null)
  const again = () => qc.invalidateQueries({ queryKey: ['storage'] })
  return (
    <Page
      title={t('Storage')}
      intro={t('Where files live: on this server, on S3-compatible storage or on another computer over SFTP.')}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
          {t('New storage')}
        </Button>
      }
    >
      {q.error && <ErrorBox error={q.error} />}
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : (
          <Table head={[t('Name'), { label: t('Contains'), className: 'max-sm:hidden' }, { label: t('Where'), className: 'max-md:hidden' }, t('Space'), '']}>
            {q.data.map((l) => (
              <tr key={l.id} className="row-hover">
                <td>
                  <p className="font-semibold">{l.name}</p>
                  <p className="text-[13px] sm:hidden">{kinds[l.type]}</p>
                  <p className="text-[13px] text-muted">{l.type === 'backup' ? '' : l.stations ? plural(l.stations, '{n} station', '{n} stations') : t('Not used')}</p>
                </td>
                <td className="max-sm:hidden">{kinds[l.type]}</td>
                <td className="max-md:hidden">
                  {where(l)}
                  <span className="block text-[13px] text-muted">{l.path}</span>
                </td>
                <td className="sm:min-w-32">
                  <span className="num text-sm">
                    {bytes(l.used_bytes)}
                    {l.quota_bytes > 0 && t(' of {size}', { size: bytes(l.quota_bytes) })}
                  </span>
                  {l.quota_bytes > 0 && <Meter value={l.used_bytes} max={l.quota_bytes} label={t('Space used in {name}', { name: l.name })} />}
                </td>
                <td className="text-right">
                  <Menu
                    label={t('Actions for {name}', { name: l.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('Edit'), icon: <Pencil />, onClick: () => setEdit(l) },
                      {
                        label: t('Delete'),
                        icon: <Trash2 />,
                        danger: true,
                        disabled: l.stations > 0,
                        onClick: async () => {
                          if (await confirm({ title: t('Delete the storage {name}?', { name: l.name }), body: t('OpenRegia forgets about it, but the files stay where they are.'), action: t('Delete'), danger: true })) await run('d', () => api.del(`/storage/${l.id}`).then(again), t('Storage deleted'))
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
          title: changed ? t("The server's identity has changed") : t('Is this the right server?'),
          body: t('{intro}The server shows this fingerprint: {fingerprint}. Compare it with the one given to you by whoever runs it.', { intro: changed ? t('The fingerprint differs from the one on record: it happens if the server was reinstalled, but also if someone got in between. ') : t('This is the first time OpenRegia connects to it. '), fingerprint: fp }),
          action: t('Trust and save'),
          danger: changed,
        })
      )
        return save(fp)
      throw e
    }
  }
  return (
    <FormDialog open size="lg" title={l.id ? t('Edit {name}', { name: l.name }) : t('New storage')} action={l.id ? t('Test and save') : t('Test and create')} onClose={onClose} onSubmit={() => save().then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('Name')}>
          <Input autoFocus required {...f.text('name')} />
        </Field>
        <Field label={t('Contains')}>
          <Select disabled={!!l.id} {...f.text('type')}>
            {Object.entries(kinds).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('Where')}>
          <Select {...f.text('adapter')}>
            <option value="local">{t('On this server')}</option>
            <option value="s3">{t('S3-compatible storage (AWS, Wasabi, Backblaze, MinIO…)')}</option>
            <option value="sftp">{t('Another computer over SFTP')}</option>
          </Select>
        </Field>
        <Field label={t('Maximum space')} help={t('0 = no limit.')}>
          <NumberInput unit="GB" value={Math.round((f.v.quota_bytes ?? 0) / 1e9)} onValue={(v) => f.set('quota_bytes', (v ?? 0) * 1e9)} />
        </Field>
        <Field label={a === 'local' ? t('Folder') : t('Folder in the storage')} help={a === 'local' ? t("Inside /var/openregia. Empty: it's chosen for you.") : t('Optional.')} className="sm:col-span-2">
          <Input {...f.text('path')} />
        </Field>
        {a === 's3' && (
          <>
            <Field label={t('Bucket')}>
              <Input required {...f.text('s3_bucket')} />
            </Field>
            <Field label={t('Region')}>
              <Input placeholder="eu-south-1" {...f.text('s3_region')} />
            </Field>
            <Field label={t('Service address')} help={t('Empty for AWS.')} className="sm:col-span-2">
              <Input type="url" placeholder="https://" {...f.text('s3_endpoint')} />
            </Field>
            <Field label={t('Access key')}>
              <Input required autoComplete="off" {...f.text('s3_access_key')} />
            </Field>
            <Field label={t('Secret key')} help={l.id ? t('Empty: the previous one is kept.') : undefined}>
              <Input type="password" autoComplete="new-password" required={!l.id} {...f.text('secret_key')} />
            </Field>
            <div className="sm:col-span-2">
              <Switch {...f.flag('s3_path_style')} label={t('Bucket in the path')} help={t('Needed by MinIO and some compatible services.')} />
            </div>
          </>
        )}
        {a === 'sftp' && (
          <>
            <Field label={t('Server')}>
              <Input required {...f.text('sftp_host')} />
            </Field>
            <Field label={t('Port')}>
              <NumberInput {...f.num('sftp_port')} />
            </Field>
            <Field label={t('User')}>
              <Input required autoComplete="off" {...f.text('sftp_user')} />
            </Field>
            <Field label={t('Password or private key')} help={l.id ? t('Empty: the previous one is kept.') : t('You can paste an SSH key.')} className="sm:col-span-2">
              <Textarea rows={2} autoComplete="off" spellCheck={false} {...f.text('password')} />
            </Field>
            {l.sftp_host_key && <p className="text-[13px] break-all text-muted sm:col-span-2">{t('Server fingerprint on record: {fingerprint}', { fingerprint: l.sftp_host_key })}</p>}
          </>
        )}
      </div>
      <p className="text-[13px] text-muted">{t('Before saving, a small test file is written and deleted.')}</p>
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
      title={t('Backups')}
      intro={t('A copy of settings, playlists, schedule, statistics and covers. Of the music too, if you like.')}
      actions={
        <Button variant="primary" icon={<Archive className="size-4" />} onClick={() => setMake(true)}>
          {t('Back up now')}
        </Button>
      }
    >
      {canSet && <BackupSettings stores={stores.data ?? []} />}
      <Panel flush title={t('Available copies')}>
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('No backups yet')} icon={<Archive />} />
        ) : (
          <Table head={[t('When'), { label: t('File'), className: 'max-md:hidden' }, { label: t('Where'), className: 'max-sm:hidden' }, t('Size'), '']}>
            {q.data.map((b) => (
              <tr key={b.storage_id + b.path} className="row-hover">
                <td className="num whitespace-nowrap">
                  {dateTime(b.created_at)}
                  <span className="block text-[13px] whitespace-normal text-muted sm:hidden">{b.storage}</span>
                </td>
                <td className="text-muted max-md:hidden">{b.path}</td>
                <td className="max-sm:hidden">{b.storage}</td>
                <td className="num">{bytes(b.size)}</td>
                <td className="text-right">
                  <Menu
                    label={t('Actions for {path}', { path: b.path })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      me.user.is_admin && { label: t('Download'), icon: <Download />, onClick: () => window.open(`/api/backups/download${qs({ storage: b.storage_id, path: b.path })}`) },
                      {
                        label: t('Delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('Delete this backup?'), body: b.path, action: t('Delete'), danger: true })) await run('d', () => api.del(`/backups${qs({ storage: b.storage_id, path: b.path })}`).then(again), t('Backup deleted'))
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
      <Section title={t('Restore')} intro={t("Restoring replaces everything that's there now, so it's done from the terminal and not with a click.")}>
        <p className="text-sm">{t('Open a terminal in the OpenRegia folder, on the computer where it runs, and run these commands one at a time:')}</p>
        <CopyText text="docker compose stop openregia" />
        <CopyText text={`docker compose run --rm openregia restore /var/openregia/backups/${q.data?.[0]?.path ?? t('FILE-NAME.tar.gz')}`} />
        <CopyText text="docker compose up -d" />
      </Section>
      {make && (
        <FormBackup
          stores={(stores.data ?? []).filter((s) => s.type === 'backup')}
          busy={busy}
          onClose={() => setMake(false)}
          go={async (b) => {
            await api.post('/backups', b)
            toast(t('Backup created'))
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
    <FormDialog open size="sm" title={t('Make a backup')} action={t('Create the backup')} onClose={onClose} onSubmit={() => go({ storage_id: id, media })}>
      <Checkbox checked={media} onChange={setMedia} label={t('Include the music too (much larger)')} />
      {stores.length > 1 && (
        <Field label={t('Save it in')}>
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
      {f.v.backup_last_error && <Notice tone="lamp">{t('The last automatic backup failed: {error}', { error: f.v.backup_last_error })}</Notice>}
      <Section title={t('Automatic backup')} intro={f.v.backup_last ? t('Last backup: {when}.', { when: ago(f.v.backup_last) }) : t('None has been made yet.')}>
        <Switch {...f.flag('backup_enabled')} label={t('Back up every day')} />
        {f.v.backup_enabled && (
          <>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('At what time')}>
                <Input type="time" value={hhmm(f.v.backup_time)} onChange={(e) => e.target.value && f.set('backup_time', fromHhmm(e.target.value))} />
              </Field>
              <Field label={t('How many to keep')} help={t('The oldest ones are deleted automatically.')}>
                <NumberInput {...f.num('backup_keep')} />
              </Field>
              {stores.some((s) => s.type === 'backup') && (
                <Field label={t('Where')} help={t("Better if it's not on this computer.")} className="sm:col-span-2">
                  <Select value={f.v.backup_storage_id} onChange={(e) => f.set('backup_storage_id', Number(e.target.value))}>
                    <option value={0}>{t('Default storage')}</option>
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
            <Switch {...f.flag('backup_media')} label={t('Include the music too')} />
          </>
        )}
      </Section>
      {f.bar}
    </>
  )
}

// ---------------------------------------------------------------- custom fields

export function FieldsPage() {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['custom-fields'], queryFn: () => api.get<CustomField[]>('/custom-fields') })
  const [edit, setEdit] = useState<Partial<CustomField> | null>(null)
  const again = () => qc.invalidateQueries({ queryKey: ['custom-fields'] })
  return (
    <Page
      title={t('Custom fields')}
      intro={t('Extra information to write on every track, for example the mood or who suggested it. It appears in the track details and in the API.')}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
          {t('New field')}
        </Button>
      }
    >
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('No custom fields')} />
        ) : (
          <Table head={[t('Name'), t('Name in the API'), t('Filled in from'), '']}>
            {q.data.map((f) => (
              <tr key={f.id} className="row-hover">
                <td className="font-semibold">{f.name}</td>
                <td className="text-muted">{f.short_name}</td>
                <td>{f.auto_tag || t('By hand')}</td>
                <td className="text-right">
                  <Menu
                    label={t('Actions for {name}', { name: f.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('Edit'), icon: <Pencil />, onClick: () => setEdit(f) },
                      {
                        label: t('Delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('Delete the field {name}?', { name: f.name }), body: t('What you wrote in this field is lost on every track.'), action: t('Delete'), danger: true })) await run('d', () => api.del(`/custom-fields/${f.id}`).then(again), t('Field deleted'))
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
    <FormDialog open size="sm" title={x.id ? t('Edit {name}', { name: x.name }) : t('New field')} onClose={onClose} onSubmit={() => (x.id ? api.put(`/custom-fields/${x.id}`, f.v) : api.post('/custom-fields', f.v)).then(again).then(onClose)}>
      <Field label={t('Name')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label={t('Fill it in from a file tag')} help={t('Optional. The tag name, for example mood, bpm or language.')}>
        <Input {...f.text('auto_tag')} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- status and activity log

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
    <Page title={t('Server status')} intro={rich('OpenRegia {version}, running for {duration}. Free software under the AGPL license: <a>code and news</a>.', { version: s.version, duration: span((Date.now() - +new Date(s.started_at)) / 1000), a: (x) => <a className="font-semibold text-brand-ink hover:underline" href="https://github.com/BranchScope/openregia" target="_blank" rel="noreferrer">{x}</a> })}>
      <div className="grid gap-x-8 gap-y-5 border-y border-line py-5 sm:grid-cols-3">
        {(
          [
            [t('Processor'), s.cpu, 100, t('{percent}% of {cores}', { percent: dec(s.cpu), cores: plural(s.cpus, '{n} core', '{n} cores') })],
            [t('Memory'), s.mem_used, s.mem_total, t('{used} of {total}', { used: bytes(s.mem_used), total: bytes(s.mem_total) })],
            [t('Disk'), s.disk_used, s.disk_total, t('{size} free', { size: bytes(s.disk_free) })],
          ] as const
        ).map(([l, v, m, text]) => (
          <div key={l} className="grid gap-2">
            <p className="flex justify-between text-sm">
              <span className="font-semibold">{l}</span>
              <span className="num text-muted">{text}</span>
            </p>
            <Meter value={v} max={m} label={l} />
          </div>
        ))}
        <p className="text-sm text-muted sm:col-span-3">
          {t('Network: {out}/s out, {in}/s in.', { out: bytes(s.net_out), in: bytes(s.net_in) })}
          {s.analysis_pending > 0 && ' ' + plural(s.analysis_pending, 'Measuring the volume of {n} track.', 'Measuring the volume of {n} tracks.')}
        </p>
      </div>
      <Panel flush title={t('Stations')}>
        <Table head={[t('Station'), t('Status'), { label: t('Listeners'), className: 'text-right' }, t('On air for')]}>
          {s.stations.map((x) => (
            <tr key={x.id} className="row-hover">
              <td>
                <Link className="font-semibold hover:underline" to={`/station/${x.id}`}>
                  {x.name}
                </Link>
                {x.status.last_error && <p className="text-[13px] text-lamp">{x.status.last_error}</p>}
              </td>
              <td>{x.status.running ? <Tag tone="ok">{t('On air')}</Tag> : x.status.wanted ? <Tag tone="amber">{t('Restarting')}</Tag> : <Tag>{t('Off|station state')}</Tag>}</td>
              <td className="num text-right">{int(x.listeners)}</td>
              <td className="num">
                {x.status.running && x.status.started_at ? span((Date.now() - +new Date(x.status.started_at)) / 1000) : '–'}
                {x.status.restarts > 0 && <span className="block text-[13px] text-muted">{plural(x.status.restarts, '{n} restart', '{n} restarts')}</span>}
              </td>
            </tr>
          ))}
        </Table>
      </Panel>
      {log.data && (
        <Panel flush title={t("OpenRegia's log")}>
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
const ops: Record<string, string> = { create: t('created'), update: t('edited'), delete: t('deleted'), action: t('ran') }
const show = (v: any): string => (v === null || v === undefined || v === '' ? t('empty') : v === true ? t('yes') : v === false ? t('no') : typeof v === 'object' ? JSON.stringify(v).slice(0, 160) : String(v).slice(0, 160))
export function AuditPage() {
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: ['audit', text, offset], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Audit[] }>(`/audit${qs({ q: text, offset, limit: 50 })}`) })
  return (
    <Page title={t('Activity log')} intro={t('Who changed what, and when.')}>
      <SearchInput className="max-w-sm" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder={t('Person, object or type')} />
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title={t('No activity')} />
        ) : (
          <ul>
            {q.data.rows.map((a) => {
              const ch = Object.entries(a.changes ?? {})
              const line = (
                <>
                  <span className="num w-44 shrink-0 whitespace-nowrap text-muted">{dateTime(a.created_at)}</span>
                  <span className="min-w-0 flex-1">
                    <strong>{a.user_name || t('System')}</strong> {ops[a.operation] ?? a.operation} {a.class.charAt(1) === a.class.charAt(1).toUpperCase() ? a.class : a.class.charAt(0).toLowerCase() + a.class.slice(1)} <strong className="font-semibold">{a.target}</strong>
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
                            <dd className="break-all">{Array.isArray(v) && v.length === 2 ? t('from {show} to {show2}', { show: show(v[0]), show2: show(v[1]) }) : show(v)}</dd>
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
