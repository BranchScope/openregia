import { Heart } from 'lucide-react'
import { money, listed } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { PublicGoal, Thanks } from '@/lib/types'

const words = (x: Thanks) => {
  const amount = x.amount ? money(x.amount, x.currency) : ''
  if (!x.name) return amount ? t('thank_you_to_who_gave_amount', { amount }) : t('thank_you_to_who_gave')
  return amount ? t('thank_you_name_amount', { name: x.name, amount }) : t('thank_you_name', { name: x.name })
}

/** What the station needs money for, how far it is, and who already gave. */
export function Goal({ g, thanks }: { g: PublicGoal; thanks: Thanks | null }) {
  const share = g.target > 0 ? Math.min(1, g.got / g.target) : 0
  return (
    <section aria-labelledby="goal" className="mb-12 grid gap-4 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
        <header className="grid min-w-0 flex-1 basis-72 gap-1">
          <h2 id="goal" className="wide text-xl leading-snug font-extrabold text-balance break-words">
            {g.title}
          </h2>
          <p className="num font-medium">
            {g.target > 0 ? (g.got >= g.target ? t('goal_reached') : t('amount_to_go', { amount: money(g.target - g.got, g.currency) })) : g.got > 0 && t('amount_collected', { amount: money(g.got, g.currency) })}
          </p>
        </header>
        {g.link && (
          <a href={g.link} target="_blank" rel="noopener noreferrer nofollow" className="inline-flex min-h-11 items-center gap-2 rounded-ctl bg-brand px-5 font-semibold text-on-brand hover:brightness-95">
            <Heart className="size-4" />
            {t('give_something')}
          </a>
        )}
      </div>
      {g.target > 0 && (
        <div>
          <div role="meter" aria-labelledby="goal" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)} className="h-4 overflow-hidden rounded-full bg-brand-soft">
            <div className="h-full rounded-full bg-brand transition-[width] duration-700" style={{ width: `${share * 100}%` }} />
          </div>
          <p className="num mt-1.5 flex justify-between text-sm text-muted">
            <span>{money(g.got, g.currency)}</span>
            <span>{money(g.target, g.currency)}</span>
          </p>
        </div>
      )}
      <p role="status" className={thanks ? 'rounded-ctl bg-brand-soft px-4 py-3 text-lg font-bold break-words' : 'sr-only'}>
        {thanks && words(thanks)}
      </p>
      {!!g.names.length && <p className="text-sm break-words text-muted">{t('thanks_to_names', { names: listed(g.names) })}</p>}
    </section>
  )
}
