import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Minus, Play, Plus, Share, Square, Volume2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { remember, useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import { TogetherPlayer } from '@/lib/together'
import type { TogetherState } from '@/lib/together'
import { Button, CopyText, IconButton, Input, cx } from '@/ui'
import { apple } from '@/lib/push'
import { useExtras, useLive, usePub } from './data'
import { Missing } from './page'
import { dress, useFont } from './themes'

const signs = 'abcdefghjkmnpqrstuvwxyz23456789' // none that look alike
const newCode = () => Array.from(crypto.getRandomValues(new Uint8Array(6)), (x) => signs[x % signs.length]).join('')
const clean = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '').slice(0, 12)

/** Phone, computer and TV play the same instant, without an echo. The link, or its code, is what puts them together. */
export function PublicTogether() {
  const station = useParams().station!
  const pub = usePub(station)
  const np = useLive(station, pub.data?.nowplaying)?.np ?? pub.data?.nowplaying
  const [sp, setSp] = useSearchParams()
  const [, radio] = useRadio()
  const code = clean(sp.get('with') ?? '')
  const [typed, setTyped] = useState('')
  const [s, setS] = useState<TogetherState>({ state: 'off', devices: 0, behind: 0 })
  const [volume, setVolume] = useState(Number(remember.read('openregia-volume', '0.85')))
  const [nudge, setNudge] = useState(Number(remember.read('openregia-nudge', '0')) || 0)
  const player = useRef<TogetherPlayer | null>(null)
  const theme = dress(pub.data?.theme, pub.data?.branding.accent ?? '', useDark())
  useFont(theme.font)
  useExtras(pub.data?.branding, false)
  const name = np?.station.name ?? ''
  const ok = /^[a-z0-9]{4,12}$/.test(code)
  const link = useQuery({ queryKey: ['together', station, code], enabled: ok && !!pub.data?.together, staleTime: Infinity, queryFn: () => api.get<{ link: string; image: string }>(`/public/${station}/together/link?code=${code}`) }).data
  useEffect(() => void (name && (document.title = `${t('listen_together')} – ${name}`)), [name])
  useEffect(() => void (ok || setSp({ with: newCode() }, { replace: true })), [ok]) // eslint-disable-line
  useEffect(() => () => (player.current?.stop(), void (player.current = null), setS({ state: 'off', devices: 0, behind: 0 })), [code, station])
  const on = s.state !== 'off'
  useEffect(() => {
    if (!on || !apple() || !navigator.wakeLock) return
    let lock: WakeLockSentinel | undefined
    const stay = () => document.hidden || void navigator.wakeLock.request('screen').then((x) => (lock = x), () => undefined) // with the screen off an iPhone stops the page
    stay()
    document.addEventListener('visibilitychange', stay)
    return () => (document.removeEventListener('visibilitychange', stay), void lock?.release())
  }, [on])
  if ((pub.error && !pub.data) || (pub.data && !pub.data.together)) return <Missing why={pub.error} />
  if (!pub.data || !np) return <div className="min-h-dvh" aria-busy />
  const toggle = () => {
    if (on) {
      player.current?.stop()
      player.current = null
      return
    }
    radio.stop()
    player.current = new TogetherPlayer(station, np.hls_url, np.sample_rate || 44100, code, nudge, volume, setS)
    void player.current.start()
  }
  const move = (ms: number) => {
    const v = Math.max(-500, Math.min(500, nudge + ms))
    setNudge(v)
    remember.write('openregia-nudge', String(v))
    player.current?.move(v)
  }
  const says = {
    off: np.online ? t('press_play_on_every_device') : t('well_be_back_soon'),
    wait: t('getting_in_step_with_the_others'),
    on: s.devices > 1 ? plural(s.devices, 'n_devices_play_together') : t('this_is_the_only_device_for_now'),
    late: t('the_network_is_slow_here'),
    lost: t('connection_lost_reconnecting'),
  }[s.state]
  return (
    <div style={theme.style} className={cx('themed min-h-dvh', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-3xl gap-5 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {name}
          </Link>
          <h1 className="wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold">{t('listen_together')}</h1>
          <p className="max-w-[60ch] leading-relaxed">{t('every_device_that_opens_this_link')}</p>
          <div className="flex items-center gap-5">
            <button className="grid size-20 shrink-0 place-items-center rounded-full bg-(--c-on-brand) text-brand transition hover:scale-105 disabled:opacity-40 motion-reduce:transition-none" disabled={!on && !np.hls_url} aria-label={on ? t('stop') : t('listen_together')} onClick={toggle}>
              {on ? <Square className="size-7 fill-current" /> : <Play className="size-9 translate-x-[6%] fill-current" />}
            </button>
            <div className="min-w-0">
              <p className="truncate text-lg font-bold">{np.now?.title || name}</p>
              <p className="truncate">{np.now?.artist}</p>
              <p role="status" className="text-sm font-medium">
                {says}
              </p>
            </div>
          </div>
        </div>
      </header>
      <main className="mx-auto grid max-w-3xl gap-10 px-5 py-8 sm:px-8">
        <section className="grid gap-3">
          <h2 className="wide text-xl font-extrabold">{t('add_a_device_or_a_friend')}</h2>
          <div className="flex flex-wrap items-center gap-6">
            {link ? <img src={link.image} alt={t('qr_code_of_the_link')} className="size-44 rounded-ctl bg-white p-2" /> : <span className="size-44 rounded-ctl bg-sunken" />}
            <div className="grid min-w-0 flex-1 basis-60 gap-3">
              <p className="text-sm text-muted">{t('point_the_camera_of_the_other_device')}</p>
              {link && <CopyText text={link.link} />}
              {link && !!navigator.share && (
                <Button className="justify-self-start" icon={<Share className="size-4" />} onClick={() => void navigator.share({ url: link.link }).catch(() => undefined)}>
                  {t('share')}
                </Button>
              )}
              <p>
                {t('code')}: <strong className="num tracking-widest">{code}</strong>
              </p>
            </div>
          </div>
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (clean(typed).length > 3) setSp({ with: clean(typed) })
              setTyped('')
            }}
          >
            <label className="grid gap-1 text-sm font-semibold">
              {t('do_you_have_a_code')}
              <Input value={typed} autoCapitalize="none" autoComplete="off" spellCheck={false} maxLength={12} className="w-44" onChange={(e) => setTyped(e.target.value)} />
            </label>
            <Button type="submit" disabled={clean(typed).length < 4}>
              {t('join')}
            </Button>
          </form>
        </section>
        <section className="grid gap-3">
          <h2 className="wide text-xl font-extrabold">{t('this_device')}</h2>
          <label className="flex items-center gap-3">
            <Volume2 className="size-5 shrink-0" aria-hidden />
            <input
              type="range"
              min={0}
              max={1}
              step={0.01}
              value={volume}
              aria-label={t('volume')}
              className="w-56 min-w-0 accent-current"
              onChange={(e) => {
                setVolume(Number(e.target.value))
                remember.write('openregia-volume', e.target.value)
                player.current?.loud(Number(e.target.value))
              }}
            />
          </label>
          <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t('do_you_still_hear_an_echo')}>
            <span className="font-semibold">{t('do_you_still_hear_an_echo')}</span>
            <IconButton label={t('later_by_10_ms')} onClick={() => move(-10)}>
              <Minus className="size-4" />
            </IconButton>
            <span className="num min-w-16 text-center">{nudge > 0 ? '+' : ''}{nudge} ms</span>
            <IconButton label={t('earlier_by_10_ms')} onClick={() => move(10)}>
              <Plus className="size-4" />
            </IconButton>
          </div>
          <p className="max-w-[65ch] text-sm leading-relaxed text-muted">{t('wireless_speakers_play_later')}</p>
          {apple() && <p className="max-w-[65ch] text-sm leading-relaxed text-muted">{t('keep_this_page_open_on_iphone')}</p>}
        </section>
      </main>
    </div>
  )
}
