import { SlidersHorizontal } from 'lucide-react'
import { useSyncExternalStore } from 'react'
import { createPortal } from 'react-dom'
import { Link, useLocation } from 'react-router'
import { t } from '@/lib/i18n'
import { usePanel } from '@/lib/panel'
import { useStation } from '@/lib/station'
import { Switch, cx } from '.'

interface Item {
  to: string
  label: string
}
/** The page of a station an address opens: "music", "schedule". Empty for the first one, and outside the stations. */
const pageOf = (to: string) => (to.startsWith('/station/') ? to.split('/').slice(3).join('/') : '')

/** The pages of the menu, without those that whoever is looking has taken away. The one they are on is there all the same. */
export function useMenu<T extends Item>(items: T[]) {
  const off = usePanel().panel.menu
  const { pathname } = useLocation()
  return off?.length ? items.filter((i) => !off.includes(pageOf(i.to)) || pathname === i.to || pathname.startsWith(i.to + '/')) : items
}

// Only the menu knows which pages there are, and who sees them: so it is the menu that draws their switches, inside the page where
// one chooses.
let place: HTMLElement | null = null
const subs = new Set<() => void>()
export const MenuPlace = () => (
  <div
    className="grid items-start gap-x-10 gap-y-6 sm:grid-cols-2 xl:grid-cols-3"
    ref={(e) => {
      place = e
      subs.forEach((f) => f())
    }}
  />
)
export function MenuSwitches({ title, items }: { title?: string; items: Item[] }) {
  const at = useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => place,
  )
  const { panel, change } = usePanel()
  const pages = items.filter((i) => pageOf(i.to))
  if (!at || !pages.length) return null
  const off = panel.menu ?? []
  return createPortal(
    <fieldset className="grid content-start gap-1.5">
      <legend className="pb-1 text-sm font-bold">{title ?? t('at_the_top')}</legend>
      {pages.map((i) => {
        const id = pageOf(i.to)
        return <Switch key={id} label={i.label} checked={!off.includes(id)} onChange={(v) => change({ menu: v ? off.filter((x) => x !== id) : [...off, id] })} />
      })}
    </fieldset>,
    at,
  )
}

/** The way to the page where one chooses: at the end of the menu and of the first page. */
export function ChooseLink({ className }: { className?: string }) {
  const s = useStation()
  return (
    <Link to={s.link('my-panel')} className={cx('flex items-center gap-2.5 rounded-ctl px-2 py-2 text-sm font-medium', className)}>
      <SlidersHorizontal className="size-4.25" />
      {t('choose_what_you_see')}
    </Link>
  )
}
