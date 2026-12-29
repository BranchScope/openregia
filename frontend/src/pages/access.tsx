import { useQueryClient } from '@tanstack/react-query'
import { KeyRound, Music, Radio } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { api } from '@/lib/api'
import { passkeyError, passkeyLogin, passkeySupported } from '@/lib/passkey'
import { useMe, useStatus } from '@/lib/station'
import { Button, Choice, Field, Input, useForm } from '@/ui'
import { Wordmark } from '@/ui/shell'

function Gate({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  const st = useStatus().data
  useEffect(() => {
    document.title = `${title} – ${st?.name ?? 'OpenRegia'}`
  }, [title, st])
  return (
    <div className="grid min-h-dvh bg-bg lg:grid-cols-[minmax(20rem,2fr)_3fr]">
      <div className="hidden content-between bg-rail p-10 text-rail-ink lg:grid">
        <Wordmark name={st?.name} />
        <Bars />
        <p className="text-sm text-rail-muted">
          Gestionale per web radio, versione {st?.version}.{' '}
          <a className="underline underline-offset-4 hover:text-rail-ink" href="https://github.com/BranchScope/openregia" target="_blank" rel="noreferrer">
            Software libero
          </a>
        </p>
      </div>
      <main className="grid content-center justify-items-center px-5 py-10">
        <div className="grid w-full max-w-md gap-6">
          <div className="grid gap-2">
            <div className="mb-4 lg:hidden">
              <Wordmark name={st?.name} />
            </div>
            <h1 className="wide text-3xl leading-tight font-extrabold">{title}</h1>
            {intro && <p className="leading-relaxed text-muted">{intro}</p>}
          </div>
          {children}
        </div>
      </main>
    </div>
  )
}
/** Un nastro fermo di programmazione: lo stesso segno che poi si ritrova in ogni pagina. */
const Bars = () => (
  <div aria-hidden className="grid gap-1.5 opacity-90">
    {[
      [30, 8, 44, 18],
      [12, 38, 6, 44],
      [48, 22, 24, 6],
      [20, 30, 8, 42],
    ].map((r, i) => (
      <div key={i} className="flex h-12 gap-1.5">
        {r.map((w, j) => (
          <span key={j} className="rounded-[4px]" style={{ width: `${w}%`, background: ['#2f7f86', '#c98a1c', '#4b6f9c', '#e0352b', '#5d8f6a'][(i * 3 + j) % 5], opacity: 0.35 + ((i + j) % 3) * 0.25 }} />
        ))}
      </div>
    ))}
  </div>
)

function useSubmit(fn: () => Promise<void>) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  return {
    busy,
    err,
    setErr,
    onSubmit: async (e: { preventDefault: () => void }) => {
      e.preventDefault()
      setBusy(true)
      setErr('')
      try {
        await fn()
      } catch (x: any) {
        setErr(x.message)
      } finally {
        setBusy(false)
      }
    },
  }
}
const Err = ({ children }: { children: ReactNode }) =>
  children ? (
    <p role="alert" className="rounded-ctl bg-lamp-soft px-4 py-3 text-sm font-medium">
      {children}
    </p>
  ) : null

