import { useQuery } from '@tanstack/react-query'
import { LogOut, SwitchCamera, Video } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { useAwake, useStay } from '@/lib/awake'
import { cameraSupported } from '@/lib/camera'
import { handheld } from '@/lib/where'
import { t } from '@/lib/i18n'
import { Lens } from '@/lib/phones'
import type { NowPlaying } from '@/lib/types'
import { Art, Button, Field, Input, Notice, cx } from '@/ui'
import { Shot } from '@/ui/camera'
import { Preferences } from '@/ui/preferences'

/** The page of the link that makes a phone one of the cameras of a show. */
export function CameraPage() {
  const short = useParams().station!
  const [token] = useState(() => location.hash.slice(1))
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [name, setName] = useState('')
  const ref = useRef<Lens | null>(null)
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), staleTime: Infinity })
  const station = q.data?.station.name ?? short
  const v = ref.current
  const inside = v?.state === 'in'
  useEffect(() => void (document.title = t('a_camera_of_name', { name: station })), [station])
  useEffect(() => () => ref.current?.close(), [])
  useAwake(inside)
  useStay(inside)
  const enter = () => {
    ref.current ??= new Lens(`${location.origin}/api/public/${short}/film`, token)
    ref.current.onchange = draw
    void ref.current.enter(name.trim())
  }
  const s = v?.stream?.getVideoTracks()[0]?.getSettings()
  const upright = !!s && (s.height ?? 0) > (s.width ?? 0)
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
      <header className="flex items-center gap-4">
        <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
        <div className="min-w-0">
          <h1 className="wide text-2xl leading-tight font-extrabold">{t('a_camera_of_name', { name: station })}</h1>
          <p className="text-muted">{t('this_phone_films_the_show')}</p>
        </div>
      </header>
      {!token ? (
        <Notice tone="amber">{t('this_invitation_is_no_longer_valid')}</Notice>
      ) : !cameraSupported() ? (
        <Notice tone="amber">{t('this_browser_cannot_be_a_camera')}</Notice>
      ) : inside ? (
        <div className={cx('grid gap-5 rounded-panel p-5 text-white transition-colors', v!.air ? 'bg-[#8f1d15]' : 'bg-rail')}>
          <div aria-live="polite">
            <p className="wide text-3xl leading-tight font-extrabold">{!v!.up ? t('connecting') : v!.air ? t('on_air') : t('this_camera_is_ready')}</p>
            <p className="mt-2 text-white/80">{!v!.up ? t('it_comes_back_by_itself_wait') : v!.air ? t('people_see_what_you_film') : v!.host ? t('who_hosts_decides_when_it_is_seen') : t('nobody_is_at_the_desk_yet')}</p>
          </div>
          <div className="aspect-video overflow-hidden rounded-ctl bg-black">{v!.stream && <Shot key={v!.stream.id} stream={v!.stream} />}</div>
          {upright && <p className="font-semibold">{t('turn_the_phone_on_its_side')}</p>}
          {v!.deaf && <p className="text-sm text-white/80">{t('without_the_microphone_it_does_not_know')}</p>}
          <div className="grid gap-3 sm:grid-cols-2">
            {handheld() && (
              <button type="button" onClick={() => void v!.film(v!.side === 'user' ? 'environment' : 'user').catch(() => v!.film(v!.side)).catch(() => undefined)} className="flex min-h-14 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
                <SwitchCamera className="size-5" />
                {v!.side === 'user' ? t('use_the_back_camera') : t('use_the_front_camera')}
              </button>
            )}
            <button type="button" onClick={() => v!.close()} className="flex min-h-14 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
              <LogOut className="size-5" />
              {t('stop_filming')}
            </button>
          </div>
        </div>
      ) : (
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            enter()
          }}
        >
          {v?.state === 'error' && <Notice tone="lamp">{v.error}</Notice>}
          {v?.state === 'over' && <Notice tone="amber">{t('who_hosts_closed_this_camera')}</Notice>}
          <Field label={t('name_of_this_camera')} help={t('only_who_hosts_sees_it')}>
            <Input maxLength={30} value={name} placeholder={t('for_example_the_guest_on_the_left')} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Notice>{t('what_the_microphone_of_a_camera_is_for')}</Notice>
          <Button type="submit" variant="primary" className="min-h-14 text-lg" busy={v?.state === 'connecting'} icon={<Video className="size-5" />}>
            {t('start_filming')}
          </Button>
        </form>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
