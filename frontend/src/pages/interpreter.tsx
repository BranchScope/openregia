import { useQuery } from '@tanstack/react-query'
import { Languages, LogOut, Mic, MicOff, Volume2 } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { useAwake, useStay } from '@/lib/awake'
import { guestsSupported } from '@/lib/guests'
import { plural, t } from '@/lib/i18n'
import { Interpreter } from '@/lib/interpreter'
import type { NowPlaying } from '@/lib/types'
import { Art, Button, Field, Input, Notice, cx } from '@/ui'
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

/** The page of the link that the station sends to an interpreter. */
export function InterpreterPage() {
  const short = useParams().station!
  const [token] = useState(() => location.hash.slice(1))
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [name, setName] = useState(known)
  const [loud, setLoud] = useState(1)
  const ref = useRef<Interpreter | null>(null)
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), staleTime: Infinity })
  const station = q.data?.station.name ?? short
  const v = ref.current
  const inside = v?.state === 'in' || v?.state === 'lost'
  useEffect(() => void (document.title = t('interpreter_of_name', { name: station })), [station])
  useEffect(() => () => ref.current?.close(false), [])
  useAwake(inside)
  useStay(inside)
  const enter = () => {
    try {
      localStorage.setItem(NAME, name.trim())
    } catch {
      /* private browsing */
    }
    if (!ref.current) {
      ref.current = new Interpreter(`${location.origin}/api/public/${short}/interpreter`)
      ref.current.onchange = draw
    }
    void ref.current.enter(token, name.trim())
  }
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
      <header className="flex items-center gap-4">
        <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
        <div className="min-w-0">
          <h1 className="wide text-2xl leading-tight font-extrabold">{t('interpreter_of_name', { name: station })}</h1>
          <p className="text-muted">{inside ? t('you_speak_in_language', { language: v!.language }) : t('you_hear_the_show_and_say_it')}</p>
        </div>
      </header>
      {!token ? (
        <Notice tone="amber">{t('this_invitation_is_no_longer_valid')}</Notice>
      ) : !guestsSupported() ? (
        <Notice tone="amber">{window.isSecureContext ? t('this_browser_cant_broadcast_audio_try') : t('browsers_only_allow_the_microphone_on_secure')}</Notice>
      ) : inside ? (
        <div className={cx('grid gap-6 rounded-panel p-6 text-white transition-colors', v!.open && v!.state === 'in' ? 'bg-[#8f1d15]' : 'bg-rail')}>
          <div aria-live="polite">
            <p className="wide text-3xl leading-tight font-extrabold">{v!.state === 'lost' ? t('the_line_dropped') : v!.open ? t('they_hear_you_in_language', { language: v!.language }) : t('your_microphone_is_off')}</p>
            <p className="mt-2 text-white/80">{v!.state === 'lost' ? t('it_comes_back_by_itself_wait') : v!.slow ? t('your_line_is_too_slow_words_are_lost') : v!.open ? t('the_show_goes_down_while_you_talk') : t('who_chose_language_hears_the_show', { language: v!.language })}</p>
          </div>
          <button type="button" aria-pressed={v!.open} onClick={() => v!.speak(!v!.open)} className={cx('flex min-h-24 items-center justify-center gap-3 rounded-panel px-3 text-xl font-bold', v!.open ? 'bg-white text-[#10343a]' : 'bg-[#c9281e] hover:brightness-110')}>
            {v!.open ? <MicOff className="size-7" /> : <Mic className="size-7" />}
            {v!.open ? t('close_the_microphone') : t('open_the_microphone')}
          </button>
          <Meter get={() => ref.current?.level() ?? 0} label={t('microphone_level')} />
          <label className="flex items-center gap-3">
            <Volume2 className="size-5 shrink-0" aria-hidden />
            <span className="sr-only">{t('volume_of_the_show_in_your_headphones')}</span>
            <input
              type="range"
              min={0}
              max={2}
              step={0.01}
              value={loud}
              onChange={(e) => {
                setLoud(Number(e.target.value))
                v!.loud(Number(e.target.value))
              }}
              className="w-full accent-white"
            />
          </label>
          <p className="text-sm text-white/80">
            <strong className="text-white">{v!.live ? t('somebody_is_live_now') : t('nobody_is_live_now')}</strong>
            {v!.title && <span className="block break-words">{v!.title}</span>}
            <span className="num block">{v!.listeners ? plural(v!.listeners, 'n_listen_in_this_language') : t('nobody_listens_in_this_language_yet')}</span>
          </p>
          <button type="button" onClick={() => v!.close()} className="flex min-h-14 items-center justify-center gap-2 rounded-panel bg-white/15 px-3 font-bold hover:bg-white/25">
            <LogOut className="size-5" />
            {t('leave')}
          </button>
        </div>
      ) : v?.state === 'over' ? (
        <Notice
          action={
            <Button small onClick={enter}>
              {t('come_in')}
            </Button>
          }
        >
          {t('another_interpreter_took_your_place')}
        </Notice>
      ) : (
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            enter()
          }}
        >
          {v?.state === 'error' && <Notice tone="lamp">{v.error}</Notice>}
          <Field label={t('your_name')} help={t('the_station_sees_it')}>
            <Input required maxLength={40} autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Notice>{t('wear_headphones_or_the_show_comes_back')}</Notice>
          <Button type="submit" variant="primary" className="min-h-14 text-lg" busy={v?.state === 'connecting'} icon={<Languages className="size-5" />}>
            {t('come_in')}
          </Button>
        </form>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