export function Login() {
  const st = useStatus()
  const qc = useQueryClient()
  const nav = useNavigate()
  const [q] = useSearchParams()
  const f = useForm({ email: '', password: '', code: '' })
  const [second, setSecond] = useState(false)
  const poi = q.get('poi') ?? ''
  const target = /^\/(?!\/)/.test(poi) ? poi : '/stazioni'
  const enter = async () => {
    await qc.invalidateQueries()
    nav(target, { replace: true })
  }
  const s = useSubmit(async () => {
    if (second) {
      await api.post('/auth/2fa', { code: f.v.code })
      return enter()
    }
    const r = await api.post('/auth/login', { email: f.v.email, password: f.v.password })
    if (r.two_factor) setSecond(true)
    else await enter()
  })
  const me = useMe()
  if (st.data && !st.data.setup_done) return <Navigate to="/configurazione" replace />
  if (me.data && !me.error && !me.isFetching && !s.busy) return <Navigate to={target} replace />
  if (second || st.data?.needs_2fa)
    return (
      <Gate title="Codice di verifica" intro="Apri l'app di autenticazione e scrivi il codice di 6 cifre. Se non hai il telefono puoi usare un codice di recupero.">
        <form className="grid gap-5" onSubmit={(e) => (setSecond(true), s.onSubmit(e))}>
          <Field label="Codice">
            <Input {...f.text('code')} autoFocus autoComplete="one-time-code" required className="num text-lg" />
          </Field>
          <Err>{s.err}</Err>
          <Button type="submit" variant="primary" busy={s.busy}>
            Conferma
          </Button>
          <button type="button" className="text-sm font-semibold text-brand hover:underline" onClick={() => api.post('/auth/logout').then(() => location.reload())}>
            Torna all'accesso
          </button>
        </form>
      </Gate>
    )
  return (
    <Gate title="Accedi">
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        <Field label="Email">
          <Input type="email" autoComplete="username webauthn" autoFocus required {...f.text('email')} />
        </Field>
        <Field label="Password">
          <Input type="password" autoComplete="current-password" required {...f.text('password')} />
        </Field>
        <Err>{s.err}</Err>
        <Button type="submit" variant="primary" busy={s.busy}>
          Accedi
        </Button>
        {passkeySupported() && (
          <Button icon={<KeyRound className="size-4" />} onClick={() => passkeyLogin().then(enter, (e) => s.setErr(passkeyError(e)))}>
            Accedi con una passkey
          </Button>
        )}
        <Link to="/recupera" className="justify-self-center text-sm font-semibold text-brand hover:underline">
          Password dimenticata
        </Link>
      </form>
    </Gate>
  )
}

export function Recover() {
  const [q] = useSearchParams()
  const token = q.get('token')
  const nav = useNavigate()
  const f = useForm({ email: '', password: '' })
  const [sent, setSent] = useState(false)
  const s = useSubmit(async () => {
    if (token) {
      await api.post('/auth/reset', { token, password: f.v.password })
      nav('/accedi')
    } else {
      await api.post('/auth/forgot', { email: f.v.email })
      setSent(true)
    }
  })
  if (sent)
    return (
      <Gate title="Controlla la posta" intro={`Se ${f.v.email} appartiene a un account, tra poco arriva un'email con il link per scegliere una nuova password. Il link vale un'ora.`}>
        <Link to="/accedi" className="font-semibold text-brand hover:underline">
          Torna all'accesso
        </Link>
      </Gate>
    )
  return (
    <Gate title={token ? 'Scegli una nuova password' : 'Password dimenticata'} intro={token ? 'Dopo il cambio dovrai accedere di nuovo su tutti i dispositivi.' : 'Scrivi la tua email: ti mandiamo un link per sceglierne una nuova.'}>
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        {token ? (
          <Field label="Nuova password" help="Almeno 8 caratteri">
            <Input type="password" autoComplete="new-password" autoFocus required {...f.text('password')} />
          </Field>
        ) : (
          <Field label="Email">
            <Input type="email" autoComplete="username" autoFocus required {...f.text('email')} />
          </Field>
        )}
        <Err>{s.err}</Err>
        <Button type="submit" variant="primary" busy={s.busy}>
          {token ? 'Salva la password' : 'Invia il link'}
        </Button>
        <Link to="/accedi" className="justify-self-center text-sm font-semibold text-brand hover:underline">
          Torna all'accesso
        </Link>
      </form>
    </Gate>
  )
}

const isLocal = (h: string) => h === 'localhost' || h.endsWith('.local') || /^(127|10|192\.168|172\.(1[6-9]|2\d|3[01]))\./.test(h) || h === '[::1]'

