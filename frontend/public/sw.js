// Shows the alerts of the shows people follow. It never touches the requests of the pages.
self.addEventListener('push', (e) => {
  let m = {}
  try {
    m = e.data.json()
  } catch {
    // an empty alert still has to show something
  }
  e.waitUntil(self.registration.showNotification(m.title || 'OpenRegia', { body: m.body, icon: m.icon, tag: m.tag, requireInteraction: !!m.alarm, ...(m.alarm && { renotify: true, vibrate: [600, 300, 600, 300, 600, 300, 600] }), data: { url: m.url } }))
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
