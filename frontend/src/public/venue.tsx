import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { btn } from '@/ui'

/** There is an evening with an audience, and who listens from home is welcome too. */
export const VenueInvite = ({ short }: { short: string }) => (
  <section className="mb-12 flex flex-wrap items-center justify-between gap-4 rounded-panel border-2 border-brand p-5">
    <div className="min-w-0">
      <h2 className="wide text-xl font-extrabold">{t('an_evening_with_an_audience')}</h2>
      <p>{t('you_can_take_part_from_home')}</p>
    </div>
    <Link to={`/${short}/here`} className={btn('primary')}>
      {t('take_part')}
    </Link>
  </section>
)
