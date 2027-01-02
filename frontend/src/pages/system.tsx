import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, ArrowRightLeft, BookOpen, CircleOff, Copy, Download, MapPin, MoreVertical, Pencil, Plus, RefreshCw, Send, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { LANGUAGES, plural, rich, t } from '@/lib/i18n'
import { ApiError, api, qs } from '@/lib/api'
import { ago, bytes, dateTime, day, dec, fromHhmm, hhmm, int, span } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { CustomField, StorageLocation } from '@/lib/types'
import { Button, Checkbox, Choice, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, Input, Loading, Menu, Meter, Notice, NumberInput, Page, Panel, Section, Sections, Select, Switch, Table, Tag, Textarea, confirm, cx, toast, useAction, useForm } from '@/ui'
import { CostsPanel } from '@/ui/cost'
import { CrowdPanel } from './crowd'
import { DatabasePanel } from './database'
import { DrillPanel } from './drill'
import { KeyPanel, useKeys } from './keys'
import { Continuous, GoBack } from './moments'
import { BackupTest } from './trial'
import { Prometheus, ServerHistory, Warnings, WhoWorks, type Warning, type Work } from './server'
import { LogText, SaveBar } from './settings'
import { StorageGuide } from './storage-guide'

interface Cert {
  domain: string
  expires: string | null
  error: string
}
export interface Settings {
  instance_name: string
  base_url: string
  public_home: boolean
  main_station_id: number
  main_home: boolean
  locale: string
  trust_proxy: boolean
  https_domain: string
  spare_domain: string
  force_https: boolean
  analytics_level: 'full' | 'anonymous' | 'none'
  history_days: number
  listener_days: number
  sync_minutes: number
  bin_days: number
  cache_gb: number
  geo_auto: boolean
  custom_css: string
  smtp_host: string
  smtp_port: number
  smtp_secure: boolean
  smtp_user: string
  smtp_password?: string
  has_smtp_password: boolean
  stun_url: string
  turn_url: string
  turn_user: string
  turn_password?: string
  has_turn_password: boolean
  smtp_from: string
  smtp_from_name: string
  backup_enabled: boolean
  backup_time: number
  backup_media: boolean
  backup_keep: number
  backup_storage_id: number
  backup_encrypt: boolean
  backup_continuous: boolean
  backup_continuous_storage: number
  backup_continuous_days: number
  backup_last: string | null
  backup_last_error: string
  backup_test: boolean
  geo: { installed: boolean; type?: string; built_at?: string }
  cert: Cert | null
  spare_cert: Cert | null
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
    const { geo, ports, cert, spare_cert, ...b } = f.v
    await api.put('/settings', b)
    toast(t('settings_saved'))
    await qc.invalidateQueries({ queryKey: ['settings'] })
    void qc.invalidateQueries({ queryKey: ['status'] })
  }
  return { ...f, ready, error: q.error, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => q.data && f.setV(q.data)} /> }
}

