import { useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  Archive,
  AudioLines,
  AudioWaveform,
  BadgeEuro,
  BellRing,
  BookOpen,
  CalendarDays,
  CalendarHeart,
  CassetteTape,
  FolderOpen,
  CheckCheck,
  ChevronsUpDown,
  CircleHelp,
  CopyPlus,
  Database,
  Disc3,
  Download,
  Ear,
  FileText,
  Gauge,
  Gift,
  Guitar,
  HandCoins,
  Headphones,
  Headset,
  HeartPulse,
  History,
  KeyRound,
  Languages,
  Layers,
  LayoutGrid,
  LifeBuoy,
  ListMusic,
  ListOrdered,
  LogOut,
  Mail,
  Megaphone,
  Menu as MenuIcon,
  MessageSquare,
  MessageSquareQuote,
  MessagesSquare,
  Mic,
  Mic2,
  MicOff,
  Minus,
  Moon,
  Music,
  Music2,
  Newspaper,
  Palette,
  PartyPopper,
  Projector,
  Pause,
  Pin,
  Play,
  Plus,
  Podcast,
  Radio,
  RefreshCw,
  Scissors,
  ScrollText,
  Search,
  Server,
  Settings,
  Share2,
  ShieldCheck,
  SkipForward,
  Signpost,
  Stethoscope,
  Store,
  Sun,
  Tags,
  Trophy,
  UserRound,
  Users,
  Webhook,
  X,
  ZoomIn,
} from 'lucide-react'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import type { ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useForMe } from '@/lib/board'
import { clock, dateTime, songLabel } from '@/lib/format'
import { preview, usePreview, usePreviewTime } from '@/lib/player'
import { useAsks } from '@/lib/sponsor'
import { releaseOf, useMe, useMessages, useNow, useStation, useStatus } from '@/lib/station'
import { SIZES, applySize, useScale, useSize } from '@/lib/size'
import { applyTheme, useDark } from '@/lib/theme'
import { clearUploads, useUploads } from '@/lib/upload'
import { usePlace } from '@/lib/scroll'
import { undone } from '@/lib/undo'
import { Button, IconButton, confirm, cx, useAction } from '.'
import { FindButton, FindIcon } from './finder'
import { Guide, GuideButton, guide, useAside, useFrame } from './guide'
import { ChooseLink, MenuSwitches, useMenu } from './my-panel'
import { useDesk } from './room'
import { Tape } from './tape'
import { TransmissionDialog } from './transmission'

export function Wordmark({ className, name = 'OpenRegia' }: { className?: string; name?: string }) {
  return (
    <span className={cx('inline-flex min-w-0 items-center gap-2.5', className)}>
      <span className="lamp h-3.5 w-5 shrink-0 rounded-[3px]" data-on="true" />
      <span className="truncate text-lg leading-none font-extrabold [font-variation-settings:'wdth'_125]">{name}</span>
    </span>
  )
}

interface Item {
  to: string
  label: string
  icon: ReactNode
  show?: boolean
  end?: boolean
  badge?: number
}
const Nav = ({ title, items }: { title?: string; items: Item[] }) => {
  const all = items.filter((i) => i.show !== false)
  const l = useMenu(all)
  const choose = <MenuSwitches title={title} items={all} />
  if (!l.length) return choose
  return (
    <div className="grid gap-px">
      {choose}
      {title && <h2 className="px-3 pt-3 pb-1 text-note font-medium text-rail-muted">{title}</h2>}
      {l.map((i) => (
        <NavLink
          key={i.to}
          to={i.to}
          end={i.end}
          className={({ isActive }) => cx('flex items-center gap-2.5 rounded-ctl px-3 py-1.5 text-sm font-medium transition [&>svg]:size-4.25 [&>svg]:shrink-0', isActive ? 'bg-white/14 font-bold text-white' : 'text-rail-ink/90 hover:bg-white/7')}
        >
          {i.icon}
          {i.label}
          {!!i.badge && <span className="num ml-auto rounded-full bg-[#d32f25] px-1.5 text-xs leading-5 font-bold text-white">{i.badge}</span>}
        </NavLink>
      ))}
    </div>
  )
}

