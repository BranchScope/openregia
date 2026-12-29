import { FolderOpen, Mic, MicOff, Pause, Play, Plus, SkipForward, Trash2, Volume2 } from 'lucide-react'
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { clock, songLabel } from '@/lib/format'
import { Mixer, mixerSupported } from '@/lib/mixer'
import type { DeckTrack } from '@/lib/mixer'
import { useNow } from '@/lib/station'
import { Button, Checkbox, Field, FilePick, IconButton, Notice, Panel, Select, cx, toast } from '.'

/** Il banco: due piatti, microfono, uscita e il pulsante rosso. */
export function Console({ url, creds, library }: { url: string; creds?: () => { user: string; password: string }; library?: (add: (t: DeckTrack) => void, close: () => void) => ReactNode }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const mx = useRef<Mixer | null>(null)
  const [ready, setReady] = useState(false)
  const [devs, setDevs] = useState<MediaDeviceInfo[]>([])
  const [dev, setDev] = useState('')
  const [title, setTitle] = useState('')
  const now = useNow()
  // Il banco nasce al primo gesto: i browser vietano l'audio prima di un clic.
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
        {window.isSecureContext ? 'Questo browser non permette di trasmettere audio. Prova con Chrome, Edge o Firefox aggiornati.' : 'Il browser concede il microfono solo su pagine sicure. Apri il gestionale con https://, oppure da questo stesso computer con http://localhost.'}
      </Notice>
    )
  return (
    <div className="grid gap-5">
      {m?.state === 'error' && <Notice tone="lamp">{m.error}</Notice>}
      <section className={cx('grid gap-5 rounded-panel p-5 transition-colors lg:grid-cols-[1fr_auto] lg:items-center', live ? 'bg-[#8f1d15] text-white' : 'bg-rail text-rail-ink')}>
        <div className="grid gap-3">
          <p className="wide text-2xl font-extrabold">{live ? `Sei in diretta da ${clock((now - m!.since) / 1000)}` : m?.state === 'connecting' ? 'Mi collego…' : 'Pronto per la diretta'}</p>
          <Meter get={ready ? () => mx.current?.level('out') ?? 0 : undefined} label="Uscita" />
          <form
            className="flex max-w-lg gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              mixer().title('', title)
              toast(live ? 'Titolo aggiornato' : 'Il titolo si aggiorna quando sei in diretta', live ? 'ok' : 'error')
            }}
          >
            <input aria-label="Titolo in onda" className="min-w-0 flex-1 rounded-ctl border border-white/25 bg-white/10 px-3 py-2 text-white placeholder:text-white/60 focus-visible:outline-2 focus-visible:outline-white" placeholder="Titolo mostrato agli ascoltatori" value={title} onChange={(e) => setTitle(e.target.value)} />
            <button className="rounded-ctl border border-white/25 px-4 text-sm font-semibold hover:bg-white/10">Aggiorna</button>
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
          {live ? 'Chiudi la diretta' : m?.state === 'connecting' ? 'Un momento…' : 'Vai in diretta'}
        </button>
      </section>
      <div className="grid gap-5 xl:grid-cols-[1fr_1fr_18rem]">
        <Deck k="a" name="Piatto A" mixer={mixer} m={m} library={library} now={now} />
        <Deck k="b" name="Piatto B" mixer={mixer} m={m} library={library} now={now} />
        <Panel title="Microfono">
          <div className="grid gap-4">
            <button type="button" aria-pressed={!!m?.micOn} onClick={() => void mic(!m?.micOn)} className={cx('flex min-h-16 items-center justify-center gap-3 rounded-panel text-base font-bold transition', m?.micOn ? 'bg-[#c9281e] text-white' : 'bg-sunken hover:bg-line')}>
              {m?.micOn ? <Mic className="size-5" /> : <MicOff className="size-5" />}
              {m?.micOn ? 'Microfono aperto' : 'Apri il microfono'}
            </button>
            <Meter get={ready ? () => mx.current?.level('mic') ?? 0 : undefined} label="Livello del microfono" />
            <Fader value={m?.vol.mic ?? 1} max={2} label="Volume del microfono" onChange={(v) => mixer().setVol('mic', v)} />
            {devs.length > 1 && (
              <Field label="Ingresso">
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
                      {d.label || 'Microfono'}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <Checkbox checked={m?.duck ?? true} onChange={(v) => mixer().setDuck(v)} label="Abbassa la musica quando parlo" />
            <p className="text-[13px] leading-snug text-muted">Usa le cuffie: dalle casse la musica rientrerebbe nel microfono.</p>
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

/** Barra di livello disegnata a ogni fotogramma, senza ridisegnare la pagina. */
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

function Deck({ k, name, mixer, m, library, now }: { k: 'a' | 'b'; name: string; mixer: () => Mixer; m: Mixer | null; library?: (add: (t: DeckTrack) => void, close: () => void) => ReactNode; now: number }) {
  const [list, setList] = useState<DeckTrack[]>([])
  const [cur, setCur] = useState<DeckTrack | null>(null)
  const [auto, setAuto] = useState(true)
  const [pick, setPick] = useState(false)
  const st = useRef({ list, cur, auto })
  st.current = { list, cur, auto }
  const el = m?.decks[k]
  const playing = !!el && !el.paused && !!cur
  const load = (t: DeckTrack | null, play: boolean) => {
    const x = mixer()
    x.load(k, t)
    setCur(t)
    if (t && play) {
      void x.decks[k].play()
      x.title(t.artist, t.title)
    }
  }
  const next = (play: boolean) => {
    const [t, ...rest] = st.current.list
    setList(rest)
    load(t ?? null, play)
  }
  useEffect(() => {
    if (!m) return
    const old = m.onended
    m.onended = (d) => (d === k ? next(st.current.auto) : old(d))
  }, [m]) // eslint-disable-line
  const add = (t: DeckTrack) => {
    if (!st.current.cur) load(t, false)
    else setList((l) => [...l, t])
  }
  const len = el && isFinite(el.duration) ? el.duration : (cur?.length ?? 0)
  const at = useMemo(() => el?.currentTime ?? 0, [now, el, cur]) // eslint-disable-line
  return (
    <Panel title={name} actions={<span className="num text-sm text-muted">{cur ? `-${clock(Math.max(0, len - at))}` : ''}</span>}>
      <div className="grid gap-4">
        <div className="min-h-12">
          <p className="truncate font-bold">{cur?.title ?? 'Nessun brano'}</p>
          <p className="truncate text-sm text-muted">{cur ? cur.artist || 'Artista sconosciuto' : 'Aggiungi brani dalla tua musica o dal computer'}</p>
        </div>
        <input type="range" aria-label={`Posizione nel ${name}`} disabled={!cur} min={0} max={len || 1} step={0.1} value={at} onChange={(e) => el && (el.currentTime = Number(e.target.value))} className="w-full accent-(--c-brand)" />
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
            {playing ? 'Pausa' : 'Suona'}
          </Button>
          <IconButton label="Passa al prossimo" disabled={!cur} onClick={() => next(playing)}>
            <SkipForward className="size-4" />
          </IconButton>
          <div className="flex-1">
            <Fader value={m?.vol[k] ?? 1} label={`Volume del ${name}`} onChange={(v) => mixer().setVol(k, v)} />
          </div>
        </div>
        <Checkbox checked={auto} onChange={setAuto} label="Prosegui da solo con il brano successivo" />
        {list.length > 0 && (
          <ol className="max-h-52 overflow-y-auto border-t border-line">
            {list.map((t, i) => (
              <li key={t.id + i} className="flex items-center gap-2 border-b border-line/60 py-1.5 text-sm">
                <span className="num w-5 text-muted">{i + 1}</span>
                <span className="min-w-0 flex-1 truncate">{songLabel(t)}</span>
                <IconButton label={`Togli ${t.title}`} className="size-8" onClick={() => setList(list.filter((_, j) => j !== i))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ol>
        )}
        <div className="flex flex-wrap gap-2">
          {library && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
              Dalla mia musica
            </Button>
          )}
          <FilePick
            className="inline-flex min-h-8 items-center gap-2 rounded-ctl border border-line px-2.5 text-[13px] font-semibold hover:bg-sunken"
            accept="audio/*"
            multiple
            onFiles={(fs) =>
              fs.forEach((f) => {
                const n = f.name.replace(/\.[^.]+$/, '')
                const [a, ...t] = n.split(' - ')
                add({ id: f.name + f.size, src: URL.createObjectURL(f), title: t.length ? t.join(' - ') : n, artist: t.length ? a : '' })
              })
            }
          >
            <FolderOpen className="size-4" />
            Dal computer
          </FilePick>
        </div>
      </div>
      {pick && library?.(add, () => setPick(false))}
    </Panel>
  )
}
