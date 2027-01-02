import { Ticket } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { day, money } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { copy } from '@/ui'
import { say } from './data'
import { keepCode } from './perk'
import type { Perk } from './perk'

export interface Gives {
  least: number
  currency: string
  days: number
  no_ads: boolean
  quality: boolean
  mail: boolean
}

const button = 'inline-flex min-h-11 items-center gap-2 rounded-ctl bg-brand px-5 font-semibold text-on-brand hover:brightness-95'
const link = 'min-h-9 font-semibold underline underline-offset-4'
export const spaced = (code: string) => code.replace(/(.{4})(?=.)/g, '$1-')

/** The code of somebody, with what it is for and the address for a radio. */
export function MyCode({ perk }: { perk: Perk }) {
  const [done, setDone] = useState(false)
  return (
    <div className="grid gap-3">
      <p className="num text-2xl font-extrabold tracking-wide">{spaced(perk.code)}</p>
      <p>{perk.good ? [perk.no_ads && t('you_hear_music_instead_of_ads'), perk.until && t('it_is_good_until', { day: day(perk.until) })].filter(Boolean).join(' ') : t('this_code_is_over')}</p>
      <p className="text-sm text-muted">{t('for_a_radio_or_an_app_use', { address: '' })}</p>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <code className="min-w-0 rounded-ctl bg-brand-soft px-3 py-2 text-sm break-all">{new URL(perk.address, location.origin).href}</code>
        <button type="button" className={link} onClick={() => void copy(new URL(perk.address, location.origin).href).then(() => setDone(true))}>
          {done ? t('copied') : t('copy')}
        </button>
      </p>
      <p className="text-sm text-muted">{t('it_is_only_yours')}</p>
    </div>
  )
}

/** On the page of the station: what who gives receives, and where to write the code. */
export function Supporter({ short, gives, perk }: { short: string; gives: Gives; perk: Perk | null }) {
  const [open, setOpen] = useState(false)
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState('')
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLElement>(null)
  /** The button that was pressed goes away: who uses the keyboard goes on from here. */
  const turn = (v: boolean) => (setOpen(v), box.current?.focus())
  const send = async () => {
    setBusy(true)
    setWrong('')
    await api.post<Perk>(`/public/${short}/supporter`, { code }).then(
      (x) => (keepCode(short, x.code), turn(false)),
      (e) => setWrong(say(e)),
    )
    setBusy(false)
  }
  return (
    <section ref={box} tabIndex={-1} aria-labelledby="supporter" className="mb-12 grid outline-none gap-3 rounded-panel border border-line p-5 @min-[40rem]:p-6">
      <h2 id="supporter" className="flex items-center gap-2 text-lg font-extrabold">
        <Ticket className="size-5" aria-hidden />
        {perk ? t('thank_you_for_your_support') : t('for_who_supports_us')}
      </h2>
      {perk && !open ? (
        <>
          <p>{perk.good ? [perk.no_ads && t('you_hear_music_instead_of_ads'), perk.until && t('it_is_good_until', { day: day(perk.until) })].filter(Boolean).join(' ') : t('this_code_is_over')}</p>
          <p className="flex flex-wrap gap-x-6 text-sm">
            <button type="button" className={link} onClick={() => turn(true)}>
              {t('show_my_code')}
            </button>
            <button type="button" className={link} onClick={() => (keepCode(short, ''), turn(false))}>
              {t('forget_it_on_this_device')}
            </button>
          </p>
        </>
      ) : perk ? (
        <>
          <MyCode perk={perk} />
          <p>
            <button type="button" className={link} onClick={() => turn(false)}>
              {t('close')}
            </button>
          </p>
        </>
      ) : (
        <>
          <p>{plural(gives.days, gives.no_ads && gives.quality ? 'who_gives_hears_no_ads_and_better' : gives.no_ads ? 'who_gives_hears_no_ads' : 'who_gives_hears_better', { amount: money(gives.least, gives.currency) })}</p>
          {open ? (
            <form
              className="grid gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                void send()
              }}
            >
              <label className="grid gap-1 font-semibold">
                {t('your_code')}
                <input autoFocus required value={code} onChange={(e) => setCode(e.target.value)} autoComplete="off" autoCapitalize="characters" spellCheck={false} maxLength={20} placeholder="ABCD-EFGH-JKLM" aria-describedby="supporter-says" className="num min-h-11 max-w-xs rounded-ctl border border-line bg-surface px-3 font-normal text-ink" />
              </label>
              <p id="supporter-says" role="status" className="text-sm empty:hidden">
                {wrong}
              </p>
              <p>
                <button type="submit" disabled={busy} className={button}>
                  {t('use_this_code')}
                </button>
              </p>
            </form>
          ) : (
            <p className="flex flex-wrap gap-x-6 text-sm">
              <button type="button" className={link} onClick={() => setOpen(true)}>
                {t('i_have_a_code')}
              </button>
              <Link to={`/${short}/thanks`} className={link}>
                {t('i_gave_and_have_no_code')}
              </Link>
            </p>
          )}
        </>
      )}
    </section>
  )
}
