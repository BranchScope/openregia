import { Bell, BellRing } from 'lucide-react'
import { useEffect, useState } from 'react'
import { t } from '@/lib/i18n'
import { worker } from '@/lib/spare'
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
  await navigator.serviceWorker.register(worker())
  const reg = await navigator.serviceWorker.ready
  const old = await reg.pushManager.getSubscription()
  const same = old?.options.applicationServerKey && String(new Uint8Array(old.options.applicationServerKey)) === String(bytes(key))
  if (old && same) return old
  await old?.unsubscribe() // the server has changed its key
  return reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes(key) })
}

/** The alert when a show starts, or the reminder of an event. When it is late to ask for it, only who has it sees the button, to take it back. */
export function AlertButton({ short, show, event, late, className }: { short: string; show?: number; event?: number; late?: boolean; className?: string }) {
  const [on, setOn] = useState(false)
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const ask = (sub: PushSubscription, more: { show?: number; event?: number; on?: boolean } = {}) =>
    api.post<{ shows: number[]; events: number[] }>(`/public/${short}/alerts`, { ...sub.toJSON(), ...more }).then((r) => (event ? r.events.includes(event) : r.shows.includes(show!)))
  useEffect(() => {
    let gone = false
    if (able())
      void current()
        .then((sub) => sub && ask(sub).then((yes) => !gone && setOn(yes)))
        .catch(() => undefined)
    return () => void (gone = true)
  }, [short, show, event]) // eslint-disable-line
  const press = async () => {
    setNote('')
    if (!able()) return setNote(apple() && window.isSecureContext ? t('on_iphone_add_this_page_first') : t('this_browser_cannot_receive_alerts'))
    setBusy(true)
    try {
      if (!on && (await Notification.requestPermission()) !== 'granted') setNote(t('the_browser_blocks_the_alerts'))
      else setOn(await ask(await subscribe(short), { show, event, on: !on }))
    } catch (e: any) {
      setNote(e.status ? say(e) : t('this_browser_cannot_receive_alerts'))
    }
    setBusy(false)
  }
  if (late && !on) return null
  return (
    <div className={cx('grid justify-items-start gap-2', className)}>
      <button aria-pressed={on} disabled={busy} onClick={press} className={cx('flex min-h-11 items-center gap-2 rounded-full border-2 border-current px-5 font-bold transition disabled:opacity-60', on && 'bg-(--c-on-brand) text-brand')}>
        {on ? <BellRing className="size-5" /> : <Bell className="size-5" />}
        {event ? (on ? t('reminder_on') : t('remind_me')) : on ? t('alert_on') : t('tell_me_when_it_starts')}
      </button>
      {note && (
        <p role="status" className="max-w-[46ch] text-sm font-medium">
          {note}
        </p>
      )}
    </div>
  )
}
