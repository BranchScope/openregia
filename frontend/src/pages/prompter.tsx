import { AArrowDown, AArrowUp, ChevronLeft, ChevronRight, FlipHorizontal2, Pause, Play, Rabbit, Square, Turtle } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { listen } from '@/lib/events'
import { clock } from '@/lib/format'
import { useNow } from '@/lib/station'
import type { Rundown } from '@/lib/types'
import { Button, IconButton, Notice, cx, toast } from '@/ui'

const KEEP = 'openregia-prompter'
const kept = (): { size: number; speed: number; mirror: boolean } => {
  try {
    return { size: 44, speed: 40, mirror: false, ...JSON.parse(localStorage.getItem(KEEP) ?? '{}') }
  } catch {
    return { size: 44, speed: 40, mirror: false } // private browsing
  }
}

/** How a show is going: ahead of its times, or late. */
export function pace(r: Rundown, now: number) {
  if (!r.started_at || !r.since) return { here: 0, left: 0, late: 0, toEnd: 0 }
  const item = r.items[r.index]
  const here = Math.max(0, (now - +new Date(r.since)) / 1000)
  const left = (item?.seconds ?? 0) - here
  const should = r.items.slice(0, r.index).reduce((n, x) => n + x.seconds, 0)
  const did = (+new Date(r.since) - +new Date(r.started_at)) / 1000
  const late = did - should + Math.max(0, -left)
  return { here, left, late, toEnd: Math.max(0, left) + r.items.slice(r.index + 1).reduce((n, x) => n + x.seconds, 0) }
}

/** Late or early, said in words. Under a quarter of a minute it is on time. */
export function Pace({ r, className }: { r: Rundown; className?: string }) {
  const now = useNow()
  const p = pace(r, now)
  if (!r.started_at) return null
  const off = Math.abs(p.late) < 15
  return <span className={cx('num font-semibold', off ? 'text-ok' : p.late > 0 ? 'text-lamp' : 'text-brand', className)}>{off ? t('on_time') : p.late > 0 ? t('time_late', { time: clock(p.late) }) : t('time_early', { time: clock(-p.late) })}</span>
}

