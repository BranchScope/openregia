import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Fingerprint, KeyRound, Plus, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { LANGUAGES, plural, rich, setLanguage, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, day } from '@/lib/format'
import { passkeyCreate, passkeyError, passkeySupported } from '@/lib/passkey'
import { useMe } from '@/lib/station'
import { SIZES, applySize, usualSize, useSize } from '@/lib/size'
import { applyTheme } from '@/lib/theme'
import type { Theme } from '@/lib/theme'
import { Button, Checkbox, CopyText, Dialog, Empty, Field, FormDialog, IconButton, Input, Loading, Notice, Page, Panel, SearchInput, Section, Sections, Segmented, Select, Switch, Table, Tag, btn, confirm, toast, useAction } from '@/ui'
import { Linked } from './sign-ins'

export function AccountPage() {
  const me = useMe().data!.user
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [name, setName] = useState(me.name)
  const [email, setEmail] = useState(me.email)
  const [pw, setPw] = useState('')
  const size = useSize()
  const save = (b: object, ok?: string) => run('save', () => api.put('/me', b).then(() => qc.invalidateQueries({ queryKey: ['me'] })), ok)
  return (
    <Page title={t('my_profile')}>
      <Sections>
        <Section title={t('about_you')}>
          <form
            className="grid gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              void save({ name, email, current_password: pw }, t('profile_updated')).then((ok) => ok && setPw(''))
            }}
          >
            <Field label={t('name')}>
              <Input value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label={t('email')} help={t('you_use_it_to_sign_in')}>
              <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            {email !== me.email && (
              <Field label={t('current_password')} help={t('to_change_your_email_we_check')}>
                <Input type="password" autoComplete="current-password" required value={pw} onChange={(e) => setPw(e.target.value)} />
              </Field>
            )}
            <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'save'} disabled={name === me.name && email === me.email}>
              {t('save')}
            </Button>
          </form>
        </Section>
        <Section title={t('language_and_appearance')}>
          <Field label={t('language')}>
            <Select value={me.locale} onChange={(e) => void save({ locale: e.target.value }).then((ok) => ok && setLanguage(e.target.value))}>
              <option value="">{t('same_as_the_browser')}</option>
              {LANGUAGES.map((l) => (
                <option key={l.code} value={l.code} lang={l.code}>
                  {l.name}
                </option>
              ))}
            </Select>
          </Field>
          <div className="grid justify-items-start gap-1.5">
            <span className="text-sm font-semibold">{t('theme')}</span>
            <Segmented
              label={t('theme')}
              value={me.theme}
              onChange={(theme) => {
                applyTheme(theme as Theme)
                void save({ theme: theme })
              }}
              options={[
                { value: 'system', label: t('same_as_the_device') },
                { value: 'light', label: t('light_theme') },
                { value: 'dark', label: t('dark') },
              ]}
            />
          </div>
          <Field label={t('size_of_the_control_panel')} help={t('only_on_this_device')} className="max-w-md">
            <Select value={size} onChange={(e) => applySize(Number(e.target.value))}>
              <option value={0}>{t('right_for_this_screen_n', { n: usualSize() })}</option>
              {SIZES.map((n) => (
                <option key={n} value={n}>
                  {n}%
                </option>
              ))}
            </Select>
          </Field>
        </Section>
        <RemoteControl />
      </Sections>
    </Page>
  )
}

interface RemoteInfo {
  bot: string
  can_choose: boolean
  chats: { id: number; name: string; created_at: string }[]
}

