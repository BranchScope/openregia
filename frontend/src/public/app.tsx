import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Download } from 'lucide-react'
import { useEffect } from 'react'
import { Link, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useDark } from '@/lib/theme'
import { cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { apple } from './alerts'
import { usePub } from './data'
import { Missing } from './page'
import { dress, useFont } from './themes'

interface Offer {
  name: string
  version: number
  code: number
  size: number
  play_url: string
  apple_url: string
}

/** Where people get the app of the station. */
export function PublicApp() {
  const station = useParams().station!
  const pub = usePub(station)
  const q = useQuery({ queryKey: ['pub', station, 'app'], queryFn: () => api.get<Offer>(`/public/${station}/app`) })
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  const d = q.data
  useEffect(() => void (d && (document.title = d.name)), [d?.name]) // eslint-disable-line
  if (q.error || pub.error) return <Missing />
  if (!pub.data || !d) return <div className="min-h-dvh" aria-busy />
  const android = /Android/.test(navigator.userAgent)
  const iphone = apple()
  const big = 'inline-flex min-h-12 items-center justify-center gap-2 rounded-full bg-(--c-on-brand) px-6 text-lg font-bold text-brand transition hover:scale-[1.02] motion-reduce:transition-none'
  return (
    <div style={theme.style} className={cx('themed min-h-dvh', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-3xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {pub.data.nowplaying.station.name}
          </Link>
          <div className="flex flex-wrap items-center gap-6">
            <img src={here(`/api/public/${station}/app/icon?v=${d.code}`)} alt="" className="size-28 rounded-[22%] shadow-xl" />
            <div className="grid min-w-0 flex-1 basis-56 gap-1">
              <h1 className="wide text-[clamp(1.7rem,5vw,2.8rem)] leading-tight font-extrabold text-balance break-words">{d.name}</h1>
              <p className="font-medium">{t('the_radio_with_the_screen_off')}</p>
            </div>
          </div>
          <div className="flex flex-wrap gap-3">
            {d.play_url && !iphone && (
              <a className={big} href={d.play_url}>
                Google Play
              </a>
            )}
            {d.apple_url && !android && (
              <a className={big} href={d.apple_url}>
                App Store
              </a>
            )}
            {!iphone && (
              <a className={big} href={here(`/api/public/${station}/app/android.apk`)} download>
                <Download className="size-5" /> {d.play_url ? t('download_the_file') : android ? t('get_the_app') : t('app_for_android')}
              </a>
            )}
          </div>
        </div>
      </header>
      <main className="mx-auto grid max-w-3xl gap-6 px-5 py-8 leading-relaxed sm:px-8">
        {iphone && !d.apple_url && <p className="text-lg">{t('there_is_no_app_for_iphone_yet')}</p>}
        {!iphone && (
          <section className="grid gap-3">
            <h2 className="wide text-xl font-extrabold">{t('how_to_install_it')}</h2>
            <ol className="grid list-decimal gap-2 pl-5">
              <li>{t('install_step_download')}</li>
              <li>{t('install_step_open')}</li>
              <li>{t('install_step_allow')}</li>
            </ol>
            <p className="text-sm text-muted">{t('version_and_size', { version: d.version, size: bytes(d.size) })}</p>
          </section>
        )}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
    </div>
  )
}