/** The certificate is obtained automatically: this shows how it is going, without reloading. */
function Certificate({ domain, spare }: { domain: string; spare?: boolean }) {
  const c = useQuery({
    queryKey: ['cert', !!spare],
    enabled: !!domain,
    queryFn: () => api.get<Settings>('/settings').then((x) => (spare ? { domain: x.spare_domain, cert: x.spare_cert } : { domain: x.https_domain, cert: x.cert })),
    refetchInterval: (x) => (x.state.data?.cert?.expires ? false : 5000),
  }).data
  if (!domain || !c || c.domain !== domain) return null // not saved yet
  if (!c.cert) return <Notice tone="neutral">{t('asking_lets_encrypt_for_the_certificate')}</Notice>
  if (c.cert.error) return <Notice tone="amber">{c.cert.error}. {t('it_will_be_retried_automatically_theres')}</Notice>
  return (
    <Notice tone="ok">
      {rich(spare ? 'certificate_active_players_go_there' : 'certificate_active_the_station', {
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

interface Http3State {
  on: boolean
  domain: boolean
  here: boolean
  open: boolean
  port: string
  button: boolean
  state: '' | 'running' | 'done' | 'failed'
}
/** It is turned on by itself, without saving the page: a container has to start, and the answer comes after a moment. */
function Http3({ domain }: { domain: string }) {
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const h = useQuery({ queryKey: ['http3'], queryFn: () => api.get<Http3State>('/system/http3'), refetchInterval: (x) => (x.state.data?.state === 'running' ? 3000 : x.state.data?.on && !x.state.data.open ? 15_000 : false) }).data
  if (!h) return null
  const turn = (on: boolean) => void run('http3', async () => qc.setQueryData(['http3'], await api.post<Http3State>('/system/http3', { on })))
  return (
    <div className="grid gap-3">
      <Switch checked={h.on} disabled={!!busy || h.state === 'running'} onChange={turn} label={t('who_changes_network_goes_on_listening')} help={t('http3_keeps_the_connection', { port: h.port })} />
      {h.on &&
        (h.state === 'running' ? (
          <Notice tone="neutral">{t('it_is_starting')}</Notice>
        ) : h.open ? (
          <Notice tone="ok">{t('http3_works_browsers_are_told')}</Notice>
        ) : h.here ? (
          <Notice tone="amber">{h.domain ? t('nobody_answers_at_udp_port', { port: h.port, domain }) : t('http3_needs_the_domain_first')}</Notice>
        ) : (
          <Notice>
            <p>{h.state === 'failed' ? t('http3_did_not_start') : t('the_part_for_http3_is_off')}</p>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <CopyText text="./openregia.sh http3 on" />
              {h.button && (
                <Button small busy={!!busy} onClick={() => turn(true)}>
                  {t('turn_it_on_from_here')}
                </Button>
              )}
            </div>
          </Notice>
        ))}
    </div>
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
    <Page title={t('system_settings')} intro={t('they_apply_to_every_station')}>
      <Sections>
        <Section title={t('general')}>
          <Field label={t('name_of_this_installation')}>
            <Input {...f.text('instance_name')} />
          </Field>
          <Field label={t('public_address')} help={me.user.is_admin ? t('the_one_listeners_use_to_reach') : t('only_administrators_can_change_this')}>
            <Input type="url" placeholder="https://radio.example.com" disabled={!me.user.is_admin} {...f.text('base_url')} />
          </Field>
          <Field label={t('language')} help={t('used_for_emails')}>
            <Select {...f.text('locale')}>
              {LANGUAGES.map((l) => (
                <option key={l.code} value={l.code} lang={l.code}>
                  {l.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('main_station')} help={t('the_flagship_of_your_radio')}>
            <Select value={f.v.main_station_id} onChange={(e) => f.set('main_station_id', Number(e.target.value))}>
              <option value={0}>{t('none')}</option>
              {me.stations.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('what_people_see_at_the_main')}>
            <Select
              value={f.v.main_station_id && f.v.main_home ? 'main' : f.v.public_home ? 'list' : 'login'}
              onChange={(e) => {
                f.set('main_home', e.target.value === 'main')
                if (e.target.value !== 'main') f.set('public_home', e.target.value === 'list')
              }}
            >
              {!!f.v.main_station_id && <option value="main">{t('the_main_stations_page')}</option>}
              <option value="list">{t('the_list_of_stations')}</option>
              <option value="login">{t('the_sign_in_page')}</option>
            </Select>
          </Field>
        </Section>
        {me.user.is_admin && <Section title="HTTPS" intro={t('needed_to_use_the_microphone')}>
          <Field label={t('domain')} help={t('buy_the_domain_wherever_you_like')}>
            <Input placeholder="radio.example.com" {...f.text('https_domain')} />
          </Field>
          <Certificate domain={f.v.https_domain} />
          {(f.v.https_domain || f.v.base_url || f.v.spare_domain) && (
            <Field label={t('spare_domain')} help={t('spare_domain_help')}>
              <Input placeholder="radio.example.net" {...f.text('spare_domain')} />
            </Field>
          )}
          <Certificate domain={f.v.spare_domain} spare />
          <Switch {...f.flag('force_https')} label={t('always_send_visitors_to_https')} help={t('it_only_starts_when_the_certificate')} />
          <Http3 domain={f.v.https_domain} />
          <Switch {...f.flag('trust_proxy')} label={t('theres_another_proxy_in_front')} help={t('takes_listeners_addresses_from_what')} />
        </Section>}
        <Section title={t('statistics_and_privacy')}>
          <Choice
            value={f.v.analytics_level}
            onChange={(x) => f.set('analytics_level', x)}
            options={[
              { value: 'full', label: t('full'), help: t('listeners_ip_addresses_are_kept_too') },
              { value: 'anonymous', label: t('anonymous_statistics'), help: t('no_ip_addresses_only_country_program') },
              { value: 'none', label: t('count_only'), help: t('how_many_people_listen_and_thats') },
            ]}
          />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('keep_listens_for')} help={t('n0_forever')}>
              <NumberInput unit={t('days_lowercase')} {...f.num('listener_days')} />
            </Field>
            <Field label={t('keep_played_tracks_for')} help={t('n0_forever_check_how_long')}>
              <NumberInput unit={t('days_lowercase')} {...f.num('history_days')} />
            </Field>
          </div>
        </Section>
        <Section title={t('listeners_countries_and_cities')} intro={t('its_worked_out_on_this_server')}>
          <div className="flex flex-wrap items-center gap-3">
            <MapPin className="size-5 text-muted" />
            <span className="text-sm">{f.v.geo.installed ? t('database_installed_updated_on_date', { date: day(f.v.geo.built_at!) }) : t('no_database_countries_and_cities_stay')}</span>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button busy={busy === 'geo'} icon={<Download className="size-4" />} onClick={() => run('geo', () => api.post('/settings/geo').then(() => f.refresh()), t('database_installed'))}>
              {f.v.geo.installed ? t('update') : t('download_from_db_ip_free')}
            </Button>
            <FilePick accept=".mmdb,.gz" onFiles={(x) => void run('geo', () => api.upload('/settings/geo', x[0]).then(() => f.refresh()), t('database_installed'))}>
              <Upload className="size-4" />
                  {t('upload_an_mmdb_file')}
            </FilePick>
            {f.v.geo.installed && (
              <Button variant="danger" onClick={() => run('geo', () => api.del('/settings/geo').then(() => f.refresh()))}>
                {t('remove')}
              </Button>
            )}
          </div>
          <Switch {...f.flag('geo_auto')} label={t('update_it_every_month')} />
        </Section>
        {me.user.is_admin && <Section title={t('email')} intro={t('for_password_recovery_and_alerts')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('smtp_server')}>
              <Input placeholder="smtp.example.com" {...f.text('smtp_host')} />
            </Field>
            <Field label={t('port')} help={t('usually_587_or_465_with_tls')}>
              <NumberInput {...f.num('smtp_port')} />
            </Field>
            <Field label={t('user')}>
              <Input autoComplete="off" {...f.text('smtp_user')} />
            </Field>
            <Field label={t('password')}>
              <Input type="password" autoComplete="new-password" placeholder={f.v.has_smtp_password ? t('already_set') : ''} {...f.text('smtp_password')} />
            </Field>
            <Field label={t('sender_address')}>
              <Input type="email" {...f.text('smtp_from')} />
            </Field>
            <Field label={t('sender_name')}>
              <Input {...f.text('smtp_from_name')} />
            </Field>
          </div>
          <Switch {...f.flag('smtp_secure')} label={t('tls_connection_from_the_start_port')} />
          {f.v.smtp_host && (
            <div className="flex flex-wrap items-end gap-2">
              <Field label={t('send_a_test_to')} className="flex-1 basis-56">
                <Input type="email" value={to} onChange={(e) => setTo(e.target.value)} />
              </Field>
              <Button icon={<Send className="size-4" />} busy={busy === 'mail'} onClick={() => run('mail', () => api.post('/settings/test-email', { to }), t('email_sent'))}>
                {t('send')}
              </Button>
            </div>
          )}
        </Section>}
        <Section title={t('guests_of_the_live_shows')} intro={t('guests_talk_from_browser_to_browser')}>
          <Field label={t('relay_server_turn')} help={t('a_relay_carries_the_voice_where')}>
            <Input spellCheck={false} placeholder="turn:turn.example.com:3478" {...f.text('turn_url')} />
          </Field>
          {f.v.turn_url && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('user')} help={t('empty_for_a_shared_secret')}>
                <Input autoComplete="off" {...f.text('turn_user')} />
              </Field>
              <Field label={t('password_or_secret')}>
                <Input type="password" autoComplete="new-password" placeholder={f.v.has_turn_password ? t('already_set') : ''} {...f.text('turn_password')} />
              </Field>
            </div>
          )}
          <Field label={t('address_server_stun')} help={t('it_tells_each_browser_its_own_address')}>
            <Input spellCheck={false} placeholder="stun:stun.cloudflare.com:3478" {...f.text('stun_url')} />
          </Field>
        </Section>
        <Section title={t('advanced')}>
          <Field label={t('look_for_new_files')} help={t('uploads_from_openregia_and_over_sftp')} className="max-w-64">
            <NumberInput unit="min" {...f.num('sync_minutes')} />
          </Field>
          <Field label={t('keep_what_is_deleted')} help={t('deleted_files_wait_in_a_bin')} className="max-w-96">
            <NumberInput unit={t('days_lowercase')} min={0} max={30} {...f.num('bin_days')} />
          </Field>
          <Field label={t('space_for_the_music_kept_ready')} help={t('for_every_external_storage_the_tracks')} className="max-w-96">
            <NumberInput unit="GB" {...f.num('cache_gb')} />
          </Field>
          <Field label={t('extra_css_for_the_management_pages')}>
            <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-note" {...f.text('custom_css')} />
          </Field>
        </Section>
      </Sections>
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- storage

const kinds = { media: t('music'), recordings: t('recordings'), podcasts: t('podcasts'), backup: t('backup') }
const where = (l: StorageLocation) => (l.adapter === 'local' ? t('on_this_server') : l.adapter === 's3' ? `S3, ${l.s3_bucket}` : `SFTP, ${l.sftp_host}`)

export function StoragePage() {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['storage'], queryFn: () => api.get<StorageLocation[]>('/storage'), refetchInterval: (x) => (x.state.data?.some((l) => l.transfer && !l.transfer.error) ? 2000 : false) })
  const [edit, setEdit] = useState<Partial<StorageLocation> | null>(null)
  const [copy, setCopy] = useState<{ l: StorageLocation; kind: 'move' | 'mirror' } | null>(null)
  const [guide, setGuide] = useState(false)
  const name = (id: number) => q.data?.find((x) => x.id === id)?.name ?? ''
  const mirrorOf = (id: number) => q.data?.find((x) => x.mirror_id === id)
  const remove = async (l: StorageLocation) => {
    if (await confirm({ title: t('delete_the_storage_name', { name: l.name }), body: t('openregia_forgets_about'), action: t('delete'), danger: true })) await run('d', () => api.del(`/storage/${l.id}`).then(again), t('storage_deleted'))
  }
  const empty = async (l: StorageLocation) => {
    if (await confirm({ title: t('empty_the_bin_of_name', { name: l.name }), body: t('size_will_be_gone_for_good', { size: bytes(l.bin_bytes) }), action: t('empty_the_bin'), danger: true })) await run('b', () => api.post(`/storage/${l.id}/bin/empty`).then(again), t('the_bin_is_empty'))
  }
  const erase = async (l: StorageLocation) => {
    if (await confirm({ title: t('delete_name_and_its_files', { name: l.name }), body: t('size_are_freed_on_this_server', { size: bytes(l.used_bytes) }), action: t('delete_the_files_too'), danger: true })) await run('d', () => api.del(`/storage/${l.id}?files=true`).then(again), t('storage_and_files_deleted'))
  }
  const again = () => qc.invalidateQueries({ queryKey: ['storage'] })
  return (
    <Page
      title={t('storage')}
      intro={t('where_files_live_on_this_server')}
      actions={
        <>
          <Button icon={<BookOpen className="size-4" />} onClick={() => setGuide(true)}>
            {t('guide_hetzner_storage_box')}
          </Button>
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
            {t('new_storage')}
          </Button>
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} />}
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : (
          <Table head={[t('name'), { label: t('contains'), className: 'max-sm:hidden' }, { label: t('where'), className: 'max-md:hidden' }, t('space'), '']}>
            {q.data.map((l) => (
              <tr key={l.id} className="row-hover">
                <td>
                  <p className="font-semibold">{l.name}</p>
                  <p className="text-note sm:hidden">{kinds[l.type]}</p>
                  <p className="text-note text-muted">{l.type === 'backup' ? '' : l.stations ? plural(l.stations, 'n_stations') : mirrorOf(l.id) ? t('second_copy_of_name', { name: mirrorOf(l.id)!.name }) : t('not_used')}</p>
                  <StorageState l={l} name={name} again={again} />
                </td>
                <td className="max-sm:hidden">{kinds[l.type]}</td>
                <td className="max-md:hidden">
                  {where(l)}
                  <span className="block text-note text-muted">{l.path}</span>
                </td>
                <td className="sm:min-w-32">
                  <span className="num text-sm">
                    {bytes(l.used_bytes)}
                    {l.quota_bytes > 0 && t('of_size', { size: bytes(l.quota_bytes) })}
                  </span>
                  {l.bin_bytes > 0 && <span className="block text-note text-muted">{t('size_in_the_bin', { size: bytes(l.bin_bytes) })}</span>}
                  {l.quota_bytes > 0 && <Meter value={l.used_bytes} max={l.quota_bytes} label={t('space_used_in_name', { name: l.name })} />}
                </td>
                <td className="text-right">
                  <Menu
                    label={t('actions_for_name', { name: l.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(l) },
                      l.type !== 'backup' && l.stations > 0 && { label: t('move_to_another_storage'), icon: <ArrowRightLeft />, disabled: !!l.move_to, onClick: () => setCopy({ l, kind: 'move' }) },
                      l.type !== 'backup' && l.stations > 0 && !l.mirror_id && { label: t('keep_a_second_copy'), icon: <Copy />, disabled: !!l.move_to, onClick: () => setCopy({ l, kind: 'mirror' }) },
                      l.mirror_id > 0 && { label: t('update_the_second_copy_now'), icon: <RefreshCw />, disabled: !!l.transfer && !l.transfer.error, onClick: () => void run('c', () => api.post(`/storage/${l.id}/mirror`, { to: l.mirror_id }).then(again), t('copy_started')) },
                      l.mirror_id > 0 && { label: t('stop_keeping_a_second_copy'), icon: <CircleOff />, onClick: () => void run('c', () => api.post(`/storage/${l.id}/mirror`, { to: 0 }).then(again), t('the_files_already_copied_stay_where')) },
                      l.bin_bytes > 0 && { label: t('empty_the_bin'), icon: <Trash2 />, onClick: () => void empty(l) },
                      { label: t('delete'), icon: <Trash2 />, danger: true, disabled: l.stations > 0 || !!mirrorOf(l.id), onClick: () => void remove(l) },
                      l.adapter === 'local' && !l.stations && !mirrorOf(l.id) && { label: t('delete_the_files_too'), icon: <Trash2 />, danger: true, onClick: () => void erase(l) },
                    ]}
                  />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {edit && <StorageForm l={edit} onClose={() => setEdit(null)} again={again} />}
      {guide && (
        <StorageGuide
          onClose={() => setGuide(false)}
          fill={(l) => {
            setGuide(false)
            setEdit(l)
          }}
        />
      )}
      {copy && (
        <CopyForm
          {...copy}
          choices={(q.data ?? []).filter((x) => x.type === copy.l.type && x.id !== copy.l.id && !x.stations && !x.mirror_id && !x.move_to && (!mirrorOf(x.id) || (copy.kind === 'move' && copy.l.mirror_id === x.id)))}
          onClose={() => setCopy(null)}
          create={() => {
            setEdit({ type: copy.l.type, adapter: 'sftp' })
            setCopy(null)
          }}
          again={again}
        />
      )}
    </Page>
  )
}

/** Progress of a move and state of the second copy, under the name of the storage. */
function StorageState({ l, name, again }: { l: StorageLocation; name: (id: number) => string; again: () => void }) {
  const { run, busy } = useAction()
  const p = l.transfer
  if (p?.error) return <p className="mt-1 max-w-[44ch] text-note text-lamp">{t('the_move_stopped_error', { error: p.error })}</p>
  if (l.move_to)
    return (
      <div className="mt-2 grid max-w-80 gap-1.5">
        <p className="text-note">
          {t('moving_to_name', { name: name(l.move_to) })}
          {!!p?.total && <span className="num block text-muted">{t('done_of_total_files_size', { done: int(p.files), total: int(p.total), size: bytes(p.bytes) })}</span>}
        </p>
        <Meter progress value={p?.bytes ?? 0} max={p?.size ?? 0} label={t('moving_to_name', { name: name(l.move_to) })} />
        <Button small className="justify-self-start" busy={busy === 's'} onClick={() => void run('s', () => api.del(`/storage/${l.id}/move`).then(again), t('move_stopped_what_was_copied_stays'))}>
          {t('stop')}
        </Button>
      </div>
    )
  if (!l.mirror_id) return null
  return (
    <p className={cx('mt-1 max-w-[44ch] text-note', l.mirror_error && !p ? 'text-lamp' : 'text-muted')}>
      {p ? t('copying_to_name_done_of_total', { name: name(l.mirror_id), done: int(p.files), total: int(p.total) }) : l.mirror_error ? t('the_second_copy_on_name_failed', { name: name(l.mirror_id), error: l.mirror_error }) : l.mirror_at ? t('second_copy_on_name_updated_when', { name: name(l.mirror_id), when: ago(l.mirror_at) }) : t('second_copy_on_name', { name: name(l.mirror_id) })}
    </p>
  )
}

function CopyForm({ l, kind, choices, onClose, create, again }: { l: StorageLocation; kind: 'move' | 'mirror'; choices: StorageLocation[]; onClose: () => void; create: () => void; again: () => void }) {
  const [to, setTo] = useState(choices.find((x) => x.adapter !== 'local')?.id ?? choices[0]?.id ?? 0)
  const move = kind === 'move'
  const title = move ? t('move_name', { name: l.name }) : t('second_copy_of_name', { name: l.name })
  const text = move
    ? t('everything_is_copied_while_the_station')
    : t('openregia_copies_every_file')
  if (!choices.length)
    return (
      <Dialog open size="sm" title={title} onClose={onClose}>
        <div className="grid gap-4">
          <p className="text-sm">{text}</p>
          <p className="text-sm">{t('first_add_the_storage_to_copy')}</p>
          <Button variant="primary" className="justify-self-start" onClick={create}>
            {t('new_storage')}
          </Button>
        </div>
      </Dialog>
    )
  return (
    <FormDialog open size="sm" title={title} action={move ? t('start_the_move') : t('start_the_copy')} onClose={onClose} onSubmit={() => api.post(`/storage/${l.id}/${kind}`, { to }).then(again).then(onClose)}>
      <p className="text-sm">{text}</p>
      <Field label={t('copy_to')}>
        <Select value={to} onChange={(e) => setTo(Number(e.target.value))}>
          {choices.map((x) => (
            <option key={x.id} value={x.id}>
              {`${x.name} (${where(x)})`}
            </option>
          ))}
        </Select>
      </Field>
    </FormDialog>
  )
}

function StorageForm({ l, onClose, again }: { l: Partial<StorageLocation>; onClose: () => void; again: () => void }) {
  const f = useForm<Partial<StorageLocation> & { secret_key?: string; password?: string }>({ type: 'media', name: '', adapter: 'local', path: '', quota_bytes: 0, s3_endpoint: '', s3_region: '', s3_bucket: '', s3_access_key: '', s3_path_style: false, sftp_host: '', sftp_port: 22, sftp_user: '', ...l })
  const a = f.v.adapter
  const [guide, setGuide] = useState(false)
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
          title: changed ? t('the_servers_identity_has_changed') : t('is_this_the_right_server'),
          body: t('intro_the_server_shows_this_fingerprint', { intro: changed ? t('the_fingerprint_differs_from_the_one') : t('this_is_the_first_time_openregia'), fingerprint: fp }),
          action: t('trust_and_save'),
          danger: changed,
        })
      )
        return save(fp)
      throw e
    }
  }
  return (
    <FormDialog open size="lg" title={l.id ? t('edit_name', { name: l.name }) : t('new_storage')} action={l.id ? t('test_and_save') : t('test_and_create')} onClose={onClose} onSubmit={() => save().then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('name')}>
          <Input autoFocus required {...f.text('name')} />
        </Field>
        <Field label={t('contains')}>
          <Select disabled={!!l.id} {...f.text('type')}>
            {Object.entries(kinds).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('where')}>
          <Select {...f.text('adapter')}>
            <option value="local">{t('on_this_server')}</option>
            <option value="s3">{t('s3_compatible_storage_aws_wasabi_backblaze')}</option>
            <option value="sftp">{t('another_computer_over_sftp')}</option>
          </Select>
        </Field>
        <Field label={t('maximum_space')} help={t('n0_no_limit')}>
          <NumberInput unit="GB" value={Math.round((f.v.quota_bytes ?? 0) / 1e9)} onValue={(v) => f.set('quota_bytes', (v ?? 0) * 1e9)} />
        </Field>
        <Field label={a === 'local' ? t('folder') : t('folder_in_the_storage')} help={a === 'local' ? t('inside_var_openregia_empty_its_chosen') : t('optional')} className="sm:col-span-2">
          <Input {...f.text('path')} />
        </Field>
        {a === 's3' && (
          <>
            <Field label={t('bucket')}>
              <Input required {...f.text('s3_bucket')} />
            </Field>
            <Field label={t('region')}>
              <Input placeholder="eu-south-1" {...f.text('s3_region')} />
            </Field>
            <Field label={t('service_address')} help={t('empty_for_aws')} className="sm:col-span-2">
              <Input type="url" placeholder="https://" {...f.text('s3_endpoint')} />
            </Field>
            <Field label={t('access_key')}>
              <Input required autoComplete="off" {...f.text('s3_access_key')} />
            </Field>
            <Field label={t('secret_key')} help={l.id ? t('empty_the_previous_one_is_kept') : undefined}>
              <Input type="password" autoComplete="new-password" required={!l.id} {...f.text('secret_key')} />
            </Field>
            <div className="sm:col-span-2">
              <Switch {...f.flag('s3_path_style')} label={t('bucket_in_the_path')} help={t('needed_by_minio_and_some_compatible')} />
            </div>
          </>
        )}
        {a === 'sftp' && (
          <>
            {!l.id && (
              <Button small className="justify-self-start sm:col-span-2" icon={<BookOpen className="size-4" />} onClick={() => setGuide(true)}>
                {t('guide_hetzner_storage_box')}
              </Button>
            )}
            <Field label={t('server')}>
              <Input required placeholder="u123456.your-storagebox.de" {...f.text('sftp_host')} />
            </Field>
            <Field label={t('port')}>
              <NumberInput {...f.num('sftp_port')} />
            </Field>
            <Field label={t('user')}>
              <Input required autoComplete="off" {...f.text('sftp_user')} />
            </Field>
            <Field label={t('password_or_private_key')} help={l.id ? t('empty_the_previous_one_is_kept') : t('you_can_paste_an_ssh_key')} className="sm:col-span-2">
              <Textarea rows={2} autoComplete="off" spellCheck={false} {...f.text('password')} />
            </Field>
            {l.sftp_host_key && <p className="text-note break-all text-muted sm:col-span-2">{t('server_fingerprint_on_record_fingerprint', { fingerprint: l.sftp_host_key })}</p>}
          </>
        )}
      </div>
      <p className="text-note text-muted">{t('before_saving_a_small_test_file')}</p>
      {guide && (
        <StorageGuide
          onClose={() => setGuide(false)}
          fill={(v) => {
            setGuide(false)
            f.setV((o) => ({ ...o, ...v, name: o.name || v.name, type: o.type, path: o.path || (o.type === 'media' ? v.path : `openregia/${o.type}`) }))
          }}
        />
      )}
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
  encrypted: boolean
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
      title={t('backups')}
      intro={t('a_copy_of_settings_playlists_schedule')}
      actions={
        <Button variant="primary" icon={<Archive className="size-4" />} onClick={() => setMake(true)}>
          {t('back_up_now')}
        </Button>
      }
    >
      {canSet ? <BackupSettings stores={stores.data ?? []} /> : <BackupTest />}
      {me.user.is_admin && <KeyPanel />}
      <Panel flush title={t('available_copies')}>
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('no_backups_yet')} icon={<Archive />} />
        ) : (
          <Table head={[t('when'), { label: t('file'), className: 'max-md:hidden' }, { label: t('where'), className: 'max-sm:hidden' }, t('size'), '']}>
            {q.data.map((b) => (
              <tr key={b.storage_id + b.path} className="row-hover">
                <td className="num whitespace-nowrap">
                  {dateTime(b.created_at)}
                  <span className="block text-note whitespace-normal text-muted sm:hidden">{b.storage}</span>
                </td>
                <td className="text-muted max-md:hidden">
                  {b.path} {b.encrypted && <Tag tone="ok">{t('encrypted')}</Tag>}
                </td>
                <td className="max-sm:hidden">{b.storage}</td>
                <td className="num">{bytes(b.size)}</td>
                <td className="text-right">
                  <Menu
                    label={t('actions_for_path', { path: b.path })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      me.user.is_admin && { label: t('download'), icon: <Download />, onClick: () => window.open(`/api/backups/download${qs({ storage: b.storage_id, path: b.path })}`) },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_this_backup'), body: b.path, action: t('delete'), danger: true })) await run('d', () => api.del(`/backups${qs({ storage: b.storage_id, path: b.path })}`).then(again), t('backup_deleted'))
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
      {me.user.is_admin && stores.data && <GoBack stores={stores.data} />}
      <Section title={t('restore')} intro={t('restoring_replaces_everything_thats_there_now')}>
        <p className="text-sm">{t('open_a_terminal_in_the_openregia')}</p>
        <CopyText text="docker compose stop openregia" />
        <CopyText text={`docker compose run --rm openregia restore /var/openregia/backups/${q.data?.[0]?.path ?? t('file_name_tar_gz')}`} />
        <CopyText text="docker compose up -d" />
        <p className="text-sm text-muted">{t('restore_may_ask_for_the_code')}</p>
      </Section>
      {make && (
        <FormBackup
          stores={(stores.data ?? []).filter((s) => s.type === 'backup')}
          busy={busy}
          onClose={() => setMake(false)}
          go={async (b) => {
            await api.post('/backups', b)
            toast(t('backup_created'))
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
    <FormDialog open size="sm" title={t('make_a_backup')} action={t('create_the_backup')} onClose={onClose} onSubmit={() => go({ storage_id: id, media })}>
      <Checkbox checked={media} onChange={setMedia} label={t('include_the_music_too_much_larger')} />
      {stores.length > 1 && (
        <Field label={t('save_it_in')}>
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
  const keys = useKeys(useMe().data!.user.is_admin).data
  const recoverable = !keys || !!(keys.code_at || keys.password_at)
  if (!f.ready) return <Loading rows={3} />
  return (
    <>
      {f.v.backup_last_error && <Notice tone="lamp">{t('the_last_automatic_backup_failed_error', { error: f.v.backup_last_error })}</Notice>}
      <Section title={t('automatic_backup')} intro={f.v.backup_last ? t('last_backup_when', { when: ago(f.v.backup_last) }) : t('none_has_been_made_yet')}>
        <Switch {...f.flag('backup_enabled')} label={t('back_up_every_day')} />
        {f.v.backup_enabled && (
          <>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('at_what_time')}>
                <Input type="time" value={hhmm(f.v.backup_time)} onChange={(e) => e.target.value && f.set('backup_time', fromHhmm(e.target.value))} />
              </Field>
              <Field label={t('how_many_to_keep')} help={t('the_oldest_ones_are_deleted_automatically')}>
                <NumberInput {...f.num('backup_keep')} />
              </Field>
              {stores.some((s) => s.type === 'backup') && (
                <Field label={t('where')} help={t('better_if_its_not')} className="sm:col-span-2">
                  <Select value={f.v.backup_storage_id} onChange={(e) => f.set('backup_storage_id', Number(e.target.value))}>
                    <option value={0}>{t('default_storage')}</option>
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
            <Switch {...f.flag('backup_media')} label={t('include_the_music_too')} />
          </>
        )}
        <Switch {...f.flag('backup_encrypt')} disabled={!recoverable && !f.v.backup_encrypt} label={t('encrypt_the_whole_backup')} help={recoverable ? t('without_the_key_the_code_or_the_password') : t('first_make_a_recovery_code_below')} />
      </Section>
      <Continuous f={f} stores={stores} />
      <BackupTest weekly={f.flag('backup_test')} />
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
      title={t('custom_fields')}
      intro={t('extra_information_to_write_on_every')}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
          {t('new_field')}
        </Button>
      }
    >
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('no_custom_fields')} />
        ) : (
          <Table head={[t('name'), t('name_in_the_api'), t('filled_in_from'), '']}>
            {q.data.map((f) => (
              <tr key={f.id} className="row-hover">
                <td className="font-semibold">{f.name}</td>
                <td className="text-muted">{f.short_name}</td>
                <td>{f.auto_tag || t('by_hand')}</td>
                <td className="text-right">
                  <Menu
                    label={t('actions_for_name', { name: f.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(f) },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_the_field_name', { name: f.name }), body: t('what_you_wrote_in_this_field'), action: t('delete'), danger: true })) await run('d', () => api.del(`/custom-fields/${f.id}`).then(again), t('field_deleted'))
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
    <FormDialog open size="sm" title={x.id ? t('edit_name', { name: x.name }) : t('new_field')} onClose={onClose} onSubmit={() => (x.id ? api.put(`/custom-fields/${x.id}`, f.v) : api.post('/custom-fields', f.v)).then(again).then(onClose)}>
      <Field label={t('name')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <Field label={t('fill_it_in_from_a_file')} help={t('optional_the_tag_name_for_example')}>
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
  work: Work
  warnings: Warning[] | null
  started_at: string
  stations: { id: number; uuid: string; name: string; listeners: number; status: { running: boolean; wanted: boolean; started_at: string | null; restarts: number; last_error: string } }[]
}
export function StatusPage() {
  const me = useMe().data!
  const q = useQuery({ queryKey: ['system'], queryFn: () => api.get<Sys>('/system'), refetchInterval: 5000 })
  const log = useQuery({ queryKey: ['system-log'], enabled: me.global.includes('logs'), queryFn: () => api.get<{ text: string }>('/system/logs'), refetchInterval: 15_000 })
  const s = q.data
  if (q.error) return <ErrorBox error={q.error} />
  if (!s) return <Loading rows={8} />
  return (
    <Page title={t('server_status')} intro={rich('openregia_version_running_for_duration_free', { version: s.version, duration: span((Date.now() - +new Date(s.started_at)) / 1000), a: (x) => <a className="font-semibold text-brand-ink hover:underline" href="https://github.com/BranchScope/openregia" target="_blank" rel="noreferrer">{x}</a> })}>
      {s.warnings?.length ? <Warnings list={s.warnings} /> : <Notice tone="ok">{t('the_server_is_fine')}</Notice>}
      <div className="grid gap-x-8 gap-y-5 border-y border-line py-5 sm:grid-cols-3">
        {(
          [
            [t('processor'), s.cpu, 100, t('percent_percent_of_cores', { percent: dec(s.cpu), cores: plural(s.cpus, 'n_cores') })],
            [t('memory'), s.mem_used, s.mem_total, t('used_of_total', { used: bytes(s.mem_used), total: bytes(s.mem_total) })],
            [t('disk'), s.disk_used, s.disk_total, t('size_free', { size: bytes(s.disk_free) })],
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
          {t('network_out_s_out_in_s', { out: bytes(s.net_out), in: bytes(s.net_in) })}
          {s.analysis_pending > 0 && ' ' + plural(s.analysis_pending, 'measuring_the_volume_of_n_tracks')}
        </p>
      </div>
      <Panel flush title={t('stations')}>
        <Table head={[t('station'), t('status'), { label: t('listeners'), className: 'text-right' }, t('on_air_for')]}>
          {s.stations.map((x) => (
            <tr key={x.id} className="row-hover">
              <td>
                <Link className="font-semibold hover:underline" to={`/station/${x.uuid}`}>
                  {x.name}
                </Link>
                {x.status.last_error && <p className="text-note text-lamp">{x.status.last_error}</p>}
              </td>
              <td>{x.status.running ? <Tag tone="ok">{t('on_air')}</Tag> : x.status.wanted ? <Tag tone="amber">{t('restarting')}</Tag> : <Tag>{t('off_station_state')}</Tag>}</td>
              <td className="num text-right">{int(x.listeners)}</td>
              <td className="num">
                {x.status.running && x.status.started_at ? span((Date.now() - +new Date(x.status.started_at)) / 1000) : '–'}
                {x.status.restarts > 0 && <span className="block text-note text-muted">{plural(x.status.restarts, 'n_restarts')}</span>}
              </td>
            </tr>
          ))}
        </Table>
      </Panel>
      <WhoWorks work={s.work} cpus={s.cpus} />
      <ServerHistory />
      {me.global.includes('settings') && <DatabasePanel />}
      <CostsPanel />
      <CrowdPanel stations={s.stations.filter((x) => x.status.running)} change={me.global.includes('settings')} />
      <DrillPanel stations={s.stations} change={me.global.includes('settings')} />
      <Prometheus />
      {log.data && (
        <Panel flush title={t('openregias_log')}>
          <LogText text={log.data.text} follow />
        </Panel>
      )}
    </Page>
  )
}

