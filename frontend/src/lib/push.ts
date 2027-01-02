import { api } from './api'
import { worker } from './spare'

// What the alerts of the browsers need, for the listeners (public/alerts.tsx) and for who manages a station (pages/notifications.tsx).

export const able = () => window.isSecureContext && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
/** On iPhone and iPad alerts exist only for the pages added to the Home Screen. */
export const apple = () => /iP(hone|ad|od)/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)

const bytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
export const current = async () => (await navigator.serviceWorker.getRegistration('/'))?.pushManager.getSubscription() ?? null

export const subscribe = async (short: string) => subscribeWith((await api.get<{ key: string }>(`/public/${short}/alerts`)).key)

/** With the key of the server, which tells the browser who is writing. */
export async function subscribeWith(key: string): Promise<PushSubscription> {
  await navigator.serviceWorker.register(worker())
  const reg = await navigator.serviceWorker.ready
  const old = await reg.pushManager.getSubscription()
  const same = old?.options.applicationServerKey && String(new Uint8Array(old.options.applicationServerKey)) === String(bytes(key))
  if (old && same) return old
  await old?.unsubscribe() // the server has changed its key
  return reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes(key) })
}
