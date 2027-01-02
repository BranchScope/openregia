import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { date, dateTime } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useDark } from '@/lib/theme'
import { usePub } from '@/public/data'
import { Missing } from '@/public/page'
import { dress, useFont } from '@/public/themes'
import { Art, Button, ErrorBox, Loading, Notice, Overlays, cx, useAction } from '@/ui'
import { Preferences } from '@/ui/preferences'

interface Person {
  id: number
  name: string
  bio: string
  link: string
  art_at: number
  episodes: { id: number; podcast: number; title: string; show: string; date: string }[]
}
const long = (d: string) => date(d, { day: 'numeric', month: 'long', year: 'numeric' })

/** What the page of a person says, also before it is public. */
function About({ short, p, heading }: { short: string; p: Person; heading: 'h2' | 'h3' }) {
  const H = heading
  return (
    <>
      {p.bio && <p className="max-w-[68ch] leading-relaxed whitespace-pre-line wrap-anywhere">{p.bio}</p>}
      {p.link && (
        <a href={p.link} target="_blank" rel="noopener noreferrer nofollow" className="w-fit font-semibold underline underline-offset-4 wrap-anywhere">
          {p.link.replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '')}
        </a>
      )}
      <section>
        <H className="text-lg font-bold">{t('their_episodes')}</H>
        <ul className="mt-2 grid">
          {p.episodes.map((e) => (
            <li key={e.id} className="border-t border-line">
              <Link to={`/${short}/podcast/${e.podcast}`} className="grid gap-0.5 py-3.5 hover:underline hover:underline-offset-4">
                <span className="font-semibold wrap-anywhere">{e.title}</span>
                <span className="text-sm text-muted">
                  {e.show}, {long(e.date)}
                </span>
              </Link>
            </li>
          ))}
          {!p.episodes.length && <li className="text-muted">{t('no_episode_of_theirs_is_out_yet')}</li>}
        </ul>
      </section>
    </>
  )
}

/** The page of somebody who came to the microphone. It is there when the station and the person both want it. */
export function PersonOpen() {
  const { station, id } = useParams()
  const pub = usePub(station!)
  const q = useQuery({ queryKey: ['pub', station, 'person', id], queryFn: () => api.get<Person>(`/public/${station}/people/${id}`) })
  const p = q.data
  useEffect(() => void (p && (document.title = p.name)), [p?.name]) // eslint-disable-line
  const theme = dress(pub.data?.theme, pub.data?.branding?.accent ?? '', useDark())
  useFont(theme.font)
  if (q.error && !p) return <Missing why={q.error} />
  if (!p) return <div className="min-h-dvh" aria-busy />
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-16', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {pub.data?.nowplaying.station.name ?? t('back_to_the_station')}
          </Link>
          <div className="flex flex-wrap items-center gap-6">
            {p.art_at > 0 && <Art src={`/api/public/${station}/people/${p.id}/photo?at=${p.art_at}`} className="size-36 rounded-full shadow-xl" />}
            <h1 className="wide min-w-0 flex-1 basis-64 text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold wrap-anywhere">{p.name}</h1>
          </div>
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
        <About short={station!} p={p} heading="h2" />
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
    </div>
  )
}

interface Mine {
  station: string
  page: Person
  photo: string
  yes: string | null
  no: string | null
}

/** The private page of a person: what their page would say, and a yes or a no that they can change when they want. */
export function MyPage() {
  const short = useParams().station!
  const [code] = useState(() => location.hash.slice(1))
  const [a, setA] = useState<Mine | null>(null)
  const [error, setError] = useState<unknown>(null)
  const { busy, run } = useAction()
  useEffect(() => void (document.title = t('a_page_about_you')), [])
  // Not in the address: that ends up in the logs.
  useEffect(() => void api.post<Mine>(`/public/${short}/my-page`, { code }).then(setA, setError), [short, code])
  const say = (yes: boolean) => run(yes ? 'yes' : 'no', async () => setA(await api.post<Mine>(`/public/${short}/my-page/answer`, { code, yes })))
  return (
    <main className="mx-auto grid min-h-dvh max-w-xl content-start gap-6 px-5 py-8">
      <header className="flex items-center gap-4">
        <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
        <h1 className="wide min-w-0 text-2xl leading-tight font-extrabold">{t('a_page_about_you')}</h1>
      </header>
      {error ? (
        <ErrorBox error={error} />
      ) : !a ? (
        <Loading />
      ) : (
        <>
          <p>{t('a_page_about_you_intro', { station: a.station })}</p>
          <section aria-label={t('this_is_how_it_would_be')} className="grid gap-4 rounded-panel border border-line p-5">
            <div className="flex items-center gap-4">
              {a.photo && <img src={a.photo} alt="" className="size-20 rounded-full object-cover" />}
              <h2 className="text-xl font-extrabold wrap-anywhere">{a.page.name}</h2>
            </div>
            <About short={short} p={a.page} heading="h3" />
          </section>
          {a.yes ? (
            <Notice tone="brand">
              {t('you_said_yes_on', { date: dateTime(a.yes) })}{' '}
              <Link className="font-semibold underline underline-offset-4" to={`/${short}/person/${a.page.id}`}>
                {t('open_the_page')}
              </Link>
            </Notice>
          ) : (
            a.no && <Notice>{t('you_said_no_on', { date: dateTime(a.no) })}</Notice>
          )}
          <div className="flex flex-wrap gap-3">
            {!a.yes && (
              <Button variant="primary" busy={busy === 'yes'} onClick={() => void say(true)}>
                {t('yes_publish_it')}
              </Button>
            )}
            {(!a.no || a.yes) && (
              <Button variant={a.yes ? 'danger' : undefined} busy={busy === 'no'} onClick={() => void say(false)}>
                {t(a.yes ? 'take_my_page_away' : 'no_thanks')}
              </Button>
            )}
          </div>
          <p className="text-note text-muted">{t('keep_this_address_to_change_your_mind')}</p>
        </>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
      <Overlays />
    </main>
  )
}