function Rail({ children, open, close }: { children: ReactNode; open: boolean; close: () => void }) {
  const me = useMe().data
  const status = useStatus().data
  const qc = useQueryClient()
  const nav = useNavigate()
  const x = useRef<HTMLButtonElement>(null)
  const { key } = useLocation()
  useEffect(close, [key]) // also when the page was found with the search
  useEffect(() => {
    if (!open) return
    const from = document.activeElement as HTMLElement | null
    x.current?.focus()
    const esc = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      close()
      from?.focus()
    }
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [open]) // eslint-disable-line
  return (
    <>
      {open && <div className="fixed inset-0 z-30 bg-black/50 lg:hidden" onClick={close} />}
      <aside className={cx('fixed inset-y-0 left-0 z-40 flex w-60 flex-col bg-rail text-rail-ink transition-transform lg:sticky lg:top-0 lg:h-dvh lg:translate-x-0', open ? 'translate-x-0' : '-translate-x-full max-lg:invisible')}>
        <div className="flex items-center justify-between px-5 pt-5 pb-4">
          <Link to="/stations" className="min-w-0">
            <Wordmark name={status?.name} />
          </Link>
          <button ref={x} className="-m-2.5 p-2.5 lg:hidden" aria-label={t('close_the_menu')} onClick={close}>
            <X className="size-5" />
          </button>
        </div>
        <FindButton />
        {/* On a phone the bar of the station has no room for it. */}
        <button type="button" className="mx-3 mb-2 flex items-center gap-2.5 rounded-ctl px-3 py-2 text-left text-sm font-medium hover:bg-white/7 sm:hidden" onClick={() => (close(), guide.show())}>
          <CircleHelp className="size-4.25 shrink-0" />
          {t('the_guide_of_this_page')}
        </button>
        <nav aria-label={t('menu')} className="min-h-0 flex-1 overflow-y-auto px-2 pb-4" onClick={close}>
          {children}
        </nav>
        <div className="flex items-center gap-1 border-t border-rail-line p-2">
          <Link to="/account" className="flex min-w-0 flex-1 items-center gap-2.5 rounded-ctl px-3 py-2 text-sm font-medium hover:bg-white/7">
            <UserRound className="size-4.25 shrink-0" />
            <span className="truncate">{me?.user.name || me?.user.email}</span>
          </Link>
          <button
            aria-label={t('sign_out_leave')}
            title={t('sign_out_leave')}
            className="grid size-9 place-items-center rounded-ctl hover:bg-white/7"
            onClick={async () => {
              await api.post('/auth/logout').catch(() => {})
              qc.clear()
              nav('/login')
            }}
          >
            <LogOut className="size-4.25" />
          </button>
        </div>
        {status && (
          <>
          {status.update && me?.user.is_admin && (
            <Link to="/system/updates" className="mx-3 mb-2 rounded-ctl bg-brand px-3 py-1.5 text-xs font-semibold text-on-brand hover:brightness-110">
              {t('version_version_is_out', { version: status.update })}
            </Link>
          )}
          <a href={releaseOf(status.version)} target="_blank" rel="noreferrer" title={t('what_is_new_in_this_version')} className="px-5 pb-3 text-xs text-rail-muted hover:text-white hover:underline">
            OpenRegia {status.version}
          </a>
          </>
        )}
      </aside>
    </>
  )
}

function StationSwitch() {
  const s = useStation()
  const me = useMe().data
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    setText('')
    if (!open) return
    const f = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false)
    const esc = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopImmediatePropagation() // only the list, not the menu of a phone it is in
      setOpen(false)
      ref.current?.querySelector('button')?.focus()
    }
    addEventListener('click', f)
    addEventListener('keydown', esc, true)
    return () => (removeEventListener('click', f), removeEventListener('keydown', esc, true))
  }, [open])
  const cur = me?.stations.find((x) => x.id === s.id)
  const found = (me?.stations ?? []).filter((x) => !text || x.name.toLowerCase().includes(text.toLowerCase()))
  return (
    <div ref={ref} className="relative mb-1" onClick={(e) => e.stopPropagation()}>
      <button onClick={() => setOpen(!open)} aria-expanded={open} className="flex w-full items-center gap-2.5 rounded-ctl border border-rail-line px-3 py-2 text-left hover:bg-white/7">
        <span className="size-3 shrink-0 rounded-full" style={{ background: cur?.accent || '#e4572e' }} />
        <span className="min-w-0 flex-1 truncate text-sm font-bold">{cur?.name}</span>
        <ChevronsUpDown className="size-4 text-rail-muted" />
      </button>
      {open && (
        <div className="absolute inset-x-0 top-full z-10 mt-1 max-h-72 overflow-y-auto rounded-ctl border border-rail-line bg-rail p-1 shadow-xl">
          {(me?.stations.length ?? 0) > 12 && <input autoFocus className="sticky top-0 mb-1 w-full rounded-[4px] border border-rail-line bg-rail px-2.5 py-2 text-sm" aria-label={t('search')} placeholder={t('search')} value={text} onChange={(e) => setText(e.target.value)} />}
          {found.map((x) => (
            <Link key={x.id} to={`/station/${x.uuid}`} onClick={() => setOpen(false)} className="flex items-center gap-2.5 rounded-[4px] px-2.5 py-2 text-sm font-medium hover:bg-white/10">
              <span className="size-3 shrink-0 rounded-full" style={{ background: x.accent || '#e4572e' }} />
              <span className="truncate">{x.name}</span>
            </Link>
          ))}
          <Link to="/stations" onClick={() => setOpen(false)} className="mt-1 flex items-center gap-2.5 border-t border-rail-line px-2.5 pt-2.5 pb-1.5 text-sm font-medium text-rail-muted hover:text-white">
            <LayoutGrid className="size-4" />
            {t('all_stations')}
          </Link>
        </div>
      )}
    </div>
  )
}

