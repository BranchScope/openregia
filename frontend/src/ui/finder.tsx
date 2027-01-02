import { ChevronRight, Search } from 'lucide-react'
import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Link, useLocation, useNavigationType } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { useMe } from '@/lib/station'
import { cx, toast } from '.'

const mac = /Mac|iP(hone|ad|od)/.test(navigator.platform)
let show = () => {}

/** At the top of the menu. It looks like a field, and it becomes one. */
export const FindButton = () => (
  <button type="button" aria-haspopup="dialog" aria-keyshortcuts="Control+K Meta+K /" onClick={() => show()} className="mx-2 mb-2 flex min-h-10 items-center gap-2.5 rounded-ctl border border-rail-line bg-white/5 px-3 text-left text-sm text-rail-muted hover:bg-white/10 hover:text-rail-ink">
    <Search className="size-4 shrink-0" />
    <span className="min-w-0 flex-1 truncate">{t('find_a_setting')}</span>
    <kbd aria-hidden className="font-sans text-xs max-lg:hidden">{mac ? '⌘K' : 'Ctrl K'}</kbd>
  </button>
)

type Find = typeof import('@/lib/find')
/** The places already shown: going back to one of them does not light it again. */
const done = new Set<string>()
let last = ''

/** The search of the settings, over any page, and what happens when an address says ?find=… */
export function Finder() {
  const me = useMe().data!
  const at = useLocation()
  const type = useNavigationType()
  const [open, setOpen] = useState(false)
  const now = useRef<{ what: string } | null>(null) // the one on its way
  const station = me.stations.find((s) => s.uuid === at.pathname.split('/')[2]) ?? (me.stations.length === 1 ? me.stations[0] : undefined)
  useEffect(() => {
    show = () => setOpen(true)
    const key = (e: KeyboardEvent) => {
      const on = e.target as HTMLElement
      const k = (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k'
      if ((!k && (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || on.isContentEditable || on.closest?.('input, textarea, select'))) || e.defaultPrevented || document.querySelector('dialog[open]')) return
      e.preventDefault()
      setOpen(true)
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [])
  useEffect(() => {
    setOpen(false)
    const key = new URLSearchParams(at.search).get('find')
    const what = at.pathname + ' ' + key
    if (!key) {
      if (!now.current?.what.startsWith(at.pathname + ' ')) now.current = null // a page may put something of its own in the address: it goes on
      return
    }
    if (done.has(at.key) || (type === 'REPLACE' && (what === last || what === now.current?.what))) return
    const mine = (now.current = { what })
    const gone = () => now.current !== mine
    void Promise.all([import('@/lib/find'), import('@/lib/reveal')]).then(async ([f, r]) => {
      const s = f.asked(at.pathname, key)
      if (!s || gone()) return
      await r.reveal(s, gone, (how) => {
        if (how !== 'here') toast(t(how === 'by' ? 'name_shows_up_when_you_change_this' : how === 'inside' ? 'name_is_inside_open_one_of_these' : 'name_is_not_here_now', { name: s.name }))
      })
      if (gone()) return
      now.current = null
      done.add(at.key)
      last = what
    })
  }, [at.key]) // eslint-disable-line
  useEffect(() => () => void (now.current = null), [])
  return open ? <Palette who={{ me, station }} onClose={() => setOpen(false)} /> : null
}

function Palette({ who, onClose }: { who: import('@/lib/find').Who; onClose: () => void }) {
  const box = useRef<HTMLDialogElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const id = useId()
  const [find, setFind] = useState<Find>()
  const [text, setText] = useState('')
  const [on, setOn] = useState(0)
  useLayoutEffect(() => {
    const d = box.current!
    d.showModal()
    d.querySelector('input')!.focus()
    return () => d.close()
  }, [])
  useEffect(() => void import('@/lib/find').then((f) => f.ready.then(() => setFind(f))), [])
  const found = useMemo(() => find?.search(text, who) ?? [], [find, text]) // eslint-disable-line
  const move = (to: number) => {
    setOn(to)
    list.current?.children[to]?.scrollIntoView({ block: 'nearest' })
  }
  const empty = !!text.trim() && !!find && !found.length
  return (
    <dialog
      ref={box}
      aria-label={t('find_a_setting')}
      onCancel={(e) => (e.preventDefault(), onClose())}
      onClick={(e) => e.target === e.currentTarget && onClose()}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        e.preventDefault()
        e.stopPropagation() // only the search, not the menu of a phone it is in
        onClose()
      }}
      className="mx-auto mt-[10dvh] mb-auto max-h-[75dvh] w-[calc(100%-1.5rem)] max-w-xl flex-col overflow-hidden rounded-panel bg-surface text-ink shadow-2xl open:flex max-sm:mt-3 max-sm:max-h-[calc(100dvh-1.5rem)]"
    >
      <div className="flex items-center gap-2 border-b border-line pr-2 pl-4">
        <Search className="size-5 shrink-0 text-muted" />
        <input
          type="text"
          role="combobox"
          aria-label={t('find_a_setting')}
          aria-autocomplete="list"
          aria-expanded={found.length > 0}
          aria-controls={found.length ? id : undefined}
          aria-activedescendant={found.length ? `${id}${on}` : undefined}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          enterKeyHint="go"
          placeholder={t('find_a_setting')}
          className="min-h-14 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setOn(0)
            list.current?.scrollTo(0, 0)
          }}
          onKeyDown={(e) => {
            if (!found.length || e.nativeEvent.isComposing) return
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault()
              move((on + (e.key === 'ArrowDown' ? 1 : -1) + found.length) % found.length)
            } else if (e.key === 'Enter') {
              e.preventDefault()
              ;(list.current!.children[on] as HTMLElement).click()
            }
          }}
        />
        <button type="button" className="min-h-10 shrink-0 rounded-ctl px-3 text-sm font-semibold text-brand-ink hover:bg-sunken" onClick={onClose}>
          {t('close')}
        </button>
      </div>
      {found.length > 0 && (
        <div ref={list} id={id} role="listbox" aria-label={t('find_a_setting')} className="min-h-0 overflow-y-auto overscroll-contain p-2">
          {found.map((s, i) => (
            // A link, so that a page with something not saved can ask first. See lib/leave.ts.
            <Link
              key={s.page + s.key}
              id={`${id}${i}`}
              role="option"
              aria-selected={i === on}
              tabIndex={-1}
              to={find!.addressOf(s, who.station?.uuid)}
              onPointerMove={() => i !== on && setOn(i)}
              onClick={onClose}
              className={cx('block rounded-ctl px-3 py-2', i === on && 'bg-brand-soft')}
            >
              <span className="block text-sm font-semibold wrap-anywhere">{s.name}</span>
              <span className={cx('flex flex-wrap items-center gap-x-1 text-note', i === on ? 'text-ink' : 'text-muted')}>
                {s.way.map((x, j) => (
                  <Fragment key={j}>
                    {j > 0 && <ChevronRight aria-hidden className="size-3 shrink-0" />}
                    <span className="wrap-anywhere">{x}</span>
                  </Fragment>
                ))}
              </span>
            </Link>
          ))}
        </div>
      )}
      <p role="status" className={cx('px-4 py-4 text-sm text-muted', found.length > 0 && 'sr-only')}>
        {found.length ? plural(found.length, 'n_found') : empty ? `${t('nothing_has_that_name')} ${who.station ? '' : t('open_a_station_to_find_its_settings')}` : t('write_what_you_look_for')}
      </p>
    </dialog>
  )
}
