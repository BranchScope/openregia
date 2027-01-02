import { useQuery } from '@tanstack/react-query'
import { ChevronRight, ListMusic, Mic, Music, Podcast, Radio, Search, Settings, TableProperties, UserRound, Users, Zap } from 'lucide-react'
import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Link, useLocation, useNavigationType } from 'react-router'
import { api } from '@/lib/api'
import { useCommands } from '@/lib/do'
import { plural, t } from '@/lib/i18n'
import type { TextId } from '@/lib/i18n'
import { useMe } from '@/lib/station'
import { cx, toast } from '.'

const mac = /Mac|iP(hone|ad|od)/.test(navigator.platform)
let show = () => {}

/** At the top of the menu. It looks like a field, and it becomes one. */
export const FindButton = () => (
  <button type="button" aria-haspopup="dialog" aria-keyshortcuts="Control+K Meta+K /" onClick={() => show()} className="mx-2 mb-2 flex min-h-10 items-center gap-2.5 rounded-ctl border border-rail-line bg-white/5 px-3 text-left text-sm text-rail-muted hover:bg-white/10 hover:text-rail-ink">
    <Search className="size-4 shrink-0" />
    <span className="min-w-0 flex-1 truncate">{t('search')}</span>
    <kbd aria-hidden className="font-sans text-xs max-lg:hidden">{mac ? '⌘K' : 'Ctrl K'}</kbd>
  </button>
)

/** The same on a phone, where the menu is closed. */
export const FindIcon = ({ className }: { className?: string }) => (
  <button type="button" aria-haspopup="dialog" aria-label={t('search')} title={t('search')} onClick={() => show()} className={cx('grid size-9 shrink-0 place-items-center rounded-ctl transition', className)}>
    <Search className="size-4.5" />
  </button>
)

type Find = typeof import('@/lib/find')
/** The places already shown: going back to one of them does not light it again. */
const done = new Set<string>()
let last = ''

/** The search, over any page, and what happens when an address says ?find=… */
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

const KINDS = {
  playlist: { icon: ListMusic, name: 'playlist', to: (id) => `playlists/${id}` },
  dj: { icon: Mic, name: 'dj', to: (id) => `djs?open=${id}` },
  show: { icon: Users, name: 'show', to: (id) => `shows?open=${id}` },
  podcast: { icon: Podcast, name: 'podcast', to: (id) => `podcasts/${id}` },
  rundown: { icon: TableProperties, name: 'rundown', to: (id) => `rundowns/${id}` },
  user: { icon: UserRound, name: 'user', to: (id) => `/system/users?open=${id}` },
} satisfies Record<string, { icon: typeof Music; name: TextId; to: (id: number) => string }>

interface Answer {
  tracks: { id: number; title: string; artist: string }[]
  things: { kind: keyof typeof KINDS; id: number; name: string; more: string }[]
}
interface Row {
  id: string
  icon: typeof Music
  name: string
  way: string[] // where it is, or what it is
  to?: string
  run?: () => unknown
}

/** What was written, once the fingers have stopped for a moment. */
function useCalm(text: string) {
  const [calm, setCalm] = useState(text)
  useEffect(() => {
    const k = setTimeout(() => setCalm(text), 180)
    return () => clearTimeout(k)
  }, [text])
  return calm
}

/** Settings, pages, tracks, people and what can be done, in one list: what answers best by its name comes first. */
function useRows(text: string, find: Find | undefined, who: import('@/lib/find').Who) {
  const { me, station } = who
  const commands = useCommands(station)
  const ask = text.trim()
  const calm = useCalm(ask)
  const there = [...ask].length > 1 && !!station?.permissions.includes('view')
  const q = useQuery({
    queryKey: [station?.id, 'search', calm],
    enabled: there && [...calm].length > 1,
    staleTime: 20_000,
    placeholderData: (x?: Answer) => x,
    queryFn: ({ signal }) => api.get<Answer>(`/stations/${station!.uuid}/search?q=${encodeURIComponent(calm)}`, signal),
  })
  const at = `/station/${station?.uuid}/`
  const doing = (x: (typeof commands)[number]): Row => ({ id: 'do-' + x.id, icon: Zap, name: x.name, way: station ? [station.name] : [], run: x.run })
  const found = useMemo(() => find?.search(text, who) ?? [], [find, text]) // eslint-disable-line
  if (!ask || !find) return { rows: ask ? [] : commands.map(doing), busy: !!ask }
  const settings = found.map<Row>((s) => ({ id: s.page + s.key, icon: Settings, name: s.name, way: s.way, to: find.addressOf(s, station?.uuid) }))
  const sure = found.length > 0 && find.named(text, found[0].name) > 0.5
  const d = there ? q.data : undefined
  const here: Row[] = [
    ...(d?.things ?? []).map((x) => ({ id: x.kind + x.id, icon: KINDS[x.kind].icon, name: x.name, way: [t(KINDS[x.kind].name) + (x.more && x.more !== x.name ? ': ' + x.more : '')], to: KINDS[x.kind].to(x.id).replace(/^(?!\/)/, at) })),
    ...(d?.tracks ?? []).map((x) => ({ id: 'track' + x.id, icon: Music, name: x.title || t('untitled'), way: [x.artist || t('unknown_artist')], to: `${at}music/track/${x.id}` })),
  ]
  const rows: Row[] = [
    ...commands.filter((x) => find.named(text, x.name + ' ' + x.also) > 0.5).map(doing),
    ...(me.stations.length > 1 ? me.stations.filter((x) => x.id !== station?.id && find.named(text, x.name) > 0.5).map((x) => ({ id: 'station' + x.id, icon: Radio, name: x.name, way: [t('station')], to: `/station/${x.uuid}` })) : []),
    ...(sure ? settings : here),
    ...(sure ? here : settings),
  ]
  return { rows, busy: there && (ask !== calm || q.isFetching) }
}

