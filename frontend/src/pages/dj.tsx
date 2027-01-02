import { useQuery } from '@tanstack/react-query'
import { Clapperboard, Headset, Smartphone } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useInstall } from '@/lib/install'
import type { NowPlaying } from '@/lib/types'
import { Button, Field, Input, btn } from '@/ui'
import { Console } from '@/ui/console'
import { FeedDialog } from '@/ui/feed'
import { DjSafety } from '@/ui/safety'
import { Preferences } from '@/ui/preferences'
import { MyShifts } from '@/ui/shifts'

/** Where a DJ goes live from the browser, with their own name and password. */
export function PublicDj() {
  const short = useParams().station!
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), refetchInterval: 10_000 })
  const [obs, setObs] = useState(false)
  const install = useInstall()
  const cred = useRef({ user: '', password: '' })
  useEffect(() => void (document.title = t('dj_studio')), [])
  return (
    <main className="mx-auto grid max-w-5xl content-start gap-6 px-4 py-6 sm:px-8 sm:py-8">
      <header className="grid gap-1">
        <h1 className="wide text-[1.625rem] leading-tight font-extrabold">{t('studio_of_name', { name: q.data?.station.name ?? short })}</h1>
        <p className="max-w-[68ch] text-muted">{t('broadcast_from_your_browser_without_installing')}</p>
        {q.data?.live.active && <p className="font-semibold text-lamp">{t('name_is_live_right_now', { name: q.data.live.streamer })}</p>}
      </header>
      <div className="grid gap-4 sm:max-w-xl sm:grid-cols-2">
        <Field label={t('dj_username')}>
          <Input autoComplete="username" onChange={(e) => (cred.current.user = e.target.value.trim())} />
        </Field>
        <Field label={t('password')}>
          <Input type="password" autoComplete="current-password" onChange={(e) => (cred.current.password = e.target.value)} />
        </Field>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <Button icon={<Clapperboard className="size-4" />} onClick={() => setObs(true)}>
          {t('come_in_from_obs')}
        </Button>
        <a className={btn()} href={`/${short}/cues`} target="_blank" rel="noreferrer">
          <Headset className="size-4" />
          {t('cues_of_who_directs')}
        </a>
        {install && (
          <Button icon={<Smartphone className="size-4" />} onClick={install}>
            {t('keep_it_as_an_app')}
          </Button>
        )}
      </div>
      {obs && <FeedDialog id="dj" load={() => api.post(`/public/${short}/studio/feed`, cred.current)} change={(o) => api.post(`/public/${short}/studio/feed`, { ...cred.current, ...o })} onClose={() => setObs(false)} />}
      {q.data?.live.active && <DjSafety short={short} creds={() => cred.current} />}
      <MyShifts short={short} creds={() => cred.current} />
      <Console short={short} ahead={q.data?.live.active ? q.data.live.streamer : undefined} url={`${location.origin}/api/public/${short}/studio/live`} room={{ url: `${location.origin}/api/public/${short}/studio/room`, link: `${location.origin}/${short}/guest` }} creds={() => cred.current} />
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