/** The private chat with the Telegram bot, where the station is driven with buttons. */
function RemoteControl() {
  const { run, busy } = useAction()
  const [token, setToken] = useState('')
  const q = useQuery({ queryKey: ['telegram'], queryFn: () => api.get<RemoteInfo>('/me/telegram'), refetchOnWindowFocus: true })
  if (!q.data || (!q.data.bot && !q.data.can_choose)) return null
  const { bot, chats, can_choose } = q.data
  const choose = (value: string) => run('bot', () => api.put('/system/telegram', { token: value }).then(() => q.refetch())).then((ok) => ok && setToken(''))
  const connect = () => {
    const win = window.open('', '_blank') // opened now, or the browser would block it
    void run('connect', () =>
      api.post<{ url: string }>('/me/telegram').then((r) => {
        if (win) win.location.href = r.url
        else location.href = r.url
      }),
    ).then((ok) => !ok && win?.close())
  }
  return (
    <Section title={t('remote_control_on_telegram')} intro={t('skip_a_track_from_your_phone')}>
      {bot ? (
        <>
          {chats.map((c) => (
            <div key={c.id} className="flex items-center justify-between gap-3">
              <span>
                <b>{c.name || 'Telegram'}</b> <span className="text-muted">{day(c.created_at)}</span>
              </span>
              <IconButton label={t('remove')} onClick={() => void run('del', () => api.del('/me/telegram/' + c.id).then(() => q.refetch()))}>
                <Trash2 />
              </IconButton>
            </div>
          ))}
          <div className="grid justify-items-start gap-2">
            <Button variant={chats.length ? 'soft' : 'primary'} busy={busy === 'connect'} icon={<Send className="size-4" />} onClick={connect}>
              {t('connect_my_telegram')}
            </Button>
            <p className="text-sm text-muted">{t('telegram_opens_press_start')}</p>
          </div>
          {can_choose && (
            <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
              <a className="font-semibold underline" href={'https://t.me/' + bot} target="_blank" rel="noreferrer">
                @{bot}
              </a>
              <Button small busy={busy === 'bot'} onClick={() => void choose('')}>
                {t('turn_off')}
              </Button>
            </div>
          )}
        </>
      ) : (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void choose(token)
          }}
        >
          <Field label={t('bot_token')} help={rich('one_bot_for_the_whole_server', { a: (x) => <a className="font-semibold underline" href="https://t.me/BotFather" target="_blank" rel="noreferrer">{x}</a> })}>
            <Input type="password" autoComplete="off" required value={token} onChange={(e) => setToken(e.target.value)} />
          </Field>
          <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'bot'}>
            {t('turn_on')}
          </Button>
        </form>
      )}
    </Section>
  )
}

interface PasskeyRow {
  id: number
  name: string
  created_at: string
  last_used: string | null
}
interface SessionRow {
  id: string
  ip: string
  user_agent: string
  created_at: string
  last_seen: string
  current: boolean
}
const browser = (ua: string) => {
  const b = /Edg\//.test(ua) ? 'Edge' : /OPR\//.test(ua) ? 'Opera' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ua.split('/')[0] || t('unknown_program')
  const o = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : ''
  return o ? t('browser_on_system', { browser: b, system: o }) : b
}