function Palette({ who, onClose }: { who: import('@/lib/find').Who; onClose: () => void }) {
  const box = useRef<HTMLDialogElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const id = useId()
  const [find, setFind] = useState<Find>()
  const [text, setText] = useState('')
  const [chosen, setChosen] = useState('') // the row, by its name: others may arrive above it
  const pressed = useRef(false) // Enter, before the answer was there
  useLayoutEffect(() => {
    const d = box.current!
    d.showModal()
    d.querySelector('input')!.focus()
    return () => d.close()
  }, [])
  useEffect(() => void import('@/lib/find').then((f) => f.ready.then(() => setFind(f))), [])
  const { rows, busy } = useRows(text, find, who)
  const asked = !!text.trim()
  const on = Math.max(rows.findIndex((x) => x.id === chosen), asked ? 0 : -1)
  const row = (i: number) => list.current?.children[i] as HTMLElement | undefined
  const move = (to: number) => {
    setChosen(rows[to].id)
    row(to)?.scrollIntoView({ block: 'nearest' })
  }
  useEffect(() => {
    if (!pressed.current || busy) return
    pressed.current = false
    row(on)?.click()
  })
  const empty = asked && !!find && !busy && !rows.length
  const label = t('a_page_a_song_a_person_or_what_to_do')
  return (
    <dialog
      ref={box}
      aria-label={label}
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
          aria-label={label}
          aria-autocomplete="list"
          aria-expanded={rows.length > 0}
          aria-controls={rows.length ? id : undefined}
          aria-activedescendant={on < 0 || !rows.length ? undefined : `${id}${on}`}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          enterKeyHint="go"
          placeholder={label}
          className="min-h-14 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setChosen('')
            pressed.current = false
            list.current?.scrollTo(0, 0)
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return
            if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && rows.length) {
              e.preventDefault()
              move((on + (e.key === 'ArrowDown' ? 1 : on < 0 ? 0 : -1) + rows.length) % rows.length)
            } else if (e.key === 'Enter') {
              e.preventDefault()
              if (busy && !chosen) pressed.current = true // what it finds first may still change
              else row(on)?.click()
            }
          }}
        />
        <button type="button" className="min-h-10 shrink-0 rounded-ctl px-3 text-sm font-semibold text-brand-ink hover:bg-sunken" onClick={onClose}>
          {t('close')}
        </button>
      </div>
      {rows.length > 0 && (
        <div ref={list} id={id} role="listbox" aria-label={label} className="min-h-0 overflow-y-auto overscroll-contain p-2">
          {rows.map((x, i) => {
            const common = {
              id: `${id}${i}`,
              role: 'option',
              'aria-selected': i === on,
              tabIndex: -1,
              onPointerMove: () => i !== on && setChosen(x.id),
              className: cx('flex w-full items-center gap-3 rounded-ctl px-3 py-2 text-left', i === on && 'bg-brand-soft'),
            }
            const inside = (
              <>
                <x.icon aria-hidden className={cx('size-4.5 shrink-0', x.run ? 'text-brand-ink' : 'text-muted')} />
                <span className="min-w-0 flex-1" data-words>
                  <span className="block text-sm font-semibold wrap-anywhere">{x.name}</span>
                  <span className={cx('flex flex-wrap items-center gap-x-1 text-note', i === on ? 'text-ink' : 'text-muted')}>
                    {x.way.map((w, j) => (
                      <Fragment key={j}>
                        {j > 0 && <ChevronRight aria-hidden className="size-3 shrink-0" />}
                        <span className="wrap-anywhere">{w}</span>
                      </Fragment>
                    ))}
                  </span>
                </span>
              </>
            )
            return x.run ? (
              <button
                key={x.id}
                type="button"
                {...common}
                onClick={() => {
                  onClose()
                  void x.run!()
                }}
              >
                {inside}
              </button>
            ) : (
              // A link, so that a page with something not saved can ask first. See lib/leave.ts.
              <Link key={x.id} {...common} to={x.to!} onClick={onClose}>
                {inside}
              </Link>
            )
          })}
        </div>
      )}
      <p role="status" className={cx('px-4 py-4 text-sm text-muted', !empty && 'sr-only')}>
        {empty ? `${t('nothing_has_that_name')} ${who.station ? '' : t('open_a_station_to_find_its_settings')}` : asked && !busy ? plural(rows.length, 'n_found') : ''}
      </p>
    </dialog>
  )
}
