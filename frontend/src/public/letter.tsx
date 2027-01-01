import { useQuery } from '@tanstack/react-query'
import { Mail } from 'lucide-react'
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useTitle } from '@/ui'
import { readable } from './color'
import { say } from './data'

const button = 'inline-flex min-h-11 items-center justify-self-start rounded-ctl bg-brand px-5 font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'

/** On the page of the station: who wants the letter leaves an address. */
export function LetterForm({ short }: { short: string }) {
  const [email, setEmail] = useState('')
  const [said, setSaid] = useState('')
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const send = async () => {
    setBusy(true)
    setSaid('')
    await api.post(`/public/${short}/letter`, { email }).then(
      () => setDone(true),
      (e) => setSaid(say(e)),
    )
    setBusy(false)
  }
  return (
    <section aria-labelledby="letter" className="mt-12 grid gap-3 rounded-panel border border-line p-5 @min-[40rem]:p-6">
      <h2 id="letter" className="flex items-center gap-2 text-lg font-extrabold">
        <Mail className="size-5" aria-hidden />
        {t('our_weekly_letter')}
      </h2>
      <p className="text-muted">{t('what_is_new_once_a_week')}</p>
      {!done && (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          <label className="grid min-w-0 flex-1 basis-64 gap-1 font-semibold">
            {t('your_email')}
            <input required type="email" maxLength={200} value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" className="min-h-11 rounded-ctl border border-line bg-surface px-3 font-normal text-ink" />
          </label>
          <button disabled={busy} className={button}>
            {t('send_it_to_me')}
          </button>
        </form>
      )}
      <p role="status" className="font-medium empty:hidden">
        {done ? t('open_the_email_to_confirm') : said}
      </p>
    </section>
  )
}

/** Where the links of the mails lead: to say yes, and to stop. Opening it changes nothing, because some mail programs open every link. */
export function LetterPage() {
  const { station: short = '', key = '' } = useParams()
  const path = `/public/${short}/letter/${key}`
  const q = useQuery({ queryKey: ['letter', short, key], queryFn: () => api.get<{ station: string; accent: string; on: boolean; email: string }>(path), retry: false, staleTime: Infinity })
  const [end, setEnd] = useState<'yes' | 'no' | null>(null)
  const [said, setSaid] = useState('')
  const d = q.data
  useTitle(d ? `${t('our_weekly_letter')} – ${d.station}` : '')
  if (q.isLoading) return <div className="min-h-dvh" aria-busy />
  const go = (stop: boolean) =>
    void api.post(path + (stop ? '/stop' : '')).then(
      () => (setSaid(''), setEnd(stop ? 'no' : 'yes')),
      (e) => setSaid(say(e)),
    )
  return (
    <main className="mx-auto grid max-w-xl gap-5 p-5 sm:py-12">
      {d && <style>{`:root{--c-brand:${readable(d.accent, '#000000', '#ffffff')}}@media screen{.dark{--c-brand:${readable(d.accent, '#ffffff', '#15262a')}}}`}</style>}
      <h1 className="wide text-2xl font-extrabold text-balance">{d ? t('the_weekly_letter_of_station', { station: d.station }) : t('our_weekly_letter')}</h1>
      <p role="status">{!d ? t('this_link_is_over') : end === 'yes' ? t('done_it_arrives_once_a_week') : end === 'no' ? t('done_it_does_not_arrive_any_more') : d.on ? t('it_arrives_to_address', { address: d.email }) : t('do_you_want_it_at_address', { address: d.email })}</p>
      {d && !end && (
        <div className="flex flex-wrap gap-3">
          <button type="button" className={button} onClick={() => go(d.on)}>
            {d.on ? t('stop_the_letter') : t('yes_i_want_it')}
          </button>
          {!d.on && (
            <button type="button" className="min-h-11 font-semibold underline underline-offset-4" onClick={() => go(true)}>
              {t('no_forget_my_address')}
            </button>
          )}
        </div>
      )}
      {said && (
        <p role="alert" className="font-medium">
          {said}
        </p>
      )}
      <Link to={`/${short}`} className="justify-self-start font-semibold underline underline-offset-4">
        {t('go_and_listen')}
      </Link>
    </main>
  )
}
