import { useQuery } from '@tanstack/react-query'
import { Component, Suspense, useEffect } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, Outlet, Route, Routes, useLocation, useParams } from 'react-router'
import { LANGUAGES, savedLanguage, setLanguage, t } from '@/lib/i18n'
import { fetchAhead } from './lib/ahead'
import { ApiError, api } from './lib/api'
import { later } from './lib/later'
import { keepDevice, marked } from './lib/devices'
import { applyEase } from './lib/ease'
import { takePending } from './lib/prefs'
import { StationProvider, useMe, useStatus } from './lib/station'
import { applyTheme } from './lib/theme'
import { Button, Empty, Loading, Page, Panel, btn } from './ui'
import { Finder } from './ui/finder'
import { StationShell, SystemShell } from './ui/shell'
import { TransmissionPage } from './ui/transmission'

// Each page is a file of its own, so the first load stays light.
const pages = new Set<() => Promise<any>>()
const page = <P extends object = object,>(load: () => Promise<any>, name: string) => {
  pages.add(load)
  return later<P>(load, name)
}
/** Once the management area is up, the other pages arrive in the background: on a phone every tap would wait for a download. */
function useAllPages() {
  useEffect(() => {
    if ((navigator as { connection?: { saveData?: boolean } }).connection?.saveData) return
    const timer = setTimeout(() => void fetchAhead([...pages].filter((x) => x !== access)), 1200)
    return () => clearTimeout(timer)
  }, [])
}
const access = () => import('./pages/access')
const Login = page(access, 'Login')
const Recover = page(access, 'Recover')
const Setup = page(access, 'Setup')
const Stations = page(() => import('./pages/stations'), 'Stations')
const Overview = page(() => import('./pages/overview'), 'Overview')
const MyPanelPage = page(() => import('./pages/my-panel'), 'MyPanelPage')
const QueuePage = page(() => import('./pages/queue'), 'QueuePage')
const MusicPage = page(() => import('./pages/music'), 'MusicPage')
const FindPage = page(() => import('./pages/find'), 'FindPage')
const CarePage = page(() => import('./pages/care'), 'CarePage')
const DoublesPage = page(() => import('./pages/doubles'), 'DoublesPage')
const XrayPage = page(() => import('./pages/xray'), 'XrayPage')
const MissingPage = page(() => import('./pages/missing'), 'MissingPage')
const SingingPage = page(() => import('./pages/singing'), 'SingingPage')
const playlists = () => import('./pages/playlists')
const PlaylistsPage = page(playlists, 'PlaylistsPage')
const PlaylistPage = page(playlists, 'PlaylistPage')
const ElsewherePage = page(() => import('./pages/elsewhere'), 'ElsewherePage')
const CalendarPage = page(() => import('./pages/calendar'), 'CalendarPage')
const DjsPage = page(() => import('./pages/djs'), 'DjsPage')
const StudioPage = page(() => import('./pages/studio'), 'StudioPage')
const BoardPage = page(() => import('./pages/board'), 'BoardPage')
const DirectPage = page(() => import('./pages/direct'), 'DirectPage')
const PracticePage = page(() => import('./pages/practice'), 'PracticePage')
const PracticeReportPage = page(() => import('./pages/practice'), 'PracticeReportPage')
const InboxPage = page(() => import('./pages/inbox'), 'InboxPage')
const room = () => import('./pages/room')
const RoomPage = page(room, 'RoomPage')
const RoomAlone = page(room, 'RoomAlone')
const SocialPage = page(() => import('./pages/social'), 'SocialPage')
const PostPage = page(() => import('./pages/posts'), 'PostPage')
const LetterPage = page(() => import('./pages/letter'), 'LetterPage')
const SupportersPage = page(() => import('./pages/supporters'), 'SupportersPage')
const GoalsPage = page(() => import('./pages/goals'), 'GoalsPage')
const MatchesPage = page(() => import('./pages/matches'), 'MatchesPage')
const LanguagesPage = page(() => import('./pages/languages'), 'LanguagesPage')
const QuizzesPage = page(() => import('./pages/quizzes'), 'QuizzesPage')
const VenuePage = page(() => import('./pages/venue'), 'VenuePage')
const ChartPage = page(() => import('./pages/chart'), 'ChartPage')
const ListenersPage = page(() => import('./pages/listeners'), 'ListenersPage')
const StatsPage = page(() => import('./pages/stats'), 'StatsPage')
const RoyaltiesPage = page(() => import('./pages/royalties'), 'RoyaltiesPage')
const CheckupPage = page(() => import('./pages/checkup'), 'CheckupPage')
const TrackPage = page(() => import('./pages/track'), 'TrackPage')
const HistoryPage = page(() => import('./pages/history'), 'HistoryPage')
const podcasts = () => import('./pages/podcasts')
const PodcastsPage = page(podcasts, 'PodcastsPage')
const PodcastPage = page(podcasts, 'PodcastPage')
const WordsPage = page(() => import('./pages/words'), 'WordsPage')
const SaidPage = page(() => import('./pages/said'), 'SaidPage')
const OnAirPage = page(() => import('./pages/on-air'), 'OnAirPage')
const PrivacyPage = page(() => import('./pages/privacy'), 'PrivacyPage')
const ConsentPage = page(() => import('./pages/consent'), 'ConsentPage')
const EpisodePage = page(() => import('./pages/episode'), 'EpisodePage')
const ClipsPage = page(() => import('./pages/clips'), 'ClipsPage')
const ClocksPage = page(() => import('./pages/clock'), 'ClocksPage')
const ChannelPage = page(() => import('./pages/channel'), 'ChannelPage')
const RehearsalPage = page(() => import('./pages/rehearsal'), 'RehearsalPage')
const SeasonsPage = page(() => import('./pages/seasons'), 'SeasonsPage')
const RotationPage = page(() => import('./pages/rotation'), 'RotationPage')
const EnergyPage = page(() => import('./pages/energy'), 'EnergyPage')
const TransitionsPage = page(() => import('./pages/transitions'), 'TransitionsPage')
const WeekPage = page(() => import('./pages/week'), 'WeekPage')
const prepared = () => import('./pages/prepared')
const PreparedPage = page(prepared, 'PreparedPage')
const PreparedShowPage = page(prepared, 'PreparedShowPage')
const ReelsPage = page(() => import('./pages/reels'), 'ReelsPage')
const ReelPage = page(() => import('./pages/reel'), 'ReelPage')
const RundownsPage = page(() => import('./pages/rundowns'), 'RundownsPage')
const RundownPage = page(() => import('./pages/rundowns'), 'RundownPage')
const ShowsPage = page(() => import('./pages/shows'), 'ShowsPage')
const EventsPage = page(() => import('./pages/events'), 'EventsPage')
const AdSalesPage = page(() => import('./pages/adsales'), 'AdSalesPage')
const NumbersSetup = page(() => import('./pages/numbers'), 'NumbersSetup')
const StatusPagePage = page(() => import('./pages/status-page'), 'StatusPagePage')
const FoundPage = page(() => import('./pages/found'), 'FoundPage')
const PlacesPage = page(() => import('./pages/places'), 'PlacesPage')
const SponsorsPage = page(() => import('./pages/sponsors'), 'SponsorsPage')
const BedsPage = page(() => import('./pages/beds'), 'BedsPage')
const JinglesPage = page(() => import('./pages/jingles'), 'JinglesPage')
const AuditionsPage = page(() => import('./pages/auditions'), 'AuditionsPage')
const ArtistsPage = page(() => import('./pages/artists'), 'ArtistsPage')
const AnnouncementsPage = page(() => import('./pages/announcements'), 'AnnouncementsPage')
const NewsroomPage = page(() => import('./pages/newsroom'), 'NewsroomPage')
const InstallmentsPage = page(() => import('./pages/installments'), 'InstallmentsPage')
const InstallmentPage = page(() => import('./pages/installments'), 'InstallmentPage')
const OnThisDayPage = page(() => import('./pages/on-this-day'), 'OnThisDayPage')
const MemoryPage = page(() => import('./pages/memory'), 'MemoryPage')
const PersonPage = page(() => import('./pages/memory'), 'PersonPage')
const TapesPage = page(() => import('./pages/tapes'), 'TapesPage')
const TapePage = page(() => import('./pages/tapes'), 'TapePage')
const TwoYesesPage = page(() => import('./pages/two-yeses'), 'TwoYesesPage')
const StationTwoYesesPage = page(() => import('./pages/two-yeses'), 'StationTwoYesesPage')
const ArchivePage = page(() => import('./pages/archive'), 'ArchivePage')
const ArchiveItemPage = page(() => import('./pages/archive'), 'ArchiveItemPage')
const SourcesPage = page(() => import('./pages/sources'), 'SourcesPage')
const StandbyPage = page(() => import('./pages/standby'), 'StandbyPage')
const IntegrationsPage = page(() => import('./pages/integrations'), 'IntegrationsPage')
const AudioPage = page(() => import('./pages/audio'), 'AudioPage')
const settings = () => import('./pages/settings')
const SettingsPage = page(settings, 'SettingsPage')
const BrandingPage = page(settings, 'BrandingPage')
const TemplatesPage = page(() => import('./pages/templates'), 'TemplatesPage')
const StationFilePage = page(() => import('./pages/station-file'), 'StationFilePage')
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
const HelpPage = page(() => import('./pages/help'), 'HelpPage')
const AuditPage = page(() => import('./pages/activity'), 'AuditPage')
const UsersPage = page(() => import('./pages/users'), 'UsersPage')
const account = () => import('./pages/account')
const AccountPage = page(account, 'AccountPage')
const SecurityPage = page(account, 'SecurityPage')
const KeysPage = page(account, 'KeysPage')
const ApiPage = page(account, 'ApiPage')
const NotificationsPage = page(() => import('./pages/notifications'), 'NotificationsPage')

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
    if (user.ease) applyEase(user.ease)
    if (user.locale !== savedLanguage() && (!user.locale || LANGUAGES.some((l) => l.code === user.locale))) setLanguage(user.locale)
  }, [user?.theme, user?.locale, JSON.stringify(user?.ease)]) // eslint-disable-line
  // Once for each sign-in: signing out empties these answers.
  useQuery({ queryKey: ['this-device'], queryFn: keepDevice, enabled: !!user && marked(user.id), staleTime: Infinity, gcTime: Infinity, retry: false })
  if (st.data && !st.data.setup_done) return <Navigate to="/setup" replace />
  if (me.error instanceof ApiError && me.error.status === 401) return <Navigate to={`/login?next=${encodeURIComponent(loc.pathname + loc.search)}`} replace />
  if (me.error && !me.data) // otherwise the page stays: a live show can be going on in it
    return (
      <Page title={t('openregia_isnt_responding')}>
        <p className="text-muted">{me.error.message}</p>
        <Button className="justify-self-start" onClick={() => me.refetch()}>
          {t('try_again')}
        </Button>
      </Page>
    )
  if (!me.data) return <Loading />
  return (
    <>
      {children}
      <Finder />
    </>
  )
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
      <main className="grid min-h-dvh content-center">
        <h1 className="sr-only">{t('station_not_found')}</h1>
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
      </main>
    )
  if (station.uuid !== ref) return <Navigate to={pathname.replace(ref, station.uuid) + search} replace /> // links saved when stations had a number
  if (!bare && !station.permissions.includes('view')) return <Navigate to={`/station/${station.uuid}/keep-order`} replace />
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

