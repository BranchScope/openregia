import { useQuery } from '@tanstack/react-query'
import { Check, Hand, LogIn, Send } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { listen } from '@/lib/events'
import { t } from '@/lib/i18n'
import { remember } from '@/lib/radio'
import type { Ballot, NowPlaying, PublicQuiz } from '@/lib/types'
import type { VenueQuestion, VenueView } from '@/lib/venue'
import { say } from '@/public/data'
import { NextVote } from '@/public/nextvote'
import { Quiz } from '@/public/quiz'
import { Button, Field, Input, Notice, Textarea, cx } from '@/ui'
import { Preferences } from '@/ui/preferences'

const CLAP = 1200 // between two claps that leave: the station counts who claps, not how fast

/** What who is in the room has on the phone: the vote, the applause and the messages. It opens with the code of the screen. */
export function HerePage() {
  const short = useParams().station!
  const key = 'openregia-in-the-room-' + short
  const [token, setToken] = useState('')
  const [state, setState] = useState<'asking' | 'door' | 'in' | 'over' | 'none'>('asking')
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [v, setV] = useState<VenueView | null>(null)
  const [ballot, setBallot] = useState<Ballot | null>(null)
  const [quiz, setQuiz] = useState<PublicQuiz | null>(null)
  const inside = useRef(false)
  const np = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), staleTime: Infinity })
  const station = np.data?.station.name ?? short
  const enter = useCallback(
    async (code: string) => {
      const was = remember.read(key, '')
      setBusy(true)
      try {
        const r = await api.post<{ token: string }>(`/public/${short}/venue/enter`, { code, token: was })
        remember.write(key, r.token)
        setToken(r.token)
        setState('in')
        setError('')
        inside.current = true
      } catch (e: any) {
        if (e.code === 'over') setState(inside.current ? 'over' : 'none')
        else if (!inside.current || e.status === 400) setState('door') // with any other trouble, like the line, who is in stays in
        setError(code || inside.current ? say(e) : '')
      }
      setBusy(false)
    },
    [key, short],
  )
  useEffect(() => void (document.title = t('take_part_from_your_phone')), [])
  useEffect(() => {
    const c = location.hash.slice(1)
    if (c) history.replaceState(history.state, '', location.pathname) // it is old in a minute: an open page must not keep it
    void enter(c)
  }, [enter])
  useEffect(() => {
    if (state !== 'in') return
    const back = () => document.visibilityState === 'visible' && void enter('') // after a while in a pocket: is the evening still on?
    document.addEventListener('visibilitychange', back)
    const close = listen(`/public/${short}/venue/here/${token}`, { venue: (x: VenueView | null) => (x ? setV(x) : setState('over')), 'next-vote': setBallot, quiz: setQuiz })
    return () => (document.removeEventListener('visibilitychange', back), close())
  }, [state, token, short, enter])
  const post = <T,>(what: string, body: object) =>
    api.post<T>(`/public/${short}/venue/${what}`, { token, ...body }).catch((e) => {
      if (e.code === 'enter' || e.code === 'over') setState(e.code === 'enter' ? 'door' : 'over')
      throw e
    })
  if (state === 'asking') return <main className="min-h-dvh" aria-busy />
  if (state === 'over' || state === 'none')
    return (
      <main className="mx-auto grid min-h-dvh max-w-lg place-content-center gap-3 px-5 text-center">
        <h1 className="wide text-3xl font-extrabold text-balance">{state === 'over' ? t('the_evening_is_over') : t('there_is_no_evening_now')}</h1>
        <p className="text-muted">{state === 'over' ? t('thank_you_for_being_there', { name: station }) : t('come_back_when_it_begins')}</p>
      </main>
    )
  if (state === 'door')
    return (
      <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
        <header className="grid gap-1">
          <p className="font-semibold text-muted">{station}</p>
          <h1 className="wide text-3xl leading-tight font-extrabold text-balance">{t('take_part_from_your_phone')}</h1>
          <p className="text-muted">{t('the_code_is_on_the_screen')}</p>
        </header>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void enter(code)
          }}
        >
          <Field label={t('code_on_the_screen')} error={error}>
            <Input required autoComplete="off" autoCapitalize="characters" spellCheck={false} maxLength={12} value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} className="num text-center text-2xl font-bold tracking-[0.2em]" />
          </Field>
          <Button type="submit" variant="primary" className="min-h-14 text-lg" busy={busy} icon={<LogIn className="size-5" />}>
            {t('come_in')}
          </Button>
        </form>
        <p className="text-sm text-muted">{t('nothing_about_you_is_kept')}</p>
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
    )
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-start gap-6 px-5 py-6">
      <header>
        <p className="font-semibold text-muted">{station}</p>
        <h1 className="wide text-2xl leading-tight font-extrabold">{t('you_are_in')}</h1>
      </header>
      {error && <Notice tone="amber">{error}</Notice>}
      <ClapButton clap={() => void post('clap', {}).catch(() => undefined)} />
      {v?.question && <Asked key={v.question.id} q={v.question} mine={`${key}-vote`} id={`${v.since} ${v.question.id}`} send={(choice) => post('vote', { to: 'question', id: String(v.question!.id), choice })} />}
      <div className="grid gap-6 empty:hidden [&>section]:mb-0">
        {quiz && <Quiz short={short} q={{ ...quiz, contact: false }} skew={0} send={(o) => post<{ won: boolean }>('vote', { to: 'quiz', id: String(quiz.id), ...o })} />}
        {ballot && <NextVote short={short} b={ballot} skew={0} send={(choice) => post('vote', { to: 'next', id: ballot.id, choice })} />}
      </div>
      {v?.write && <Write send={(o) => post('message', o)} />}
      <p className="text-sm text-muted">{t('nothing_about_you_is_kept')}</p>
    </main>
  )
}