/** Bar that is always visible: broadcast status, tape and essential controls. */
function OnAirBar({ menu }: { menu: () => void }) {
  const s = useStation()
  const home = useLocation().pathname.replace(/\/$/, '') === s.link()
  const o = s.overview
  const now = useNow()
  const { run, busy } = useAction()
  const pv = usePreview()
  const admin = !!useMe().data?.user.is_admin
  const [data, setData] = useState(false)
  const live = !!o?.live
  const on = !!o?.status.running
  const cur = o?.on_air
  const src = o ? (o.nowplaying.listen_url.startsWith('http') ? new URL(o.nowplaying.listen_url).pathname : o.nowplaying.listen_url) : ''
  const left = cur && !cur.is_live ? cur.duration - (now - new Date(cur.started_at).getTime()) / 1000 : 0
  return (
    <header className="sticky top-0 z-20 bg-rail text-rail-ink">
      {/* With larger letters it takes two lines. */}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 sm:px-6">
        <button className="-m-2 p-2 lg:hidden" aria-label={t('open_the_menu')} onClick={menu}>
          <MenuIcon className="size-6" />
        </button>
        <div className="flex min-w-0 flex-1 items-center gap-3 md:w-60 md:flex-none">
          <span className="lamp h-4 w-6 shrink-0 rounded-[3px]" data-on={on} data-live={live} />
          <div className="min-w-0">
            <div className="truncate text-sm leading-tight font-bold">{!o ? '…' : live ? t('live_name', { name: o.live!.name }) : o.status.asleep ? t('asleep') : on ? t('on_air') : t('off_station_state')}</div>
            <div className="narrow truncate text-note leading-tight text-rail-muted" title={cur ? songLabel(cur) : undefined}>
              {on && cur ? (
                <>
                  {songLabel(cur)}
                  {!cur.is_live && <span className="num"> ({clock(Math.max(0, left))})</span>}
                </>
              ) : on ? (
                t('waiting_for_the_next_track')
              ) : (
                t('no_audio_going_out')
              )}
            </div>
          </div>
        </div>
        {home ? (
          <div className="hidden flex-1 md:block" />
        ) : (
          <Link to={s.link('queue')} className="hidden min-w-0 flex-1 md:block" title={t('open_the_queue')}>
            <Tape />
          </Link>
        )}
        <div className="ml-auto flex flex-wrap items-center justify-end gap-1">
          {s.can('broadcast') && (
            <NavLink to={s.link('checkup')} title={t('openregia_listens_to_your_radio')} className={({ isActive }) => cx('flex items-center gap-1.5 rounded-ctl px-2.5 py-2 text-sm font-bold whitespace-nowrap hover:bg-white/10 max-md:hidden', isActive && 'bg-white/12')}>
              <Stethoscope className="size-4.5" />
              {t('check_up')}
            </NavLink>
          )}
          <Link to={s.link('listeners')} title={t('listeners_unique_unique', { listeners: plural(o?.listeners ?? 0, 'n_listeners'), unique: o?.unique ?? 0 })} className="num flex items-center gap-1.5 rounded-ctl px-2.5 py-2 text-sm font-bold hover:bg-white/10">
            <Headphones className="size-4" />
            {o?.listeners ?? 0}
          </Link>
          <BarButton label={pv.is(src) ? t('stop_listening') : t('listen_to_the_station')} disabled={!on} onClick={() => preview.toggle({ src, title: t('name_live', { name: o!.station.name }), live: true })}>
            {pv.is(src) ? <Pause className="size-4.5" /> : <Play className="size-4.5" />}
          </BarButton>
          {s.can('broadcast') && (
            <BarButton label={t('skip_track')} disabled={!on || live || busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/skip'), t('the_next_track_starts'))}>
              <SkipForward className="size-4.5" />
            </BarButton>
          )}
          {admin && (
            <BarButton label={t('live_transmission')} onClick={() => setData(true)}>
              <AudioWaveform className="size-4.5" />
            </BarButton>
          )}
          <FindIcon className="hover:bg-white/10 lg:hidden" />
          <GuideButton className="hover:bg-white/10 max-sm:hidden" />
          <SizeButton className="hover:bg-white/10 max-sm:hidden" />
          <ThemeButton className="hover:bg-white/10" />
        </div>
      </div>
      {admin && <TransmissionDialog open={data} onClose={() => setData(false)} />}
    </header>
  )
}
const BarButton = ({ label, ...p }: { label: string; disabled?: boolean; onClick: () => void; children: ReactNode }) => (
  <button type="button" aria-label={label} title={label} {...p} className="grid size-9 place-items-center rounded-ctl transition hover:bg-white/10 disabled:opacity-35 disabled:hover:bg-transparent" />
)

/** Makes the whole control panel bigger or smaller, on this device only. */
function SizeButton({ className }: { className?: string }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  const now = Math.round(useScale() * 100)
  const chosen = useSize()
  useEffect(() => {
    if (!open) return
    const out = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false)
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    addEventListener('click', out)
    addEventListener('keydown', esc)
    return () => (removeEventListener('click', out), removeEventListener('keydown', esc))
  }, [open])
  const less = SIZES.filter((x) => x < now).at(-1)
  const more = SIZES.find((x) => x > now)
  const step = 'grid size-10 place-items-center rounded-ctl border border-line hover:bg-sunken disabled:opacity-35'
  return (
    <div ref={ref} className="relative">
      <button type="button" aria-label={t('size_of_the_control_panel')} title={t('size_of_the_control_panel')} aria-expanded={open} className={cx('grid size-9 shrink-0 place-items-center rounded-ctl transition', className)} onClick={() => setOpen(!open)}>
        <ZoomIn className="size-4.5" />
      </button>
      {open && (
        <div className="absolute top-full right-0 z-30 mt-1.5 grid w-64 gap-3 rounded-panel border border-line bg-surface p-4 text-ink shadow-xl">
          <p className="text-sm font-bold">{t('size_of_the_control_panel')}</p>
          <div className="flex items-center justify-between gap-2">
            <button type="button" className={step} aria-label={t('smaller')} disabled={!less} onClick={() => applySize(less!)}>
              <Minus className="size-5" />
            </button>
            <span aria-live="polite" className="num text-2xl font-extrabold">
              {now}%
            </span>
            <button type="button" className={step} aria-label={t('bigger')} disabled={!more} onClick={() => applySize(more!)}>
              <Plus className="size-5" />
            </button>
          </div>
          <Button small disabled={!chosen} onClick={() => applySize(0)}>
            {t('right_for_this_screen')}
          </Button>
        </div>
      )}
    </div>
  )
}

