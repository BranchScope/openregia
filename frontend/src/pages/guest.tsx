import { useQuery } from '@tanstack/react-query'
import { Mic, MicOff, PhoneOff, SwitchCamera, Video, VideoOff } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { type Side, handheld } from '@/lib/camera'
import { Visit, guestsSupported } from '@/lib/guests'
import type { NowPlaying } from '@/lib/types'
import { Art, Button, Checkbox, Field, Input, Notice, cx, toast } from '@/ui'
import { Meter } from '@/ui/console'
import { Preferences } from '@/ui/preferences'

const NAME = 'openregia-guest'
const known = () => {
  try {
    return localStorage.getItem(NAME) ?? ''
  } catch {
    return '' // private browsing
  }
}

/** The page of the link that whoever hosts a live show sends to a guest. */
export function GuestPage() {
  const short = useParams().station!
  const [token] = useState(() => location.hash.slice(1))
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [name, setName] = useState(known)
  const [phones, setPhones] = useState(true)
  const ref = useRef<Visit | null>(null)
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), refetchInterval: 15_000 })
  const station = q.data?.station.name ?? short
  useEffect(() => void (document.title = t('guest_of_name', { name: station })), [station])
  useEffect(() => () => ref.current?.close(), [])
  const v = ref.current
  const inside = v?.state === 'waiting' || v?.state === 'in'
  useEffect(() => {
    if (!inside) return
    // A phone that goes to sleep closes the microphone.
    let lock: WakeLockSentinel | undefined
    const hold = () => document.visibilityState === 'visible' && void navigator.wakeLock?.request('screen').then((x) => (lock = x), () => undefined)
    const stay = (e: BeforeUnloadEvent) => e.preventDefault()
    hold()
    document.addEventListener('visibilitychange', hold)
    addEventListener('beforeunload', stay)
    return () => {
      document.removeEventListener('visibilitychange', hold)
      removeEventListener('beforeunload', stay)
      void lock?.release()
    }
  }, [inside])
  const film = async (on: boolean, side?: Side) => {
    try {
      await v?.film(on, side)
    } catch (e: any) {
      toast(e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use_the_camera') : t('i_cant_find_a_camera'), 'error')
    }
  }
  const enter = () => {
    try {
      localStorage.setItem(NAME, name.trim())
    } catch {
      /* private browsing */
    }
    if (!ref.current) {
      ref.current = new Visit(`${location.origin}/api/public/${short}/guest`)
      ref.current.onchange = draw
    }
    void ref.current.enter(token, name.trim(), phones)
  }
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
      <header className="flex items-center gap-4">
        <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
        <div className="min-w-0">
          <h1 className="wide text-2xl leading-tight font-extrabold">{t('guest_of_name', { name: station })}</h1>
          {!inside && v?.state !== 'over' && <p className="text-muted">{t('you_are_invited_to_talk_live')}</p>}
        </div>
      </header>
      {!token ? (
        <Notice tone="amber">{t('this_invitation_is_no_longer_valid')}</Notice>
      ) : !guestsSupported() ? (
        <Notice tone="amber">{window.isSecureContext ? t('this_browser_cant_broadcast_audio_try') : t('browsers_only_allow_the_microphone_on_secure')}</Notice>
      ) : inside ? (
        <div className={cx('grid gap-6 rounded-panel p-6 text-white transition-colors', v.air ? 'bg-[#8f1d15]' : 'bg-rail')}>
          <div aria-live="polite">
            <p className="wide text-3xl leading-tight font-extrabold">{v.air ? (v.muted ? t('your_microphone_is_off') : t('youre_on_air')) : v.state === 'in' ? t('youre_in_the_studio') : t('wait_for_the_host')}</p>
            <p className="mt-2 text-white/80">{v.air ? t('all_the_listeners_hear_you') : v.state === 'in' ? t('the_host_hears_you_listeners_dont_yet') : t('it_starts_by_itself_leave_this_page_open')}</p>
          </div>
          <Meter get={() => ref.current?.level() ?? 0} label={t('microphone_level')} />
          {v.camera && <video ref={(el) => void (el && el.srcObject !== v.camera && (el.srcObject = v.camera ?? null))} autoPlay muted playsInline className="aspect-video w-full rounded-panel bg-black object-cover" style={{ scale: v.side === 'user' ? '-1 1' : undefined }} />}
          {!v.far && (
            <div className="grid gap-2">
              <button type="button" aria-pressed={!!v.camera} onClick={() => void film(!v.camera)} className="flex min-h-14 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
                {v.camera ? <VideoOff className="size-5" /> : <Video className="size-5" />}
                {v.camera ? t('turn_off_the_camera') : t('turn_on_the_camera')}
              </button>
              {v.camera && handheld() && (
                <button type="button" onClick={() => void film(true, v.side === 'user' ? 'environment' : 'user')} className="flex min-h-14 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
                  <SwitchCamera className="size-5" />
                  {v.side === 'user' ? t('use_the_back_camera') : t('use_the_front_camera')}
                </button>
              )}
              {v.camera && <p className="text-note text-white/80">{t('the_host_sees_you_listeners_when_on_air')}</p>}
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <button type="button" aria-pressed={v.muted} onClick={() => v.mute(!v.muted)} className={cx('flex min-h-16 items-center justify-center gap-2 rounded-panel px-3 font-bold', v.muted ? 'bg-white text-[#10343a]' : 'bg-white/15 hover:bg-white/25')}>
              {v.muted ? <Mic className="size-5" /> : <MicOff className="size-5" />}
              {v.muted ? t('open_the_microphone') : t('close_the_microphone')}
            </button>
            <button type="button" onClick={() => v.close()} className="flex min-h-16 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
              <PhoneOff className="size-5" />
              {t('leave')}
            </button>
          </div>
        </div>
      ) : v?.state === 'over' ? (
        <Notice>{t('the_host_has_closed_your_connection')}</Notice>
      ) : (
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            enter()
          }}
        >
          {v?.state === 'error' && <Notice tone="lamp">{v.error}</Notice>}
          <Field label={t('your_name')} help={t('the_host_sees_it')}>
            <Input required maxLength={40} autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <div className="grid gap-1">
            <Checkbox checked={phones} onChange={setPhones} label={t('im_wearing_headphones')} />
            <p className="text-note text-muted">{t('without_headphones_the_echo_is_removed')}</p>
          </div>
          <Button type="submit" variant="primary" className="min-h-14 text-lg" busy={v?.state === 'connecting'} icon={<Mic className="size-5" />}>
            {t('come_in')}
          </Button>
        </form>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
