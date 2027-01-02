// Shows the alerts of the shows people follow. It never touches the requests of the pages, unless the station has a second address: then,
// when the first does not answer, a page opens from there.
const spare = new URL(location).searchParams.get('spare')
// An expired domain may lead to somebody else's page: it answers, but without our header. An error is this server starting again.
const answers = (at) =>
  fetch(at + '/healthz', { mode: 'no-cors', cache: 'no-store', signal: AbortSignal.timeout(6000) }).then(
    (r) => r.type === 'opaque' || !r.ok || r.headers.has('x-openregia') || Promise.reject(),
  )
if (spare)
  self.addEventListener('fetch', (e) => {
    if (e.request.mode !== 'navigate') return
    const { pathname, search } = new URL(e.request.url)
    const first = fetch(e.request)
    e.respondWith(
      Promise.all([first, answers('')]).then(
        ([page]) => page,
        // With no line at all the browser says so better.
        () => answers(spare).then(() => Response.redirect(spare + pathname + search), () => first),
      ),
    )
  })
self.addEventListener('push', (e) => {
  let m = {}
  try {
    m = e.data.json()
  } catch {
    // an empty alert still has to show something
  }
  e.waitUntil(self.registration.showNotification(m.title || 'OpenRegia', { body: m.body, icon: m.icon, tag: m.tag, requireInteraction: !!m.alarm, ...(m.again && { renotify: true, badge: '/icons/openregia-badge.png' }), ...(m.alarm && { renotify: true, vibrate: [600, 300, 600, 300, 600, 300, 600] }), data: { url: m.url } }))
})
self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const url = new URL(e.notification.data?.url || '/', location.origin).href
  e.waitUntil(
    clients.matchAll({ type: 'window', includeUncontrolled: true }).then((l) => {
      const open = l.find((c) => c.url === url)
      return open ? open.focus() : clients.openWindow(url)
    }),
  )
})
