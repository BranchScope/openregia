import { useQuery } from '@tanstack/react-query'
import { Ear, Handshake, Hourglass, LogOut, Radio, UserCheck, Volume2 } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { BoothLine } from '@/lib/booth'
import type { Booth } from '@/lib/booth'
import { clock, hour } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { useNow } from '@/lib/station'
import type { NowPlaying } from '@/lib/types'
import { Button, Checkbox, Notice, Panel, cx } from '.'

// The change of the guard: who comes next gets ready while somebody else is on air, and the line passes from one to the other without
// a gap. See backend/internal/core/guard.go.

/** How long the one on air still has. */
function Countdown({ booth, mine }: { booth: Booth; mine?: boolean }) {
  const now = useNow(500)
  if (!booth.ends) return mine ? null : <p className="text-sm text-muted">{t('no_shift_written_for_name', { name: booth.host })}</p>
  const left = Math.ceil((booth.over - now) / 1000)
  if (left <= 0) return <p className="text-sm font-semibold">{mine ? t('your_time_is_over') : t('the_time_of_name_is_over', { name: booth.host })}</p>
  return (
    <p role="timer" aria-live="off" className="flex flex-wrap items-baseline gap-x-3 text-sm">
      <span className={cx('num text-3xl leading-none font-extrabold', left <= 60 && 'text-lamp')}>{clock(left)}</span>
      {mine ? t('to_the_end_of_your_time') : t('to_the_end_of_the_time_of_name', { name: booth.host })}
    </p>
  )
}

/** For who is on air: who comes next, and the button that gives them the line. */
export function NextHost({ booth, give, agree }: { booth: Booth; give: () => void; agree: (on: boolean) => void }) {
  const n = booth.next
  if (!n) return null
  return (
    <section aria-label={t('who_comes_next')} className={cx('grid gap-3 rounded-panel p-5', n.ready ? 'bg-ok-soft' : 'bg-surface')}>
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <p role="status" className="wide flex min-w-0 items-center gap-2.5 text-xl leading-tight font-extrabold">
          <UserCheck className="size-5 shrink-0" />
          <span className="min-w-0 break-words">{t(n.ready ? 'name_is_ready_to_take_over' : 'name_comes_after_you', { name: n.name })}</span>
        </p>
        <Countdown booth={booth} mine />
      </div>
      {n.ready && (
        <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
          <Button variant="primary" className="min-h-12 px-6" icon={<Handshake className="size-5" />} onClick={give}>
            {t('give_them_the_line')}
          </Button>
          {booth.ends && booth.left > 0 && <Checkbox checked={n.agreed} onChange={agree} label={t('pass_it_by_itself_at_time', { time: hour(booth.ends) })} />}
          <p className="w-full text-note text-muted">{t('no_gap_then_your_show_is_over')}</p>
        </div>
      )}
    </section>
  )
}

