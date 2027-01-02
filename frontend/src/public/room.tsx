import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MessagesSquare, MoreVertical, Pencil, Send, Trash2, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { hour, keptFor } from '@/lib/format'
import { remember } from '@/lib/radio'
import type { Source } from '@/lib/radio'
import type { RoomLine, RoomNews, RoomRules } from '@/lib/types'
import { Field, IconButton, Input, Menu, confirm, cx } from '@/ui'
import { ROOM, say } from './data'
import { PlayButton } from './player'

interface Said {
  rules: RoomRules
  lines: RoomLine[]
}
/** A message of this device that waits. `no`: the station did not let it through. */
type Own = Pick<RoomLine, 'id' | 'text' | 'at'> & { no?: boolean }

function after(v: Said, n: RoomNews): Said {
  const old = n.empty ? [] : v.lines.filter((x) => !n.gone?.includes(x.id))
  return { rules: n.rules ?? v.rules, lines: [...old, ...(n.add ?? []).filter((x) => !old.some((y) => y.id === x.id))].slice(-200) }
}

function useRoom(short: string) {
  const qc = useQueryClient()
  const id = ['pub', short, 'room']
  const slot = `openregia-room-${short}`
  const [me, setMe] = useState<{ key: string; nick: string; mine: number[] }>(() => {
    try {
      return { key: '', nick: '', mine: [], ...JSON.parse(remember.read(slot, '{}')) }
    } catch {
      return { key: '', nick: '', mine: [] }
    }
  })
  const [waits, setWaits] = useState<Own[]>([])
  const keep = (x: Partial<typeof me>) =>
    setMe((m) => {
      const n = { ...m, ...x }
      remember.write(slot, n.key ? JSON.stringify(n) : '')
      return n
    })
  const q = useQuery({ queryKey: id, staleTime: Infinity, retry: false, queryFn: () => api.get<Said>(`/public/${short}/room`) })
  useEffect(() => {
    const hear = (e: Event) => {
      const n = (e as CustomEvent<RoomNews | null>).detail
      if (!n || !qc.getQueryData(id)) return void qc.invalidateQueries({ queryKey: id }) // the line was down: something may have been missed
      if (n.off) return void qc.setQueryData(id, null)
      qc.setQueryData<Said>(id, (v) => v && after(v, n))
      setWaits((l) => (n.empty ? [] : l.filter((x) => !n.add?.some((y) => y.id === x.id)).map((x) => (n.gone?.includes(x.id) ? { ...x, no: true } : x))))
    }
    addEventListener(ROOM, hear)
    return () => removeEventListener(ROOM, hear)
  }, [short]) // eslint-disable-line
  const post = <T,>(p: string, b: object) => api.post<T>(`/public/${short}/room${p}`, b)
  const enter = async (nick: string) => {
    const { key } = await post<{ key: string }>('/enter', { key: me.key, nick })
    keep({ key, nick })
    return key
  }
  const write = async (text: string) => {
    const go = (key: string) => post<RoomLine & { shown: boolean }>('/messages', { key, text })
    const m = await go(me.key).catch(async (e) => {
      if (e.code !== 'enter') throw e
      return go(await enter(me.nick)) // they have not written for a while, and the server forgot them
    })

    keep({ mine: [...me.mine, m.id].slice(-100) })
    setWaits((l) => [...l.filter((x) => !x.no), ...(m.shown ? [] : [m])])
  }
  const drop = async (one?: number) => {
    await post('/delete', { key: me.key, id: one ?? 0 })
    setWaits((l) => (one ? l.filter((x) => x.id !== one) : []))
    if (!one) keep({ key: '', nick: '', mine: [] })
  }
  // One that was let in while the line was down came with all the others.
  return { said: q.data, error: q.error, me, waits: waits.filter((x) => !q.data?.lines.some((y) => y.id === x.id)), enter, write, drop }
}

/** The screens with room for the chat next to the player. */
function useWide() {
  const [m] = useState(() => matchMedia('(min-width: 72rem)'))
  const [wide, setWide] = useState(m.matches)
  useEffect(() => {
    const look = () => setWide(m.matches)
    m.addEventListener('change', look)
    return () => m.removeEventListener('change', look)
  }, [m])
  return wide
}

