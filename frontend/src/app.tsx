import { Component, Suspense, useEffect, useLayoutEffect } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, Outlet, Route, Routes, useLocation, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { fetchAhead } from './lib/ahead'
import { ApiError, api } from './lib/api'
import { fresh } from './lib/fresh'
import { later } from './lib/later'
import { StationProvider, useMe, useStatus } from './lib/station'
import { LANGUAGES, savedLanguage, setLanguage } from './lib/i18n'
import { takePending } from './lib/prefs'
import { paintSize } from './lib/size'
import { applyTheme } from './lib/theme'
import { Button, Empty, Loading, Page, Panel, btn } from './ui'
import { StationShell, SystemShell } from './ui/shell'
import { TransmissionPage } from './ui/transmission'

// Each page is a file of its own, so the first load stays light.
const pages = new Set<() => Promise<any>>()
const page = <P = object,>(load: () => Promise<any>, name: string) => {
  pages.add(load)
  return later<P>(load, name)
}
/** Once the management area is up, the other pages arrive in the background: on a phone every tap would wait for a download. */
function useAllPages() {
  useEffect(() => {
    if ((navigator as { connection?: { saveData?: boolean } }).connection?.saveData) return
    const timer = setTimeout(() => void fetchAhead([...pages].filter((x) => x !== pub && x !== access)), 1200)
    return () => clearTimeout(timer)
  }, [])
}
const access = () => import('./pages/access')
const Login = page(access, 'Login')
const Recover = page(access, 'Recover')
const Setup = page(access, 'Setup')
const Stations = page(() => import('./pages/stations'), 'Stations')
const Overview = page(() => import('./pages/overview'), 'Overview')
const QueuePage = page(() => import('./pages/queue'), 'QueuePage')
const MusicPage = page(() => import('./pages/music'), 'MusicPage')
const playlists = () => import('./pages/playlists')
const PlaylistsPage = page(playlists, 'PlaylistsPage')
const PlaylistPage = page(playlists, 'PlaylistPage')
const CalendarPage = page(() => import('./pages/calendar'), 'CalendarPage')
const DjsPage = page(() => import('./pages/djs'), 'DjsPage')
const StudioPage = page(() => import('./pages/studio'), 'StudioPage')
const InboxPage = page(() => import('./pages/inbox'), 'InboxPage')
const ListenersPage = page(() => import('./pages/listeners'), 'ListenersPage')
const StatsPage = page(() => import('./pages/stats'), 'StatsPage')
const RoyaltiesPage = page(() => import('./pages/royalties'), 'RoyaltiesPage')
const CheckupPage = page(() => import('./pages/checkup'), 'CheckupPage')
const HistoryPage = page(() => import('./pages/history'), 'HistoryPage')
const podcasts = () => import('./pages/podcasts')
const PodcastsPage = page(podcasts, 'PodcastsPage')
const PodcastPage = page(podcasts, 'PodcastPage')
const ClipsPage = page(() => import('./pages/clips'), 'ClipsPage')
const ShowsPage = page(() => import('./pages/shows'), 'ShowsPage')
const SponsorsPage = page(() => import('./pages/sponsors'), 'SponsorsPage')
const AnnouncementsPage = page(() => import('./pages/announcements'), 'AnnouncementsPage')
const StandbyPage = page(() => import('./pages/standby'), 'StandbyPage')
const IntegrationsPage = page(() => import('./pages/integrations'), 'IntegrationsPage')
const AudioPage = page(() => import('./pages/audio'), 'AudioPage')
const settings = () => import('./pages/settings')
const SettingsPage = page(settings, 'SettingsPage')
const BrandingPage = page(settings, 'BrandingPage')
const LogPage = page(settings, 'LogPage')
const VideoEditor = page(() => import('./pages/video-editor'), 'VideoEditor')
const ThemeEditor = page(() => import('./pages/theme-editor'), 'ThemeEditor')
const system = () => import('./pages/system')
const SystemPage = page(system, 'SystemPage')
const StoragePage = page(system, 'StoragePage')
const BackupPage = page(system, 'BackupPage')
const FieldsPage = page(system, 'FieldsPage')
const StatusPage = page(system, 'StatusPage')
const MovePage = page(() => import('./pages/move'), 'MovePage')
const UpdatesPage = page(() => import('./pages/updates'), 'UpdatesPage')
const AuditPage = page(system, 'AuditPage')
const UsersPage = page(() => import('./pages/users'), 'UsersPage')
const account = () => import('./pages/account')
const AccountPage = page(account, 'AccountPage')
const SecurityPage = page(account, 'SecurityPage')
const KeysPage = page(account, 'KeysPage')
const ApiPage = page(account, 'ApiPage')
const pub = () => import('./pages/public')
const PublicHome = page(pub, 'PublicHome')
const PublicStation = page<{ short?: string }>(pub, 'PublicStation')
const PublicPodcast = page(pub, 'PublicPodcast')
const PublicShow = page(pub, 'PublicShow')
const PublicDj = page(pub, 'PublicDj')
const GuestPage = page(() => import('./pages/guest'), 'GuestPage')
const EmbedPage = page(pub, 'EmbedPage')

