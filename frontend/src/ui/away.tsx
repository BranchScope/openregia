import { useEffect, useRef, useSyncExternalStore } from 'react'
import { away } from '@/lib/away'
import { t } from '@/lib/i18n'
import { inPanel } from '@/lib/where'

/** One line at the top while OpenRegia is updated. It covers nothing that one can press, and goes away by itself. */
export function AwayLine() {
  const now = useSyncExternalStore(away.subscribe, away.get)
  const panel = inPanel()
  const text = !now ? '' : panel ? { soon: t('openregia_is_about_to_be_updated'), now: t('openregia_is_being_updated') + ' ' + t('what_you_typed_stays_here'), back: t('openregia_is_back'), updated: t('openregia_has_been_updated') }[now] : now === 'now' ? t('we_are_updating_the_radio_quiet') : ''
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const h = host.current as any // above an open dialog too
    try {
      if (text) h.showPopover()
      else h.hidePopover()
    } catch {
      /* it already is */
    }
  }, [text])
  return (
    <div ref={host} popover="manual" role="status" aria-live="polite" className="pointer-events-none fixed inset-x-0 top-0 bottom-auto m-0 w-full max-w-none border-0 bg-rail px-4 py-1.5 text-center text-sm font-medium text-rail-ink">
      {text}
    </div>
  )
}