/** Shows the theme a click switches to: the moon while the light one is on, the sun while the dark one is on. */
export function ThemeButton({ className }: { className?: string }) {
  const dark = useDark()
  const qc = useQueryClient()
  const { run } = useAction()
  const label = t(dark ? 'switch_to_the_light_theme' : 'switch_to_the_dark_theme')
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cx('grid size-9 shrink-0 place-items-center rounded-ctl transition', className)}
      onClick={() => {
        const theme = dark ? 'light' : 'dark'
        applyTheme(theme)
        void run('theme', () => api.put('/me', { theme }).then(() => qc.invalidateQueries({ queryKey: ['me'] })))
      }}
    >
      {dark ? <Sun className="size-4.5" /> : <Moon className="size-4.5" />}
    </button>
  )
}

/** After a restore on another server: the radio plays, but what needs those keys does not. */
function LockedNotice() {
  if (!useMe().data?.locked) return null
  return (
    <section aria-labelledby="locked-notice" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 bg-amber-soft px-4 py-2.5 text-sm sm:px-8">
      <span id="locked-notice">{t('some_keys_and_passwords_are_locked')}</span>
      <Link className="font-semibold text-brand-ink hover:underline" to="/system/backups">
        {t('open_them')}
      </Link>
    </section>
  )
}

