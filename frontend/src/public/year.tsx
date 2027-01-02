import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { wall } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import { cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { useExtras, usePub } from './data'
import type { Kept } from './hearts'
import { Missing } from './page'
import { Bar } from './player'
import { Picture, Scenes } from './story'
import { mineOf, minePoster, mineScenes, stationPoster, stationScenes } from './story-scenes'
import type { Year } from './story-scenes'
import { forgetTally, tallies } from './tally'
import { dress, useFont } from './themes'

/** The year of a station, for everybody: only what the station decided to tell. */
export function YearPage() {
  const { station, year } = useParams()
  const short = station!
  const pub = usePub(short)
  const [r] = useRadio()
  const q = useQuery({ queryKey: ['pub', short, 'year', year], retry: 1, staleTime: 300_000, queryFn: () => api.get<{ story: Year; words: string }>(`/public/${short}/year/${Number(year)}`) })
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  const st = pub.data?.nowplaying.station
  const title = st && q.data ? t('the_year_of_station', { year: q.data.story.year, station: st.name }) : ''
  useEffect(() => void (title && (document.title = title)), [title])
  if ((q.error && !q.data) || (pub.error && !pub.data)) return <Missing why={q.error ?? pub.error} />
  if (!q.data || !pub.data || !st) return <div className="min-h-dvh" aria-busy />
  const { story, words } = q.data
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-3xl gap-3 px-5 py-8 sm:px-8">
          <Link to={`/${short}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          <h1 className="wide text-[clamp(1.9rem,6vw,3.5rem)] leading-tight font-extrabold break-words">{title}</h1>
          {words && <p className="max-w-[60ch] text-lg whitespace-pre-line">{words}</p>}
        </div>
      </header>
      <main className="mx-auto grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-10 px-5 py-10 sm:px-8">
        <Scenes scenes={stationScenes(story)} />
        <Picture poster={stationPoster(story, st.name)} short={short} />
        {pub.data.hearts && (
          <p>
            <Link to={`/${short}/my-tracks?year=${story.year}`} className="font-semibold underline underline-offset-4">
              {t('and_yours_it_is_in_my_tracks')}
            </Link>
          </p>
        )}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

/** The year of who listens, from their hearts and from what this browser counted. The station does not see it. */
export function MyYear({ short, name, tz, year, rows }: { short: string; name: string; tz?: string; year: number; rows: Kept[] }) {
  const [open, setOpen] = useState(false)
  const [all, setAll] = useState(() => tallies(short))
  const m = mineOf(rows, all, year, (at) => wall(new Date(at), tz))
  const scenes = mineScenes(m, name, tz)
  if (!scenes.length) return null
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-6 rounded-panel bg-brand-soft p-5 sm:p-7">
      <div className="grid gap-1.5">
        <h2 className="wide text-2xl font-extrabold">{t('your_year_with_station', { year, station: name })}</h2>
        <p className="max-w-[60ch] text-sm">{t('your_year_is_made_here')}</p>
      </div>
      {!open ? (
        <button type="button" className="min-h-11 justify-self-start rounded-ctl bg-brand px-4 text-sm font-semibold text-on-brand hover:brightness-95" onClick={() => setOpen(true)}>
          {t('see_your_year')}
        </button>
      ) : (
        <>
          <Scenes scenes={scenes} />
          <Picture poster={minePoster(m, year, name)} short={short} />
          {m.tally && (
            <div className="grid justify-items-start gap-2 border-t border-line pt-4 text-sm">
              <p className="max-w-[60ch]">{t('the_time_is_counted_by_this_browser')}</p>
              <button
                type="button"
                className="min-h-9 font-semibold underline underline-offset-4"
                onClick={() => {
                  forgetTally(short)
                  setAll([])
                }}
              >
                {t('forget_how_long_i_listened')}
              </button>
            </div>
          )}
        </>
      )}
    </section>
  )
}
