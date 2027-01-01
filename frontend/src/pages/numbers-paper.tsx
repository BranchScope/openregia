import { Mail } from 'lucide-react'
import { country, date, int, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Clock, Figure, Figures, Part, Rule, devices, hours, share } from './month-paper'

export interface Numbers {
  from: string
  to: string
  zone: string
  days: number
  level: 'full' | 'anonymous' | 'none'
  listens: number
  few: boolean
  least: number
  seconds?: number
  mean?: number
  people?: number
  times?: number[]
  countries?: { name: string; people: number }[]
  cities?: { name: string; people: number }[]
  devices?: { name: string; people: number; seconds: number }[]
  podcasts?: { name: string; episodes: number; new: number; seconds: number; listens: number }[]
}

/** The station in numbers, for who may become a sponsor: on a screen, a phone and paper. */
export function NumbersPaper({ n, station, logo, words, contact, alone }: { n: Numbers; station: string; logo?: string; words: string; contact: string; alone?: boolean }) {
  const Title = alone ? 'h1' : 'h2'
  const last = new Date(Date.parse(n.to) - 3600_000).toISOString()
  const places = [...(n.cities ?? []), ...(n.countries ?? []).map((x) => ({ ...x, name: country(x.name) }))]
  const mail = /^\S+@\S+\.\S+$/.test(contact)
  const link = /^https?:\/\/\S+$/.test(contact)
  return (
    <article data-paper className="grid gap-7 rounded-panel bg-surface p-5 sm:p-8">
      <header className="flex items-center gap-4 border-b border-line pb-5">
        {logo && <img src={logo} alt="" className="size-14 shrink-0 rounded-ctl object-contain sm:size-16" />}
        <div className="min-w-0">
          <Title className="wide text-2xl leading-tight font-extrabold wrap-anywhere sm:text-3xl">{station}</Title>
          {n.days > 0 && <p className="text-muted">{t('from_day_to_day', { from: date(n.from, { day: 'numeric', month: 'long', timeZone: n.zone }), to: date(last, { day: 'numeric', month: 'long', year: 'numeric', timeZone: n.zone }) })}</p>}
        </div>
      </header>
      {words && <p className="max-w-prose whitespace-pre-line wrap-anywhere">{words}</p>}
      {!n.days ? (
        <p className="text-muted">{t('the_first_numbers_arrive_after_a_whole_day')}</p>
      ) : (
        <>
          {(!!n.seconds || !!n.people) && (
            <Figures>
              {!!n.seconds && (
                <Figure label={t('hours_listened')} value={hours(n.seconds)}>
                  <p>{t('hours_a_day', { hours: hours(n.seconds / n.days) })}</p>
                </Figure>
              )}
              {!!n.people && <Figure label={n.level === 'full' ? t('different_people') : t('people_a_day_on_average')} value={int(n.people)} />}
              {!!n.mean && <Figure label={t('how_long_a_listen_lasts')} value={span(n.mean)} />}
            </Figures>
          )}
          {n.few && <p className="text-sm text-muted">{t('too_few_people_to_say')}</p>}
          <div className="grid gap-7 sm:grid-cols-2 print:grid-cols-2">
            {n.times && (
              <Part title={t('at_what_time')}>
                <Clock hours={n.times} label={t('people_at_each_hour')} head={t('average_listeners')} />
              </Part>
            )}
            {places.length > 0 && (
              <Part title={t('where_they_listen')}>
                <ul className="grid gap-1.5 text-sm">
                  {places.map((x) => (
                    <li key={x.name} className="flex justify-between gap-4">
                      <span>{x.name}</span>
                      <span className="num shrink-0">{plural(x.people, 'n_people')}</span>
                    </li>
                  ))}
                </ul>
                <p className="mt-2 text-note text-muted">{t('places_with_less_than_n_people_are_left_out', { n: n.least })}</p>
              </Part>
            )}
            {!!n.devices?.length && (
              <Part title={t('what_they_listen_with')}>
                <ul className="grid gap-2.5 text-sm">
                  {n.devices.map((x) => (
                    <li key={x.name} className="grid gap-1">
                      <span className="flex justify-between gap-4">
                        <span>{devices[x.name] ?? x.name}</span>
                        <span className="num shrink-0">{share(x.seconds, n.devices!)}</span>
                      </span>
                      <Rule part={x.seconds / n.devices![0].seconds} />
                    </li>
                  ))}
                </ul>
              </Part>
            )}
            {!!n.podcasts?.length && (
              <Part title={t('podcasts')}>
                <ul className="grid gap-1.5 text-sm">
                  {n.podcasts.map((x) => (
                    <li key={x.name}>
                      <b className="wrap-anywhere">{x.name}</b>
                      <span className="block text-muted">{[x.listens > 0 && plural(x.listens, 'n_listens'), plural(x.episodes, 'n_episodes'), x.new > 0 && plural(x.new, 'n_in_these_days'), x.seconds > 0 && t('about_time_each', { time: span(x.seconds) })].filter(Boolean).join(', ')}</span>
                    </li>
                  ))}
                </ul>
              </Part>
            )}
          </div>
          <p className="text-note text-muted">{n.listens > 0 ? plural(n.listens, 'the_numbers_come_from_n_listens', { days: n.days }) : t('the_numbers_come_from_how_many_were_there', { days: n.days })}</p>
        </>
      )}
      {contact && (
        <p className="flex items-center gap-2 border-t border-line pt-5 font-semibold">
          <Mail className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 wrap-anywhere">{mail || link ? <a className="underline underline-offset-4" href={mail ? 'mailto:' + contact : contact} {...(link && { target: '_blank', rel: 'noopener noreferrer' })}>{contact}</a> : contact}</span>
        </p>
      )}
    </article>
  )
}
