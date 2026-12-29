import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Fingerprint, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { LANGUAGES, setLanguage, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, day } from '@/lib/format'
import { passkeyCreate, passkeyError, passkeySupported } from '@/lib/passkey'
import { useMe } from '@/lib/station'
import { applyTheme } from '@/lib/theme'
import type { Theme } from '@/lib/theme'
import { Button, CopyText, Dialog, Empty, Field, FormDialog, IconButton, Input, Loading, Notice, Page, Panel, SearchInput, Section, Segmented, Select, Table, Tag, btn, confirm, toast, useAction } from '@/ui'

export function AccountPage() {
  const me = useMe().data!.user
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [name, setName] = useState(me.name)
  const [email, setEmail] = useState(me.email)
  const [pw, setPw] = useState('')
  const save = (b: object, ok?: string) => run('save', () => api.put('/me', b).then(() => qc.invalidateQueries({ queryKey: ['me'] })), ok)
  return (
    <Page title={t('My profile')}>
      <Section title={t('About you')}>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            void save({ name, email, current_password: pw }, t('Profile updated')).then((ok) => ok && setPw(''))
          }}
        >
          <Field label={t('Name')}>
            <Input value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('Email')} help={t('You use it to sign in.')}>
            <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
          </Field>
          {email !== me.email && (
            <Field label={t('Current password')} help={t("To change your email we check that it's really you.")}>
              <Input type="password" autoComplete="current-password" required value={pw} onChange={(e) => setPw(e.target.value)} />
            </Field>
          )}
          <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'save'} disabled={name === me.name && email === me.email}>
            {t('Save')}
          </Button>
        </form>
      </Section>
      <Section title={t('Language and appearance')}>
        <Field label={t('Language')}>
          <Select value={me.locale} onChange={(e) => void save({ locale: e.target.value }).then((ok) => ok && setLanguage(e.target.value))}>
            <option value="">{t('Same as the browser')}</option>
            {LANGUAGES.map((l) => (
              <option key={l.code} value={l.code} lang={l.code}>
                {l.name}
              </option>
            ))}
          </Select>
        </Field>
        <div className="grid justify-items-start gap-1.5">
          <span className="text-sm font-semibold">{t('Theme')}</span>
          <Segmented
            label={t('Theme')}
            value={me.theme}
            onChange={(theme) => {
              applyTheme(theme as Theme)
              void save({ theme: theme })
            }}
            options={[
              { value: 'system', label: t('Same as the device') },
              { value: 'light', label: t('Light|theme') },
              { value: 'dark', label: t('Dark') },
            ]}
          />
        </div>
      </Section>
    </Page>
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
  const b = /Edg\//.test(ua) ? 'Edge' : /OPR\//.test(ua) ? 'Opera' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ua.split('/')[0] || t('Unknown program')
  const o = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : ''
  return o ? t('{browser} on {system}', { browser: b, system: o }) : b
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
    <Page title={t('Sign-in and security')}>
      <Section title={t('Password')} intro={t('When you change it, your other devices are signed out.')}>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            void run('pw', () => api.post('/me/password', { current: cur, password: pw }), t('Password changed')).then((ok) => {
              if (!ok) return
              setCur('')
              setPw('')
              void sess.refetch()
            })
          }}
        >
          <Field label={t('Current password')}>
            <Input type="password" autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} />
          </Field>
          <Field label={t('New password')} help={t('At least 8 characters.')}>
            <Input type="password" autoComplete="new-password" minLength={8} required value={pw} onChange={(e) => setPw(e.target.value)} />
          </Field>
          <Button type="submit" className="justify-self-start" busy={busy === 'pw'}>
            {t('Change password')}
          </Button>
        </form>
      </Section>
      <Section title={t('Two-step verification')} intro={t('Besides the password you need a code generated by your phone.')}>
        <div className="flex flex-wrap items-center gap-3">
          {me.two_factor ? <Tag tone="ok">{t('On')}</Tag> : <Tag>{t('Off')}</Tag>}
          {me.two_factor ? (
            <Button variant="danger" onClick={() => setModal('off')}>
              {t('Turn off')}
            </Button>
          ) : (
            <Button onClick={() => setModal('2fa')}>{t('Turn on')}</Button>
          )}
        </div>
      </Section>
      <Section title={t('Passkeys')} intro={t('Sign in with your fingerprint, face or device PIN, without a password.')}>
        {!!keys.data?.length && (
          <ul className="grid gap-2">
            {keys.data.map((k) => (
              <li key={k.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                <Fingerprint className="size-5 text-muted" />
                <span className="min-w-0 flex-1">
                  <span className="font-semibold">{k.name}</span>
                  <span className="block text-[13px] text-muted">{k.last_used ? t('Used {when}', { when: ago(k.last_used) }) : t('Created on {date}', { date: day(k.created_at) })}</span>
                </span>
                <IconButton
                  label={t('Delete {name}', { name: k.name })}
                  onClick={async () => {
                    if (await confirm({ title: t('Delete the passkey {name}?', { name: k.name }), action: t('Delete'), danger: true })) await run('k', () => api.del(`/me/passkeys/${k.id}`).then(() => keys.refetch()))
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
            {t('Add a passkey')}
          </Button>
        ) : (
          <p className="text-sm text-muted">{t('Passkeys only work when OpenRegia is opened over HTTPS or from localhost.')}</p>
        )}
      </Section>
      <Section title={t('Signed-in devices')}>
        {!sess.data ? (
          <Loading rows={2} />
        ) : (
          <ul className="grid gap-2">
            {sess.data.map((s) => (
              <li key={s.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                <span className="min-w-0 flex-1">
                  <span className="font-semibold">{browser(s.user_agent)}</span>
                  <span className="block text-[13px] text-muted">
                    {s.ip}
                    {!s.current && ', ' + t('used {when}', { when: ago(s.last_seen) })}
                  </span>
                </span>
                {s.current ? (
                  <Tag tone="brand">{t('This device')}</Tag>
                ) : (
                  <Button small onClick={() => run('s', () => api.del(`/me/sessions/${s.id}`).then(() => sess.refetch()), t('Device signed out'))}>
                    {t('Sign out')}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </Section>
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
        title={t('Keep your recovery codes safe')}
        footer={
          <Button variant="primary" onClick={onClose}>
            {t("I've put them somewhere safe")}
          </Button>
        }
      >
        <div className="grid gap-4">
          <p className="text-sm">{t("If you lose your phone, each of these codes lets you in once. We won't show them again.")}</p>
          <ul className="num grid grid-cols-2 gap-2 rounded-ctl bg-sunken p-4 text-center font-semibold tracking-wide">
            {codes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          <a className={btn('soft') + ' justify-self-start'} download="openregia-recovery-codes.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(codes.join('\r\n'))}`}>
            <Download className="size-4" />
          {t('Download')}
        </a>
        </div>
      </Dialog>
    )
  return (
    <FormDialog open title={t('Turn on two-step verification')} action={t('Turn on')} onClose={onClose} onSubmit={async () => setCodes((await api.post<{ recovery_codes: string[] }>('/me/2fa/enable', { secret: q.data?.secret, code })).recovery_codes)}>
      <p className="text-sm">{t('Scan the code with an app such as Google Authenticator, Aegis or 1Password, then type the six digits it shows.')}</p>
      {q.data ? (
        <div className="flex flex-wrap items-center gap-5">
          <img src={q.data.qr} alt={t('QR code for the authenticator app')} className="size-44 rounded-ctl bg-white p-2" />
          <div className="grid min-w-0 flex-1 gap-1 text-sm">
            <span className="text-muted">{t('Or copy the key')}</span>
            <CopyText text={q.data.secret} />
          </div>
        </div>
      ) : (
        <Loading rows={3} />
      )}
      <Field label={t('Six-digit code')}>
        <Input autoFocus required inputMode="numeric" autoComplete="one-time-code" maxLength={6} className="num w-40! text-lg tracking-[0.25em]" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} />
      </Field>
    </FormDialog>
  )
}
function TwoFactorOff({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState('')
  return (
    <FormDialog open danger size="sm" title={t('Turn off two-step verification?')} action={t('Turn off')} onClose={onClose} onSubmit={() => api.post('/me/2fa/disable', { password }).then(onClose)}>
      <Field label={t('Password')}>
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
      title={t('New passkey')}
      action={t('Continue')}
      onClose={onClose}
      onSubmit={async () => {
        try {
          await passkeyCreate(name)
        } catch (e) {
          throw new Error(passkeyError(e))
        }
        toast(t('Passkey added'))
        onClose()
      }}
    >
      <Field label={t('Name')} help={t('To tell it apart if you have more than one.')}>
        <Input autoFocus required value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- API

interface Key {
  id: string
  comment: string
  created_at: string
  last_used: string | null
  secret?: string
}
export function KeysPage() {
  const q = useQuery({ queryKey: ['keys'], queryFn: () => api.get<Key[] | null>('/me/keys') })
  const { run } = useAction()
  const [add, setAdd] = useState(false)
  const [comment, setComment] = useState('')
  const [made, setMade] = useState('')
  return (
    <Page
      title={t('API keys')}
      intro={t("They let a program use OpenRegia in your place, with your own permissions. Don't share them.")}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
          {t('New key')}
        </Button>
      }
    >
      <Panel flush>
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('No keys')} icon={<KeyRound />}>
            {t('You need one to connect scripts, apps or other services. There are examples in the API docs.')}
          </Empty>
        ) : (
          <Table head={[t("What it's for"), t('Created|key'), t('Last used'), '']}>
            {q.data.map((k) => (
              <tr key={k.id} className="row-hover">
                <td className="font-semibold">{k.comment || t('No name')}</td>
                <td>{day(k.created_at)}</td>
                <td>{k.last_used ? ago(k.last_used) : t('never')}</td>
                <td className="text-right">
                  <IconButton
                    label={t('Delete {comment}', { comment: k.comment })}
                    onClick={async () => {
                      if (await confirm({ title: t('Delete the key {comment}?', { comment: k.comment }), body: t('Programs using it stop working right away.'), action: t('Delete'), danger: true })) await run('d', () => api.del(`/me/keys/${k.id}`).then(() => q.refetch()), t('Key deleted'))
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
        <FormDialog
          open
          size="sm"
          title={t('New key')}
          action={t('Create')}
          onClose={() => setAdd(false)}
          onSubmit={async () => {
            const k = await api.post<Key>('/me/keys', { comment })
            setAdd(false)
            setComment('')
            setMade(k.secret!)
            void q.refetch()
          }}
        >
          <Field label={t("What it's for")}>
            <Input autoFocus required placeholder={t('Station website')} value={comment} onChange={(e) => setComment(e.target.value)} />
          </Field>
        </FormDialog>
      )}
      <Dialog
        open={!!made}
        onClose={() => setMade('')}
        title={t('Copy the key now')}
        footer={
          <Button variant="primary" onClick={() => setMade('')}>
            {t('Done')}
          </Button>
        }
      >
        <div className="grid gap-3">
          <p className="text-sm">{t("We won't be able to show it again.")}</p>
          <CopyText text={made} label={t('Copy the key')} />
        </div>
      </Dialog>
    </Page>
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
  const access = (a: string) => (a === 'public' ? t('Open to everyone') : a === 'user' ? t('Signed in') : a === 'super' ? t('Administrators') : a.replace('global:', t('Permission ')).replace('station:', t('Permission ')))
  return (
    <Page
      title={t('API docs')}
      intro={t('Everything you see in OpenRegia goes through these calls, so you can automate it.')}
      actions={
        <a className={btn('soft')} href="/api/openapi.json" download="openregia-openapi.json">
          <Download className="size-4" />
          OpenAPI
        </a>
      }
    >
      <Section title={t('Getting started')}>
        <p className="text-sm">{t('Calls marked “open to everyone” need nothing. For the others, create a key and send it in the Authorization header:')}</p>
        <CopyText text={t('curl -H "Authorization: Bearer YOUR_KEY" {origin}/api/me', { origin: location.origin })} />
        <p className="text-sm">{t("What's on air, also in real time (Server-Sent Events):")}</p>
        <CopyText text={t('curl {origin}/api/public/STATION-NAME/nowplaying', { origin: location.origin })} />
        <CopyText text={t('curl -N {origin}/api/public/STATION-NAME/events', { origin: location.origin })} />
        <Notice tone="neutral">{t("The data format is OpenRegia's own: scripts written for other software need adapting.")}</Notice>
      </Section>
      <SearchInput className="max-w-sm" value={text} onChange={setText} placeholder={t('Search for a call')} />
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
                      <span className="block text-[13px] text-muted">{r.summary}</span>
                    </span>
                    <span className="text-[13px] text-muted">{access(r.access)}</span>
                  </li>
                ))}
            </ul>
          </Panel>
        ))
      )}
    </Page>
  )
}
