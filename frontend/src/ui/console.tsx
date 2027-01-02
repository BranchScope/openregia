import { FolderOpen, Mic, MicOff, Pause, Play, Plus, SkipForward, Trash2, Volume2 } from 'lucide-react'
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { useAwake, useStay } from '@/lib/awake'
import { clock, dateTime, songLabel } from '@/lib/format'
import { leftBehind, sendLeft } from '@/lib/line'
import { Mixer, desk, lineHeld, mixerSupported } from '@/lib/mixer'
import type { DeckTrack, Table } from '@/lib/mixer'
import { Beside } from '@/lib/beside'
import type { Room } from '@/lib/guests'
import { useNow } from '@/lib/station'
import { Camera, cameraSupported } from '@/lib/camera'
import { handheld } from '@/lib/where'
import { CameraPanel } from './camera'
import { DeskTools } from './desk-tools'
import { Cuts } from './cuts'
import { TwoNetworks } from './networks'
import { Guests } from './guests'
import { useButtons } from './buttons'
import { DeskCues } from './cues'
import { NextHost, TakeOver } from './guard'
import { SafetyChoice, SafetyKey } from './safety'
import { DjPads, StationPads } from './pads'
import { StagePanel } from './stage'
import { tones, voiceSettings } from '@/lib/voice'
import type { Tone } from '@/lib/voice'
import { Button, Checkbox, Field, FilePick, IconButton, Notice, Panel, Select, cx, toast } from '.'