/** The listeners' room, next to the player. On a phone it opens over the page, and the radio goes on. */
export function Room({ short, src, low }: { short: string; src?: Source; low: boolean }) {
  const r = useRoom(short)
  const wide = useWide()
  const [shut, setShut] = useState(() => remember.read('openregia-room-shut', ''))
  const [over, setOver] = useState(() => location.hash === '#room')
  const open = wide ? !shut : over
  const last = r.said?.lines.at(-1)?.id ?? 0
  const [seen, setSeen] = useState(-1)
  useEffect(() => {
    if (r.said && (open || seen < 0)) setSeen(last)
  }, [open, last, !r.said]) // eslint-disable-line
  const box = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = box.current
    if (d && !d.open) d.showModal()
  })
  if (!r.said) return null
  const turn = (on: boolean) => {
    if (!wide) return setOver(on)
    remember.write('openregia-room-shut', on ? '' : '1')
    setShut(on ? '' : '1')
  }
  const fresh = open ? 0 : r.said.lines.filter((x) => x.id > seen).length
  const close = (
    <IconButton label={t('close_the_room')} onClick={() => turn(false)}>
      <X className="size-5" />
    </IconButton>
  )
  if (!open)
    return (
      <button type="button" onClick={() => turn(true)} className={cx('fixed right-4 z-20 flex min-h-12 items-center gap-2 rounded-full border border-(--c-on-brand)/40 bg-brand px-5 font-bold text-on-brand shadow-lg transition hover:brightness-95', low ? 'bottom-24' : 'bottom-4')}>
        <MessagesSquare className="size-5" />
        {t('listeners_room_title')}
        {fresh > 0 && (
          <span className="num rounded-full bg-(--c-on-brand) px-2 text-sm text-brand">
            {fresh}
            <span className="sr-only"> {t('new_ones')}</span>
          </span>
        )}
      </button>
    )
  if (wide)
    return (
      <aside aria-label={t('listeners_room_title')} className={cx('sticky top-0 w-88 border-l border-line bg-surface text-ink', low ? 'h-[calc(100dvh-4.5rem)]' : 'h-dvh')}>
        <Chat r={r} close={close} />
      </aside>
    )
  return (
    <dialog ref={box} aria-label={t('listeners_room_title')} onClose={() => setOver(false)} className="fixed inset-0 m-0 h-dvh max-h-none w-full max-w-none bg-surface text-ink">
      <Chat r={r} close={close} player={<PlayButton src={src} className="bg-brand text-on-brand max-sm:size-10" />} />
    </dialog>
  )
}

function Chat({ r, close, player }: { r: ReturnType<typeof useRoom>; close: ReactNode; player?: ReactNode }) {
  const { rules, lines } = r.said!
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(timer)
  }, [])
  const shown = lines.filter((x) => now - Date.parse(x.at) < rules.keep * 3_600_000)
  const [nick, setNick] = useState(false) // choosing another one
  const list = useRef<HTMLDivElement>(null)
  const down = useRef(true)
  const [more, setMore] = useState(false)
  const end = () => list.current?.scrollTo({ top: list.current.scrollHeight })
  useLayoutEffect(() => {
    if (down.current) end()
    else setMore(true)
  }, [shown.at(-1)?.id, r.waits.length])
  const leave = async () => {
    if (await confirm({ title: t('delete_all_you_wrote_here'), body: t('your_messages_and_nickname_go_away'), action: t('delete_everything'), danger: true })) await r.drop()
  }
  return (
    <div className="grid h-full grid-rows-[auto_minmax(0,1fr)_auto]">
      <header className="flex items-center gap-2 border-b border-line py-2.5 pr-2 pl-4">
        {player}
        <h2 className="wide min-w-0 flex-1 truncate text-lg font-extrabold">{t('listeners_room_title')}</h2>
        {r.me.key && (
          <Menu
            label={t('your_things_in_the_room')}
            icon={<MoreVertical className="size-5" />}
            items={[
              { label: t('change_nickname'), icon: <Pencil />, onClick: () => setNick(true) },
              { label: t('delete_what_i_wrote'), icon: <Trash2 />, danger: true, onClick: () => void leave() },
            ]}
          />
        )}
        {close}
      </header>
      <div className="relative min-h-0">
        <div
          ref={list}
          role="log"
          tabIndex={0}
          aria-label={t('messages_in_the_room')}
          onScroll={(e) => {
            const x = e.currentTarget
            down.current = x.scrollHeight - x.scrollTop - x.clientHeight < 60
            if (down.current) setMore(false)
          }}
          className="h-full overflow-y-auto overscroll-contain px-4 py-3"
        >
          {rules.welcome && <p className="mb-4 rounded-ctl bg-sunken px-3 py-2.5 text-sm whitespace-pre-line">{rules.welcome}</p>}
          {!shown.length && !r.waits.length && <p className="text-sm text-muted">{t('nobody_wrote_yet')}</p>}
          <ul className="grid gap-3">
            {shown.map((x) => (
              <Line key={x.id} x={x} links={rules.links} drop={r.me.mine.includes(x.id) ? () => void r.drop(x.id) : undefined} />
            ))}
            {r.waits.map((x) => (
              <Line key={x.id} x={{ ...x, nick: r.me.nick, staff: false }} links={false} note={x.no ? t('the_station_did_not_let_it_through') : t('waits_for_the_yes_of_the_station')} drop={x.no ? undefined : () => void r.drop(x.id)} />
            ))}
          </ul>
        </div>
        {more && (
          <button type="button" onClick={end} className="absolute inset-x-0 bottom-2 mx-auto min-h-9 w-fit rounded-full bg-brand px-4 text-sm font-bold text-on-brand shadow">
            {t('there_are_new_messages')}
          </button>
        )}
      </div>
      <footer className="border-t border-line px-4 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">{rules.paused ? <p className="text-sm text-muted">{t('nobody_can_write_right_now')}</p> : !r.me.key || nick ? <Nickname r={r} done={() => setNick(false)} /> : <Write r={r} sent={() => (down.current = true)} />}</footer>
    </div>
  )
}

