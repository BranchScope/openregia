import { useQuery } from '@tanstack/react-query'
import { Cable, Eraser } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { connectMidi, midiSupported, midiWanted, onMidi } from '@/lib/midi'
import { desk } from '@/lib/mixer'
import { askSafety, safetyAsked, safetyKeys, thrownAway } from '@/lib/safety'
import type { Safety } from '@/lib/safety'
import { useStation } from '@/lib/station'
import { Button, Field, NumberInput, cx, toast, useAction } from '.'
import { MediaField } from './media-field'
import { busyTyping } from './pads'

const MIDI = 'regia-safety-midi'
const LATE = [5, 10, 15, 20]

/** The key that throws away what nobody has heard yet, and how much that is. */
export function SafetyKey({ at, press, waits }: { at: Safety; press: () => unknown; waits?: boolean }) {
  const now = useRef(press)
  now.current = press
  const [midi, setMidi] = useState(Number(localStorage.getItem(MIDI)) || 0)
  const [learn, setLearn] = useState(false)
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if ((e.key !== 'Delete' && e.key !== 'Backspace') || e.repeat || e.ctrlKey || e.metaKey || e.altKey || busyTyping()) return
      e.preventDefault()
      void now.current()
    }
    addEventListener('keydown', down)
    safetyKeys.on++
    return () => (removeEventListener('keydown', down), void safetyKeys.on--)
  }, [])
  useEffect(() => {
    if (midiWanted()) void connectMidi().catch(() => undefined)
    return onMidi((key, on) => {
      if (!on) return
      if (learn) {
        localStorage.setItem(MIDI, String(key))
        setMidi(key)
        setLearn(false)
      } else if (key === midi) void now.current()
    })
  }, [midi, learn])
  const has = Math.min(at.has, at.want)
  return (
    <div className="grid max-w-lg gap-2 rounded-panel bg-[#14181a] p-3 text-white">
      <button type="button" onClick={() => void press()} className="flex min-h-14 items-center justify-center gap-3 rounded-ctl bg-[#ffd24a] px-4 text-base font-extrabold text-[#1b1f22] hover:brightness-110 focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-white">
        <Eraser className="size-5 shrink-0" />
        {t('throw_away_what_was_just_said')}
      </button>
      <div role="meter" aria-label={t('seconds_of_safety')} aria-valuemin={0} aria-valuemax={at.want} aria-valuenow={Math.round(has)} className="h-2 overflow-hidden rounded-[3px] bg-white/20">
        <span className={cx('block h-full origin-left transition-transform duration-700', has < 2 ? 'bg-[#ff6452]' : 'bg-[#55c78d]')} style={{ transform: `scaleX(${has / at.want})` }} />
      </div>
      <p className="num text-sm leading-snug">{t('n_of_m_seconds_of_safety', { n: has.toFixed(1), m: at.want })}</p>
      <p role="status" className="text-sm leading-snug">
        {waits ? t('it_goes_as_soon_as_the_line_is_back') : at.deaf ? t('wait_this_is_thrown_away_too') : at.covered > 0 ? t('talk_it_is_heard_after_the_jingle') : has < at.want - 0.2 ? t('the_safety_grows_by_itself') : t('the_safety_is_all_there')}
      </p>
      {midiSupported() && (
        <button type="button" className="flex w-fit items-center gap-2 rounded-ctl text-note underline underline-offset-4" onClick={() => void connectMidi().then(() => setLearn(true), () => toast(t('the_browser_did_not_allow_midi'), 'error'))}>
          <Cable className="size-4" />
          {learn ? t('press_a_key_of_the_controller') : midi ? t('change_the_midi_key') : t('assign_a_midi_key')}
        </button>
      )}
    </div>
  )
}

/** Before going live, on the desk. least is what the station wants from everybody. */
export function SafetyChoice({ least = 0 }: { least?: number }) {
  const [v, set] = useState(safetyAsked)
  return (
    <label className="grid w-fit max-w-full gap-1 text-sm">
      {t('seconds_of_safety')}
      <select
        className="max-w-full rounded-ctl border border-white/25 bg-[#1b1f22] px-3 py-2 text-white focus-visible:outline-2 focus-visible:outline-white"
        value={v > least ? v : least}
        onChange={(e) => {
          askSafety(+e.target.value)
          set(+e.target.value)
        }}
      >
        <option value={least}>{least ? t('n_seconds_as_the_station_wants', { n: least }) : t('none_they_hear_you_at_once')}</option>
        {LATE.filter((n) => n > least).map((n) => (
          <option key={n} value={n}>
            {t('n_seconds_and_a_key_to_throw_away', { n })}
          </option>
        ))}
      </select>
    </label>
  )
}

/** For a show that comes from another program: the key is not on its desk, so it is here. */
function FarSafety({ look, press, every = 700 }: { every?: number; look: () => Promise<{ safety?: Safety }>; press: () => Promise<{ gone: number }> }) {
  const q = useQuery({ queryKey: ['safety'], queryFn: look, refetchInterval: every, retry: false })
  const { run } = useAction()
  const at = q.data?.safety
  if (q.error) return <p className="text-sm text-lamp">{q.error.message}</p>
  return at ? <SafetyKey at={at} press={() => run('rescue', async () => thrownAway((await press()).gone))} /> : q.data ? <p className="text-sm text-muted">{t('this_show_goes_out_at_once')}</p> : null
}

export function PanelSafety() {
  const s = useStation()
  if (!s.overview?.live?.safety || desk.mixer?.onAir || !s.can('broadcast')) return null
  return <FarSafety look={() => api.get(s.base + '/rescue')} press={() => api.post(s.base + '/rescue')} />
}

/** A DJ without an account shows who they are with the same name and password. They are asked only once the button is pressed: wrong ones cannot be tried for ever. */
export function DjSafety({ short, creds }: { short: string; creds: () => { user: string; password: string } }) {
  const [on, setOn] = useState(false)
  const call = (press: boolean) => api.post<any>(`/public/${short}/studio/rescue`, { ...creds(), press })
  if (desk.mixer?.onAir) return null
  return on ? (
    <FarSafety every={2000} look={() => call(false)} press={() => call(true)} />
  ) : (
    <Button className="justify-self-start" icon={<Eraser className="size-4" />} onClick={() => setOn(true)}>
      {t('im_live_from_another_program')}
    </Button>
  )
}

export function SafetySettings({ seconds, jingle, set }: { seconds: number; jingle: number; set: (k: any, v: any) => void }) {
  return (
    <>
      <Field label={t('seconds_of_safety')} help={t('seconds_of_safety_help')} className="max-w-md">
        <NumberInput className="max-w-64" unit="s" min={0} max={20} value={seconds} onValue={(v) => set('safety_seconds', v ?? 0)} />
      </Field>
      <MediaField label={t('what_covers_what_you_throw_away')} help={t('what_covers_what_you_throw_away_help')} value={jingle} onChange={(id) => set('safety_jingle', id ?? 0)} />
    </>
  )
}