function ClapButton({ clap }: { clap: () => void }) {
  const last = useRef(0)
  const [n, setN] = useState(0)
  return (
    <div className="grid gap-2">
      <button
        type="button"
        onClick={() => {
          setN(n + 1)
          navigator.vibrate?.(15)
          if (Date.now() - last.current < CLAP) return
          last.current = Date.now()
          clap()
        }}
        className="flex min-h-28 touch-manipulation items-center justify-center gap-3 rounded-panel bg-brand text-2xl font-extrabold text-on-brand transition select-none active:scale-[0.97]"
      >
        <Hand key={n} className={cx('size-9', n > 0 && 'clap')} aria-hidden />
        {t('clap')}
      </button>
      <p className="text-sm text-muted">{t('keep_tapping_to_clap')}</p>
    </div>
  )
}

function Asked({ q, mine, id, send }: { q: VenueQuestion; mine: string; id: string; send: (choice: number) => Promise<unknown> }) {
  const [at, setAt] = useState(() => {
    const [was, n] = remember.read(mine, '').split('|')
    return was === id ? Number(n) : -1
  })
  const [error, setError] = useState('')
  const vote = async (i: number) => {
    const was = at
    setAt(i)
    setError('')
    try {
      await send(i)
      remember.write(mine, `${id}|${i}`)
    } catch (e) {
      setAt(was)
      setError(say(e))
    }
  }
  return (
    <section aria-labelledby="asked" className="grid gap-3 rounded-panel border-2 border-brand p-5">
      <h2 id="asked" className="wide text-xl leading-snug font-extrabold text-balance break-words">
        {q.text}
      </h2>
      <div className="grid gap-2">
        {q.choices.map((c, i) => (
          <button key={i} type="button" aria-pressed={at === i} disabled={!q.open} onClick={() => void vote(i)} className={cx('flex min-h-14 items-center justify-between gap-3 rounded-ctl border px-4 py-2 text-left text-lg font-semibold break-words transition', at === i ? 'border-brand bg-brand-soft' : 'border-line enabled:hover:border-ink', !q.open && at !== i && 'opacity-60')}>
            <span className="min-w-0">{c}</span>
            {at === i && <Check className="size-5 shrink-0" aria-hidden />}
          </button>
        ))}
      </div>
      <p role="status" className="text-sm text-muted">
        {!q.open ? t('the_vote_is_closed') : at >= 0 ? t('voted_you_can_change') : t('the_result_is_on_the_screen')}
      </p>
      {error && (
        <p role="alert" className="text-sm font-medium text-lamp">
          {error}
        </p>
      )}
    </section>
  )
}

function Write({ send }: { send: (o: { name: string; text: string }) => Promise<unknown> }) {
  const [text, setText] = useState('')
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [told, setTold] = useState<{ ok?: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  return (
    <form
      className="grid gap-3 rounded-panel border border-line p-5"
      onSubmit={async (e) => {
        e.preventDefault()
        setBusy(true)
        try {
          await send({ name, text })
          remember.write('openregia-name', name)
          setText('')
          setTold({ ok: true, text: t('sent_it_waits_for_a_yes') })
        } catch (e) {
          setTold({ text: say(e) })
        }
        setBusy(false)
      }}
    >
      <h2 className="text-lg font-bold">{t('write_to_the_screen')}</h2>
      <Field label={t('message')}>
        <Textarea required maxLength={200} rows={2} value={text} onChange={(e) => (setText(e.target.value), setTold(null))} />
      </Field>
      <Field label={t('your_name')} help={t('empty_if_you_prefer')}>
        <Input maxLength={30} autoComplete="given-name" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Button type="submit" variant="primary" className="min-h-12" busy={busy} icon={<Send className="size-4" />}>
        {t('send')}
      </Button>
      {told && (
        <p role={told.ok ? 'status' : 'alert'} className={cx('text-sm font-medium', told.ok ? 'text-ok' : 'text-lamp')}>
          {told.text}
        </p>
      )}
    </form>
  )
}
