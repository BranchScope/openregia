import { AlarmClock, Play, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { DAYS, fromHhmm, hour, showHhmm } from '@/lib/format'
import { useRadio } from '@/lib/radio'
import type { Source } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { NowPlaying } from '@/lib/types'
import { Button, Dialog, Field, IconButton, Input, Switch, cx } from '@/ui'
import { DayButtons } from '@/ui/schedule-editor'
import { able, apple, current, subscribe } from '@/lib/push'
import { say } from './data'
import { PlayerState } from './player'

interface Item {
  id: number
  clock: number
  days: number[] | null
  next: string
}

/** Wakes people up with the radio. A page cannot make noise by itself: an alert arrives, and touching it starts the music. */
export function Alarm({ short, name }: { short: string; name: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" className="inline-flex min-h-9 items-center gap-2 font-semibold underline-offset-4 hover:underline" onClick={() => setOpen(true)}>
        <AlarmClock className="size-4" aria-hidden /> {t('alarm_clock')}
      </button>
      {open && <AlarmDialog short={short} name={name} onClose={() => setOpen(false)} />}
    </>
  )
}

function AlarmDialog({ short, name, onClose }: { short: string; name: string; onClose: () => void }) {
  const [list, setList] = useState<Item[]>([])
  const [at, setAt] = useState('07:00')
  const [repeat, setRepeat] = useState(true)
  const [days, setDays] = useState([1, 2, 3, 4, 5])
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const ask = async (sub: PushSubscription, more: object = {}) => setList(await api.post<Item[]>(`/public/${short}/alarms`, { ...sub.toJSON(), ...more }))
  useEffect(() => {
    if (able())
      void current()
        .then((sub) => sub && ask(sub))
        .catch(() => undefined)
  }, [short]) // eslint-disable-line
  const act = async (more: object) => {
    setNote('')
    if (!able()) return setNote(apple() && window.isSecureContext ? t('on_iphone_add_this_page_first') : t('this_browser_cannot_receive_alerts'))
    setBusy(true)
    try {
      if ((await Notification.requestPermission()) !== 'granted') setNote(t('the_browser_blocks_the_alerts'))
      else await ask(await subscribe(short), more)
    } catch (e: any) {
      setNote(e.status ? say(e) : t('this_browser_cannot_receive_alerts'))
    }
    setBusy(false)
  }
  const which = (d: number[] | null) => (!d?.length ? t('only_once') : d.length === 7 ? t('every_day') : d.map((x) => DAYS[x - 1].slice(0, 3)).join(', '))
  return (
    <Dialog open onClose={onClose} title={t('wake_up_with_name', { name })}>
      <div className="grid gap-5">
        {!!list.length && (
          <ul className="rounded-ctl border border-line">
            {list.map((x) => (
              <li key={x.id} className="flex items-center gap-3 border-b border-line/60 py-2 pr-2 pl-4 last:border-0">
                <span className="num text-xl font-bold">{showHhmm(x.clock)}</span>
                <span className="min-w-0 flex-1 text-sm text-muted">{which(x.days)}</span>
                <IconButton label={t('delete')} onClick={() => void act({ delete: x.id })}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        <div className="grid gap-4">
          <Field label={t('at_what_time')} className="max-w-40">
            <Input type="time" required value={at} onChange={(e) => setAt(e.target.value || at)} />
          </Field>
          <Switch checked={repeat} onChange={setRepeat} label={t('repeat_it')} />
          {repeat && <DayButtons days={days.length === 7 ? [] : days} onChange={(d) => setDays(d.length ? d : [1, 2, 3, 4, 5, 6, 7])} />}
          <Button variant="primary" className="justify-self-start" busy={busy} onClick={() => void act({ set: { clock: fromHhmm(at), days: repeat ? days : [], timezone: Intl.DateTimeFormat().resolvedOptions().timeZone } })}>
            {t('set_the_alarm')}
          </Button>
          {note && (
            <p role="status" className="text-sm font-medium text-lamp">
              {note}
            </p>
          )}
        </div>
        <p className="text-note leading-relaxed text-muted">{t('an_alert_arrives_touch_it')}</p>
      </div>
    </Dialog>
  )
}

/** What opens from the alert of the alarm: one large button, for sleepy fingers. */
export function Wake({ name, src, np, onClose }: { name: string; src?: Source; np: NowPlaying; onClose: () => void }) {
  const [r, p] = useRadio()
  const now = useNow()
  const on = r.state !== 'off'
  useEffect(() => {
    if (r.state === 'on') {
      const id = setTimeout(onClose, 2500)
      return () => clearTimeout(id)
    }
  }, [r.state]) // eslint-disable-line
  return (
    <div role="dialog" aria-modal aria-label={t('good_morning')} className="fixed inset-0 z-40 grid place-content-center justify-items-center gap-6 bg-[#f7b267] p-6 text-center text-[#2c1745]">
      <button className="absolute top-3 right-3 grid size-12 place-items-center" style={{ marginTop: 'env(safe-area-inset-top)' }} aria-label={t('close')} onClick={onClose}>
        <X className="size-6" />
      </button>
      <p className="num wide text-[clamp(4rem,24vw,9rem)] leading-none font-extrabold">{hour(now)}</p>
      <p className="wide text-3xl font-extrabold text-balance">{t('good_morning')}</p>
      <button disabled={!src} aria-label={t('listen_live')} className={cx('grid size-36 place-items-center rounded-full bg-[#2c1745] text-[#f7b267] transition active:scale-95 disabled:opacity-40', on && 'animate-pulse motion-reduce:animate-none')} onClick={() => src && p.play(src)}>
        <Play className="size-16 translate-x-[6%] fill-current" />
      </button>
      <p className="flex max-w-80 items-center gap-3 text-left font-semibold">
        {np.now?.art && <img src={here(np.now.art)} alt="" className="size-12 rounded-ctl object-cover" />}
        <span className="min-w-0">
          <span className="block truncate">{np.now?.title || name}</span>
          <span className="block truncate text-sm font-medium">{np.now?.artist || name}</span>
        </span>
      </p>
      <PlayerState />
    </div>
  )
}