/** In the last day of who comes in for a time. */
function LeavingNotice() {
  const until = useMe().data?.until
  if (!until || Date.parse(until) - Date.now() > 86_400_000) return null
  return (
    <section aria-label={t('your_access')} className="bg-amber-soft px-4 py-2.5 text-sm sm:px-8">
      {t('your_access_ends_at', { time: dateTime(until) })}
    </section>
  )
}

/** On every page of a standby server: changes made here would be lost. */
function StandbyNotice() {
  if (!useStatus().data?.standby) return null
  return (
    <section aria-labelledby="standby-notice" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 bg-amber-soft px-4 py-2.5 text-sm sm:px-8">
      <span>
        <strong id="standby-notice">{t('this_is_the_standby_server')}</strong> {t('make_changes_on_the_main_one')}
      </span>
      <Link className="font-semibold text-brand-ink hover:underline" to="/system/standby">
        {t('see_how_it_is_doing')}
      </Link>
    </section>
  )
}

function RestartNotice() {
  const s = useStation()
  const { run, busy } = useAction()
  const st = s.overview?.station
  if (!st?.needs_restart || !s.overview?.status.running || !s.can('broadcast')) return null
  return (
    <section aria-labelledby="restart-notice" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 bg-amber-soft px-4 py-2.5 text-sm sm:px-8">
      <span>
        <strong id="restart-notice">{t('some_changes_arent_on_air_yet')}</strong> {t('applying_them_causes_a_pause')}
      </span>
      <Button small variant="primary" icon={<RefreshCw className="size-4" />} busy={busy === 'r'} onClick={() => run('r', () => api.post(s.base + '/restart'), t('changes_on_air'))}>
        {t('apply_the_changes')}
      </Button>
    </section>
  )
}

/** Changes when something went back: the page begins again. Not the Studio, where somebody may be talking. */
function useAgain() {
  const n = useSyncExternalStore(undone.sub, undone.get)
  return /\/(studio|direct|practice)$/.test(useLocation().pathname) ? -1 : n
}

function Main({ children, ...p }: { className: string; children?: ReactNode; 'data-corner'?: boolean }) {
  const again = useAgain()
  const ref = usePlace()
  return (
    <main ref={ref} tabIndex={-1} {...p} className={cx('outline-none', p.className)}>
      {children}
      <Outlet key={again} />
    </main>
  )
}

/** Whoever uses the keyboard does not go through the whole menu on every page. */
const ToContent = () => (
  <button type="button" className="fixed top-2 left-2 z-50 rounded-ctl bg-brand px-4 py-2 text-sm font-semibold text-on-brand not-focus:sr-only" onClick={() => document.querySelector('main')?.focus()}>
    {t('go_to_the_content')}
  </button>
)

