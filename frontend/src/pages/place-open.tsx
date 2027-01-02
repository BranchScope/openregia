import { useQuery } from '@tanstack/react-query'
import { Expand, Minus, Play, Plus, Shrink, Square } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api, here } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { hour } from '@/lib/format'
import { t } from '@/lib/i18n'
import { radio, remember, setsVolume, useRadio } from '@/lib/radio'
import { Teller } from '@/lib/teller'
import type { Due } from '@/lib/teller'
import { readable } from '@/public/color'
import { Empty, ErrorBox, Loading, cx } from '@/ui'

interface Opened {
  station: string
  branding: { accent: string; logo: string }
  online: boolean
  streams: { url: string; format: string; default: boolean }[]
  song: { title: string; artist: string } | null
  standby: string
  plan: { name: string; now: number; always: boolean; open: [number, number][]; says: Due[]; voices: boolean }
}

const TELL = 20_000
const device = () => {
  const k = remember.read('openregia-place-device', '') || Math.random().toString(36).slice(2, 12)
  remember.write('openregia-place-device', k)
  return k
}

/** Whether the place is open now, and when that changes. */
export function openAt(p: { always: boolean; open: [number, number][] }, now: number) {
  if (p.always) return { open: true, until: 0 }
  const in_ = p.open.find(([a, b]) => now >= a && now < b)
  return { open: !!in_, until: in_ ? in_[1] : (p.open.find(([a]) => a > now)?.[0] ?? 0) }
}

/** The first stream that this browser can play, the chosen one before the others. */
function best(l: Opened['streams']) {
  const a = new Audio()
  const can = (f: string) => /^(mp3|aac|aacplus)$/.test(f) || !!a.canPlayType(f === 'opus' ? 'audio/ogg; codecs=opus' : `audio/${f}`)
  return [...l].sort((x, y) => Number(y.default) - Number(x.default)).find((x) => can(x.format)) ?? l[0]
}

