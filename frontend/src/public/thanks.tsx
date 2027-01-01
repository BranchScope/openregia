import { useEffect, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useTitle } from '@/ui'
import { readable } from './color'
import { say, usePub } from './data'
import { Missing } from './page'
import { keepCode } from './perk'
import type { Perk } from './perk'
import { MyCode } from './supporter'

const input = 'min-h-11 rounded-ctl border border-line bg-surface px-3 font-normal text-ink'
const button = 'inline-flex min-h-11 items-center justify-self-start rounded-ctl bg-brand px-5 font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'

/** Where who has just given finds their code. Stripe and PayPal bring people here with the number of the payment in the address. */
export function ThanksPage() {
  const { station: short = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const [given] = useState(() => params.get('ref') ?? params.get('session_id') ?? params.get('tx') ?? '')
  const q = usePub(short)
  const gives = q.data?.gives
  const [perk, setPerk] = useState<Perk | null>(null)
  const [waiting, setWaiting] = useState(!!given)
  const [ref, setRef] = useState('')
  const [email, setEmail] = useState('')
  const [said, setSaid] = useState('')
  useTitle(q.data ? `${t('thank_you_for_your_support')} – ${q.data.nowplaying.station.name}` : '')
  const found = (x: Perk) => {
    keepCode(short, x.code)
    setPerk(x)
    setSaid('')
  }
  useEffect(() => {
    if (!given || !gives) return
    setParams({}, { replace: true }) // it is not left in the address
    let n = 0
    let timer = 0
    const ask = () =>
      void api.post<Perk>(`/public/${short}/supporter/find`, { ref: given }).then(
        (x) => (found(x), setWaiting(false)),
        () => (++n < 20 ? (timer = window.setTimeout(ask, 4000)) : setWaiting(false)), // the service tells it a little later
      )
    ask()
    return () => clearTimeout(timer)
  }, [given, !!gives]) // eslint-disable-line
  if (q.error) return <Missing />
  if (!q.data) return <div className="min-h-dvh" aria-busy />
  const send = (body: object, then: (x: Perk) => void) => (setSaid(''), void api.post<Perk>(`/public/${short}/supporter/find`, body).then(then, (e) => setSaid(say(e))))
  return (
    <main className="mx-auto grid max-w-xl gap-6 p-5 sm:py-12">
      <style>{`:root{--c-brand:${readable(q.data.branding.accent, '#000000', '#ffffff')}}@media screen{.dark{--c-brand:${readable(q.data.branding.accent, '#ffffff', '#15262a')}}}`}</style>
      <h1 className="wide text-2xl font-extrabold text-balance">{t('thank_you_for_your_support')}</h1>
      {!gives ? (
        <p>{t('this_station_gives_no_codes')}</p>
      ) : perk ? (
        <MyCode perk={perk} />
      ) : waiting ? (
        <p role="status">{t('we_are_waiting_for_the_news_of_your_gift')}</p>
      ) : (
        <>
          <form
            className="grid gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              send({ ref }, found)
            }}
          >
            <label className="grid gap-1 font-semibold">
              {t('the_number_of_the_payment')}
              <input required minLength={10} maxLength={200} value={ref} onChange={(e) => setRef(e.target.value)} autoComplete="off" spellCheck={false} className={input} aria-describedby="ref-help" />
            </label>
            <p id="ref-help" className="text-sm text-muted">
              {t('it_is_in_the_receipt')}
            </p>
            <button className={button}>{t('show_my_code')}</button>
          </form>
          {gives.mail && (
            <form
              className="grid gap-3 border-t border-line pt-6"
              onSubmit={(e) => {
                e.preventDefault()
                send({ email }, () => setSaid(t('if_you_gave_with_it_the_code_is_coming')))
              }}
            >
              <label className="grid gap-1 font-semibold">
                {t('or_the_email_you_gave_with')}
                <input required type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" className={input} />
              </label>
              <button className={button}>{t('send_me_the_code')}</button>
            </form>
          )}
        </>
      )}
      <p role="status" className="font-medium empty:hidden">
        {said}
      </p>
      <Link to={`/${short}`} className="justify-self-start font-semibold underline underline-offset-4">
        {t('go_and_listen')}
      </Link>
    </main>
  )
}