export function StationShell() {
  const s = useStation()
  const [open, setOpen] = useState(false)
  const mail = useMessages().data
  const unread = (mail?.unread ?? 0) + (mail?.asked ?? 0)
  const room = useDesk().data
  const waiting = useMe().data?.waiting ?? {}
  const st = s.overview?.station
  const frame = useFrame()
  return (
    <div className={frame}>
      <ToContent />
      <Rail open={open} close={() => setOpen(false)}>
        <StationSwitch />
        <Nav
          items={[
            { to: s.link(), label: t('overview'), icon: <Gauge />, end: true },
            { to: s.link('board'), label: t('the_teams_board'), icon: <Pin />, badge: useForMe().length },
          ]}
        />
        <Nav
          title={t('programming')}
          items={[
            { to: s.link('music'), label: t('music'), icon: <Music /> },
            { to: s.link('playlists'), label: t('playlists'), icon: <ListMusic /> },
            { to: s.link('schedule'), label: t('schedule'), icon: <CalendarDays /> },
            { to: s.link('queue'), label: t('queue'), icon: <ListOrdered /> },
            { to: s.link('announcements'), label: t('announcements'), icon: <MessageSquareQuote /> },
            { to: s.link('newsroom'), label: t('newsroom'), icon: <Newspaper />, show: s.can('studio') },
            { to: s.link('installments'), label: t('in_installments'), icon: <BookOpen />, show: s.can('playlists') },
            { to: s.link('jingles'), label: t('jingle_factory'), icon: <Megaphone /> },
            { to: s.link('beds'), label: t('music_beds'), icon: <Music2 />, show: s.can('studio') || s.can('practice') },
            { to: s.link('chart'), label: t('weekly_chart'), icon: <Trophy /> },
            { to: s.link('auditions'), label: t('listening_test'), icon: <Ear /> },
            { to: s.link('artists'), label: t('from_the_artists'), icon: <Guitar />, badge: st?.artists, show: s.can('media') },
            { to: s.link('sponsors'), label: t('sponsors'), icon: <BadgeEuro />, badge: useAsks()?.waiting.length },
          ]}
        />
        <Nav
          title={t('live_shows')}
          items={[
            { to: s.link('studio'), label: t('studio'), icon: <Mic />, show: s.can('studio') },
            { to: s.link('direct'), label: t('direct_a_show'), icon: <Headset />, show: s.can('studio') },
            { to: s.link('practice'), label: t('practice_studio'), icon: <MicOff />, show: s.can('practice') },
            { to: s.link('prepared'), label: t('shows_in_pieces'), icon: <Layers />, show: s.can('studio') },
            { to: s.link('reels'), label: t('editing_desk'), icon: <Scissors />, show: s.can('media') || s.can('podcasts') },
            { to: s.link('rundowns'), label: t('rundowns'), icon: <ScrollText />, show: s.can('studio') },
            { to: s.link('djs'), label: t('djs_and_recordings'), icon: <AudioLines /> },
            { to: s.link('inbox'), label: t('messages_and_requests'), icon: <MessageSquare />, badge: unread },
            { to: s.link('room'), label: t('listeners_room_title'), icon: <MessagesSquare />, badge: room?.count, show: s.can('room') || s.can('profile') },
            { to: s.link('quizzes'), label: t('quizzes'), icon: <Gift />, show: s.can('studio') },
            { to: s.link('venue'), label: t('audience_in_the_room'), icon: <Projector />, show: s.can('studio') },
            { to: s.link('matches'), label: t('live_sports'), icon: <Trophy />, show: s.can('studio') },
            { to: s.link('goals'), label: t('goals_and_thanks'), icon: <HandCoins />, show: s.can('studio') },
            { to: s.link('languages'), label: t('other_languages'), icon: <Languages />, show: s.can('streamers') },
          ]}
        />
        <Nav
          title={t('audience')}
          items={[
            { to: s.link('listeners'), label: t('listeners'), icon: <Headphones />, show: s.can('reports') },
            { to: s.link('stats'), label: t('statistics'), icon: <Activity />, show: s.can('reports') },
            { to: s.link('history'), label: t('played_tracks'), icon: <History />, show: s.can('reports') },
            { to: s.link('on-air'), label: t('record_of_the_air'), icon: <Disc3 />, show: s.can('record') },
            { to: s.link('shows'), label: t('shows'), icon: <Mic2 /> },
            { to: s.link('on-this-day'), label: t('on_this_day'), icon: <CalendarHeart />, show: s.can('podcasts') },
            { to: s.link('memory'), label: t('memory_of_the_station'), icon: <Archive />, show: s.can('podcasts') },
            { to: s.link('tapes'), label: t('old_recordings'), icon: <CassetteTape />, show: s.can('podcasts') },
            { to: s.link('archive'), label: t('open_archive'), icon: <FolderOpen />, show: s.can('podcasts') },
            { to: s.link('events'), label: t('events'), icon: <PartyPopper /> },
            { to: s.link('podcasts'), label: t('podcasts'), icon: <Podcast /> },
            { to: s.link('social'), label: t('posters_and_posts'), icon: <Share2 /> },
            { to: s.link('found'), label: t('be_found'), icon: <Signpost />, show: s.can('profile') },
            { to: s.link('places'), label: t('shops_and_places'), icon: <Store />, show: s.can('profile') },
            { to: s.link('letter'), label: t('weekly_letter'), icon: <Mail />, show: s.can('profile') },
          ]}
        />
        <Nav
          title={t('station')}
          items={[
            { to: s.link('audio'), label: t('audio'), icon: <Radio /> },
            { to: s.link('integrations'), label: t('integrations'), icon: <Webhook /> },
            { to: s.link('public-page'), label: t('public_page'), icon: <Palette />, show: s.can('profile') },
            { to: s.link('status-page'), label: t('status_page'), icon: <HeartPulse />, show: s.can('profile') },
            { to: s.link('privacy'), label: t('privacy_page'), icon: <ShieldCheck />, badge: st?.privacy_news, show: s.can('profile') || s.can('privacy') },
            { to: s.link('templates'), label: t('templates'), icon: <CopyPlus />, show: s.can('playlists') || s.can('podcasts') || s.can('profile') },
            { to: s.link('settings'), label: t('settings'), icon: <Settings />, show: s.can('profile') },
            { to: s.link('two-yeses'), label: t('two_yeses'), icon: <CheckCheck />, badge: waiting[s.id], show: s.can('profile') || !!waiting[s.id] },
            { to: s.link('logs'), label: t('log'), icon: <FileText />, show: s.can('logs') },
          ]}
        />
        {st?.enable_public_page && (
          <div className="px-1 pt-4">
            <a href={`/${st.short_name}`} target="_blank" rel="noreferrer" className="flex items-center gap-2.5 rounded-ctl px-2 py-2 text-sm font-medium text-rail-muted hover:text-white">
              <Share2 className="size-4.25" />
              {t('open_the_public_page')}
            </a>
          </div>
        )}
        <ChooseLink className="mx-1 text-rail-muted hover:text-white" />
      </Rail>
      <div className="min-w-0">
        <OnAirBar menu={() => setOpen(true)} />
        <StandbyNotice />
        <LockedNotice />
        <LeavingNotice />
        <RestartNotice />
        <Main className="pb-24" />
      </div>
      <Dock />
      <Guide />
    </div>
  )
}