export function SecurityPage() {
  const me = useMe().data!.user
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [cur, setCur] = useState('')
  const [pw, setPw] = useState('')
  const [modal, setModal] = useState<null | '2fa' | 'off' | 'passkey'>(null)
  const keys = useQuery({ queryKey: ['passkeys'], queryFn: () => api.get<PasskeyRow[] | null>('/me/passkeys') })
  const sess = useQuery({ queryKey: ['sessions'], queryFn: () => api.get<SessionRow[] | null>('/me/sessions') })
  return (
    <Page title={t('sign_in_and_security')}>
      <Sections>
        <Section title={t('password')} intro={t('when_you_change_it_your_other')}>
          <form
            className="grid gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              void run('pw', () => api.post('/me/password', { current: cur, password: pw }), t('password_changed')).then((ok) => {
                if (!ok) return
                setCur('')
                setPw('')
                void sess.refetch()
              })
            }}
          >
            {me.has_password !== false && (
              <Field label={t('current_password')}>
                <Input type="password" autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} />
              </Field>
            )}
            <Field label={t('new_password')} help={t('at_least_8_characters_sentence')}>
              <Input type="password" autoComplete="new-password" minLength={8} required value={pw} onChange={(e) => setPw(e.target.value)} />
            </Field>
            <Button type="submit" className="justify-self-start" busy={busy === 'pw'}>
              {t('change_password')}
            </Button>
          </form>
        </Section>
        <Linked />
        <Section title={t('two_step_verification')} intro={t('besides_the_password_you_need')}>
          <div className="flex flex-wrap items-center gap-3">
            {me.two_factor ? <Tag tone="ok">{t('on')}</Tag> : <Tag>{t('off')}</Tag>}
            {me.two_factor ? (
              <Button variant="danger" onClick={() => setModal('off')}>
                {t('turn_off')}
              </Button>
            ) : (
              <Button onClick={() => setModal('2fa')}>{t('turn_on')}</Button>
            )}
          </div>
        </Section>
        <Section title={t('passkeys')} intro={t('sign_in_with_your_fingerprint_face')}>
          {!!keys.data?.length && (
            <ul className="grid gap-2">
              {keys.data.map((k) => (
                <li key={k.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                  <Fingerprint className="size-5 text-muted" />
                  <span className="min-w-0 flex-1">
                    <span className="font-semibold">{k.name}</span>
                    <span className="block text-note text-muted">{k.last_used ? t('used_when', { when: ago(k.last_used) }) : t('created_on_date', { date: day(k.created_at) })}</span>
                  </span>
                  <IconButton
                    label={t('delete_name', { name: k.name })}
                    onClick={async () => {
                      if (await confirm({ title: t('delete_the_passkey_name', { name: k.name }), action: t('delete'), danger: true })) await run('k', () => api.del(`/me/passkeys/${k.id}`).then(() => keys.refetch()))
                    }}
                  >
                    <Trash2 className="size-4" />
                  </IconButton>
                </li>
              ))}
            </ul>
          )}
          {passkeySupported() ? (
            <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setModal('passkey')}>
              {t('add_a_passkey')}
            </Button>
          ) : (
            <p className="text-sm text-muted">{t('passkeys_only_work_when_openregia')}</p>
          )}
        </Section>
        <Section title={t('signed_in_devices')}>
          {!sess.data ? (
            <Loading rows={2} />
          ) : (
            <ul className="grid gap-2">
              {sess.data.map((s) => (
                <li key={s.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                  <span className="min-w-0 flex-1">
                    <span className="font-semibold">{browser(s.user_agent)}</span>
                    <span className="block text-note text-muted">
                      {s.ip}
                      {!s.current && ', ' + t('used_when_lowercase', { when: ago(s.last_seen) })}
                    </span>
                  </span>
                  {s.current ? (
                    <Tag tone="brand">{t('this_device')}</Tag>
                  ) : (
                    <Button small onClick={() => run('s', () => api.del(`/me/sessions/${s.id}`).then(() => sess.refetch()), t('device_signed_out'))}>
                      {t('sign_out')}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </Section>
      </Sections>
      {modal === '2fa' && <TwoFactor onClose={() => (setModal(null), void qc.invalidateQueries({ queryKey: ['me'] }))} />}
      {modal === 'off' && <TwoFactorOff onClose={() => (setModal(null), void qc.invalidateQueries({ queryKey: ['me'] }))} />}
      {modal === 'passkey' && <NewPasskey onClose={() => (setModal(null), void keys.refetch())} />}
    </Page>
  )
}

function TwoFactor({ onClose }: { onClose: () => void }) {
  const q = useQuery({ queryKey: ['2fa'], queryFn: () => api.post<{ secret: string; qr: string }>('/me/2fa/begin'), staleTime: Infinity, gcTime: 0 })
  const [code, setCode] = useState('')
  const [codes, setCodes] = useState<string[] | null>(null)
  if (codes)
    return (
      <Dialog
        open
        onClose={onClose}
        title={t('keep_your_recovery_codes_safe')}
        footer={
          <Button variant="primary" onClick={onClose}>
            {t('ive_put_them_somewhere_safe')}
          </Button>
        }
      >
        <div className="grid gap-4">
          <p className="text-sm">{t('if_you_lose_your_phone_each')}</p>
          <ul className="num grid grid-cols-2 gap-2 rounded-ctl bg-sunken p-4 text-center font-semibold tracking-wide">
            {codes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          <a className={btn('soft') + ' justify-self-start'} download="openregia-recovery-codes.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(codes.join('\r\n'))}`}>
            <Download className="size-4" />
          {t('download')}
        </a>
        </div>
      </Dialog>
    )
  return (
    <FormDialog open title={t('turn_on_two_step_verification')} action={t('turn_on')} onClose={onClose} onSubmit={async () => setCodes((await api.post<{ recovery_codes: string[] }>('/me/2fa/enable', { secret: q.data?.secret, code })).recovery_codes)}>
      <p className="text-sm">{t('scan_the_code_with_an_app')}</p>
      {q.data ? (
        <div className="flex flex-wrap items-center gap-5">
          <img src={q.data.qr} alt={t('qr_code_for_the_authenticator_app')} className="size-44 rounded-ctl bg-white p-2" />
          <div className="grid min-w-0 flex-1 gap-1 text-sm">
            <span className="text-muted">{t('or_copy_the_key')}</span>
            <CopyText text={q.data.secret} />
          </div>
        </div>
      ) : (
        <Loading rows={3} />
      )}
      <Field label={t('six_digit_code')}>
        <Input autoFocus required inputMode="numeric" autoComplete="one-time-code" maxLength={6} className="num w-40! text-lg tracking-[0.25em]" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} />
      </Field>
    </FormDialog>
  )
}
function TwoFactorOff({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState('')
  return (
    <FormDialog open danger size="sm" title={t('turn_off_two_step_verification_question')} action={t('turn_off')} onClose={onClose} onSubmit={() => api.post('/me/2fa/disable', { password }).then(onClose)}>
      <Field label={t('password')}>
        <Input autoFocus type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
    </FormDialog>
  )
}
function NewPasskey({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState(browser(navigator.userAgent))
  return (
    <FormDialog
      open
      size="sm"
      title={t('new_passkey')}
      action={t('continue')}
      onClose={onClose}
      onSubmit={async () => {
        try {
          await passkeyCreate(name)
        } catch (e) {
          throw new Error(passkeyError(e))
        }
        toast(t('passkey_added'))
        onClose()
      }}
    >
      <Field label={t('name')} help={t('to_tell_it_apart_if_you')}>
        <Input autoFocus required value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- API

interface Limits {
  reads: boolean
  stations: number[]
  actions: string[]
  global: string[]
}
interface Key {
  id: string
  comment: string
  created_at: string
  last_used: string | null
  expires_at: string | null
  limits: Limits | null
  secret?: string
}
const NO_LIMITS: Limits = { reads: true, stations: [], actions: [], global: [] }
export function KeysPage() {
  const q = useQuery({ queryKey: ['keys'], queryFn: () => api.get<Key[] | null>('/me/keys') })
  const { run } = useAction()
  const [add, setAdd] = useState(false)
  const [made, setMade] = useState('')
  return (
    <Page
      title={t('api_keys')}
      intro={t('they_let_a_program_use_openregia')}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
          {t('new_key')}
        </Button>
      }
    >
      <Panel flush>
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('no_keys')} icon={<KeyRound />}>
            {t('you_need_one_to_connect_scripts')}
          </Empty>
        ) : (
          <Table head={[t('what_its_for'), t('what_it_can_do'), { label: t('created_key'), className: 'max-md:hidden' }, t('last_used'), '']}>
            {q.data.map((k) => (
              <tr key={k.id} className="row-hover">
                <td>
                  <p className="font-semibold">{k.comment || t('no_name')}</p>
                  {k.expires_at && (new Date(k.expires_at) < new Date() ? <Tag tone="lamp">{t('expired')}</Tag> : <p className="text-note text-muted">{t('expires_on_date', { date: day(k.expires_at) })}</p>)}
                </td>
                <td className="text-muted">{k.limits ? [k.limits.reads && t('it_can_only_look'), plural(k.limits.actions.length + k.limits.global.length, 'n_permissions')].filter(Boolean).join(', ') : t('everything_you_can_do')}</td>
                <td className="max-md:hidden">{day(k.created_at)}</td>
                <td>{k.last_used ? ago(k.last_used) : t('never')}</td>
                <td className="text-right">
                  <IconButton
                    label={t('delete_comment', { comment: k.comment })}
                    onClick={async () => {
                      if (await confirm({ title: t('delete_the_key_comment', { comment: k.comment }), body: t('programs_using_it_stop_working_right'), action: t('delete'), danger: true }))
                        await run('d', () => api.del(`/me/keys/${k.id}`).then(() => q.refetch()), t('key_deleted'))
                    }}
                  >
                    <Trash2 className="size-4" />
                  </IconButton>
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {add && (
        <NewKey
          onClose={() => setAdd(false)}
          done={(k) => {
            setAdd(false)
            setMade(k.secret!)
            void q.refetch()
          }}
        />
      )}
      <Dialog
        open={!!made}
        onClose={() => setMade('')}
        title={t('copy_the_key_now')}
        footer={
          <Button variant="primary" onClick={() => setMade('')}>
            {t('done')}
          </Button>
        }
      >
        <div className="grid gap-3">
          <p className="text-sm">{t('we_wont_be_able_to_show')}</p>
          <CopyText text={made} label={t('copy_the_key')} />
        </div>
      </Dialog>
    </Page>
  )
}

/** A program gets no more than it needs: some permissions, some stations, and an end. */
function NewKey({ onClose, done }: { onClose: () => void; done: (k: Key) => void }) {
  const me = useMe().data!
  const perms = useQuery({ queryKey: ['permissions'], staleTime: Infinity, queryFn: () => api.get<{ global: [string, string][]; station: [string, string][] }>('/permissions') }).data
  const [comment, setComment] = useState('')
  const [days, setDays] = useState(0)
  const [l, setL] = useState<Limits | null>(null)
  const flip = <T,>(all: T[], x: T, on: boolean) => (on ? [...all, x] : all.filter((y) => y !== x))
  const boxes = (key: 'actions' | 'global', all: [string, string][]) => (
    <div className="grid gap-2 sm:grid-cols-2">
      {all.map(([id, text]) => (
        <Checkbox key={id} label={text} checked={l![key].includes(id)} onChange={(v) => setL({ ...l!, [key]: flip(l![key], id, v) })} />
      ))}
    </div>
  )
  return (
    <FormDialog
      open
      title={t('new_key')}
      action={t('create')}
      onClose={onClose}
      onSubmit={async () => done(await api.post<Key>('/me/keys', { comment, limits: l, expires_at: days ? new Date(Date.now() + days * 864e5).toISOString() : null }))}
    >
      <Field label={t('what_its_for')}>
        <Input autoFocus required placeholder={t('station_website')} value={comment} onChange={(e) => setComment(e.target.value)} />
      </Field>
      <Field label={t('until_when_it_works')}>
        <Select value={days} onChange={(e) => setDays(Number(e.target.value))}>
          <option value={0}>{t('until_you_delete_it')}</option>
          <option value={30}>{t('n30_days')}</option>
          <option value={90}>{t('n90_days')}</option>
          <option value={365}>{t('one_year')}</option>
        </Select>
      </Field>
      <Field label={t('what_it_can_do')}>
        <Select value={l ? 'some' : 'all'} onChange={(e) => setL(e.target.value === 'some' ? NO_LIMITS : null)}>
          <option value="all">{t('everything_you_can_do')}</option>
          <option value="some">{t('only_what_you_choose')}</option>
        </Select>
      </Field>
      {l && perms && (
        <>
          <Switch checked={l.reads} onChange={(reads) => setL({ ...l, reads })} label={t('it_can_only_look')} help={t('it_reads_and_changes_nothing')} />
          {boxes('actions', perms.station)}
          {me.stations.length > 1 && (
            <fieldset className="grid gap-2">
              <legend className="mb-2 text-sm font-semibold">{t('in_the_stations')}</legend>
              <Checkbox
                label={t('all_stations')}
                checked={!l.stations.length}
                onChange={(v) =>
                  setL({
                    ...l,
                    stations: v ? [] : me.stations.map((s) => s.id),
                  })
                }
              />
              {l.stations.length > 0 &&
                me.stations.map((s) => (
                  <Checkbox key={s.id} label={s.name} disabled={l.stations.length === 1 && l.stations[0] === s.id} checked={l.stations.includes(s.id)} onChange={(v) => setL({ ...l, stations: flip(l.stations, s.id, v) })} />
                ))}
            </fieldset>
          )}
          {me.global.length > 0 && (
            <fieldset className="grid gap-2">
              <legend className="mb-2 text-sm font-semibold">{t('across_the_whole_system')}</legend>
              {boxes(
                'global',
                perms.global.filter((p) => me.global.includes(p[0])),
              )}
            </fieldset>
          )}
        </>
      )}
    </FormDialog>
  )
}

interface RouteRow {
  method: string
  path: string
  access: string
  summary: string
  group: string
}
export function ApiPage() {
  const q = useQuery({ queryKey: ['routes'], staleTime: Infinity, queryFn: () => api.get<RouteRow[]>('/routes') })
  const [text, setText] = useState('')
  const needle = text.toLowerCase()
  const rows = (q.data ?? []).filter((r) => !needle || `${r.method} ${r.path} ${r.summary}`.toLowerCase().includes(needle))
  const groups = [...new Set(rows.map((r) => r.group))]
  const access = (a: string) => (a === 'public' ? t('open_to_everyone') : a === 'user' ? t('signed_in') : a === 'super' ? t('administrators') : a.replace('global:', t('permission')).replace('station:', t('permission')))
  return (
    <Page
      title={t('api_docs')}
      intro={t('everything_you_see_in_openregia_goes')}
      actions={
        <a className={btn('soft')} href="/api/openapi.json" download="openregia-openapi.json">
          <Download className="size-4" />
          OpenAPI
        </a>
      }
    >
      <Section title={t('getting_started')}>
        <p className="text-sm">{t('calls_marked_open_to_everyone_need')}</p>
        <CopyText text={t('curl_h_authorization_bearer_your_key', { origin: location.origin })} />
        <p className="text-sm">{t('whats_on_air_also_in_real')}</p>
        <CopyText text={t('curl_origin_api_public_station_name', { origin: location.origin })} />
        <CopyText text={t('curl_n_origin_api_public_station', { origin: location.origin })} />
        <Notice tone="neutral">{t('the_data_format_is_openregias_own')}</Notice>
      </Section>
      <SearchInput className="max-w-sm" value={text} onChange={setText} placeholder={t('search_for_a_call')} />
      {!q.data ? (
        <Loading />
      ) : (
        groups.map((g) => (
          <Panel key={g} flush title={g}>
            <ul className="text-sm">
              {rows
                .filter((r) => r.group === g)
                .map((r) => (
                  <li key={r.method + r.path} className="grid gap-x-4 border-b border-line/60 px-5 py-2 last:border-0 sm:grid-cols-[4.5rem_1fr_auto]">
                    <span className="narrow font-bold">{r.method}</span>
                    <span className="min-w-0">
                      <code className="font-sans font-medium break-all">{r.path}</code>
                      <span className="block text-note text-muted">{r.summary}</span>
                    </span>
                    <span className="text-note text-muted">{access(r.access)}</span>
                  </li>
                ))}
            </ul>
          </Panel>
        ))
      )}
    </Page>
  )
}
