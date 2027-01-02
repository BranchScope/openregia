import { useQuery } from '@tanstack/react-query'
import { BellRing, LogIn, LogOut } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { BoothLine, Earpiece, toneWanted } from '@/lib/booth'
import { t } from '@/lib/i18n'
import type { NowPlaying } from '@/lib/types'
import { Button, Checkbox, Field, Input, Notice, cx } from '@/ui'
import { CueCards } from '@/ui/cues'
import { NextHost } from '@/ui/guard'
import { Preferences } from '@/ui/preferences'

/** What who directs says, for who broadcasts with another program: on a phone in front of them, or beside the program. */
export function CuesPage() {
  const short = useParams().station!
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const cred = useRef({ user: '', password: '' })
  const ref = useRef<BoothLine | null>(null)
  const ear = useRef<Earpiece | null>(null)
  const [tone, setTone] = useState(toneWanted)
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), staleTime: Infinity })
  const station = q.data?.station.name ?? short
  const b = ref.current
  const can = b?.voice.can ?? true
  const inside = b?.state === 'in' || (b?.state === 'connecting' && !!b.me)
  useAwake(inside)
  useEffect(() => void (document.title = t('cues_of_who_directs')), [])
  useEffect(() => () => (ref.current?.close(false), ear.current?.close()), [])
  const enter = () => {
    ear.current ??= new Earpiece()
    if (!ref.current) {
      ref.current = new BoothLine(`${location.origin}/api/public/${short}/studio/booth`, 'read', () => cred.current)
      ref.current.onchange = draw
      ref.current.onfresh = () => toneWanted() && ear.current?.tone()
    }
    void ref.current.enter()
  }
  if (inside)
    return (
      <main className="dark flex min-h-dvh flex-col gap-4 bg-black p-4 text-white">
        <h1 className="sr-only">{t('cues_of_who_directs')}</h1>
        <div className="grid flex-1 content-center gap-4">
          {b!.view && <CueCards big booth={b!.view} answer={can ? (id, yes) => b!.answer(id, yes) : undefined} />}
          {b!.view?.host && !can && <p className="text-center text-lg text-white/80">{t(b!.voice.studio ? 'only_name_from_the_studio_can_answer' : 'only_name_who_is_on_air_can_answer', { name: b!.view.host })}</p>}
          {b!.view && !!b!.dj && b!.dj === b!.view.host_id && <NextHost booth={b!.view} give={() => b!.give()} agree={(on) => b!.agree(on)} />}
          {!b!.view?.cues.some((c) => !c.answer) && (
            <p role="status" className="text-center text-2xl font-bold text-white/70">
              {b!.state !== 'in' ? t('connection_lost_reconnecting') : !b!.view?.host ? t('nobody_is_live_right_now') : b!.view.directors.length ? t('name_directs_the_show', { name: b!.view.directors.map((d) => d.name).join(', ') }) : t('nobody_directs_yet')}
            </p>
          )}
        </div>
        <footer className="flex flex-wrap items-center justify-between gap-3">
          <Checkbox
            checked={tone}
            onChange={(v) => {
              setTone(v)
              ear.current?.setTone(v)
            }}
            label={t('a_short_tone_when_a_cue_comes')}
          />
          <span className="flex flex-wrap gap-2">
            {can && (
              <Button small disabled={!b!.view?.directors.length} icon={<BellRing className="size-4" />} onClick={() => b!.summon()}>
                {t('call_who_directs')}
              </Button>
            )}
            <Button small icon={<LogOut className="size-4" />} onClick={() => ((b!.me = ''), (cred.current = { user: '', password: '' }), b!.close())}>
              {t('leave')}
            </Button>
          </span>
        </footer>
      </main>
    )
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
      <header className="grid gap-1">
        <h1 className="wide text-2xl leading-tight font-extrabold">{t('cues_of_who_directs')}</h1>
        <p className="text-muted">{t('cues_page_explained', { name: station })}</p>
      </header>
      {b?.state === 'error' && <Notice tone="lamp">{b.error}</Notice>}
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          enter()
        }}
      >
        <Field label={t('dj_username')} help={t('empty_if_you_are_signed_in')}>
          <Input autoComplete="username" onChange={(e) => (cred.current.user = e.target.value.trim())} />
        </Field>
        <Field label={t('password')}>
          <Input type="password" autoComplete="current-password" onChange={(e) => (cred.current.password = e.target.value)} />
        </Field>
        <Button type="submit" variant="primary" className={cx('min-h-14 text-lg')} busy={b?.state === 'connecting'} icon={<LogIn className="size-5" />}>
          {t('show_the_cues')}
        </Button>
      </form>
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