export function SystemShell() {
  const me = useMe().data!
  const [open, setOpen] = useState(false)
  const has = (g: string) => me.global.includes(g)
  const asked = Object.values(me.waiting).reduce((a, b) => a + b, 0)
  const frame = useFrame()
  return (
    <div className={frame}>
      <ToContent />
      <Rail open={open} close={() => setOpen(false)}>
        <Nav items={[{ to: '/stations', label: t('my_stations'), icon: <LayoutGrid />, end: true }]} />
        <Nav
          title={t('system')}
          items={[
            { to: '/system', label: t('settings'), icon: <Settings />, show: has('settings'), end: true },
            { to: '/system/users', label: t('users_and_roles'), icon: <Users />, show: has('users') },
            { to: '/system/two-yeses', label: t('two_yeses'), icon: <CheckCheck />, badge: asked, show: me.user.is_admin || !!asked },
            { to: '/system/storage', label: t('storage'), icon: <Database />, show: has('storage') },
            { to: '/system/sources', label: t('sources_of_music'), icon: <Search />, show: has('settings') },
            { to: '/system/backups', label: t('backups'), icon: <Archive />, show: has('backups') },
            { to: '/system/standby', label: t('standby_server'), icon: <LifeBuoy />, show: me.user.is_admin },
            { to: '/system/fields', label: t('custom_fields'), icon: <Tags />, show: has('custom_fields') },
            { to: '/system/status', label: t('server_status'), icon: <Server />, show: has('logs') || has('settings') },
            { to: '/system/updates', label: t('updates'), icon: <Download />, show: me.user.is_admin },
            { to: '/system/help', label: t('help_file'), icon: <LifeBuoy />, show: me.user.is_admin },
            { to: '/system/activity', label: t('activity_log'), icon: <ScrollText />, show: has('logs') },
          ]}
        />
        <Nav
          title={t('my_account')}
          items={[
            { to: '/account', label: t('profile'), icon: <UserRound />, end: true },
            { to: '/account/notifications', label: t('my_notifications'), icon: <BellRing /> },
            { to: '/account/security', label: t('sign_in_and_security'), icon: <ShieldCheck /> },
            { to: '/account/keys', label: t('api_keys'), icon: <KeyRound /> },
            { to: '/account/api', label: t('api_docs'), icon: <BookOpen /> },
          ]}
        />
      </Rail>
      <div className="min-w-0">
        <header className="flex items-center gap-3 bg-rail px-4 py-3 text-rail-ink lg:hidden">
          <button className="-m-2 p-2" aria-label={t('open_the_menu')} onClick={() => setOpen(true)}>
            <MenuIcon className="size-6" />
          </button>
          <Wordmark />
          <GuideButton className="ml-auto hover:bg-white/10" />
          <ThemeButton className="hover:bg-white/10" />
        </header>
        <StandbyNotice />
        <LockedNotice />
        <LeavingNotice />
        <Main className="relative pb-24" data-corner>
          <div className="absolute top-8 right-8 z-10 flex text-muted max-lg:hidden">
            <GuideButton className="hover:bg-sunken hover:text-ink" />
            <SizeButton className="hover:bg-sunken hover:text-ink" />
            <ThemeButton className="hover:bg-sunken hover:text-ink" />
          </div>
        </Main>
      </div>
      <Dock />
      <Guide />
    </div>
  )
}

