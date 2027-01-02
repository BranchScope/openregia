import { useQuery } from '@tanstack/react-query'
import { Mic, MicOff, PhoneOff, SwitchCamera, Video, VideoOff } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useAwake, useStay } from '@/lib/awake'
import type { Side } from '@/lib/camera'
import { handheld } from '@/lib/where'
import { Visit, guestsSupported } from '@/lib/guests'
import type { NowPlaying, Use } from '@/lib/types'
import { Art, Button, Checkbox, ErrorBox, Field, Input, Loading, Notice, cx, toast } from '@/ui'
import { Meter } from '@/ui/console'
import { Preferences } from '@/ui/preferences'
import { Questions } from '@/ui/questions'

const NAME = 'openregia-guest'
const known = () => {
  try {
    return localStorage.getItem(NAME) ?? ''
  } catch {
    return '' // private browsing
  }
}

interface Terms {
  lang: string
  text: string
  live: string
  uses: { id: Use; text: string }[]
  read: string
}
interface Given {
  read?: string
  answers?: Partial<Record<Use, boolean>>
  code?: string
}
/** The answer given from this browser the last time, and the page where it can be changed. */
const given = (short: string): Given => {
  try {
    return JSON.parse(localStorage.getItem('openregia-answer-' + short) ?? '{}')
  } catch {
    return {}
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
  const ask = useQuery({ queryKey: ['pub', short, 'terms'], queryFn: () => api.get<{ on: boolean; terms?: Terms }>(`/public/${short}/guest/terms`), staleTime: Infinity, enabled: !!token })
  const terms = ask.data?.terms
  const [before, setBefore] = useState(() => given(short))
  const [chosen, setAnswers] = useState<Given['answers']>()
  const answers = chosen ?? (terms && before.read === terms.read ? before.answers : undefined) ?? {}
  useEffect(() => void (document.title = t('guest_of_name', { name: station })), [station])
  useEffect(() => () => ref.current?.close(), [])
  const v = ref.current
  const inside = v?.state === 'waiting' || v?.state === 'in'
  const off = v?.state === 'in' && (v.muted || v.gone)
  useAwake(inside)
  useStay(inside)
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
    if (terms)
      ref.current.oncode = (code) => {
        const g = { read: terms.read, answers, code }
        setBefore(g)
        try {
          localStorage.setItem('openregia-answer-' + short, JSON.stringify(g))
        } catch {
          /* private browsing: the link on this page is all they have */
        }
      }
    void ref.current.enter(token, name.trim(), phones, terms && { lang: terms.lang, read: terms.read, answers, code: before.code })
  }
  // The station may have changed its text while they were reading.
  const refused = v?.state === 'error'
  useEffect(() => {
    if (refused) void ask.refetch()
  }, [refused])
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
            <p className="wide text-3xl leading-tight font-extrabold">{off ? t('your_microphone_is_off') : v.air ? t('youre_on_air') : v.state === 'in' ? t('youre_in_the_studio') : t('wait_for_the_host')}</p>
            <p className="mt-2 text-white/80">{off ? (v.gone ? t('your_microphone_is_gone') : t('nobody_hears_you_until_you_open_it')) : v.air ? t('all_the_listeners_hear_you') : v.state === 'in' ? t('the_host_hears_you_listeners_dont_yet') : t('it_starts_by_itself_leave_this_page_open')}</p>
          </div>
          {v.directed && <p className="rounded-ctl bg-[#ffd24a] px-4 py-3 font-bold text-[#1b1f22]">{t('name_talks_to_you_off_air', { name: v.directed })}</p>}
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
          {terms && before.code && (
            <p className="text-sm text-white/80">
              <a className="font-semibold text-white underline underline-offset-4" href={`/${short}/answer#${before.code}`} target="_blank" rel="noreferrer">
                {t('what_you_answered')}
              </a>
              {': '}
              {t('keep_this_page')}
            </p>
          )}
        </div>
      ) : v?.state === 'over' ? (
        <Notice>{t('the_host_has_closed_your_connection')}</Notice>
      ) : ask.error && !ask.data ? (
        <ErrorBox error={ask.error} retry={ask.refetch} />
      ) : !ask.data ? (
        <Loading />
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
          {terms && (
            <section aria-label={t('before_you_come_in')} className="grid gap-4 border-t border-line pt-5">
              <h2 className="text-lg font-bold">{t('before_you_come_in')}</h2>
              <p className="leading-relaxed whitespace-pre-line wrap-anywhere">{terms.text}</p>
              <p className="leading-relaxed">{terms.live}</p>
              <Questions list={terms.uses} value={answers} onChange={setAnswers} />
              <p className="text-note text-muted">{t('what_is_kept_of_you', { name: station })}</p>
            </section>
          )}
          <Button type="submit" variant="primary" className="min-h-14 text-lg" busy={v?.state === 'connecting'} icon={<Mic className="size-5" />}>
            {t(terms ? 'agree_to_go_live' : 'come_in')}
          </Button>
        </form>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
