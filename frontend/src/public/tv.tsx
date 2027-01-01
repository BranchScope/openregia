import { ChevronLeft } from 'lucide-react'
import { useEffect } from 'react'
import { Link, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { here } from '@/lib/api'
import { clock, dateTime, hour } from '@/lib/format'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import { cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { useExtras, usePub } from './data'
import { Missing } from './page'
import { Screen } from './player'
import { dress, useFont } from './themes'
import { useTv } from './tv-now'

/** The TV of the station, and what comes next. */
export function PublicTv() {
  const station = useParams().station!
  const pub = usePub(station)
  const q = useTv(station)
  const [, radio] = useRadio()
  const st = pub.data?.nowplaying.station
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  useEffect(() => void (st && (document.title = `${t('tv')} – ${st.name}`)), [st?.name]) // eslint-disable-line
  if (q.error || pub.error) return <Missing />
  if (!pub.data || !st || !q.data) return <div className="min-h-dvh" aria-busy />
  const d = q.data
  const [first, ...rest] = d.guide
  return (
    <div style={theme.style} className={cx('themed min-h-dvh', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-5xl gap-5 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          {d.on ? (
            <Screen url={here(`/hls/${station}/tv/live.m3u8`)} onSound={(on) => on && radio.stop()} />
          ) : (
            <p className="wide grid aspect-video place-content-center rounded-panel bg-black/30 p-6 text-center text-xl font-extrabold text-balance">
              {d.opens ? t('the_tv_starts_again_at', { when: dateTime(d.opens) }) : t('well_be_back_soon')}
            </p>
          )}
          {d.on && first && <h1 className="wide text-2xl leading-tight font-extrabold text-balance break-words">{first.title}</h1>}
        </div>
      </header>
      <main className="mx-auto grid max-w-5xl gap-4 px-5 py-8 sm:px-8">
        {!!rest.length && (
          <>
            <h2 className="wide text-xl font-extrabold">{t('coming_up')}</h2>
            <ol>
              {(d.on ? rest : d.guide).slice(0, 40).map((x, i) => (
                <li key={x.at + i} className="flex items-baseline gap-4 border-t border-line py-2.5">
                  <span className="num w-20 shrink-0 font-semibold">{hour(x.at)}</span>
                  <span className="min-w-0 flex-1 break-words">{x.title}</span>
                  <span className="num text-sm text-muted">{clock(x.seconds)}</span>
                </li>
              ))}
            </ol>
          </>
        )}
        <Preferences />
      </main>
    </div>
  )
}