/** At the bottom: previews and running uploads, visible while changing pages. */
function Dock() {
  const { track, playing } = usePreview()
  const jobs = useUploads()
  const busy = jobs.filter((j) => j.state === 'send' || j.state === 'wait')
  const bad = jobs.filter((j) => j.state === 'error')
  const [list, setList] = useState(false)
  const aside = useAside()
  const total = jobs.reduce((a, j) => a + j.size, 0)
  const sent = jobs.reduce((a, j) => a + j.sent, 0)
  if (!track && !jobs.length) return null
  return (
    <div className={cx('pointer-events-none fixed inset-x-0 bottom-0 z-20 flex flex-wrap items-end justify-end gap-3 p-4 lg:left-60', aside)}>
      {jobs.length > 0 && (
        <div className="pointer-events-auto w-full max-w-sm rounded-panel border border-line bg-surface shadow-xl">
          {(list || (!busy.length && bad.length > 0)) && (
            <ul className="max-h-64 overflow-y-auto border-b border-line p-3 text-note">
              {(list ? jobs : bad).map((j) => (
                <li key={j.id} className="flex items-start justify-between gap-3 py-1">
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{j.name}</span>
                    {j.error && <span className="text-lamp">{j.error}</span>}
                  </span>
                  <span className="num shrink-0 text-muted">{j.state === 'done' ? t('done') : j.state === 'error' ? t('error') : j.state === 'wait' ? t('waiting') : `${Math.round((j.sent / j.size) * 100)}%`}</span>
                </li>
              ))}
            </ul>
          )}
          <div className="flex items-center gap-3 p-3">
            <button className="min-w-0 flex-1 text-left text-sm" onClick={() => setList(!list)}>
              <span className="font-semibold">{busy.length ? t('uploading_count', { count: plural(busy.length, 'n_files') }) : bad.length ? `${plural(bad.length, 'n_files_not_uploaded')}` : t('upload_finished')}</span>
              <span className="mt-1.5 block h-1.5 overflow-hidden rounded-full bg-brand-soft">
                <span className={cx('block h-full transition-all', bad.length && !busy.length ? 'bg-lamp' : 'bg-brand')} style={{ width: `${total ? (sent / total) * 100 : 0}%` }} />
              </span>
            </button>
            {!busy.length && (
              <IconButton label={t('close')} onClick={clearUploads}>
                <X className="size-4" />
              </IconButton>
            )}
          </div>
        </div>
      )}
      {track && <PreviewBar title={track.title} live={!!track.live} src={track.src} playing={playing} />}
    </div>
  )
}
function PreviewBar({ title, live, src, playing }: { title: string; live: boolean; src: string; playing: boolean }) {
  const time = usePreviewTime()
  return (
    <div role="region" aria-label={t('preview')} className="pointer-events-auto flex w-full max-w-md items-center gap-2 rounded-panel border border-line bg-surface p-2 shadow-xl">
      <IconButton label={playing ? t('pause') : t('play')} onClick={() => preview.toggle({ src, title, live })}>
        {playing ? <Pause className="size-5" /> : <Play className="size-5" />}
      </IconButton>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-semibold">{title}</div>
        {!live && <input type="range" aria-label={t('position')} className="h-4 w-full accent-(--c-brand)" min={0} max={time.length || 1} step={0.1} value={time.at} onChange={(e) => time.seek(Number(e.target.value))} />}
      </div>
      {!live && (
        <span className="num text-note text-muted">
          {clock(time.at)} / {clock(time.length)}
        </span>
      )}
      <IconButton label={t('close')} onClick={preview.stop}>
        <X className="size-4" />
      </IconButton>
    </div>
  )
}

export function usePower() {
  const s = useStation()
  const { run, busy } = useAction()
  return {
    busy,
    start: () => run('power', () => api.post(s.base + '/start'), t('the_station_is_on_air')),
    stop: async () => {
      if (await confirm({ title: t('stop_broadcasting_question'), body: t('the_station_stops_playing_for_every'), action: t('stop_broadcasting'), danger: true })) await run('power', () => api.post(s.base + '/stop'), t('broadcast_stopped'))
    },
  }
}