/** For who comes next. ahead: who is on air, when it is not them. */
export function TakeOver({ ahead, url, short, creds, mixer, m, dev, golive }: { ahead?: string; url: string; short?: string; creds?: () => { user: string; password: string }; mixer: () => Mixer; m: Mixer | null; dev?: string; golive: () => void }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const ref = useRef<BoothLine | null>(null)
  const [open, setOpen] = useState(false)
  const [loud, setLoud] = useState(1)
  const far = useRef<HTMLAudioElement>(null)
  const b = ref.current
  const v = b?.view
  const inside = open && (b?.state === 'in' || (b?.state === 'connecting' && !!b.me))
  const other = inside && !!v?.host && !v.studio // no studio to listen to: the station, as everybody hears it
  const ready = m?.state === 'next'
  const np = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), enabled: other && !!short, staleTime: 60_000 })
  const src = np.data?.listen_url.replace(/^https?:\/\/[^/]+/, '')
  const close = () => {
    if (ref.current) {
      ref.current.me = ''
      ref.current.close()
    }
    void mixer().hearSelf(false)
    setOpen(false)
  }
  useEffect(() => {
    if (!m?.onAir || !open) return
    close()
    // The button that was pressed is not there any more. Not the red one: a key pressed by mistake would end the show.
    document.getElementById('desk-status')?.focus({ preventScroll: true })
  }, [m?.onAir]) // eslint-disable-line
  useEffect(() => () => void ref.current?.close(false), [])
  useEffect(() => {
    if (far.current) far.current.volume = loud
  }, [loud, src, other])
  if (m?.onAir || (!ahead && !open)) return null
  const enter = () => {
    mixer() // the page may play sound after this tap
    if (!ref.current) {
      ref.current = new BoothLine(url.replace(/live$/, 'booth'), 'next', creds)
      ref.current.onchange = draw
    }
    setOpen(true)
    ref.current.loud(loud)
    void ref.current.enter()
  }
  const say = (on: boolean) => {
    const x = mixer()
    if (!on) return x.stop()
    const c = creds?.() ?? { user: '', password: '' }
    void x.live(url, c.user, c.password, true)
  }
  const host = v?.host || ahead || ''
  const alone = inside && !!v && !v.host
  return (
    <Panel
      title={host && !alone ? t('take_over_from_name', { name: host }) : t('who_comes_next')}
      actions={
        inside && (
          <Button
            small
            icon={<LogOut className="size-4" />}
            onClick={() => {
              if (ready) say(false)
              close()
            }}
          >
            {t('leave')}
          </Button>
        )
      }
    >
      <div className="grid gap-4">
        {b?.state === 'error' && open && <Notice tone="lamp">{b.error}</Notice>}
        {!inside ? (
          <>
            <p className="max-w-[70ch] text-sm text-muted">{t('take_over_explained')}</p>
            <Button className="w-fit" busy={open && b?.state === 'connecting'} icon={<UserCheck className="size-4" />} onClick={enter}>
              {t('i_come_next')}
            </Button>
          </>
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
              <p role="status" className="min-w-0 flex-auto font-semibold">
                {b!.state !== 'in' ? t('connection_lost_reconnecting') : alone ? t('nobody_is_live_right_now') : other ? t('you_hear_name_from_the_station', { name: host }) : b!.sound === 'here' ? t('you_hear_name_as_they_are', { name: host }) : t('the_sound_of_the_studio_is_coming')}
              </p>
              {!alone && v && <Countdown booth={v} />}
            </div>
            {other && src && <audio ref={far} autoPlay src={src} />}
            <div className="grid gap-4 sm:grid-cols-2 sm:items-center">
              <label className="flex items-center gap-3 text-muted">
                <Volume2 className="size-4 shrink-0" aria-hidden />
                <span className="sr-only">{t('volume_of_the_studio')}</span>
                <input type="range" min={0} max={1} step={0.01} value={loud} onChange={(e) => (setLoud(+e.target.value), b!.loud(+e.target.value))} className="w-full accent-(--c-brand)" />
              </label>
              <div className="grid gap-1">
                <Checkbox
                  checked={!!m?.hearsSelf}
                  onChange={(on) => void mixer().hearSelf(on, dev).catch(() => undefined)}
                  label={
                    <span className="flex items-center gap-2">
                      <Ear className="size-4" aria-hidden /> {t('hear_my_own_voice')}
                    </span>
                  }
                />
                <p className="text-note text-muted">{t('only_with_headphones')}</p>
              </div>
            </div>
            {alone ? (
              <Button variant="primary" className="min-h-12 w-fit px-6" icon={<Radio className="size-5" />} onClick={() => (ready ? mixer().take() : golive())}>
                {t('go_live')}
              </Button>
            ) : (
              <div className={cx('flex flex-wrap items-center gap-x-5 gap-y-3 rounded-ctl p-4', ready ? 'bg-ok-soft' : 'bg-sunken')}>
                <Button variant={ready ? 'soft' : 'primary'} className="min-h-12 px-6" icon={ready ? <Hourglass className="size-5" /> : <UserCheck className="size-5" />} onClick={() => say(!ready)}>
                  {ready ? t('wait_not_yet') : t('im_ready')}
                </Button>
                <p role="status" className="min-w-0 flex-1 basis-60 text-sm leading-snug">
                  {!ready ? t('press_it_when_everything_is_in_place') : v?.next?.agreed && v.ends ? t('at_time_the_line_is_yours', { time: hour(v.ends) }) : t('name_sees_that_you_are_ready', { name: host })}
                </p>
              </div>
            )}
          </>
        )}
      </div>
    </Panel>
  )
}