/** The radio of a shop, on its tablet: it starts by itself, and comes back by itself. */
export function PlacePage() {
  const { station, key } = useParams()
  const at = `/public/${station}/place/${key}`
  const [r, player] = useRadio()
  const [hand, setHand] = useState(false) // somebody stopped it here
  const [touch, setTouch] = useState(false) // it once took a touch: this browser does not start by itself
  const [, beat] = useState(0)
  const teller = useRef<Teller>(null)
  teller.current ??= new Teller((d) => here(`/api${at}/say/${d.id}?at=${d.at}${d.fresh ? '' : '&v=' + d.sound}`))
  const say = teller.current
  const state = useRef('wait')
  const q = useQuery({
    queryKey: ['place', station, key],
    refetchInterval: TELL,
    refetchIntervalInBackground: true,
    retry: (n, e) => (e as { status?: number }).status !== 404 && n < 2,
    queryFn: async () => {
      const asked = Date.now()
      const x = await api.post<Opened>(at, { device: device(), state: state.current, volume: setsVolume() ? player.get().volume : -1, said: say.last })
      say.clock(x.plan.now, asked, Date.now())
      return x
    },
  })
  const d = q.data
  const { open, until } = d ? openAt(d.plan, say.now()) : { open: false, until: 0 }
  const src = d && best(d.streams)
  const want = open && !hand && !r.blocked
  state.current = !open ? 'closed' : hand ? 'hand' : r.blocked ? 'touch' : r.state === 'on' ? 'on' : 'wait'

  useEffect(() => void (document.title = d ? `${d.plan.name} – ${d.station}` : document.title), [d?.plan.name, d?.station])
  useEffect(() => void (d && (player.standby = d.standby)), [d?.standby]) // eslint-disable-line
  useEffect(() => {
    if (!src) return
    if (want && r.state === 'off') {
      player.play({ id: 'place', url: `${here(src.url)}?place=${key}`, plain: true })
      say.wake()
    } else if (!want && !r.blocked && r.state !== 'off') player.stop() // blocked until the first sound: a touch is starting it
  }, [want, r.state, src?.url]) // eslint-disable-line
  useEffect(() => void (open && setHand(false)), [open]) // a new day
  useEffect(() => void (r.blocked && setTouch(true)), [r.blocked])
  useEffect(() => void (d && q.refetch()), [state.current]) // eslint-disable-line -- the station sees it at once
  const says = d?.plan.says
  useEffect(() => {
    const i = setInterval(() => says && say.tick(says, want), 250)
    const n = setInterval(() => beat((n) => n + 1), 1000) // the hour it opens and closes at passes by itself
    return () => (clearInterval(i), clearInterval(n))
  }, [says, want]) // eslint-disable-line
  useEffect(() => () => (say.close(), radio().stop()), []) // eslint-disable-line

  const start = useCallback(() => {
    say.wake()
    setHand(false)
    const s = src && { id: 'place', url: `${here(src.url)}?place=${key}`, plain: true }
    if (s && player.get().state === 'off') player.play(s)
  }, [src?.url]) // eslint-disable-line
  useEffect(() => { // any touch will do, once it is over: for the browsers it counts from then
    if (!r.blocked || !open) return
    addEventListener('pointerup', start)
    addEventListener('keydown', start)
    return () => (removeEventListener('pointerup', start), removeEventListener('keydown', start))
  }, [r.blocked, open, start])
  useEffect(() => { // after an update the page loads again by itself, and here nobody would be there to touch it: see fresh.ts
    if (!touch) return
    const stay = (e: Event) => !e.isTrusted && e.preventDefault()
    addEventListener('beforeunload', stay)
    return () => removeEventListener('beforeunload', stay)
  }, [touch])
  useAwake(true)

  if (!d) {
    if ((q.error as { status?: number } | null)?.status === 404)
      return (
        <main className="mx-auto max-w-xl p-5">
          <Empty as="h1" title={t('this_link_does_not_work_any_more')}>
            {t('ask_the_station_for_a_new_one')}
          </Empty>
        </main>
      )
    return <main className="mx-auto max-w-xl p-5">{q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading rows={8} />}</main>
  }
  const playing = r.state === 'on'
  const next = d.plan.says.find((x) => x.at > say.now())
  const words = !open ? (until ? t('closed_it_starts_again_at', { when: when(until) }) : t('closed_now')) : hand ? t('stopped_here') : r.blocked ? t('touch_the_screen_to_start') : playing ? t('it_is_playing') : !d.online ? t('the_station_is_off_it_starts_by_itself') : r.state === 'retry' || q.error ? t('no_line_it_starts_again_by_itself') : t('it_is_starting')
  return (
    <main className={cx('grid min-h-dvh grid-rows-[auto_1fr_auto] gap-6 p-5 sm:p-8', open ? 'bg-bg text-ink' : 'bg-black text-white')}>
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}@media screen{.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}}`}</style>
      <header className="flex items-center gap-4">
        {d.branding.logo && open && <img src={`/api/public/${station}/branding/logo?v=${d.branding.logo}`} alt="" className="size-16 rounded-ctl object-contain" />}
        <div className="min-w-0 flex-1">
          <h1 className="wide text-2xl leading-tight font-extrabold wrap-anywhere">{d.plan.name}</h1>
          <p className={cx('wrap-anywhere', open && 'text-muted')}>{d.station}</p>
        </div>
        {document.fullscreenEnabled && <Full />}
      </header>
      <div className="grid content-center justify-items-center gap-6 text-center">
        {open && (
          <button
            type="button"
            className="grid size-44 place-items-center rounded-full bg-brand text-on-brand shadow-lg transition active:scale-95 short:size-32"
            aria-label={want ? t('stop_the_radio') : t('start_the_radio')}
            onPointerUp={(e) => r.blocked && e.stopPropagation()}
            onClick={() => (want ? setHand(true) : start())}
          >
            {want ? <Square className="size-16 fill-current" /> : <Play className="size-20 fill-current" />}
          </button>
        )}
        <p role="status" className="text-2xl font-bold text-balance">
          {words}
        </p>
        {open && r.blocked && <p className="max-w-[46ch] text-muted">{t('this_browser_wants_a_touch')}</p>}
        {playing && d.song && <p className="max-w-[40ch] text-lg text-muted wrap-anywhere">{[d.song.artist, d.song.title].filter(Boolean).join(' – ')}</p>}
      </div>
      <footer className="grid justify-items-center gap-4">
        {open && setsVolume() && <Volume value={r.volume} onChange={(v) => player.volume(v)} />}
        {open && !setsVolume() && <p className="text-muted">{t('use_the_volume_buttons_of_the_tablet')}</p>}
        {open && next && <p className="text-muted">{t('next_announcement_at', { time: hour(next.at), name: next.name })}</p>}
        {open && d.plan.voices && <p className="text-note text-muted">{t('some_voices_are_synthetic')}</p>}
      </footer>
    </main>
  )
}

const when = (x: number) => (x - Date.now() < 20 * 3600_000 ? hour(x) : new Date(x).toLocaleString(document.documentElement.lang || undefined, { weekday: 'long', hour: '2-digit', minute: '2-digit' }))

function Volume({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const step = 'grid size-16 shrink-0 place-items-center rounded-full border border-line bg-surface disabled:opacity-35'
  const go = (v: number) => onChange(Math.round(Math.min(1, Math.max(0, v)) * 20) / 20)
  return (
    <div className="flex w-full max-w-xl items-center gap-4">
      <button type="button" className={step} aria-label={t('volume_down')} disabled={value <= 0} onClick={() => go(value - 0.05)}>
        <Minus className="size-8" />
      </button>
      <input type="range" min={0} max={100} step={1} className="h-12 min-w-0 flex-1 accent-brand" aria-label={t('volume')} aria-valuetext={Math.round(value * 100) + '%'} value={Math.round(value * 100)} onChange={(e) => onChange(Number(e.target.value) / 100)} />
      <button type="button" className={step} aria-label={t('volume_up')} disabled={value >= 1} onClick={() => go(value + 0.05)}>
        <Plus className="size-8" />
      </button>
    </div>
  )
}

function Full() {
  const [on, setOn] = useState(!!document.fullscreenElement)
  useEffect(() => {
    const see = () => setOn(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', see)
    return () => document.removeEventListener('fullscreenchange', see)
  }, [])
  return (
    <button type="button" className="grid size-12 place-items-center rounded-ctl hover:bg-sunken" aria-label={on ? t('leave_the_full_screen') : t('full_screen')} onClick={() => void (on ? document.exitFullscreen() : document.documentElement.requestFullscreen()).catch(() => undefined)}>
      {on ? <Shrink className="size-6" /> : <Expand className="size-6" />}
    </button>
  )
}
