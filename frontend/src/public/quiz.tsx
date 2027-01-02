import { useEffect, useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock } from '@/lib/format'
import { remember } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { PublicQuiz } from '@/lib/types'
import { Field, Input, cx } from '@/ui'
import { say } from './data'

/** The question of the station: it is on the page while people can answer, and a moment after with who won. */
export function Quiz({ short, q, skew, send: sendTo }: { short: string; q: PublicQuiz; skew: number; send?: (o: { text: string; name: string }) => Promise<{ won: boolean }> }) {
  const key = 'openregia-quiz-' + short
  const id = `${q.id}|${q.asked}` // the same one can be asked again
  const [sent, setSent] = useState(() => remember.read(key, '') === id)
  const [won, setWon] = useState(false)
  const [text, setText] = useState('')
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [contact, setContact] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => (setSent(remember.read(key, '') === id), setWon(false), setText(''), setError('')), [id]) // eslint-disable-line
  const now = useNow() + skew
  const left = q.closes_at ? Math.max(0, (Date.parse(q.closes_at) - now) / 1000) : 0
  const open = q.open && (!q.closes_at || left > 0)
  const send = async () => {
    setBusy(true)
    setError('')
    try {
      const r = await (sendTo?.({ text, name }) ?? api.post<{ won: boolean }>(`/public/${short}/quiz/${q.id}`, { text, name, contact }))
      remember.write(key, id)
      remember.write('openregia-name', name)
      setSent(true)
      setWon(r.won)
    } catch (e) {
      setError(say(e))
    }
    setBusy(false)
  }
  return (
    <section aria-labelledby="quiz" className="mb-12 grid gap-4 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <header className="grid gap-1">
        <h2 id="quiz" className="wide text-xl leading-snug font-extrabold text-balance">
          {q.question}
        </h2>
        {q.prize && <p className="font-medium">{t('the_prize_is', { prize: q.prize })}</p>}
        {open && (
          <p className="text-sm text-muted">
            {q.mode === 'first' ? t('the_first_right_answer_wins') : t('one_name_is_drawn_among')} {!!q.closes_at && <span className="num">{t('you_can_answer_for_time', { time: clock(left) })}</span>}
          </p>
        )}
      </header>
      {won ? (
        <p role="status" className="rounded-ctl bg-ok-soft px-4 py-3 font-semibold text-ok">
          {t('you_were_the_first_you_won')}
        </p>
      ) : !open ? (
        <p role="status" className="text-lg">
          {q.answer && <strong className="block">{q.answer}</strong>}
          {q.open ? t('the_quiz_is_closed') : q.winner ? t('name_wins', { name: q.winner }) : t('nobody_guessed_it')}
        </p>
      ) : sent ? (
        <p role="status" className="rounded-ctl bg-sunken px-4 py-3 text-sm font-medium">
          {t('your_answer_has_arrived')}
        </p>
      ) : (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          {q.choices.length ? (
            <div role="radiogroup" aria-labelledby="quiz" className="grid gap-2 @min-[40rem]:grid-cols-2">
              {q.choices.map((c, i) => (
                <button
                  key={i}
                  type="button"
                  role="radio"
                  aria-checked={text === c}
                  onClick={() => setText(c)}
                  className={cx('flex min-h-12 items-center gap-3 rounded-ctl border px-4 py-2 text-left font-semibold transition', text === c ? 'border-brand bg-brand-soft' : 'border-line hover:border-ink')}
                >
                  <span className="num text-muted">{i + 1}</span>
                  {c}
                </button>
              ))}
            </div>
          ) : (
            <Field label={t('your_answer')}>
              <Input required maxLength={200} value={text} onChange={(e) => setText(e.target.value)} />
            </Field>
          )}
          <div className="grid gap-4 @min-[40rem]:grid-cols-2">
            <Field label={t('your_name')}>
              <Input required maxLength={60} autoComplete="given-name" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            {q.contact && (
              <Field label={t('how_to_reach_you_if_you_win')} help={t('only_the_station_sees_it_and')}>
                <Input required maxLength={120} value={contact} onChange={(e) => setContact(e.target.value)} />
              </Field>
            )}
          </div>
          {error && (
            <p role="alert" className="rounded-ctl bg-lamp-soft px-4 py-3 text-sm font-medium text-lamp">
              {error}
            </p>
          )}
          <button className="min-h-10 justify-self-start rounded-ctl bg-brand px-4 text-sm font-semibold text-on-brand hover:brightness-95 disabled:opacity-50" disabled={busy || !text}>
            {t('send_the_answer')}
          </button>
        </form>
      )}
    </section>
  )
}
