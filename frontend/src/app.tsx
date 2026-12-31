import { Suspense, useEffect, useLayoutEffect } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router'
import { fresh } from './lib/fresh'
import { allTexts } from './lib/i18n'
import { later } from './lib/later'
import { paintSize } from './lib/size'
import { useStatus } from './lib/station'
import { inPanel, ownCode } from './lib/where'

const pub = () => import('./pages/public')
const PublicHome = later(pub, 'PublicHome')
const PublicStation = later<{ short?: string }>(pub, 'PublicStation')
const PublicPodcast = later(pub, 'PublicPodcast')
const PublicShow = later(pub, 'PublicShow')
const PublicDay = later(() => import('./public/day'), 'PublicDay')
const EmbedPage = later(pub, 'EmbedPage')
// These say much more than the others: their texts come first.
const PublicDj = later(() => allTexts().then(() => import('./pages/dj')), 'PublicDj')
const GuestPage = later(() => allTexts().then(() => import('./pages/guest')), 'GuestPage')
const Manage = later(() => allTexts().then(() => import('./manage')), 'Manage')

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
        <Route path="/:station/podcast/:id" element={<PublicPodcast />} />
        <Route path="/:station/show/:id" element={<PublicShow />} />
        <Route path="/:station/songs" element={<PublicDay />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  )
}
