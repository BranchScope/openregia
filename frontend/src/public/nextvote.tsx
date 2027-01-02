import { Check } from 'lucide-react'
import { useEffect, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { clock } from '@/lib/format'
import { remember } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { Ballot } from '@/lib/types'
import { Art, cx } from '@/ui'
import { say } from './data'

/** The vote for the next track: it is on the page only while people can vote, and a moment after. */
export function NextVote({ short, b, skew, send }: { short: string; b: Ballot; skew: number; send?: (choice: number) => Promise<unknown> }) {
  const key = 'openregia-next-' + short
  const read = () => {
    const [id, n] = remember.read(key, '').split('|')
    return id === b.id ? Number(n) : -1
  }
  const [mine, setMine] = useState(read)
  const [msg, setMsg] = useState('')
  useEffect(() => (setMine(read()), setMsg('')), [b.id]) // eslint-disable-line
  const left = Math.max(0, (Date.parse(b.ends) - (useNow() + skew)) / 1000)
  const open = b.open && left > 0
  const vote = async (i: number) => {
    const was = mine
    setMine(i)
    setMsg('')
    try {
      await (send?.(i) ?? api.post(`/public/${short}/next-vote`, { id: b.id, choice: i }))
      remember.write(key, `${b.id}|${i}`)
    } catch (e) {
      setMine(was)
      setMsg(say(e))
    }
  }
  return (
    <section aria-labelledby="next-vote" className="mb-12 grid gap-4 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <header className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
        <h2 id="next-vote" className="wide text-xl font-extrabold">
          {b.winner >= 0 ? t('you_chose_the_next_track') : open ? t('choose_the_next_track') : t('the_vote_is_closed')}
        </h2>
        {open && <p className="num text-sm font-semibold text-muted">{t('you_can_vote_for_time', { time: clock(left) })}</p>}
      </header>
      <ol className="grid gap-2.5 @min-[48rem]:grid-cols-2">
        {b.choices.map((c, i) => {
          const share = b.total ? c.votes / b.total : 0
          return (
            <li key={i}>
              <button
                aria-pressed={mine === i}
                disabled={!open}
                onClick={() => void vote(i)}
                className={cx('relative isolate flex w-full items-center gap-3 overflow-hidden rounded-ctl border p-2.5 text-left transition', mine === i ? 'border-brand' : 'border-line enabled:hover:border-ink', b.winner >= 0 && b.winner !== i && 'opacity-50')}
              >
                <span className="absolute inset-y-0 left-0 -z-10 bg-brand-soft transition-[width] duration-700" style={{ width: `${share * 100}%` }} aria-hidden />
                <Art src={here(c.art)} className="size-13 rounded-ctl" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-bold">{c.title}</span>
                  <span className="block truncate text-sm">{c.artist}</span>
                </span>
                {mine === i && <Check className="size-5 shrink-0" aria-hidden />}
                <span className="num shrink-0 font-semibold">{Math.round(share * 100)}%</span>
              </button>
            </li>
          )
        })}
      </ol>
      {msg && (
        <p role="status" className="text-sm font-medium text-lamp">
          {msg}
        </p>
      )}
    </section>
  )
}
