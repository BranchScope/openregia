import { CircleHelp } from 'lucide-react'
import { Suspense, useEffect, useSyncExternalStore } from 'react'
import { later } from '@/lib/later'
import { t } from '@/lib/i18n'
import { usePanel } from '@/lib/panel'
import { useMe } from '@/lib/station'
import { Button, Notice, cx } from '.'

/** The guide beside the page. Here is only what is always there: the button, the key, the room it takes. The rest comes when it is opened. */
interface State {
  open: boolean
  /** The place asked for, when it is not the one of the page. */
  at: string
  tour: boolean
}
let now: State = { open: false, at: '', tour: false }
const heard = new Set<() => void>()
let from: HTMLElement | null = null
export const guide = {
  show(o: Partial<State> = {}) {
    if (!now.open) from = document.activeElement as HTMLElement
    now = { at: '', tour: false, ...o, open: true }
    heard.forEach((f) => f())
  },
  close() {
    now = { open: false, at: '', tour: false }
    heard.forEach((f) => f())
    if (from?.isConnected) from.focus()
  },
}
export const useGuide = () => useSyncExternalStore((f) => (heard.add(f), () => void heard.delete(f)), () => now)

const Panel = later(() => import('./guide-panel'), 'GuidePanel')
export function Guide() {
  const { open } = useGuide()
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'F1' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || document.querySelector('dialog[open]')) return
      e.preventDefault()
      if (now.open) guide.close()
      else guide.show()
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [])
  return open ? (
    <Suspense fallback={null}>
      <Panel />
    </Suspense>
  ) : null
}

/** Where there is room the page makes some for the guide, otherwise the guide goes over it. */
export const useFrame = () => cx('lg:grid', useGuide().open ? 'lg:grid-cols-[15rem_minmax(0,1fr)] xl:grid-cols-[15rem_minmax(0,1fr)_22rem] 2xl:grid-cols-[15rem_minmax(0,1fr)_27rem]' : 'lg:grid-cols-[15rem_1fr]')
/** What is at the bottom of the window stays beside it. */
export const useAside = () => (useGuide().open ? 'xl:right-88 2xl:right-108' : '')

export function GuideButton({ className }: { className?: string }) {
  const { open } = useGuide()
  const label = t(open ? 'close_the_guide' : 'the_guide_of_this_page')
  return (
    <button type="button" aria-label={label} title={label} aria-expanded={open} aria-keyshortcuts="F1" onClick={() => (open ? guide.close() : guide.show())} className={cx('grid size-9 shrink-0 place-items-center rounded-ctl transition', className)}>
      <CircleHelp className="size-4.5" />
    </button>
  )
}

/** On the first page of an account made less than two weeks ago, until somebody takes the tour or says no. */
export function TourOffer() {
  const user = useMe().data?.user
  const { panel, change } = usePanel()
  const { open } = useGuide()
  if (!user || open || panel.tour || Date.now() - +new Date(user.created_at) > 14 * 86400e3) return null
  return (
    <Notice
      action={
        <div className="flex flex-wrap gap-2">
          <Button small variant="primary" onClick={() => guide.show({ tour: true })}>
            {t('take_the_tour')}
          </Button>
          <Button small onClick={() => change({ tour: 'no' })}>
            {t('no_thanks')}
          </Button>
        </div>
      }
    >
      <strong>{t('first_time_here')}</strong> {t('five_minutes_to_see_what_matters')}
    </Notice>
  )
}
