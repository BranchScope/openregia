import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Fingerprint, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, day } from '@/lib/format'
import { passkeyCreate, passkeyError, passkeySupported } from '@/lib/passkey'
import { useMe } from '@/lib/station'
import { applyTheme } from '@/lib/theme'
import type { Theme } from '@/lib/theme'
import { Button, CopyText, Dialog, Empty, Field, FormDialog, IconButton, Input, Loading, Notice, Page, Panel, SearchInput, Section, Segmented, Table, Tag, btn, confirm, toast, useAction } from '@/ui'

export function AccountPage() {
  const me = useMe().data!.user
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [name, setName] = useState(me.name)
  const [email, setEmail] = useState(me.email)
  const [pw, setPw] = useState('')
  const save = (b: object, ok?: string) => run('save', () => api.put('/me', b).then(() => qc.invalidateQueries({ queryKey: ['me'] })), ok)
  return (
    <Page title="Il mio profilo">
      <Section title="Chi sei">
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            void save({ name, email, current_password: pw }, 'Profilo aggiornato').then((ok) => ok && setPw(''))
          }}
        >
          <Field label="Nome">
            <Input value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Email" help="Serve per entrare.">
            <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
          </Field>
          {email !== me.email && (
            <Field label="Password attuale" help="Per cambiare email confermiamo che sei tu.">
              <Input type="password" autoComplete="current-password" required value={pw} onChange={(e) => setPw(e.target.value)} />
            </Field>
          )}
          <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'save'} disabled={name === me.name && email === me.email}>
            Salva
          </Button>
        </form>
      </Section>
      <Section title="Aspetto">
        <Segmented
          label="Tema"
          value={me.theme}
          onChange={(t) => {
            applyTheme(t as Theme)
            void save({ theme: t })
          }}
          options={[
            { value: 'system', label: 'Come il computer' },
            { value: 'light', label: 'Chiaro' },
            { value: 'dark', label: 'Scuro' },
          ]}
        />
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
  const b = /Edg\//.test(ua) ? 'Edge' : /OPR\//.test(ua) ? 'Opera' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ua.split('/')[0] || 'Programma sconosciuto'
  const o = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : ''
  return o ? `${b} su ${o}` : b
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
    <Page title="Accesso e sicurezza">
      <Section title="Password" intro="Cambiandola, gli altri dispositivi vengono scollegati.">
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            void run('pw', () => api.post('/me/password', { current: cur, password: pw }), 'Password cambiata').then((ok) => {
              if (!ok) return
              setCur('')
              setPw('')
              void sess.refetch()
            })
          }}
        >
          <Field label="Password attuale">
            <Input type="password" autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} />
          </Field>
          <Field label="Nuova password" help="Almeno 8 caratteri.">
            <Input type="password" autoComplete="new-password" minLength={8} required value={pw} onChange={(e) => setPw(e.target.value)} />
          </Field>
          <Button type="submit" className="justify-self-start" busy={busy === 'pw'}>
            Cambia la password
          </Button>
        </form>
      </Section>
      <Section title="Verifica in due passaggi" intro="Oltre alla password serve un codice generato dal telefono.">
        <div className="flex flex-wrap items-center gap-3">
          {me.two_factor ? <Tag tone="ok">Attiva</Tag> : <Tag>Non attiva</Tag>}
          {me.two_factor ? (
            <Button variant="danger" onClick={() => setModal('off')}>
              Disattiva
            </Button>
          ) : (
            <Button onClick={() => setModal('2fa')}>Attiva</Button>
          )}
        </div>
      </Section>
      <Section title="Passkey" intro="Entri con l'impronta, il volto o il PIN del dispositivo, senza password.">
        {!!keys.data?.length && (
          <ul className="grid gap-2">
            {keys.data.map((k) => (
              <li key={k.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                <Fingerprint className="size-5 text-muted" />
                <span className="min-w-0 flex-1">
                  <span className="font-semibold">{k.name}</span>
                  <span className="block text-[13px] text-muted">{k.last_used ? `Usata ${ago(k.last_used)}` : `Creata il ${day(k.created_at)}`}</span>
                </span>
                <IconButton
                  label={`Elimina ${k.name}`}
                  onClick={async () => {
                    if (await confirm({ title: `Eliminare la passkey ${k.name}?`, action: 'Elimina', danger: true })) await run('k', () => api.del(`/me/passkeys/${k.id}`).then(() => keys.refetch()))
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
            Aggiungi una passkey
          </Button>
        ) : (
          <p className="text-sm text-muted">Le passkey funzionano solo quando il gestionale è aperto in HTTPS o da localhost.</p>
        )}
      </Section>
      <Section title="Dispositivi collegati">
        {!sess.data ? (
          <Loading rows={2} />
        ) : (
          <ul className="grid gap-2">
            {sess.data.map((s) => (
              <li key={s.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
                <span className="min-w-0 flex-1">
                  <span className="font-semibold">{browser(s.user_agent)}</span>
                  <span className="block text-[13px] text-muted">
                    {s.ip}, {s.current ? 'è questo' : `usato ${ago(s.last_seen)}`}
                  </span>
                </span>
                {s.current ? (
                  <Tag tone="brand">Questo dispositivo</Tag>
                ) : (
                  <Button small onClick={() => run('s', () => api.del(`/me/sessions/${s.id}`).then(() => sess.refetch()), 'Dispositivo scollegato')}>
                    Scollega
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
        title="Conserva i codici di emergenza"
        footer={
          <Button variant="primary" onClick={onClose}>
            Li ho messi al sicuro
          </Button>
        }
      >
        <div className="grid gap-4">
          <p className="text-sm">Se perdi il telefono, ognuno di questi codici ti fa entrare una volta. Non li mostreremo più.</p>
          <ul className="num grid grid-cols-2 gap-2 rounded-ctl bg-sunken p-4 text-center font-semibold tracking-wide">
            {codes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          <a className={btn('soft') + ' justify-self-start'} download="openregia-codici-di-emergenza.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(codes.join('\r\n'))}`}>
            <Download className="size-4" />
            Scarica
          </a>
        </div>
      </Dialog>
    )
  return (
    <FormDialog open title="Attiva la verifica in due passaggi" action="Attiva" onClose={onClose} onSubmit={async () => setCodes((await api.post<{ recovery_codes: string[] }>('/me/2fa/enable', { secret: q.data?.secret, code })).recovery_codes)}>
      <p className="text-sm">Inquadra il codice con un'app come Google Authenticator, Aegis o 1Password, poi scrivi le sei cifre che mostra.</p>
      {q.data ? (
        <div className="flex flex-wrap items-center gap-5">
          <img src={q.data.qr} alt="Codice QR per l'app di autenticazione" className="size-44 rounded-ctl bg-white p-2" />
          <div className="grid min-w-0 flex-1 gap-1 text-sm">
            <span className="text-muted">Oppure copia la chiave</span>
            <CopyText text={q.data.secret} />
          </div>
        </div>
      ) : (
        <Loading rows={3} />
      )}
      <Field label="Codice a sei cifre">
        <Input autoFocus required inputMode="numeric" autoComplete="one-time-code" maxLength={6} className="num w-40! text-lg tracking-[0.25em]" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} />
      </Field>
    </FormDialog>
  )
}
function TwoFactorOff({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState('')
  return (
    <FormDialog open danger size="sm" title="Disattivare la verifica?" action="Disattiva" onClose={onClose} onSubmit={() => api.post('/me/2fa/disable', { password }).then(onClose)}>
      <Field label="Password">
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
      title="Nuova passkey"
      action="Continua"
      onClose={onClose}
      onSubmit={async () => {
        try {
          await passkeyCreate(name)
        } catch (e) {
          throw new Error(passkeyError(e))
        }
        toast('Passkey aggiunta')
        onClose()
      }}
    >
      <Field label="Nome" help="Per riconoscerla se ne hai più di una.">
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
      title="Chiavi API"
      intro="Permettono a un programma di usare OpenRegia al posto tuo, con i tuoi stessi permessi. Non condividerle."
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
          Nuova chiave
        </Button>
      }
    >
      <Panel flush>
        {!q.data && q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title="Nessuna chiave" icon={<KeyRound />}>
            Serve per collegare script, app o altri servizi. Gli esempi sono nella documentazione API.
          </Empty>
        ) : (
          <Table head={['A cosa serve', 'Creata', 'Ultimo uso', '']}>
            {q.data.map((k) => (
              <tr key={k.id} className="row-hover">
                <td className="font-semibold">{k.comment || 'Senza nome'}</td>
                <td>{day(k.created_at)}</td>
                <td>{k.last_used ? ago(k.last_used) : 'mai'}</td>
                <td className="text-right">
                  <IconButton
                    label={`Elimina ${k.comment}`}
                    onClick={async () => {
                      if (await confirm({ title: `Eliminare la chiave ${k.comment}?`, body: 'I programmi che la usano smettono subito di funzionare.', action: 'Elimina', danger: true })) await run('d', () => api.del(`/me/keys/${k.id}`).then(() => q.refetch()), 'Chiave eliminata')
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
          title="Nuova chiave"
          action="Crea"
          onClose={() => setAdd(false)}
          onSubmit={async () => {
            const k = await api.post<Key>('/me/keys', { comment })
            setAdd(false)
            setComment('')
            setMade(k.secret!)
            void q.refetch()
          }}
        >
          <Field label="A cosa serve">
            <Input autoFocus required placeholder="Sito della radio" value={comment} onChange={(e) => setComment(e.target.value)} />
          </Field>
        </FormDialog>
      )}
      <Dialog
        open={!!made}
        onClose={() => setMade('')}
        title="Copia la chiave adesso"
        footer={
          <Button variant="primary" onClick={() => setMade('')}>
            Fatto
          </Button>
        }
      >
        <div className="grid gap-3">
          <p className="text-sm">Non potremo mostrarla di nuovo.</p>
          <CopyText text={made} label="Copia la chiave" />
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
  const t = text.toLowerCase()
  const rows = (q.data ?? []).filter((r) => !t || `${r.method} ${r.path} ${r.summary}`.toLowerCase().includes(t))
  const groups = [...new Set(rows.map((r) => r.group))]
  const access = (a: string) => (a === 'public' ? 'Aperta a tutti' : a === 'user' ? 'Con accesso' : a === 'super' ? 'Amministratori' : a.replace('global:', 'Permesso ').replace('station:', 'Permesso '))
  return (
    <Page
      title="Documentazione API"
      intro="Tutto quello che vedi nel gestionale passa da queste chiamate, quindi puoi automatizzarlo."
      actions={
        <a className={btn('soft')} href="/api/openapi.json" download="openregia-openapi.json">
          <Download className="size-4" />
          OpenAPI
        </a>
      }
    >
      <Section title="Per iniziare">
        <p className="text-sm">Le chiamate «aperte a tutti» non richiedono niente. Per le altre crea una chiave e inviala nell'intestazione Authorization:</p>
        <CopyText text={`curl -H "Authorization: Bearer LA_TUA_CHIAVE" ${location.origin}/api/me`} />
        <p className="text-sm">Cosa c'è in onda, anche in tempo reale (Server-Sent Events):</p>
        <CopyText text={`curl ${location.origin}/api/public/NOME-STAZIONE/nowplaying`} />
        <CopyText text={`curl -N ${location.origin}/api/public/NOME-STAZIONE/events`} />
        <Notice tone="neutral">Il formato dei dati è di OpenRegia: script scritti per altri gestionali vanno adattati.</Notice>
      </Section>
      <SearchInput className="max-w-sm" value={text} onChange={setText} placeholder="Cerca una chiamata" />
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
