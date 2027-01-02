import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import type { ComponentType, CSSProperties, ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { ApiError, api, here } from '@/lib/api'
import { useEase } from '@/lib/ease'
import { later } from '@/lib/later'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import type { Source } from '@/lib/radio'
import type { PublicMatch } from '@/lib/score'
import type { Ballot, Block as BlockData, Look, NowPlaying, PublicGoal, PublicQuiz, Thanks, Theme } from '@/lib/types'
import { cx } from '@/ui'
import { Block, Foot, History, Message, OnDemand, Others, Podcasts, Requests, Schedule, Shows } from './blocks'
import type { OthersData } from './blocks'
import { useCover } from './cover'
import { useCarryOn, useExtras, useLive, usePub, useSources, usualID } from './data'
import type { Pub } from './data'
import Classic from './looks/classic'
import { NextVote } from './nextvote'
import { Audition } from './audition'
import { Events } from './events'
import { EaseButton } from './easy'
import { Goal } from './goal'
import { usePerk, usePerked } from './perk'
import type { Perk } from './perk'
import type { Gives } from './supporter'
import { LiveMatch } from './match'
import { LanguageChoice } from './languages'
import { Quiz } from './quiz'
import { VenueInvite } from './venue'
import { Chart } from './chart'
import { usePast } from './past'
import { Bar, Screen } from './player'
import type { Hero } from './player'
import { films } from './film'
import { Stage } from './stage'
import { Wake } from './alarm'
import { LOOKS, dress, startingBlocks, useFont, FONTS } from './themes'

/** Nothing is at this address. While OpenRegia starts again the address is right: the page waits for it, then goes on. */
export function Missing({ why }: { why?: unknown }) {
  const qc = useQueryClient()
  const away = why instanceof ApiError && !(why.status >= 400 && why.status < 500)
  useEffect(() => {
    if (!away) return
    const timer = setInterval(async () => {
      const r = await fetch(location.pathname, { method: 'HEAD' }).catch(() => null)
      if (r && r.status < 500) void qc.refetchQueries({ type: 'active', predicate: (q) => q.state.status === 'error' })
    }, 5000 + Math.random() * 3000)
    return () => clearInterval(timer)
  }, [away]) // eslint-disable-line
  if (away)
    return (
      <main role="status" className="grid min-h-dvh place-content-center p-6 text-center font-semibold">
        {t('connection_lost_reconnecting')}
      </main>
    )
  return (
    <main className="grid min-h-dvh place-content-center gap-3 p-6 text-center">
      <h1 className="wide text-2xl font-extrabold">{t('this_station_doesnt_exist')}</h1>
      <p className="text-muted">{t('the_address_is_wrong')}</p>
      <Link to="/" className="font-semibold underline">
        {t('go_to_the_home_page')}
      </Link>
    </main>
  )
}

/** The player of each theme: only the one in use is downloaded. */
export const FILES = {
  dial: () => import('./looks/dial'),
  poster: () => import('./looks/poster'),
  cassette: () => import('./looks/cassette'),
  sky: () => import('./looks/sky'),
  sleeve: () => import('./looks/sleeve'),
}
const Room = later<{ short: string; src?: Source; low: boolean }>(() => import('./room'), 'Room')
const LetterForm = later<{ short: string }>(() => import('./letter'), 'LetterForm')
const Supporter = later<{ short: string; gives: Gives; perk: Perk | null }>(() => import('./supporter'), 'Supporter')
type Player = { h: Hero; video?: ReactNode }
/** If it does not arrive the station can still be heard, with the classic one. */
const player = (load: () => Promise<any>) => later<Player>(() => load().catch(() => ({ default: Classic })))
const PLAYERS: Record<Look, ComponentType<Player> & { get?: () => Promise<unknown> }> = {
  classic: Classic,
  dial: player(FILES.dial),
  poster: player(FILES.poster),
  cassette: player(FILES.cassette),
  sky: player(FILES.sky),
  sleeve: player(FILES.sleeve),
}

/** Brings the player and the letters of a theme before the page is shown. */
export const bring = (theme: Theme | Look) => {
  const x = dress(theme, '', false)
  return Promise.all([PLAYERS[x.look].get?.(), FONTS[x.font].load()])
}

export interface PageData {
  short: string
  home: boolean
  pub: Pub
  np: NowPlaying
  /** Between the clock of this device and the moment being heard, in milliseconds. */
  skew: number
  /** The same, for what happens live. */
  clock: number
  ballot?: Ballot | null
  quiz?: PublicQuiz | null
  goal?: PublicGoal | null
  match?: PublicMatch | null
  thanks?: Thanks | null
  perk?: Perk | null
  list: Source[]
  src?: Source
  pick: (id: string) => void
  rec?: OthersData
}
/** Everything the page of a station shows, kept up to date. */
export function usePage(short: string, home: boolean): { d?: PageData; error: unknown } {
  const q = usePub(short)
  const live = useLive(short, q.data?.nowplaying)
  const rec = useQuery({ queryKey: ['pub-others', short], enabled: !!q.data?.recommends, refetchInterval: 30_000, queryFn: () => api.get<OthersData>(`/public/${short}/recommended`) }).data
  const perk = usePerk(short, !!q.data?.gives)
  const mine = usePerked(live?.np, perk)
  const [list, src, pick] = useSources(mine)
  const seen = usePast(short, live && mine ? { ...live, np: mine } : undefined)
  return { error: q.data ? null : q.error, d: q.data && live && seen ? { short, home, pub: q.data, np: seen.np, skew: seen.skew, clock: live.skew, ballot: live.ballot, quiz: live.quiz, goal: live.goal, match: live.match, thanks: live.thanks, perk, list, src, pick, rec } : undefined }
}

/** One part of the page. Where there is nothing to show it is empty, or says why in the theme editor. */
export function BlockView({ x, d, empty = null }: { x: BlockData; d: PageData; empty?: ReactNode }) {
  const { pub, short, np } = d
  switch (x.kind) {
    case 'schedule':
      return <Schedule short={short} tz={np.station.timezone} title={x.title} empty={empty} />
    case 'about':
      return np.station.description ? (
        <Block title={x.title}>
          <p className="max-w-[65ch] text-lg leading-relaxed whitespace-pre-line">{np.station.description}</p>
        </Block>
      ) : (
        empty
      )
    case 'history':
      return np.history.length ? (
        <Block title={x.title || t('recently_played')}>
          <History np={np} again={pub.on_demand} download={pub.on_demand_download} hearts={pub.hearts} />
          <div className="flex flex-wrap gap-x-6 text-sm font-semibold underline underline-offset-4 empty:hidden">
            {pub.days && (
              <Link to={`/${short}/songs`} className="min-h-9">
                {t('what_song_was_that')}
              </Link>
            )}
            {pub.hearts && (
              <Link to={`/${short}/my-tracks`} className="min-h-9">
                {t('my_tracks')}
              </Link>
            )}
            {!!pub.year && (
              <Link to={`/${short}/year/${pub.year}`} className="min-h-9">
                {t('the_story_of_year', { year: pub.year })}
              </Link>
            )}
          </div>
        </Block>
      ) : (
        empty
      )
    case 'requests':
      return pub.requests ? (
        <Block id="requests" title={x.title || t('request_a_song')}>
          <Requests short={short} everybody={pub.dedications} />
        </Block>
      ) : (
        empty
      )
    case 'chart':
      return pub.chart ? <Chart short={short} tz={np.station.timezone} title={x.title} empty={empty} /> : empty
    case 'messages':
      return pub.messages ? (
        <Block id="messages" title={x.title || t('message_the_studio')}>
          <Message short={short} voice={pub.voice_messages} />
        </Block>
      ) : (
        empty
      )
    case 'shows':
      return pub.shows ? <Shows short={short} tz={np.station.timezone} title={x.title} empty={empty} /> : empty
    case 'events':
      return pub.events ? <Events short={short} tz={np.station.timezone} title={x.title} empty={empty} /> : empty
    case 'podcasts':
      return pub.podcasts ? <Podcasts short={short} title={x.title} empty={empty} /> : empty
    case 'ondemand':
      return pub.on_demand ? <OnDemand short={short} download={pub.on_demand_download} title={x.title} /> : empty
    case 'others':
      return <Others r={d.rec} title={x.title} empty={empty} />
    case 'text':
      return x.text || x.title ? (
        <Block title={x.title}>{x.text && <p className="max-w-[65ch] text-lg leading-relaxed whitespace-pre-line">{x.text}</p>}</Block>
      ) : (
        empty
      )
    case 'picture': {
      if (!x.image) return empty
      const img = <img src={here(`/api/public/${short}/picture/${x.image}`)} alt={x.link ? x.text || x.title : ''} className="w-full rounded-panel" />
      return (
        <Block title={x.title}>
          <figure className="grid gap-2">
            {x.link ? (
              <a href={x.link} target="_blank" rel="noreferrer">
                {img}
              </a>
            ) : (
              img
            )}
            {x.text && <figcaption className="text-sm text-muted">{x.text}</figcaption>}
          </figure>
        </Block>
      )
    }
    case 'link':
      return x.title && x.link ? (
        <div className="grid gap-2">
          <a href={x.link} target={/^http/.test(x.link) ? '_blank' : undefined} rel="noreferrer" className="wide grid min-h-16 place-items-center rounded-panel bg-brand px-6 py-4 text-center text-xl font-extrabold text-on-brand transition hover:brightness-95">
            {x.title}
          </a>
          {x.text && <p className="text-center text-sm text-muted">{x.text}</p>}
        </div>
      ) : (
        empty
      )
  }
}
export const blockGrid = 'grid grid-cols-1 items-start gap-x-14 gap-y-12 @min-[64rem]:grid-cols-2'
export const blockWidth = (x: BlockData) => cx('min-w-0', !x.half && '@min-[64rem]:col-span-2')

/** The page of a station wearing a theme. The editor passes its own way to lay out the parts. */
export function PageView({ d, theme: given, player, arrange, bar }: { d: PageData; theme: Theme | Look; player?: (p: ReactNode) => ReactNode; arrange?: (blocks: BlockData[]) => ReactNode; bar?: boolean }) {
  const { short, pub, np, rec } = d
  const b = pub.branding
  const [r, p] = useRadio()
  const top = useRef<HTMLElement>(null)
  const [away, setAway] = useState(false)
  const [watch, setWatch] = useState(false)
  const { contrast } = useEase()
  // The other looks are made of their colors: who needs the strongest ones gets the plain page, with the same parts.
  const theme = useMemo(() => (!bar || !contrast ? given : typeof given === 'object' ? { ...given, look: 'classic' as const, page: '' } : 'classic'), [given, bar, contrast])
  const sleeve = (typeof theme === 'object' ? theme.look : theme) === 'sleeve'
  const cover = useCover(sleeve ? here(np.now?.art ?? `/api/public/${short}/art/default`) : '')
  const night = useDark()
  const x = useMemo(() => dress(theme, b.accent, night, cover), [theme, b.accent, night, cover])
  const ready = useFont(x.font)
  const Player = PLAYERS[x.look]
  const blocks = x.blocks ?? startingBlocks(x.look, rec?.place)
  const has = (k: BlockData['kind']) => blocks.find((y) => y.kind === k)
  const jumps = [
    { id: 'requests', on: pub.requests, x: has('requests'), label: t('request_a_song') },
    { id: 'messages', on: pub.messages, x: has('messages'), label: t('message_the_studio') },
  ].flatMap((j) => (j.on && j.x ? { id: j.id, label: j.x.title || j.label } : []))
  useEffect(() => {
    if (!bar) return
    const root = document.documentElement.style // what shows when the page is pulled past its end
    root.setProperty('--c-bg', x.page)
    return () => void root.removeProperty('--c-bg')
  }, [x, bar])
  useEffect(() => {
    if (!bar) return
    const look = () => {
      const r = top.current?.getBoundingClientRect()
      setAway(!!r && r.bottom < r.height * 0.15) // the player has been scrolled past
    }
    look()
    addEventListener('scroll', look, { passive: true })
    addEventListener('resize', look)
    return () => {
      removeEventListener('scroll', look)
      removeEventListener('resize', look)
    }
  }, [bar])
  const sound = r.state !== 'off'
  const [loud, setLoud] = useState(false) // the video has its own sound: never both
  const heard = (on: boolean) => {
    if (on) p.stop()
    setLoud(on)
  }
  useEffect(() => {
    if (sound && loud) setWatch(false)
  }, [sound, loud])
  // The few browsers that cannot show a camera over the video they draw watch the one of the server while it is on. Then
  // the radio comes back.
  const url = np.video_on_device && films.ok ? undefined : np.video_url
  const filmed = watch && !!url && !!np.video_on_device
  useCarryOn(bar && np.online ? d.src : undefined)
  const was = useRef(false)
  useEffect(() => {
    if (was.current && !filmed && np.online && d.src && r.state === 'off') p.play(d.src)
    was.current = filmed
  }, [filmed]) // eslint-disable-line
  const h: Hero = {
    short,
    name: np.station.name,
    b,
    np,
    skew: d.skew,
    clock: d.clock,
    src: np.online ? d.src : undefined,
    many: d.list.length > 1,
    pick: d.pick,
    votes: pub.votes && !r.past,
    hearts: pub.hearts,
    together: pub.together,
    main: rec?.main,
    watching: watch,
    watch: () => {
      if (url) p.stop()
      else if (d.src && (r.state === 'off' || r.file)) p.play(d.src)
      setWatch(true)
    },
    jumps,
    again: pub.on_demand,
    download: pub.on_demand_download,
    x,
    cover,
  }
  const close = () => setWatch(false)
  const video = !watch ? undefined : url ? <Screen url={here(url)} onClose={close} onSound={heard} /> : np.video_on_device ? <Stage h={h} controls={x.look === 'classic' ? 'all' : x.look === 'sky' ? 'play' : undefined} onClose={close} /> : undefined
  const hero = ready && <Player h={h} video={video} />
  const low = !!r.file || (away && np.online)
  return (
    <div style={x.style as CSSProperties} data-theme={x.look} className={cx('themed min-h-dvh', x.dark ? 'shade-dark' : 'shade-light')}>
      {bar && <EaseButton first />}
      <Suspense fallback={<div className="min-h-dvh" aria-busy />}>
        <div className={cx(pub.room && bar && 'grid grid-cols-[minmax(0,1fr)_auto]')}>
        <div className={cx('@container', bar && 'pb-28')}>
          <header ref={top}>{player ? player(hero) : hero}</header>
          {ready && (
            <>
              <main className="mx-auto max-w-6xl px-5 py-10 @min-[40rem]:px-8">
                {np.now?.dedication && (
                  <figure className="mb-12 grid gap-1 border-l-4 border-brand pl-5">
                    <blockquote className="text-lg leading-relaxed text-balance break-words">{t('quoted_text', { text: np.now.dedication.text })}</blockquote>
                    <figcaption className="text-sm text-muted">{np.now.dedication.from ? t('a_dedication_from_name', { name: np.now.dedication.from }) : t('a_dedication')}</figcaption>
                  </figure>
                )}
                <LanguageChoice np={np} src={d.src} pick={d.pick} usual={usualID(d.list)} />
                {d.match && <LiveMatch m={d.match} skew={d.clock} />}
                {pub.venue && <VenueInvite short={short} />}
                {d.quiz && <Quiz short={short} q={d.quiz} skew={d.clock} />}
                {d.goal && <Goal g={d.goal} thanks={d.thanks ?? null} />}
                {pub.gives && (
                  <Suspense fallback={null}>
                    <Supporter short={short} gives={pub.gives} perk={d.perk ?? null} />
                  </Suspense>
                )}
                {d.ballot && <NextVote short={short} b={d.ballot} skew={d.clock} />}
                {!!pub.auditions?.length && <Audition short={short} list={pub.auditions} src={d.src} />}
                {!!pub.events && !has('events') && ( // a theme made before there were events
                  <div className="mb-12 empty:hidden">
                    <Events short={short} tz={np.station.timezone} />
                  </div>
                )}
                {arrange ? (
                  arrange(blocks)
                ) : (
                  <div className={blockGrid}>
                    {blocks.map((y) => (
                      <div key={y.id} className={cx(blockWidth(y), 'empty:hidden')}>
                        <BlockView x={y} d={d} />
                      </div>
                    ))}
                  </div>
                )}
                {pub.letter && (
                  <Suspense fallback={null}>
                    <LetterForm short={short} />
                  </Suspense>
                )}
              </main>
              <Foot b={b} np={np} short={short} djs={pub.djs} home={d.home} synthetic={pub.synthetic} hearts={pub.hearts} year={pub.year} archive={pub.archive} artists={pub.artists} status={pub.status} />
            </>
          )}
        </div>
        {pub.room && bar && ready && (
          <Suspense fallback={null}>
            <Room short={short} src={np.online ? d.src : undefined} low={low} />
          </Suspense>
        )}
        </div>
      </Suspense>
      {bar && low && <Bar np={np} src={d.src} />}
    </div>
  )
}

export function Station({ short, home }: { short: string; home: boolean }) {
  const { d, error } = usePage(short, home)
  const [r, p] = useRadio()
  const [sp, setSp] = useSearchParams()
  const preview = sp.get('theme') as Look
  const { np, src, pub } = d ?? {}
  useExtras(pub?.branding)
  useEffect(() => src && p.source(src), [src?.id, src?.url]) // eslint-disable-line
  const name = np?.station.name ?? ''
  const on = !r.file && r.state !== 'off'
  useEffect(() => {
    document.title = on && np?.now ? `${np.now.text} – ${name}` : name || t('radio')
    if (on && np?.now) p.info({ title: np.now.title || name, artist: np.now.artist || name, art: np.now.art })
  }, [on, np?.now?.text, name]) // eslint-disable-line
  if (error) return <Missing why={error} />
  if (!d) return <div className="min-h-dvh" aria-busy />
  return (
    <>
      <PageView d={d} theme={LOOKS.includes(preview) ? preview : d.pub.theme} bar />
      {sp.has('wake') && <Wake name={name} src={np?.online ? src : undefined} np={np!} onClose={() => setSp({}, { replace: true })} />}
    </>
  )
}
