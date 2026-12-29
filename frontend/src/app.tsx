import { Component, Suspense, lazy, useEffect } from 'react'
import type { ComponentType, ReactNode } from 'react'
import { Link, Navigate, Outlet, Route, Routes, useLocation, useParams } from 'react-router'
import { ApiError } from './lib/api'
import { StationProvider, useMe, useStatus } from './lib/station'
import { applyTheme } from './lib/theme'
import { Button, Empty, Loading, Page, Panel, btn } from './ui'
import { StationShell, SystemShell } from './ui/shell'

// Ogni pagina si scarica quando serve: la prima apertura resta leggera.
const page = <M extends Record<string, any>>(load: () => Promise<M>, name: keyof M) => lazy(() => load().then((m) => ({ default: m[name] as ComponentType })))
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
const HistoryPage = page(() => import('./pages/history'), 'HistoryPage')
const podcasts = () => import('./pages/podcasts')
const PodcastsPage = page(podcasts, 'PodcastsPage')
const PodcastPage = page(podcasts, 'PodcastPage')
const distribution = () => import('./pages/distribution')
const OutputsPage = page(distribution, 'OutputsPage')
const IntegrationsPage = page(distribution, 'IntegrationsPage')
const settings = () => import('./pages/settings')
const SettingsPage = page(settings, 'SettingsPage')
const AudioPage = page(settings, 'AudioPage')
const BrandingPage = page(settings, 'BrandingPage')
const LogPage = page(settings, 'LogPage')
const system = () => import('./pages/system')
const SystemPage = page(system, 'SystemPage')
const StoragePage = page(system, 'StoragePage')
const BackupPage = page(system, 'BackupPage')
const FieldsPage = page(system, 'FieldsPage')
const StatusPage = page(system, 'StatusPage')
const AuditPage = page(system, 'AuditPage')
const UsersPage = page(() => import('./pages/users'), 'UsersPage')
const account = () => import('./pages/account')
const AccountPage = page(account, 'AccountPage')
const SecurityPage = page(account, 'SecurityPage')
const KeysPage = page(account, 'KeysPage')
const ApiPage = page(account, 'ApiPage')
const pub = () => import('./pages/public')
const PublicHome = page(pub, 'PublicHome')
const PublicStation = page(pub, 'PublicStation')
const PublicPodcast = page(pub, 'PublicPodcast')
const PublicDj = page(pub, 'PublicDj')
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
      <Page title="Questa pagina non si è aperta">
        <Panel>
          <p className="mb-4 text-sm text-muted">{this.state.e.message}</p>
          <Button variant="primary" onClick={() => location.reload()}>
            Ricarica la pagina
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
  useEffect(() => {
    if (me.data) applyTheme(me.data.user.theme)
  }, [me.data?.user.theme]) // eslint-disable-line
  if (st.data && !st.data.setup_done) return <Navigate to="/configurazione" replace />
  if (me.error instanceof ApiError && me.error.status === 401) return <Navigate to={`/accedi?poi=${encodeURIComponent(loc.pathname + loc.search)}`} replace />
  if (me.error)
    return (
      <Page title="Il gestionale non risponde">
        <p className="text-muted">{me.error.message}</p>
        <Button className="justify-self-start" onClick={() => me.refetch()}>
          Riprova
        </Button>
      </Page>
    )
  if (!me.data) return <Loading />
  return children
}

const Body = () => (
  <Guard k={useLocation().pathname}>
    <Suspense fallback={<Loading rows={8} />}>
      <Outlet />
    </Suspense>
  </Guard>
)

function StationRoot() {
  const id = Number(useParams().station)
  const me = useMe().data!
  if (!me.stations.some((s) => s.id === id))
    return (
      <div className="grid min-h-dvh content-center">
        <Empty
          title="Stazione non trovata"
          action={
            <Link to="/stazioni" className={btn('primary')}>
              Vai alle mie stazioni
            </Link>
          }
        >
          È stata eliminata, oppure il tuo account non può vederla.
        </Empty>
      </div>
    )
  return (
    <StationProvider key={id} id={id} me={me}>
      <StationShell />
    </StationProvider>
  )
}

const NotFound = () => (
  <Page title="Pagina non trovata">
    <Link to="/stazioni" className={btn('primary') + ' justify-self-start'}>
      Vai alle mie stazioni
    </Link>
  </Page>
)

/** La radice porta alla vetrina pubblica, se attiva, altrimenti al gestionale. */
function Home() {
  const st = useStatus().data
  if (!st) return null
  if (!st.setup_done) return <Navigate to="/configurazione" replace />
  return st.public_home ? <PublicHome /> : <Navigate to="/stazioni" replace />
}

export function App() {
  const st = useStatus().data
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
        <Route path="/accedi" element={<Login />} />
        <Route path="/recupera" element={<Recover />} />
        <Route path="/configurazione" element={<Setup />} />
        <Route
          path="/stazione/:station"
          element={
            <Private>
              <StationRoot />
            </Private>
          }
        >
          <Route element={<Body />}>
            <Route index element={<Overview />} />
            <Route path="coda" element={<QueuePage />} />
            <Route path="musica" element={<MusicPage />} />
            <Route path="playlist" element={<PlaylistsPage />} />
            <Route path="playlist/:id" element={<PlaylistPage />} />
            <Route path="palinsesto" element={<CalendarPage />} />
            <Route path="studio" element={<StudioPage />} />
            <Route path="dj" element={<DjsPage />} />
            <Route path="messaggi" element={<InboxPage />} />
            <Route path="ascoltatori" element={<ListenersPage />} />
            <Route path="statistiche/:view?" element={<StatsPage />} />
            <Route path="storico" element={<HistoryPage />} />
            <Route path="podcast" element={<PodcastsPage />} />
            <Route path="podcast/:id" element={<PodcastPage />} />
            <Route path="ascolto" element={<OutputsPage />} />
            <Route path="integrazioni" element={<IntegrationsPage />} />
            <Route path="aspetto" element={<BrandingPage />} />
            <Route path="audio" element={<AudioPage />} />
            <Route path="impostazioni" element={<SettingsPage />} />
            <Route path="log" element={<LogPage />} />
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
            <Route path="/stazioni" element={<Stations />} />
            <Route path="/sistema" element={<SystemPage />} />
            <Route path="/sistema/utenti" element={<UsersPage />} />
            <Route path="/sistema/archivi" element={<StoragePage />} />
            <Route path="/sistema/backup" element={<BackupPage />} />
            <Route path="/sistema/campi" element={<FieldsPage />} />
            <Route path="/sistema/stato" element={<StatusPage />} />
            <Route path="/sistema/registro" element={<AuditPage />} />
            <Route path="/account" element={<AccountPage />} />
            <Route path="/account/sicurezza" element={<SecurityPage />} />
            <Route path="/account/chiavi" element={<KeysPage />} />
            <Route path="/account/api" element={<ApiPage />} />
          </Route>
        </Route>
        <Route path="/:station" element={<PublicStation />} />
        <Route path="/:station/embed" element={<EmbedPage />} />
        <Route path="/:station/dj" element={<PublicDj />} />
        <Route path="/:station/podcast/:id" element={<PublicPodcast />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  )
}