function Line({ x, links, note, drop }: { x: RoomLine; links: boolean; note?: string; drop?: () => void }) {
  const parts = links ? x.text.split(/(https?:\/\/\S+)/) : [x.text]
  return (
    <li className="group min-w-0 text-[0.9375rem] leading-snug">
      <p className="flex items-baseline gap-2 text-sm">
        <span className="min-w-0 truncate font-bold">{x.nick}</span>
        {x.staff && <span className="shrink-0 rounded-[4px] bg-brand px-1.5 text-xs font-bold text-on-brand">{t('the_station')}</span>}
        <time className="num shrink-0 text-note text-muted" dateTime={x.at}>
          {hour(x.at)}
        </time>
        {drop && (
          <button type="button" onClick={drop} className="ml-auto min-h-6 shrink-0 text-note text-muted underline underline-offset-2 hover:text-ink">
            {t('delete')}
          </button>
        )}
      </p>
      <p className={cx('break-words', note && 'text-muted')}>
        {parts.map((p, i) =>
          i % 2 ? (
            <a key={i} href={p} target="_blank" rel="nofollow ugc noopener noreferrer" className="break-all underline">
              {p}
            </a>
          ) : (
            p
          ),
        )}
      </p>
      {note && <p className="text-note text-muted italic">{note}</p>}
    </li>
  )
}

const solid = 'grid min-h-11 shrink-0 place-items-center rounded-ctl bg-brand px-4 text-sm font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'

function Nickname({ r, done }: { r: ReturnType<typeof useRoom>; done: () => void }) {
  const [v, setV] = useState(r.me.nick || remember.read('openregia-name', ''))
  const [error, setError] = useState('')
  return (
    <form
      className="grid gap-2"
      onSubmit={async (e) => {
        e.preventDefault()
        try {
          await r.enter(v.trim())
          done()
        } catch (x) {
          setError(say(x))
        }
      }}
    >
      <Field label={t('your_nickname')}>
        <Input required minLength={2} maxLength={24} autoComplete="nickname" value={v} onChange={(e) => (setV(e.target.value), setError(''))} />
      </Field>
      <div role="alert" className="text-sm font-medium text-lamp empty:hidden">
        {error}
      </div>
      <p className="text-note text-muted">{t('what_the_room_keeps', { time: keptFor(r.said!.rules.keep) })}</p>
      <div className="flex gap-2">
        <button className={solid}>{r.me.key ? t('save') : t('come_in')}</button>
        {r.me.key && (
          <button type="button" className="min-h-11 rounded-ctl border border-line px-4 text-sm font-semibold hover:border-ink" onClick={done}>
            {t('cancel')}
          </button>
        )}
      </div>
    </form>
  )
}

function Write({ r, sent }: { r: ReturnType<typeof useRoom>; sent: () => void }) {
  const [v, setV] = useState('')
  const [error, setError] = useState('')
  const [wait, setWait] = useState(0)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!wait) return
    const timer = setTimeout(() => setWait(wait - 1), 1000)
    return () => clearTimeout(timer)
  }, [wait])
  const { free, slow } = r.said!.rules
  return (
    <form
      className="grid gap-2"
      onSubmit={async (e) => {
        e.preventDefault()
        if (wait || busy || !v.trim()) return
        setBusy(true)
        try {
          sent()
          await r.write(v)
          setV('')
          setError('')
          setWait(slow)
        } catch (x) {
          setError(say(x))
        }
        setBusy(false)
      }}
    >
      <div className="flex gap-2">
        <Input aria-label={t('write_as_name', { name: r.me.nick })} placeholder={t('write_as_name', { name: r.me.nick })} maxLength={300} enterKeyHint="send" autoComplete="off" value={v} onChange={(e) => (setV(e.target.value), setError(''))} />
        <button className={solid} disabled={!!wait || busy} aria-label={t('send')} title={t('send')}>
          {wait ? <span className="num">{wait}</span> : <Send className="size-5" />}
        </button>
      </div>
      <div role="alert" className="text-sm font-medium text-lamp empty:hidden">
        {error}
      </div>
      <p className="text-note text-muted empty:hidden">{[!free && t('messages_appear_after_a_yes'), slow > 0 && t('one_every_n_seconds', { seconds: slow })].filter(Boolean).join(' ')}</p>
    </form>
  )
}
