import { Suspense, useEffect, useLayoutEffect } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router'
import { first } from './lib/first'
import { fresh } from './lib/fresh'
import { allTexts } from './lib/i18n'
import { later } from './lib/later'
import { paintSize } from './lib/size'
import { useStatus } from './lib/station'
import type { Status } from './lib/types'
import { inPanel, ownCode } from './lib/where'
import type { Pub } from './public/data'

const pub = () => import('./pages/public')
const PublicHome = later(pub, 'PublicHome')
const PublicStation = later<{ short?: string }>(pub, 'PublicStation')
const PublicPodcast = later(pub, 'PublicPodcast')
const PublicShow = later(pub, 'PublicShow')
const PublicDay = later(() => import('./public/day'), 'PublicDay')
const MyTracks = later(() => import('./public/tracks'), 'MyTracks')
const YearPage = later(() => import('./public/year'), 'YearPage')
const EventPage = later(() => import('./public/event'), 'EventPage')
const NoticePage = later(() => import('./public/notice'), 'NoticePage')
const PublicArchive = later(() => import('./public/archive'), 'PublicArchive')
const PublicArchivePiece = later(() => import('./public/archive'), 'PublicArchivePiece')
const PublicTogether = later(() => import('./public/together'), 'PublicTogether')
const LetterPage = later(() => import('./public/letter'), 'LetterPage')
const ThanksPage = later(() => import('./public/thanks'), 'ThanksPage')
const EmbedPage = later(pub, 'EmbedPage')
// These say much more than the others: their texts come first.
const PublicDj = later(() => allTexts().then(() => import('./pages/dj')), 'PublicDj')
const PrompterPage = later(() => allTexts().then(() => import('./pages/prompter')), 'PrompterPage')
const CuesPage = later(() => allTexts().then(() => import('./pages/cues')), 'CuesPage')
const HerePage = later(() => allTexts().then(() => import('./pages/here')), 'HerePage')
const ScreenPage = later(() => allTexts().then(() => import('./pages/screen')), 'ScreenPage')
const GuestPage = later(() => allTexts().then(() => import('./pages/guest')), 'GuestPage')
const PersonOpen = later(() => allTexts().then(() => import('./pages/person-open')), 'PersonOpen')
const MyPage = later(() => allTexts().then(() => import('./pages/person-open')), 'MyPage')
const AnswerPage = later(() => allTexts().then(() => import('./pages/answer')), 'AnswerPage')
const MatchPage = later(() => allTexts().then(() => import('./pages/match')), 'MatchPage')
const CameraPage = later(() => allTexts().then(() => import('./pages/camera')), 'CameraPage')
const InterpreterPage = later(() => allTexts().then(() => import('./pages/interpreter')), 'InterpreterPage')
const MonthPage = later(() => allTexts().then(() => import('./pages/month-open')), 'MonthPage')
const NumbersPage = later(() => allTexts().then(() => import('./pages/numbers-open')), 'NumbersPage')
const StatusOpen = later(() => allTexts().then(() => import('./pages/status-open')), 'StatusOpen')
const PlacePage = later(() => allTexts().then(() => import('./pages/place-open')), 'PlacePage')
const SponsorPage = later(() => allTexts().then(() => import('./pages/sponsor-open')), 'SponsorPage')
const ArtistsOpenPage = later(() => allTexts().then(() => import('./pages/artists-open')), 'ArtistsOpenPage')
const Manage = later(() => allTexts().then(() => import('./manage')), 'Manage')

/** Brings what a listener is about to see, so that the first thing shown is the page and not an empty one. */
export async function bring() {
  const m = await PublicStation.get().then(pub)
  const [, short, more] = location.pathname.split('/')
  const pubs = first<Pub>(`/public/${short || first<Status>('/status').initialData()?.home_station}`).initialData()
  if (pubs && !more) await m.bring(pubs.theme)
}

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
  useLayoutEffect(paintSize, [pathname.split('/')[1]]) // only the control panel changes size
  useEffect(() => {
    if (!st?.custom_css) return
    const el = document.createElement('style')
    el.textContent = st.custom_css
    document.head.append(el)
    return () => el.remove()
  }, [st?.custom_css])
  if (inPanel(pathname) && ownCode()) { // the code added to a public page must not see who signs in
    location.reload()
    return null
  }
  if (inPanel(pathname))
    return (
      <Suspense fallback={null}>
        <Manage />
      </Suspense>
    )
  return (
    <Suspense fallback={null}>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/:station" element={<PublicStation />} />
        <Route path="/:station/embed" element={<EmbedPage />} />
        <Route path="/:station/dj" element={<PublicDj />} />
        <Route path="/:station/guest" element={<GuestPage />} />
        <Route path="/:station/answer" element={<AnswerPage />} />
        <Route path="/:station/person/:id" element={<PersonOpen />} />
        <Route path="/:station/my-page" element={<MyPage />} />
        <Route path="/:station/match" element={<MatchPage />} />
        <Route path="/:station/camera" element={<CameraPage />} />
        <Route path="/:station/interpreter" element={<InterpreterPage />} />
        <Route path="/:station/prompter" element={<PrompterPage />} />
        <Route path="/:station/cues" element={<CuesPage />} />
        <Route path="/:station/here" element={<HerePage />} />
        <Route path="/:station/screen" element={<ScreenPage />} />
        <Route path="/:station/podcast/:id" element={<PublicPodcast />} />
        <Route path="/:station/show/:id" element={<PublicShow />} />
        <Route path="/:station/event/:id" element={<EventPage />} />
        <Route path="/:station/archive" element={<PublicArchive />} />
        <Route path="/:station/archive/:id" element={<PublicArchivePiece />} />
        <Route path="/:station/songs" element={<PublicDay />} />
        <Route path="/:station/my-tracks" element={<MyTracks />} />
        <Route path="/:station/year/:year" element={<YearPage />} />
        <Route path="/:station/letter/:key" element={<LetterPage />} />
        <Route path="/:station/thanks" element={<ThanksPage />} />
        <Route path="/:station/together" element={<PublicTogether />} />
        <Route path="/:station/privacy" element={<NoticePage />} />
        <Route path="/:station/month/:key" element={<MonthPage />} />
        <Route path="/:station/numbers/:key" element={<NumbersPage />} />
        <Route path="/:station/sponsor/:key" element={<SponsorPage />} />
        <Route path="/:station/place/:key" element={<PlacePage />} />
        <Route path="/:station/status" element={<StatusOpen />} />
        <Route path="/:station/send-music" element={<ArtistsOpenPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  )
}