class Guard extends Component<{ children: ReactNode; k: string }, { e: Error | null }> {
  state = { e: null as Error | null }
  static getDerivedStateFromError(e: Error) {
    return { e }
  }
  componentDidUpdate(p: { k: string }) {
    if (p.k !== this.props.k && this.state.e) this.setState({ e: null })
  }
  render() {
    if (!this.state.e) return this.props.children
    return (
      <Page title={t('this_page_didnt_open')}>
        <Panel>
          <p className="mb-4 text-sm text-muted">{this.state.e.message}</p>
          <Button variant="primary" onClick={() => location.reload()}>
            {t('reload_the_page')}
          </Button>
        </Panel>
      </Page>
    )
  }
}

function Private({ children }: { children: ReactNode }) {
  const me = useMe()
  const loc = useLocation()
  const st = useStatus()
  const user = me.data?.user
  useEffect(() => {
    if (!user) return
    const pending = takePending()
    if (pending) {
      void api.put('/me', pending).then(() => me.refetch())
      return
    }
    applyTheme(user.theme)
    if (user.locale !== savedLanguage() && (!user.locale || LANGUAGES.some((l) => l.code === user.locale))) setLanguage(user.locale)
  }, [user?.theme, user?.locale]) // eslint-disable-line
  if (st.data && !st.data.setup_done) return <Navigate to="/setup" replace />
  if (me.error instanceof ApiError && me.error.status === 401) return <Navigate to={`/login?next=${encodeURIComponent(loc.pathname + loc.search)}`} replace />
  if (me.error)
    return (
      <Page title={t('openregia_isnt_responding')}>
        <p className="text-muted">{me.error.message}</p>
        <Button className="justify-self-start" onClick={() => me.refetch()}>
          {t('try_again')}
        </Button>
      </Page>
    )
  if (!me.data) return <Loading />
  return children
}

function Body() {
  const { pathname } = useLocation()
  useAllPages()
  return (
    <Guard k={pathname}>
      {/* A key per section: without it the old page stays on screen, as if the tap had been missed, until the new one is ready. */}
      <Suspense key={pathname.split('/').slice(0, 4).join('/')} fallback={<Loading rows={8} />}>
        <Outlet />
      </Suspense>
    </Guard>
  )
}

function StationRoot({ bare }: { bare?: boolean }) {
  const ref = useParams().station!
  const { pathname, search } = useLocation()
  const station = useMe().data!.stations.find((s) => s.uuid === ref || String(s.id) === ref)
  if (!station)
    return (
      <div className="grid min-h-dvh content-center">
        <Empty
          title={t('station_not_found')}
          action={
            <Link to="/stations" className={btn('primary')}>
              {t('go_to_my_stations')}
            </Link>
          }
        >
          {t('it_has_been_deleted')}
        </Empty>
      </div>
    )
  if (station.uuid !== ref) return <Navigate to={pathname.replace(ref, station.uuid) + search} replace /> // links saved when stations had a number
  return (
    <StationProvider key={station.id} station={station}>
      {bare ? <Outlet /> : <StationShell />}
    </StationProvider>
  )
}

const NotFound = () => (
  <Page title={t('page_not_found')}>
    <Link to="/stations" className={btn('primary') + ' justify-self-start'}>
      {t('go_to_my_stations')}
    </Link>
  </Page>
)

/** The root shows the public home page if enabled, otherwise the management area. */
function Home() {
  const st = useStatus().data
  if (!st) return null
  if (!st.setup_done) return <Navigate to="/setup" replace />
  if (st.home_station) return <PublicStation short={st.home_station} />
  return st.public_home ? <PublicHome /> : <Navigate to="/stations" replace />
}

