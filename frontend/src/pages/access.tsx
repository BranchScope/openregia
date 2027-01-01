import { useQueryClient } from '@tanstack/react-query'
import { KeyRound, Music, Radio } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { passkeyError, passkeyLogin, passkeySupported } from '@/lib/passkey'
import { useMe, useStatus } from '@/lib/station'
import { Ways, useProblem } from '@/lib/ways'
import { Button, Choice, Field, Input, useForm } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { Wordmark } from '@/ui/shell'
import { JoinForm } from './standby'

function Gate({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  const st = useStatus().data
  useEffect(() => {
    document.title = `${title} – ${st?.name ?? 'OpenRegia'}`
  }, [title, st])
  return (
    <div className="grid min-h-dvh bg-bg lg:grid-cols-[minmax(20rem,2fr)_3fr]">
      <header className="hidden content-between bg-rail p-10 text-rail-ink lg:grid">
        <Wordmark name={st?.name} />
        <Bars />
        <p className="text-sm text-rail-muted">
          {t('web_radio_manager_version_version', { version: st?.version ?? '' })}{' '}
          <a className="underline underline-offset-4 hover:text-rail-ink" href="https://github.com/BranchScope/openregia" target="_blank" rel="noreferrer">
            {t('free_software')}
          </a>
        </p>
      </header>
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
          <Preferences className="border-t border-line pt-3 text-muted" />
        </div>
      </main>
    </div>
  )
}
/** A still strip of programming: the same mark that is found again on every page. */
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
  const next = q.get('next') ?? ''
  const target = /^\/(?!\/)/.test(next) ? next : '/stations'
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
  const problem = useProblem()
  if (st.data && !st.data.setup_done) return <Navigate to="/setup" replace />
  if (me.data && !me.error && !me.isFetching && !s.busy) return <Navigate to={target} replace />
  if (second || st.data?.needs_2fa)
    return (
      <Gate title={t('verification_code')} intro={t('open_your_authenticator_app_and_type')}>
        <form className="grid gap-5" onSubmit={(e) => (setSecond(true), s.onSubmit(e))}>
          <Field label={t('code')}>
            <Input {...f.text('code')} autoFocus autoComplete="one-time-code" required className="num text-lg" />
          </Field>
          <Err>{s.err}</Err>
          <Button type="submit" variant="primary" busy={s.busy}>
            {t('confirm')}
          </Button>
          <button type="button" className="text-sm font-semibold text-brand-ink hover:underline" onClick={() => api.post('/auth/logout').then(() => location.reload())}>
            {t('back_to_sign_in')}
          </button>
        </form>
      </Gate>
    )
  return (
    <Gate title={t('sign_in')}>
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        <Field label={t('email')}>
          <Input type="email" autoComplete="username webauthn" autoFocus required {...f.text('email')} />
        </Field>
        <Field label={t('password')}>
          <Input type="password" autoComplete="current-password" required {...f.text('password')} />
        </Field>
        <Err>{s.err || problem}</Err>
        <Button type="submit" variant="primary" busy={s.busy}>
          {t('sign_in')}
        </Button>
        {passkeySupported() && (
          <Button icon={<KeyRound className="size-4" />} onClick={() => passkeyLogin().then(enter, (e) => s.setErr(passkeyError(e)))}>
            {t('sign_in_with_a_passkey')}
          </Button>
        )}
        <Ways all={st.data?.ways ?? []} next={target} failed={s.setErr} />
        <Link to="/recover" className="justify-self-center text-sm font-semibold text-brand-ink hover:underline">
          {t('forgot_password')}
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
      nav('/login')
    } else {
      await api.post('/auth/forgot', { email: f.v.email })
      setSent(true)
    }
  })
  if (sent)
    return (
      <Gate title={t('check_your_email')} intro={t('if_email_belongs_to_an_account', { email: f.v.email })}>
        <Link to="/login" className="font-semibold text-brand-ink hover:underline">
          {t('back_to_sign_in')}
        </Link>
      </Gate>
    )
  return (
    <Gate title={token ? t('choose_a_new_password') : t('forgot_password')} intro={token ? t('after_the_change_youll_need') : t('type_your_email_well_send_you')}>
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        {token ? (
          <Field label={t('new_password')} help={t('at_least_8_characters')}>
            <Input type="password" autoComplete="new-password" autoFocus required {...f.text('password')} />
          </Field>
        ) : (
          <Field label={t('email')}>
            <Input type="email" autoComplete="username" autoFocus required {...f.text('email')} />
          </Field>
        )}
        <Err>{s.err}</Err>
        <Button type="submit" variant="primary" busy={s.busy}>
          {token ? t('save_password') : t('send_the_link')}
        </Button>
        <Link to="/login" className="justify-self-center text-sm font-semibold text-brand-ink hover:underline">
          {t('back_to_sign_in')}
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
  const created = useRef(false) // account created here: this is not a visit to a setup already done
  const [q] = useSearchParams()
  const f = useForm({ code: q.get('code') ?? '', name: '', email: '', password: '', kind: 'demo' as 'demo' | 'own', radio: '' })
  const s = useSubmit(async () => {
    if (step === 1) {
      if (f.v.password.length < 8) throw new Error(t('the_password_needs_at_least_8'))
      setStep(2)
      return
    }
    // On a public address we save it right away; at home it stays empty and links work from any device.
    const base = isLocal(location.hostname) ? '' : location.origin
    if (!created.current) await api.post('/setup', { name: f.v.name, email: f.v.email, password: f.v.password, base_url: base, code: f.v.code, demo: f.v.kind === 'demo', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
    created.current = true
    let to = '/stations'
    if (f.v.kind === 'own') {
      const r = await api.post('/stations', { name: f.v.radio, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
      to = `/station/${r.uuid}`
    }
    await qc.invalidateQueries()
    nav(to, { replace: true })
  })
  const [standby, setStandby] = useState(false)
  if (st.data?.setup_done && !created.current) return <Navigate to="/login" replace />
  return (
    <Gate title={step === 1 ? t('create_your_account') : t('your_station')} intro={step === 1 ? t('this_is_the_first_sign') : t('how_do_you_want_to_start')}>
      <form className="grid gap-5" onSubmit={s.onSubmit}>
        {step === 1 ? (
          <>
            {st.data?.setup_code && !q.get('code') && (
              <Field label={t('setup_code')} help={t('its_printed_at_the_end')}>
                <Input autoFocus required autoComplete="off" {...f.text('code')} />
              </Field>
            )}
            <Field label={t('name')}>
              <Input autoComplete="name" autoFocus={!st.data?.setup_code || !!q.get('code')} required {...f.text('name')} />
            </Field>
            <Field label={t('email')}>
              <Input type="email" autoComplete="username" required {...f.text('email')} />
            </Field>
            <Field label={t('password')} help={t('at_least_8_characters_no_need')}>
              <Input type="password" autoComplete="new-password" required {...f.text('password')} />
            </Field>
          </>
        ) : (
          <>
            <Choice
              value={f.v.kind}
              onChange={(v) => f.set('kind', v)}
              options={[
                { value: 'demo', label: t('with_a_demo_station'), help: t('ill_create_a_station') },
                { value: 'own', label: t('with_my_own_station_empty'), help: t('choose_its_name_then_upload') },
              ]}
            />
            {f.v.kind === 'own' && (
              <Field label={t('station_name')}>
                <Input autoFocus required {...f.text('radio')} />
              </Field>
            )}
          </>
        )}
        <Err>{s.err}</Err>
        <div className="flex gap-2">
          {step === 2 && (
            <Button onClick={() => setStep(1)} disabled={s.busy}>
              {t('back')}
            </Button>
          )}
          <Button type="submit" variant="primary" busy={s.busy} className="flex-1" icon={step === 2 ? f.v.kind === 'demo' ? <Music className="size-4" /> : <Radio className="size-4" /> : undefined}>
            {step === 1 ? t('continue') : s.busy ? t('setting_everything_up_a_few_seconds') : f.v.kind === 'demo' ? t('create_and_go_on_air') : t('create_the_station')}
          </Button>
        </div>
        {step === 1 && (
          <p className="text-center text-note text-muted">
            {t('this_one_takes_over_if_the_other_stops')}{' '}
            <button type="button" className="py-1 font-semibold text-brand-ink hover:underline" onClick={() => setStandby(true)}>
              {t('this_is_a_standby_server_or')}
            </button>
          </p>
        )}
      </form>
      {standby && <JoinForm setup={f.v.code} onClose={() => setStandby(false)} />}
    </Gate>
  )
}