/** The page of the link in the rundown: a phone in front of whoever speaks. The key is after the #: it stays out of the history other sites can see. */
export function PrompterPage() {
  const short = useParams().station!
  const [key] = useState(() => location.hash.slice(1))
  const base = `/public/${short}/prompter/${key}`
  const [r, setR] = useState<Rundown | null>(null)
  const [error, setError] = useState('')
  const [set, setSet] = useState(kept)
  const [run, setRun] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const place = useRef(0)
  const now = useNow()
  useAwake(true)
  useEffect(() => {
    document.title = t('prompter')
    if (!key) return void setError(t('this_link_is_incomplete'))
    let close: (() => void) | undefined
    api.get<Rundown>(base).then(
      (x) => {
        setR(x)
        close = listen(base + '/events', { rundown: setR })
      },
      (e) => setError(e.status === 404 ? t('this_link_does_not_work_any_more') : e.message),
    )
    return () => close?.()
  }, [base]) // eslint-disable-line
  useEffect(() => {
    try {
      localStorage.setItem(KEEP, JSON.stringify(set))
    } catch {
      /* private browsing */
    }
  }, [set])
  useEffect(() => {
    place.current = 0
    box.current?.scrollTo({ top: 0 })
  }, [r?.index, r?.started_at])
  useEffect(() => {
    if (!run) return
    let last = performance.now()
    let id = 0
    place.current = box.current?.scrollTop ?? 0
    const step = (at: number) => {
      const el = box.current
      if (el) {
        if (Math.abs(el.scrollTop - place.current) > 3) place.current = el.scrollTop // moved with a finger
        place.current += ((at - last) / 1000) * set.speed
        el.scrollTop = place.current
      }
      last = at
      id = requestAnimationFrame(step)
    }
    id = requestAnimationFrame(step)
    return () => cancelAnimationFrame(id)
  }, [run, set.speed])
  const go = (index: number | null) =>
    api.post<Rundown>(base + '/go', { index }).then(
      (x) => {
        setR(x)
        setRun(index != null)
      },
      (e) => toast(e.message, 'error'),
    )
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (!r) return
      const k = e.key
      if (k === ' ') setRun((x) => !x)
      else if ((k === 'ArrowRight' || k === 'PageDown') && r.started_at && r.index < r.items.length - 1) void go(r.index + 1)
      else if ((k === 'ArrowLeft' || k === 'PageUp') && r.started_at && r.index > 0) void go(r.index - 1)
      else return
      e.preventDefault()
    }
    addEventListener('keydown', on)
    return () => removeEventListener('keydown', on)
  }, [r]) // eslint-disable-line
  if (error)
    return (
      <main className="mx-auto grid min-h-dvh max-w-lg content-center p-6">
        <Notice tone="lamp">{error}</Notice>
      </main>
    )
  if (!r) return null
  const p = pace(r, now)
  const item = r.items[r.index]
  const next = r.items[r.index + 1]
  return (
    <main className="dark flex h-dvh flex-col bg-black text-white">
      <header className="grid gap-1 border-b border-white/20 px-4 py-2">
        <div className="flex items-baseline justify-between gap-3">
          <h1 className="min-w-0 truncate text-lg font-bold">{item?.title || r.name}</h1>
          {r.started_at && <p className={cx('num text-3xl font-extrabold', p.left < 0 ? 'text-[#ff6b5e]' : p.left < 15 && 'text-[#ffc65c]')}>{(p.left < 0 ? '+' : '') + clock(Math.abs(p.left))}</p>}
        </div>
        <div className="flex items-baseline justify-between gap-3 text-sm text-white/70">
          <span className="min-w-0 truncate">{next ? t('then_name', { name: next.title || '…' }) : t('this_is_the_last_one')}</span>
          {r.started_at ? <Pace r={r} /> : <span>{clock(r.items.reduce((n, x) => n + x.seconds, 0))}</span>}
        </div>
      </header>
      <div ref={box} tabIndex={0} onClick={() => setRun(!run)} className="min-h-0 flex-1 overflow-y-auto px-5" style={{ transform: set.mirror ? 'scaleX(-1)' : undefined }}>
        <p className="mx-auto max-w-4xl pt-[22dvh] pb-[70dvh] leading-[1.35] font-semibold break-words whitespace-pre-wrap" style={{ fontSize: set.size }}>
          {item?.text || <span className="text-white/50">{item ? t('no_text_here') : t('the_rundown_is_empty')}</span>}
        </p>
      </div>
      <footer className="grid gap-2 border-t border-white/20 px-3 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
        <div className="flex items-center justify-between gap-1">
          <IconButton label={t('slower')} onClick={() => setSet({ ...set, speed: Math.max(10, set.speed - 6) })}>
            <Turtle className="size-5" />
          </IconButton>
          <IconButton label={t('faster')} onClick={() => setSet({ ...set, speed: Math.min(240, set.speed + 6) })}>
            <Rabbit className="size-5" />
          </IconButton>
          <IconButton label={run ? t('stop_the_text') : t('scroll_the_text')} onClick={() => setRun(!run)}>
            {run ? <Pause className="size-6" /> : <Play className="size-6" />}
          </IconButton>
          <IconButton label={t('smaller_text')} onClick={() => setSet({ ...set, size: Math.max(20, set.size - 4) })}>
            <AArrowDown className="size-5" />
          </IconButton>
          <IconButton label={t('larger_text')} onClick={() => setSet({ ...set, size: Math.min(120, set.size + 4) })}>
            <AArrowUp className="size-5" />
          </IconButton>
          <IconButton label={t('mirror_for_a_glass')} aria-pressed={set.mirror} onClick={() => setSet({ ...set, mirror: !set.mirror })}>
            <FlipHorizontal2 className="size-5" />
          </IconButton>
        </div>
        {!r.started_at ? (
          <Button variant="primary" disabled={!r.items.length} icon={<Play className="size-5" />} onClick={() => void go(0)}>
            {t('start_the_show')}
          </Button>
        ) : (
          <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] gap-2">
            <Button disabled={!r.index} aria-label={t('back')} onClick={() => void go(r.index - 1)}>
              <ChevronLeft className="size-5" />
            </Button>
            <Button variant="primary" disabled={!next} onClick={() => void go(r.index + 1)}>
              {t('next_item')} <ChevronRight className="size-5" />
            </Button>
            <Button aria-label={t('close_the_show')} onClick={() => void go(null)}>
              <Square className="size-5" />
            </Button>
          </div>
        )}
      </footer>
    </main>
  )
}