export function App() {
  const st = useStatus().data
  const { pathname } = useLocation()
  useEffect(() => fresh.now(), [pathname]) // moving to another page is a good moment
  useLayoutEffect(paintSize, [pathname.split('/')[1]]) // eslint-disable-line -- only the control panel changes size
  useEffect(() => {
    if (!st?.custom_css) return
    const el = document.createElement('style')
    el.textContent = st.custom_css
    document.head.append(el)
    return () => el.remove()
  }, [st?.custom_css])
  return (
    <Suspense fallback={null}>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/login" element={<Login />} />
        <Route path="/recover" element={<Recover />} />
        <Route path="/setup" element={<Setup />} />
        <Route
          path="/station/:station"
          element={
            <Private>
              <StationRoot />
            </Private>
          }
        >
          <Route element={<Body />}>
            <Route index element={<Overview />} />
            <Route path="queue" element={<QueuePage />} />
            <Route path="music" element={<MusicPage />} />
            <Route path="playlists" element={<PlaylistsPage />} />
            <Route path="playlists/:id" element={<PlaylistPage />} />
            <Route path="schedule" element={<CalendarPage />} />
            <Route path="studio" element={<StudioPage />} />
            <Route path="djs" element={<DjsPage />} />
            <Route path="inbox" element={<InboxPage />} />
            <Route path="listeners" element={<ListenersPage />} />
            <Route path="stats/:view?" element={<StatsPage />} />
            <Route path="history" element={<HistoryPage />} />
            <Route path="checkup" element={<CheckupPage />} />
            <Route path="royalties" element={<RoyaltiesPage />} />
            <Route path="shows" element={<ShowsPage />} />
            <Route path="shows/recordings/:recording/videos" element={<ClipsPage />} />
            <Route path="sponsors" element={<SponsorsPage />} />
            <Route path="announcements" element={<AnnouncementsPage />} />
            <Route path="podcasts" element={<PodcastsPage />} />
            <Route path="podcasts/:id" element={<PodcastPage />} />
            <Route path="streams" element={<Navigate to="../audio" replace />} />
            <Route path="integrations/:view?" element={<IntegrationsPage />} />
            <Route path="public-page" element={<BrandingPage />} />
            <Route path="audio/:view?" element={<AudioPage />} />
            <Route path="settings" element={<SettingsPage />} />
            <Route path="logs" element={<LogPage />} />
            <Route path="*" element={<NotFound />} />
          </Route>
        </Route>
        <Route
          element={
            <Private>
              <SystemShell />
            </Private>
          }
        >
          <Route element={<Body />}>
            <Route path="/stations" element={<Stations />} />
            <Route path="/stations/azuracast" element={<MovePage />} />
            <Route path="/system" element={<SystemPage />} />
            <Route path="/system/users" element={<UsersPage />} />
            <Route path="/system/storage" element={<StoragePage />} />
            <Route path="/system/backups" element={<BackupPage />} />
            <Route path="/system/standby" element={<StandbyPage />} />
            <Route path="/system/fields" element={<FieldsPage />} />
            <Route path="/system/status" element={<StatusPage />} />
            <Route path="/system/updates" element={<UpdatesPage />} />
            <Route path="/system/activity" element={<AuditPage />} />
            <Route path="/account" element={<AccountPage />} />
            <Route path="/account/security" element={<SecurityPage />} />
            <Route path="/account/keys" element={<KeysPage />} />
            <Route path="/account/api" element={<ApiPage />} />
          </Route>
        </Route>
        <Route
          path="/station/:station/public-page/:theme"
          element={
            <Private>
              <StationRoot bare />
            </Private>
          }
        >
          <Route index element={<ThemeEditor />} />
        </Route>
        <Route
          path="/station/:station/live-video"
          element={
            <Private>
              <StationRoot bare />
            </Private>
          }
        >
          <Route index element={<VideoEditor />} />
        </Route>
        <Route
          path="/station/:station/transmission"
          element={
            <Private>
              <StationRoot bare />
            </Private>
          }
        >
          <Route index element={<TransmissionPage />} />
        </Route>
        <Route path="/:station" element={<PublicStation />} />
        <Route path="/:station/embed" element={<EmbedPage />} />
        <Route path="/:station/dj" element={<PublicDj />} />
        <Route path="/:station/guest" element={<GuestPage />} />
        <Route path="/:station/podcast/:id" element={<PublicPodcast />} />
        <Route path="/:station/show/:id" element={<PublicShow />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  )
}