/** The desk: two decks, microphone, output and the red button. With a head of its own it is the desk of who practices, and has no red button. */
export function Console({ url, creds, library, room, after, late, short, phone, head, ahead }: { url: string; ahead?: string; head?: (mixer: () => Mixer, m: Mixer | null) => ReactNode; phone?: () => void; short?: string; after?: string; late?: number; room?: { url: string; link: string }; creds?: () => { user: string; password: string }; library?: (add: (track: DeckTrack) => void, close: () => void) => ReactNode }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const mx = useRef<Mixer | null>(null)
  const cam = useRef<Camera | null>(null)
  const [ready, setReady] = useState(false)
  const [devs, setDevs] = useState<MediaDeviceInfo[]>([])
  const [dev, setDev] = useState('')
  const [title, setTitle] = useState('')
  const now = useNow()
  // The desk is created on the first gesture: browsers forbid audio before a click.
  const mixer = useCallback(() => {
    if (!mx.current) {
      desk.mixer = mx.current = new Mixer()
      mx.current.practice = !!head
      mx.current.onchange = () => (cam.current?.sync(), draw())
      setReady(true)
    }
    void mx.current.ctx.resume()
    return mx.current
  }, []) // eslint-disable-line
  const camera = useCallback(() => {
    if (!cam.current) {
      cam.current = new Camera(mixer(), url.replace(/live$/, 'camera'), creds)
      cam.current.onchange = draw
    }
    return cam.current
  }, []) // eslint-disable-line
  useEffect(
    () => () => {
      cam.current?.close()
      cam.current = null
      mx.current?.close()
      desk.mixer = mx.current = null
    },
    [],
  )
  // Who sits beside another host works on that desk. Only the microphone is here.
  const beside = useRef<Beside | null>(null)
  const sit = () => {
    if (!beside.current) {
      beside.current = new Beside(mixer(), room!.url, creds)
      beside.current.onchange = draw
    }
    beside.current.sit()
  }
  useEffect(() => () => (beside.current?.close(), void (beside.current = null)), [])
  const call = useRef<Room | null>(null)
  const far = beside.current?.sitting === 'in' ? beside.current : null
  const own = mx.current
  const m: Table | null = far ?? own
  const table = far ? () => far : mixer
  const live = m?.state === 'live'
  const onAir = !!m?.onAir
  const left = own?.left ?? 0
  useAwake(onAir)
  useStay(onAir || left > 0)
  const mic = async (on: boolean, id = dev) => {
    try {
      if (far) await far.mic(on, id)
      else await mixer().setMic(on, id)
      setDevs((await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'audioinput'))
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  useButtons({ table, m, mixer, own, far: !!far, mic, camera: room && !head && cameraSupported() ? camera : undefined, c: cam.current })
  const goLive = () => {
    const c = creds?.() ?? { user: '', password: '' }
    void mixer().live(url, c.user, c.password)
  }
  if (!mixerSupported())
    return (
      <Notice tone="amber">
        {window.isSecureContext ? t('this_browser_cant_broadcast_audio_try') : t('browsers_only_allow_the_microphone_on_secure')}
      </Notice>
    )
  return (
    <div className="grid gap-5">
      {m?.state === 'error' && <Notice tone="lamp">{m.error}</Notice>}
      {left > 0 && <Notice tone="amber">{t('keep_this_page_open_n_seconds', { n: left })}</Notice>}
      {!head && !onAir && !left && <LeftBehind url={url} creds={creds} />}
      {head?.(mixer, own) ?? (
        <section className={cx('grid gap-5 rounded-panel p-5 transition-colors lg:grid-cols-[1fr_auto] lg:items-center', onAir ? 'bg-[#8f1d15] text-white' : 'bg-rail text-rail-ink')}>
          <div className="grid gap-3">
            <p id="desk-status" tabIndex={-1} role={live ? undefined : 'status'} className="wide text-2xl font-extrabold outline-none">
              {live ? t('youve_been_live_for_time', { time: clock((now - m!.since) / 1000) }) : onAir ? t('connection_lost_reconnecting') : m?.state === 'connecting' ? t('connecting') : m?.state === 'next' ? t('you_come_next') : t('ready_to_go_live')}
            </p>
            <Meter key={far ? 'far' : 'near'} get={ready ? () => (far ?? mx.current)?.level('out') ?? 0 : undefined} label={t('output')} />
            <form
              className="flex max-w-lg gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                table().name(title)
                toast(live ? t('title_updated') : t('the_title_updates_once_youre_live'))
              }}
            >
              <input aria-label={t('title_on_air')} className="min-w-0 flex-1 rounded-ctl border border-white/25 bg-white/10 px-3 py-2 text-white placeholder:text-white/60 focus-visible:outline-2 focus-visible:outline-white" placeholder={t('title_shown_to_listeners')} value={title} onChange={(e) => setTitle(e.target.value)} />
              <button className="rounded-ctl border border-white/25 px-4 text-sm font-semibold hover:bg-white/10">{t('update')}</button>
            </form>
            <label className="flex w-fit items-center gap-2.5 text-sm">
              <input
                type="checkbox"
                className="size-4 accent-white"
                checked={m?.resumes ?? after !== 'next'}
                onChange={(e) => table().resume(e.target.checked)}
              />
              {t('afterwards_the_interrupted_track_goes_on')}
            </label>
            {live && m?.line ? (
              <p role="status" className="max-w-[60ch] text-sm leading-snug">
                {!m.line.on ? t('the_line_is_gone_go_on_talking', { n: m.line.waiting }) : !m.line.air ? t('listeners_hear_you_in_a_moment') : m.line.waiting > 3 ? t('n_seconds_are_still_leaving', { n: m.line.waiting }) : t('a_short_drop_goes_unheard')}
              </p>
            ) : (
              !onAir &&
              !far && (
                <label className="grid w-fit max-w-full gap-1 text-sm">
                  {t('the_line_of_this_device')}
                  <select className="max-w-full rounded-ctl border border-white/25 bg-[#1b1f22] px-3 py-2 text-white focus-visible:outline-2 focus-visible:outline-white" value={own?.held ?? lineHeld()} onChange={(e) => mixer().setHeld(+e.target.value)}>
                    <option value={0}>{t('steady_listeners_hear_you_at_once')}</option>
                    <option value={4}>{t('it_may_drop_n_seconds', { n: 4 })}</option>
                    <option value={10}>{t('it_drops_often_n_seconds', { n: 10 })}</option>
                  </select>
                </label>
              )
            )}
            {onAir ? m?.safety && <SafetyKey at={m.safety} waits={!far && !!own?.stuck} press={() => table().rescue()} /> : !far && <SafetyChoice least={late} />}
            {!head && !far && <TwoNetworks mixer={mixer} m={own} />}
          </div>
          <button
            type="button"
            disabled={m?.state === 'connecting' || m?.state === 'next'}
            onClick={() => {
              const x = mixer()
              if (far) onAir ? far.stop() : far.live()
              else if (onAir) x.stop()
              else goLive()
            }}
            className={cx('min-h-20 rounded-panel px-8 text-xl font-extrabold transition [font-variation-settings:"wdth"_118] disabled:opacity-60', onAir ? 'bg-white text-[#8f1d15]' : 'bg-[#d32f25] text-white hover:brightness-110')}
          >
            {onAir ? t('end_the_show') : m?.state === 'connecting' ? t('one_moment') : t('go_live')}
          </button>
        </section>
      )}
      <DeskCues m={m} near={own} />
      {!far && own?.onAir && own.booth && <NextHost booth={own.booth} give={() => own.give()} agree={(on) => own.agree(on)} />}
      {!far && !head && <TakeOver ahead={ahead} url={url} short={short} creds={creds} mixer={mixer} m={own} dev={dev} golive={goLive} />}
      <div className="grid gap-5 xl:grid-cols-[1fr_1fr_18rem]">
        <Deck k="a" name={t('deck_a')} mixer={table} m={m} library={library} now={now} near={!far} />
        <Deck k="b" name={t('deck_b')} mixer={table} m={m} library={library} now={now} near={!far} />
        <Panel title={t('microphone')} className="max-md:order-first">
          <div className="grid gap-4">
            <button type="button" aria-pressed={!!own?.micOn} onClick={() => void mic(!own?.micOn)} className={cx('flex min-h-16 items-center justify-center gap-3 rounded-panel text-base font-bold transition', own?.micOn ? 'bg-[#c9281e] text-white' : 'bg-sunken hover:bg-line')}>
              {own?.micOn ? <Mic className="size-5" /> : <MicOff className="size-5" />}
              {own?.micOn ? t('microphone_open') : t('open_the_microphone')}
            </button>
            <Meter get={ready ? () => mx.current?.level('mic') ?? 0 : undefined} label={t('microphone_level')} />
            <Fader value={own?.vol.mic ?? 1} max={2} label={t('microphone_volume')} onChange={(v) => mixer().setVol('mic', v)} />
            {devs.length > 1 && (
              <Field label={t('input')}>
                <Select
                  value={dev}
                  onChange={(e) => {
                    setDev(e.target.value)
                    void mixer()
                      .openMic(e.target.value)
                      .catch((x) => toast(x.message, 'error'))
                  }}
                >
                  {devs.map((d) => (
                    <option key={d.deviceId} value={d.deviceId}>
                      {d.label || t('microphone')}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <VoiceTone mixer={mixer} m={own} dev={dev} />
            <Checkbox checked={own?.even ?? handheld()} onChange={(v) => mixer().setEven(v)} label={t('level_my_voice')} />
            <Checkbox checked={m?.duck ?? true} onChange={(v) => table().setDuck(v)} label={t('lower_the_music_when_i_talk')} />
            <p className="text-note leading-snug text-muted">{t('use_headphones_from_speakers_the_music')}</p>
          </div>
        </Panel>
      </div>
      {!far && <DeskTools mixer={mixer} m={own} dj={creds && short ? { short, creds } : undefined} />}
      {creds ? short && <DjPads short={short} creds={creds} mixer={table} m={m} /> : <StationPads mixer={table} m={m} />}
      {room && <Guests {...room} phone={phone} room={call} beside={beside.current} sit={sit} creds={creds} mixer={mixer} m={own} live={live} far={far} golive={() => goLive()} camera={camera} c={cam.current} mic={(v) => void mic(v)} />}
      {!head && !far && <CameraPanel camera={camera} c={cam.current} m={own} short={short} title={title} />}
      {room && !head && !far && cameraSupported() && <Cuts camera={camera} c={cam.current} m={own} url={room.url.replace(/room$/, 'cameras')} link={room.link.replace(/guest$/, 'camera')} creds={creds} />}
      {!head && !far && <StagePanel camera={camera} c={cam.current} live={live} short={short} />}
    </div>
  )
}

/** A show whose page was closed before all of it had left: the rest is still on this device, and its recording waits for it. */
function LeftBehind({ url, creds }: { url: string; creds?: () => { user: string; password: string } }) {
  const [when, setWhen] = useState<number[]>([])
  const [busy, setBusy] = useState(-1)
  const look = useCallback(() => void leftBehind(url, creds ? undefined : '').then((l) => setWhen(l.map((x) => x.at))), []) // eslint-disable-line
  useEffect(look, [look])
  if (!when.length) return null
  return (
    <Notice tone="amber">
      <div className="flex flex-wrap items-center gap-3">
        <span>{busy > 0 ? t('keep_this_page_open_n_seconds', { n: busy }) : t('part_of_the_show_of_day_is_here', { day: dateTime(when[0]) })}</span>
        <Button
          small
          busy={busy >= 0}
          onClick={() => {
            setBusy(0)
            let said = ''
            void sendLeft(url, creds?.() ?? { user: '', password: '' }, (n, why) => {
              setBusy(n)
              said = why ?? said
            }).finally(() => {
              setBusy(-1)
              look()
              if (said) toast(said, 'error')
            })
          }}
        >
          {t('send_what_is_missing')}
        </Button>
      </div>
    </Notice>
  )
}

const toneNames: Record<Tone, () => string> = {
  off: () => t('as_it_is'),
  natural: () => t('tone_natural'),
  warm: () => t('tone_warm'),
  bright: () => t('tone_bright'),
  big: () => t('tone_big_radio'),
}
/** How the voice of the host sounds: the choice stays in this browser. */
function VoiceTone({ mixer, m, dev }: { mixer: () => Mixer; m: Mixer | null; dev?: string }) {
  const now = m?.sounding ?? voiceSettings()
  const [step, setStep] = useState<'' | 'talk' | 'listen'>('')
  return (
    <div className="grid gap-3">
      <Field label={t('how_your_voice_sounds')}>
        <Select value={now.tone} onChange={(e) => void mixer().setTone({ ...now, tone: e.target.value as Tone })}>
          {tones.map((x) => (
            <option key={x} value={x}>
              {toneNames[x]()}
            </option>
          ))}
        </Select>
      </Field>
      <Checkbox checked={now.clean} onChange={(clean) => void mixer().setTone({ ...now, clean })} label={t('remove_the_background_noise')} />
      <Button
        small
        disabled={!!step}
        onClick={() =>
          void mixer()
            .hearMe(5, dev, setStep)
            .catch((e) => toast(e.message, 'error'))
            .finally(() => setStep(''))
        }
      >
        {step === 'talk' ? t('talk_for_five_seconds') : step === 'listen' ? t('this_is_how_you_sound') : t('hear_how_i_sound')}
      </Button>
    </div>
  )
}

const Fader = ({ value, max = 1, label, onChange }: { value: number; max?: number; label: string; onChange: (v: number) => void }) => (
  <label className="flex items-center gap-3 text-muted">
    <Volume2 className="size-4 shrink-0" />
    <input type="range" aria-label={label} min={0} max={max} step={0.01} value={value} onChange={(e) => onChange(Number(e.target.value))} className="w-full accent-(--c-brand)" />
  </label>
)

/** Level bar drawn on every frame, without re-rendering the page. */
export function Meter({ get, label }: { get?: () => number; label: string }) {
  const bar = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    if (!get) return
    let id = 0
    let v = 0
    const f = () => {
      const p = get()
      v = Math.max(p, v * 0.93)
      const db = v > 0.001 ? Math.max(0, 1 + (20 * Math.log10(v)) / 48) : 0
      if (bar.current) {
        bar.current.style.transform = `scaleX(${db})`
        bar.current.style.background = v > 0.97 ? '#ff6452' : v > 0.7 ? '#e8b04a' : '#55c78d'
      }
      id = requestAnimationFrame(f)
    }
    id = requestAnimationFrame(f)
    return () => cancelAnimationFrame(id)
  }, [!!get]) // eslint-disable-line
  return (
    <div role="img" aria-label={label} className="h-2.5 overflow-hidden rounded-[3px] bg-black/30 dark:bg-black/50">
      <span ref={bar} className="block h-full origin-left scale-x-0" />
    </div>
  )
}

/** The seconds left to talk over a track, before somebody sings. */
function Countdown({ sings, playing, at }: { sings: number; playing: boolean; at: () => number }) {
  const [left, setLeft] = useState(0)
  const get = useRef(at)
  get.current = at
  useEffect(() => {
    const look = () => setLeft(Math.max(0, Math.ceil(sings - get.current())))
    look()
    const id = setInterval(look, 100)
    return () => clearInterval(id)
  }, [sings])
  if (left <= 0) return <p className="rounded-ctl bg-sunken px-3 py-2 text-sm text-muted">{t('the_singing_has_started')}</p>
  return (
    <p role="timer" className={cx('flex items-baseline gap-3 rounded-ctl px-3 py-2', playing && left <= 5 ? 'bg-[#c9281e] text-white' : 'bg-sunken')}>
      <span className="num text-5xl leading-none font-extrabold">{left}</span>
      <span className="text-sm font-semibold">{t('seconds_before_the_singing')}</span>
    </p>
  )
}

function Deck({ k, name, mixer, m, library, now, near }: { k: 'a' | 'b'; name: string; mixer: () => Table; m: Table | null; library?: (add: (track: DeckTrack) => void, close: () => void) => ReactNode; now: number; near: boolean }) {
  const [pick, setPick] = useState(false)
  const { list, cur, auto } = m?.deck[k] ?? { list: [], cur: null, auto: true }
  const playing = !!m?.plays(k)
  const len = m?.len(k) ?? 0
  const at = useMemo(() => m?.at(k) ?? 0, [now, m, cur, playing, m?.deck[k]]) // eslint-disable-line
  return (
    <Panel title={name} actions={<span className="num text-sm text-muted">{cur ? `-${clock(Math.max(0, len - at))}` : ''}</span>}>
      <div className="grid gap-4">
        <div className="min-h-12">
          <p className="truncate font-bold">{cur?.title ?? t('no_track')}</p>
          <p className="truncate text-sm text-muted">{cur ? cur.artist || t('unknown_artist') : t('add_tracks_from_your_music')}</p>
        </div>
        {cur?.note && <p className="border-l-4 border-amber bg-amber-soft px-3 py-2 text-sm leading-snug whitespace-pre-line">{cur.note}</p>}
        {cur?.sings != null && cur.sings >= 0 && <Countdown sings={cur.sings} playing={playing} at={() => m?.at(k) ?? 0} />}
        <input type="range" aria-label={t('position_in_name', { name })} disabled={!cur} min={0} max={len || 1} step={0.1} value={at} onChange={(e) => m?.seek(k, Number(e.target.value))} className="w-full accent-(--c-brand)" />
        <div className="flex items-center gap-2">
          <Button variant={playing ? 'soft' : 'primary'} disabled={!cur} icon={playing ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (playing ? m!.pause(k) : mixer().play(k))}>
            {playing ? t('pause') : t('play_deck')}
          </Button>
          <IconButton label={t('go_to_the_next_one')} disabled={!cur} onClick={() => m!.next(k)}>
            <SkipForward className="size-4" />
          </IconButton>
          <div className="flex-1">
            <Fader value={m?.vol[k] ?? 1} label={t('volume_of_name', { name })} onChange={(v) => mixer().setVol(k, v)} />
          </div>
        </div>
        <Checkbox checked={auto} onChange={(v) => mixer().setAuto(k, v)} label={t('play_the_next_track_automatically')} />
        {list.length > 0 && (
          <ol className="max-h-52 overflow-y-auto border-t border-line">
            {list.map((track, i) => (
              <li key={track.id + i} className="flex items-center gap-2 border-b border-line/60 py-1.5 text-sm">
                <span className="num w-5 text-muted">{i + 1}</span>
                <span className="min-w-0 flex-1 truncate">{songLabel(track)}</span>
                <IconButton label={t('remove_title', { title: track.title })} className="size-8" onClick={() => m!.drop(k, i)}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ol>
        )}
        <div className="flex flex-wrap gap-2">
          {library && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
              {t('from_your_music')}
            </Button>
          )}
          {near && ( // the desk of somebody else cannot open a file that is here
            <FilePick
              className="inline-flex min-h-8 items-center gap-2 rounded-ctl border border-line px-2.5 text-note font-semibold hover:bg-sunken"
              accept="audio/*"
              multiple
              onFiles={(fs) =>
                fs.forEach((f) => {
                  const n = f.name.replace(/\.[^.]+$/, '')
                  const [a, ...rest] = n.split(' - ')
                  mixer().add(k, { id: f.name + f.size, src: URL.createObjectURL(f), title: rest.length ? rest.join(' - ') : n, artist: rest.length ? a : '' })
                })
              }
            >
              <FolderOpen className="size-4" />
              {t('from_your_computer')}
            </FilePick>
          )}
        </div>
      </div>
      {pick && library?.((track) => mixer().add(k, track), () => setPick(false))}
    </Panel>
  )
}
