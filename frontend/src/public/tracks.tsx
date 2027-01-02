import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { dayShort, wall } from '@/lib/format'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import { Art, CopyText, confirm, cx, toast } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { Again } from './blocks'
import { say, useExtras, usePub } from './data'
import { HeartButton, openList, useHearts } from './hearts'
import { Missing } from './page'
import { Bar } from './player'
import { storyYear } from './story-scenes'
import { forgetTally } from './tally'
import { dress, useFont } from './themes'
import { MyYear } from './year'

const solid = 'min-h-11 justify-self-start rounded-ctl bg-brand px-4 text-sm font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'
const outline = 'inline-flex min-h-11 items-center gap-2 justify-self-start rounded-ctl border border-line px-4 text-sm font-semibold hover:border-ink'

/** The tracks somebody left a heart on. The key of the list is after the #: browsers do not send that part to anybody. */
export function MyTracks() {
  const short = useParams().station!
  const { hash } = useLocation()
  const asked = Number(useSearchParams()[0].get('year'))
  const nav = useNavigate()
  const pub = usePub(short)
  const [r] = useRadio()
  const h = useHearts(short)
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  const st = pub.data?.nowplaying.station
  useEffect(() => void (st && (document.title = `${t('my_tracks')} – ${st.name}`)), [st?.name]) // eslint-disable-line
  const key = hash.slice(1)
  const other = key && key !== h.mine.key ? key : '' // the list of another device, or of another person
  const q = useQuery({ queryKey: ['pub', short, 'hearts', other], enabled: !!other, retry: false, queryFn: () => openList(short, other) })
  const [busy, setBusy] = useState(false)
  if (pub.error && !pub.data) return <Missing why={pub.error} />
  if (!pub.data || !st || (other && q.isPending)) return <div className="min-h-dvh" aria-busy />
  if (!pub.data.hearts && !key && !h.mine.key) return <Missing />
  const rows = other ? q.data : h.mine.rows
  const act = (f: () => Promise<unknown>) => async () => {
    setBusy(true)
    try {
      await f()
    } catch (e) {
      toast(say(e), 'error')
    }
    setBusy(false)
  }
  const here = `/${short}/my-tracks`
  const year = asked || storyYear(wall(new Date(), st.timezone))
  const list = other || h.mine.key
  const drop = async () => {
    if (!(await confirm({ title: t('delete_all_these_tracks'), body: t('they_disappear_from_every_device'), action: t('delete_everything'), danger: true }))) return
    await h.drop(list)
    if (!other) forgetTally(short)
    nav(here, { replace: true })
    toast(t('your_list_is_deleted'))
  }
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-3xl gap-3 px-5 py-8 sm:px-8">
          <Link to={`/${short}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          <h1 className="wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold">{t('my_tracks')}</h1>
          <p className="max-w-[60ch]">{t('the_tracks_you_left_a_heart_on')}</p>
        </div>
      </header>
      <main className="mx-auto grid max-w-3xl gap-8 px-5 py-8 sm:px-8">
        {!pub.data.hearts && <p className="rounded-ctl bg-sunken px-4 py-3 text-sm">{t('the_station_turned_this_off')}</p>}
        {other && (
          <section className="grid gap-3 rounded-panel bg-brand-soft p-5">
            {!rows ? (
              <p>{(q.error as any)?.status === 404 ? t('this_list_is_not_there_any_more') : say(q.error)}</p>
            ) : (
              <>
                <p>{h.mine.rows.length ? plural(h.mine.rows.length, 'this_list_comes_from_elsewhere_and_n_here') : t('this_list_comes_from_elsewhere')}</p>
                <button
                  className={solid}
                  disabled={busy}
                  onClick={act(async () => {
                    await h.join(other)
                    nav(here, { replace: true })
                  })}
                >
                  {h.mine.rows.length ? t('put_them_together_here') : t('keep_it_on_this_device_too')}
                </button>
              </>
            )}
            <Link to={here} replace className="min-h-9 justify-self-start text-sm font-semibold underline underline-offset-4">
              {t('see_my_own_tracks')}
            </Link>
          </section>
        )}
        {!!year && !other && !!h.mine.key && <MyYear short={short} name={st.name} tz={st.timezone} year={year} rows={h.mine.rows} />}
        {!rows?.length ? (
          !other && (
            <div className="grid gap-4">
              <p className="max-w-[60ch] text-lg">{t('press_the_heart_next_to_a_track')}</p>
              <Link to={`/${short}`} className={cx(solid, 'inline-flex items-center')}>
                {t('go_to_the_station')}
              </Link>
            </div>
          )
        ) : (
          <ol className="grid">
            {rows.map((s) => (
              <li key={s.song_id} className="flex items-center gap-3 border-b border-line py-2.5 first:border-t">
                <Art src={s.art} className="size-12 rounded-ctl" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-semibold">{s.title || t('untitled')}</span>
                  <span className="block truncate text-sm text-muted">{s.artist}</span>
                </span>
                <span className="num text-sm whitespace-nowrap text-muted max-sm:hidden">{dayShort(s.at, st.timezone)}</span>
                {s.play && <Again short={short} id={s.play} song={s} download={pub.data!.on_demand_download} />}
                {!other && <HeartButton short={short} song={s} />}
              </li>
            ))}
          </ol>
        )}
        {!!list && !!rows && (
          <>
            {!other && <Elsewhere short={short} list={list} />}
            <section className="grid gap-3">
              <h2 className="wide text-xl font-extrabold">{t('delete_everything')}</h2>
              <p className="max-w-[65ch] text-muted">{t('what_is_kept_of_my_tracks')}</p>
              <button className={outline} disabled={busy} onClick={act(drop)}>
                <Trash2 className="size-4" />
                {t('delete_my_tracks')}
              </button>
            </section>
          </>
        )}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

/** The private link, and the square a phone can read. */
function Elsewhere({ short, list }: { short: string; list: string }) {
  const [open, setOpen] = useState(false)
  const q = useQuery({ queryKey: ['pub', short, 'hearts-link', list], enabled: open, retry: 1, queryFn: () => api.post<{ url: string; image: string }>(`/public/${short}/hearts/link`, { key: list }) })
  return (
    <section className="grid gap-3">
      <h2 className="wide text-xl font-extrabold">{t('open_it_on_another_device')}</h2>
      <p className="max-w-[65ch] text-muted">{t('whoever_has_the_link_sees_your_list')}</p>
      {!open ? (
        <button className={outline} onClick={() => setOpen(true)}>
          {t('show_the_private_link')}
        </button>
      ) : q.data ? (
        <div className="grid grid-cols-1 gap-3">
          <img src={q.data.image} alt={t('qr_code_of_the_link')} className="size-44 rounded-ctl bg-white p-2" />
          <CopyText text={q.data.url} label={t('copy_the_link')} />
        </div>
      ) : (
        q.error && <p role="alert">{say(q.error)}</p>
      )}
    </section>
  )
}