/** The control panel: everything that takes an account. */
export function Manage() {
  return (
    <Routes>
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
          <Route path="my-panel" element={<MyPanelPage />} />
          <Route path="queue" element={<QueuePage />} />
          <Route path="music" element={<MusicPage />} />
          <Route path="music/find" element={<FindPage />} />
          <Route path="music/care" element={<CarePage />} />
          <Route path="music/track/:ref" element={<TrackPage />} />
          <Route path="music/doubles" element={<DoublesPage />} />
          <Route path="music/xray" element={<XrayPage />} />
          <Route path="music/missing" element={<MissingPage />} />
          <Route path="music/singing" element={<SingingPage />} />
          <Route path="playlists" element={<PlaylistsPage />} />
          <Route path="playlists/from" element={<ElsewherePage />} />
          <Route path="playlists/:id" element={<PlaylistPage />} />
          <Route path="schedule" element={<CalendarPage />} />
          <Route path="schedule/clock" element={<ClocksPage />} />
          <Route path="schedule/rehearsal" element={<RehearsalPage />} />
          <Route path="schedule/seasons" element={<SeasonsPage />} />
          <Route path="schedule/test" element={<ChannelPage />} />
          <Route path="schedule/rotation" element={<RotationPage />} />
          <Route path="schedule/energy" element={<EnergyPage />} />
          <Route path="schedule/transitions" element={<TransitionsPage />} />
          <Route path="schedule/week" element={<WeekPage />} />
          <Route path="rundowns" element={<RundownsPage />} />
          <Route path="rundowns/:id" element={<RundownPage />} />
          <Route path="prepared" element={<PreparedPage />} />
          <Route path="prepared/:id" element={<PreparedShowPage />} />
          <Route path="reels" element={<ReelsPage />} />
          <Route path="reels/:id" element={<ReelPage />} />
          <Route path="studio" element={<StudioPage />} />
          <Route path="board" element={<BoardPage />} />
          <Route path="direct" element={<DirectPage />} />
          <Route path="practice" element={<PracticePage />} />
          <Route path="practice/:practice" element={<PracticeReportPage />} />
          <Route path="djs" element={<DjsPage />} />
          <Route path="inbox" element={<InboxPage />} />
          <Route path="room" element={<RoomPage />} />
          <Route path="letter" element={<LetterPage />} />
          <Route path="social/posts/:post" element={<PostPage />} />
          <Route path="social/:view?" element={<SocialPage />} />
          <Route path="supporters" element={<SupportersPage />} />
          <Route path="goals" element={<GoalsPage />} />
          <Route path="matches" element={<MatchesPage />} />
          <Route path="languages" element={<LanguagesPage />} />
          <Route path="quizzes" element={<QuizzesPage />} />
          <Route path="venue" element={<VenuePage />} />
          <Route path="chart" element={<ChartPage />} />
          <Route path="listeners" element={<ListenersPage />} />
          <Route path="stats/:view?" element={<StatsPage />} />
          <Route path="history" element={<HistoryPage />} />
          <Route path="checkup" element={<CheckupPage />} />
          <Route path="royalties" element={<RoyaltiesPage />} />
          <Route path="shows" element={<ShowsPage />} />
          <Route path="events" element={<EventsPage />} />
          <Route path="shows/recordings/:recording/videos" element={<ClipsPage />} />
          <Route path="shows/recordings/:recording/words" element={<WordsPage />} />
          <Route path="ad-sales" element={<AdSalesPage />} />
          <Route path="numbers" element={<NumbersSetup />} />
          <Route path="sponsors" element={<SponsorsPage />} />
          <Route path="places" element={<PlacesPage />} />
          <Route path="found" element={<FoundPage />} />
          <Route path="status-page" element={<StatusPagePage />} />
          <Route path="announcements" element={<AnnouncementsPage />} />
          <Route path="newsroom" element={<NewsroomPage />} />
          <Route path="installments" element={<InstallmentsPage />} />
          <Route path="installments/:id" element={<InstallmentPage />} />
          <Route path="on-this-day" element={<OnThisDayPage />} />
          <Route path="memory/people/:id" element={<PersonPage />} />
          <Route path="memory/*" element={<MemoryPage />} />
          <Route path="tapes" element={<TapesPage />} />
          <Route path="tapes/:id" element={<TapePage />} />
          <Route path="two-yeses" element={<StationTwoYesesPage />} />
          <Route path="archive" element={<ArchivePage />} />
          <Route path="archive/:id" element={<ArchiveItemPage />} />
          <Route path="jingles" element={<JinglesPage />} />
          <Route path="beds" element={<BedsPage />} />
          <Route path="auditions" element={<AuditionsPage />} />
          <Route path="artists" element={<ArtistsPage />} />
          <Route path="podcasts" element={<PodcastsPage />} />
          <Route path="podcasts/:id" element={<PodcastPage />} />
          <Route path="podcasts/:id/episodes/:episode" element={<EpisodePage />} />
          <Route path="words" element={<SaidPage />} />
          <Route path="on-air" element={<OnAirPage />} />
          <Route path="consent" element={<ConsentPage />} />
          <Route path="privacy/:view?" element={<PrivacyPage />} />
          <Route path="streams" element={<Navigate to="../audio" replace />} />
          <Route path="integrations/:view?" element={<IntegrationsPage />} />
          <Route path="public-page" element={<BrandingPage />} />
          <Route path="audio/:view?" element={<AudioPage />} />
          <Route path="settings" element={<SettingsPage />} />
          <Route path="templates" element={<TemplatesPage />} />
          <Route path="settings/file" element={<StationFilePage />} />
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
          <Route path="/system/two-yeses" element={<TwoYesesPage />} />
          <Route path="/system/storage" element={<StoragePage />} />
          <Route path="/system/sources" element={<SourcesPage />} />
          <Route path="/system/backups" element={<BackupPage />} />
          <Route path="/system/standby" element={<StandbyPage />} />
          <Route path="/system/fields" element={<FieldsPage />} />
          <Route path="/system/status" element={<StatusPage />} />
          <Route path="/system/updates" element={<UpdatesPage />} />
          <Route path="/system/help" element={<HelpPage />} />
          <Route path="/system/activity" element={<AuditPage />} />
          <Route path="/account" element={<AccountPage />} />
          <Route path="/account/notifications" element={<NotificationsPage />} />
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
        path="/station/:station/keep-order"
        element={
          <Private>
            <StationRoot bare />
          </Private>
        }
      >
        <Route element={<Body />}>
          <Route index element={<RoomAlone />} />
        </Route>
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
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
