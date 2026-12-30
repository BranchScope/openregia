import { Bell, BellRing } from 'lucide-react'
import { useEffect, useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { cx } from '@/ui'
import { say } from './data'

// Alerts when a show starts. The browser gives an address where it receives them: nothing else is known about who follows.

export const able = () => window.isSecureContext && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
/** On iPhone and iPad alerts exist only for the pages added to the Home Screen. */
export const apple = () => /iP(hone|ad|od)/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)

const bytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
export const current = async () => (await navigator.serviceWorker.getRegistration('/'))?.pushManager.getSubscription() ?? null

export async function subscribe(short: string): Promise<PushSubscription> {
  const { key } = await api.get<{ key: string }>(`/public/${short}/alerts`)
  await navigator.serviceWorker.register('/sw.js')
  const reg = await navigator.serviceWorker.ready
  const old = await reg.pushManager.getSubscription()
  const same = old?.options.applicationServerKey && String(new Uint8Array(old.options.applicationServerKey)) === String(bytes(key))
  if (old && same) return old
  await old?.unsubscribe() // the server has changed its key
  return reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes(key) })
}

export function AlertButton({ short, show, className }: { short: string; show: number; className?: string }) {
  const [on, setOn] = useState(false)
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const ask = (sub: PushSubscription, more: { show?: number; on?: boolean } = {}) => api.post<{ shows: number[] }>(`/public/${short}/alerts`, { ...sub.toJSON(), ...more })
  useEffect(() => {
    let gone = false
    if (able())
      void current()
        .then((sub) => sub && ask(sub).then((r) => !gone && setOn(r.shows.includes(show))))
        .catch(() => undefined)
    return () => void (gone = true)
  }, [short, show]) // eslint-disable-line
  const press = async () => {
    setNote('')
    if (!able()) return setNote(apple() && window.isSecureContext ? t('on_iphone_add_this_page_first') : t('this_browser_cannot_receive_alerts'))
    setBusy(true)
    try {
      if (!on && (await Notification.requestPermission()) !== 'granted') setNote(t('the_browser_blocks_the_alerts'))
      else {
        const r = await ask(await subscribe(short), { show, on: !on })
        setOn(r.shows.includes(show))
      }
    } catch (e: any) {
      setNote(e.status ? say(e) : t('this_browser_cannot_receive_alerts'))
    }
    setBusy(false)
  }
  return (
    <div className={cx('grid justify-items-start gap-2', className)}>
      <button aria-pressed={on} disabled={busy} onClick={press} className={cx('flex min-h-11 items-center gap-2 rounded-full border-2 border-current px-5 font-bold transition disabled:opacity-60', on && 'bg-(--c-on-brand) text-brand')}>
        {on ? <BellRing className="size-5" /> : <Bell className="size-5" />}
        {on ? t('alert_on') : t('tell_me_when_it_starts')}
      </button>
      {note && (
        <p role="status" className="max-w-[46ch] text-sm font-medium">
          {note}
        </p>
      )}
    </div>
  )
}
