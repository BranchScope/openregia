import { FolderOpen, Mic, MicOff, Pause, Play, Plus, SkipForward, Trash2, Volume2 } from 'lucide-react'
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { clock, songLabel } from '@/lib/format'
import { Mixer, mixerSupported } from '@/lib/mixer'
import type { DeckTrack } from '@/lib/mixer'
import { useNow } from '@/lib/station'
import { Button, Checkbox, Field, FilePick, IconButton, Notice, Panel, Select, cx, toast } from '.'

/** The desk: two decks, microphone, output and the red button. */
export function Console({ url, creds, library }: { url: string; creds?: () => { user: string; password: string }; library?: (add: (track: DeckTrack) => void, close: () => void) => ReactNode }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const mx = useRef<Mixer | null>(null)
  const [ready, setReady] = useState(false)
  const [devs, setDevs] = useState<MediaDeviceInfo[]>([])
  const [dev, setDev] = useState('')
  const [title, setTitle] = useState('')
  const now = useNow()
  // The desk is created on the first gesture: browsers forbid audio before a click.
  const mixer = useCallback(() => {
    if (!mx.current) {
      mx.current = new Mixer()
      mx.current.onchange = draw
      setReady(true)
    }
    void mx.current.ctx.resume()
    return mx.current
  }, [])
  useEffect(
    () => () => {
      mx.current?.close()
      mx.current = null
    },
    [],
  )
  const m = mx.current
  const live = m?.state === 'live'
  useEffect(() => {
    if (!live) return
    const f = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', f)
    return () => removeEventListener('beforeunload', f)
  }, [live])
  const mic = async (on: boolean, id = dev) => {
    try {
      await mixer().setMic(on, id)
      setDevs((await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'audioinput'))
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  if (!mixerSupported())
    return (
      <Notice tone="amber">
        {window.isSecureContext ? t("This browser can't broadcast audio. Try an up-to-date Chrome, Edge or Firefox.") : t('Browsers only allow the microphone on secure pages. Open OpenRegia with https://, or from this same computer with http://localhost.')}
      </Notice>
    )
  return (
    <div className="grid gap-5">
      {m?.state === 'error' && <Notice tone="lamp">{m.error}</Notice>}
      <section className={cx('grid gap-5 rounded-panel p-5 transition-colors lg:grid-cols-[1fr_auto] lg:items-center', live ? 'bg-[#8f1d15] text-white' : 'bg-rail text-rail-ink')}>
        <div className="grid gap-3">
          <p className="wide text-2xl font-extrabold">{live ? t("You've been live for {time}", { time: clock((now - m!.since) / 1000) }) : m?.state === 'connecting' ? t('Connecting…') : t('Ready to go live')}</p>
          <Meter get={ready ? () => mx.current?.level('out') ?? 0 : undefined} label={t('Output')} />
          <form
            className="flex max-w-lg gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              mixer().title('', title)
              toast(live ? t('Title updated') : t("The title updates once you're live"), live ? 'ok' : 'error')
            }}
          >
            <input aria-label={t('Title on air')} className="min-w-0 flex-1 rounded-ctl border border-white/25 bg-white/10 px-3 py-2 text-white placeholder:text-white/60 focus-visible:outline-2 focus-visible:outline-white" placeholder={t('Title shown to listeners')} value={title} onChange={(e) => setTitle(e.target.value)} />
            <button className="rounded-ctl border border-white/25 px-4 text-sm font-semibold hover:bg-white/10">{t('Update')}</button>
          </form>
        </div>
        <button
          type="button"
          disabled={m?.state === 'connecting'}
          onClick={() => {
            const x = mixer()
            if (live) x.stop()
            else {
              const c = creds?.() ?? { user: '', password: '' }
              void x.live(url, c.user, c.password)
            }
          }}
          className={cx('min-h-20 rounded-panel px-8 text-xl font-extrabold transition [font-variation-settings:"wdth"_118] disabled:opacity-60', live ? 'bg-white text-[#8f1d15]' : 'bg-[#d32f25] text-white hover:brightness-110')}
        >
          {live ? t('End the show') : m?.state === 'connecting' ? t('One moment…') : t('Go live')}
        </button>
      </section>
      <div className="grid gap-5 xl:grid-cols-[1fr_1fr_18rem]">
        <Deck k="a" name={t('Deck A')} mixer={mixer} m={m} library={library} now={now} />
        <Deck k="b" name={t('Deck B')} mixer={mixer} m={m} library={library} now={now} />
        <Panel title={t('Microphone')}>
          <div className="grid gap-4">
            <button type="button" aria-pressed={!!m?.micOn} onClick={() => void mic(!m?.micOn)} className={cx('flex min-h-16 items-center justify-center gap-3 rounded-panel text-base font-bold transition', m?.micOn ? 'bg-[#c9281e] text-white' : 'bg-sunken hover:bg-line')}>
              {m?.micOn ? <Mic className="size-5" /> : <MicOff className="size-5" />}
              {m?.micOn ? t('Microphone open') : t('Open the microphone')}
            </button>
            <Meter get={ready ? () => mx.current?.level('mic') ?? 0 : undefined} label={t('Microphone level')} />
            <Fader value={m?.vol.mic ?? 1} max={2} label={t('Microphone volume')} onChange={(v) => mixer().setVol('mic', v)} />
            {devs.length > 1 && (
              <Field label={t('Input')}>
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
                      {d.label || t('Microphone')}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <Checkbox checked={m?.duck ?? true} onChange={(v) => mixer().setDuck(v)} label={t('Lower the music when I talk')} />
            <p className="text-[13px] leading-snug text-muted">{t('Use headphones: from speakers the music would get back into the microphone.')}</p>
          </div>
        </Panel>
      </div>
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
function Meter({ get, label }: { get?: () => number; label: string }) {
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

function Deck({ k, name, mixer, m, library, now }: { k: 'a' | 'b'; name: string; mixer: () => Mixer; m: Mixer | null; library?: (add: (track: DeckTrack) => void, close: () => void) => ReactNode; now: number }) {
  const [list, setList] = useState<DeckTrack[]>([])
  const [cur, setCur] = useState<DeckTrack | null>(null)
  const [auto, setAuto] = useState(true)
  const [pick, setPick] = useState(false)
  const st = useRef({ list, cur, auto })
  st.current = { list, cur, auto }
  const el = m?.decks[k]
  const playing = !!el && !el.paused && !!cur
  const load = (track: DeckTrack | null, play: boolean) => {
    const x = mixer()
    x.load(k, track)
    setCur(track)
    if (track && play) {
      void x.decks[k].play()
      x.title(track.artist, track.title)
    }
  }
  const next = (play: boolean) => {
    const [track, ...rest] = st.current.list
    setList(rest)
    load(track ?? null, play)
  }
  useEffect(() => {
    if (!m) return
    const old = m.onended
    m.onended = (d) => (d === k ? next(st.current.auto) : old(d))
  }, [m]) // eslint-disable-line
  const add = (track: DeckTrack) => {
    if (!st.current.cur) load(track, false)
    else setList((l) => [...l, track])
  }
  const len = el && isFinite(el.duration) ? el.duration : (cur?.length ?? 0)
  const at = useMemo(() => el?.currentTime ?? 0, [now, el, cur]) // eslint-disable-line
  return (
    <Panel title={name} actions={<span className="num text-sm text-muted">{cur ? `-${clock(Math.max(0, len - at))}` : ''}</span>}>
      <div className="grid gap-4">
        <div className="min-h-12">
          <p className="truncate font-bold">{cur?.title ?? t('No track')}</p>
          <p className="truncate text-sm text-muted">{cur ? cur.artist || t('Unknown artist') : t('Add tracks from your music or from your computer')}</p>
        </div>
        <input type="range" aria-label={t('Position in {name}', { name })} disabled={!cur} min={0} max={len || 1} step={0.1} value={at} onChange={(e) => el && (el.currentTime = Number(e.target.value))} className="w-full accent-(--c-brand)" />
        <div className="flex items-center gap-2">
          <Button
            variant={playing ? 'soft' : 'primary'}
            disabled={!cur}
            icon={playing ? <Pause className="size-4" /> : <Play className="size-4" />}
            onClick={() => {
              if (playing) el!.pause()
              else if (cur) {
                void mixer().decks[k].play()
                mixer().title(cur.artist, cur.title)
              }
            }}
          >
            {playing ? t('Pause') : t('Play|deck')}
          </Button>
          <IconButton label={t('Go to the next one')} disabled={!cur} onClick={() => next(playing)}>
            <SkipForward className="size-4" />
          </IconButton>
          <div className="flex-1">
            <Fader value={m?.vol[k] ?? 1} label={t('Volume of {name}', { name })} onChange={(v) => mixer().setVol(k, v)} />
          </div>
        </div>
        <Checkbox checked={auto} onChange={setAuto} label={t('Play the next track automatically')} />
        {list.length > 0 && (
          <ol className="max-h-52 overflow-y-auto border-t border-line">
            {list.map((track, i) => (
              <li key={track.id + i} className="flex items-center gap-2 border-b border-line/60 py-1.5 text-sm">
                <span className="num w-5 text-muted">{i + 1}</span>
                <span className="min-w-0 flex-1 truncate">{songLabel(track)}</span>
                <IconButton label={t('Remove {title}', { title: track.title })} className="size-8" onClick={() => setList(list.filter((_, j) => j !== i))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ol>
        )}
        <div className="flex flex-wrap gap-2">
          {library && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
              {t('From your music')}
            </Button>
          )}
          <FilePick
            className="inline-flex min-h-8 items-center gap-2 rounded-ctl border border-line px-2.5 text-[13px] font-semibold hover:bg-sunken"
            accept="audio/*"
            multiple
            onFiles={(fs) =>
              fs.forEach((f) => {
                const n = f.name.replace(/\.[^.]+$/, '')
                const [a, ...rest] = n.split(' - ')
                add({ id: f.name + f.size, src: URL.createObjectURL(f), title: rest.length ? rest.join(' - ') : n, artist: rest.length ? a : '' })
              })
            }
          >
            <FolderOpen className="size-4" />
            {t('From your computer')}
          </FilePick>
        </div>
      </div>
      {pick && library?.(add, () => setPick(false))}
    </Panel>
  )
}