export function Setup() {
  const st = useStatus()
  const qc = useQueryClient()
  const nav = useNavigate()
  const [step, setStep] = useState(1)
  const created = useRef(false) // account creato qui: non è una visita a configurazione già fatta
  const [q] = useSearchParams()
  const f = useForm({ code: q.get('codice') ?? '', name: '', email: '', password: '', kind: 'demo' as 'demo' | 'own', radio: '' })
  const s = useSubmit(async () => {
    if (step === 1) {
      if (f.v.password.length < 8) throw new Error('La password deve avere almeno 8 caratteri')
      setStep(2)
      return
    }
    // Su un indirizzo pubblico lo si salva subito; in casa resta vuoto e i link funzionano da ogni dispositivo.
    const base = isLocal(location.hostname) ? '' : location.origin
    if (!created.current) await api.post('/setup', { name: f.v.name, email: f.v.email, password: f.v.password, base_url: base, code: f.v.code, demo: f.v.kind === 'demo' })
    created.current = true
    let to = '/stazioni'
    if (f.v.kind === 'own') {
      const r = await api.post('/stations', { name: f.v.radio, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
      to = `/stazione/${r.id}`
    }
    await qc.invalidateQueries()
    nav(to, { replace: true })
  })
  if (st.data?.setup_done && !created.current) return <Navigate to="/accedi" replace />
  return (
    <Gate title={step === 1 ? 'Crea il tuo account' : 'La tua radio'} intro={step === 1 ? 'È il primo accesso: questo account sarà amministratore e potrà fare tutto. Gli altri potrai aggiungerli dopo.' : 'Come vuoi cominciare?'}>
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        {step === 1 ? (
          <>
            {st.data?.setup_code && !q.get('codice') && (
              <Field label="Codice di installazione" help="È scritto alla fine dell'installazione, e nel file .env alla voce SETUP_CODE. Così nessun altro può creare l'account al posto tuo.">
                <Input autoFocus required autoComplete="off" {...f.text('code')} />
              </Field>
            )}
            <Field label="Nome">
              <Input autoComplete="name" autoFocus={!st.data?.setup_code || !!q.get('codice')} required {...f.text('name')} />
            </Field>
            <Field label="Email">
              <Input type="email" autoComplete="username" required {...f.text('email')} />
            </Field>
            <Field label="Password" help="Almeno 8 caratteri. Non serve cambiarla spesso: meglio lunga.">
              <Input type="password" autoComplete="new-password" required {...f.text('password')} />
            </Field>
          </>
        ) : (
          <>
            <Choice
              value={f.v.kind}
              onChange={(v) => f.set('kind', v)}
              options={[
                { value: 'demo', label: 'Con una stazione di prova', help: "Creo «Radio Prova» con qualche brano generato apposta e la mando in onda: ideale per capire come funziona. Potrai eliminarla quando vuoi." },
                { value: 'own', label: 'Con la mia stazione, vuota', help: 'Scegli il nome, poi carichi la tua musica.' },
              ]}
            />
            {f.v.kind === 'own' && (
              <Field label="Nome della stazione">
                <Input autoFocus required {...f.text('radio')} />
              </Field>
            )}
          </>
        )}
        <Err>{s.err}</Err>
        <div className="flex gap-2">
          {step === 2 && (
            <Button onClick={() => setStep(1)} disabled={s.busy}>
              Indietro
            </Button>
          )}
          <Button type="submit" variant="primary" busy={s.busy} className="flex-1" icon={step === 2 ? f.v.kind === 'demo' ? <Music className="size-4" /> : <Radio className="size-4" /> : undefined}>
            {step === 1 ? 'Continua' : s.busy ? 'Preparo tutto, qualche secondo' : f.v.kind === 'demo' ? 'Crea e vai in onda' : 'Crea la stazione'}
          </Button>
        </div>
      </form>
    </Gate>
  )
}
