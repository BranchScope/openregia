import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ear, Pause, Play, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, clock, dateTime, dec } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { CustomField, Media, RunUp } from '@/lib/types'
import { BoardNotes } from './board'
import { MissingDetails } from './details'
import { TrackLink } from './track-link'
import { XraySection } from './xray'
import { Art, Button, Field, FilePick, Fold, FormDialog, Input, Names, NumberInput, Segmented, Switch, Textarea, cx, toast, useAction, useForm } from '.'

type Tab = 'details' | 'audio' | 'cover'
export const mediaArt = (short: string, m: { unique_id: string; art_updated_at: number }) => `/api/public/${short}/art/${m.unique_id}?v=${m.art_updated_at}`

export function MediaEditor({ id, tab, onClose }: { id: number; tab?: Tab; onClose: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'one', id], queryFn: () => api.get<Media>(`${s.base}/media/${id}`), staleTime: 0, refetchOnWindowFocus: false })
  if (!q.data) return null
  return <Editor key={id} m={q.data} first={tab} onClose={onClose} />
}

function Editor({ m, first, onClose }: { m: Media; first?: Tab; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [tab, setTab] = useState<Tab>(first ?? 'details')
  const f = useForm({ ...m, artists: m.artists ?? (m.artist ? [m.artist] : []), custom_fields: m.custom_fields ?? {} })
  const fields = useQuery({ queryKey: ['custom-fields'], queryFn: () => api.get<CustomField[]>('/custom-fields'), staleTime: 300_000 }).data ?? []
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'media'] })
  const can = s.can('media')
  return (
    <FormDialog
      open
      size="lg"
      onClose={onClose}
      title={m.title || m.path.split('/').pop()}
      action={can ? t('save') : t('close')}
      onSubmit={async () => {
        if (can) {
          const { title, artist, artists, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, vocals, custom_fields } = f.v
          const r = await api.put(`${s.base}/media/${m.id}`, { title, artist, artists, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, vocals, custom_fields })
          toast(r.warning || t('details_saved'), r.warning ? 'error' : 'ok')
          void again()
          void qc.invalidateQueries({ queryKey: [s.id, 'playlist'] })
        }
        onClose()
      }}
    >
      <Segmented
        label={t('section_of_the_details')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'details', label: t('details') },
          { value: 'audio', label: t('start_end_and_volume') },
          { value: 'cover', label: t('cover') },
        ]}
      />
      {tab === 'details' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('title')} className="sm:col-span-2">
            <Input {...f.text('title')} />
          </Field>
          <div className="grid content-start gap-2 sm:col-span-2">
            <Field label={t('artists')} help={t('write_a_name_and_press_enter')}>
              <Names value={f.v.artists} add={t('add_an_artist')} onChange={(artists) => f.setV((o) => ({ ...o, artists, artist: artists.join(', ') }))} />
            </Field>
            {f.v.artists.length > 1 && (
              <Field label={t('how_people_read_them')} help={t('for_example_name_feat_name', { one: f.v.artists[0], other: f.v.artists.slice(1).join(', ') })}>
                <Input {...f.text('artist')} />
              </Field>
            )}
          </div>
          <Field label={t('album')}>
            <Input {...f.text('album')} />
          </Field>
          <Field label={t('genre')}>
            <Input {...f.text('genre')} />
          </Field>
          <Field label={t('year')}>
            <Input {...f.text('year')} />
          </Field>
          <div className="sm:col-span-2">
            <Fold title={t('lyrics_and_rights')} note={t('label_composer_isrc')} open={!!(f.v.lyrics || f.v.isrc || f.v.composer || f.v.label || Object.values(f.v.custom_fields).some(Boolean))}>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t('label')}>
                  <Input {...f.text('label')} />
                </Field>
                <Field label={t('composer')} help={t('required_in_royalty_reports')}>
                  <Input {...f.text('composer')} />
                </Field>
                <Field label="ISRC" help={t('the_recordings_code_for_rights_organizations')}>
                  <Input {...f.text('isrc')} />
                </Field>
                {fields.map((c) => (
                  <Field key={c.id} label={c.name}>
                    <Input value={f.v.custom_fields[c.short_name] ?? ''} onChange={(e) => f.set('custom_fields', { ...f.v.custom_fields, [c.short_name]: e.target.value })} />
                  </Field>
                ))}
                <Field label={t('lyrics')} help={t('with_times_they_scroll_in_the_live_video')} className="sm:col-span-2">
                  <Textarea rows={4} {...f.text('lyrics')} />
                </Field>
              </div>
            </Fold>
          </div>
          <dl className="grid gap-x-6 gap-y-1 border-t border-line pt-4 text-note text-muted sm:col-span-2 sm:grid-cols-2 [&_dd]:text-ink [&>div]:flex [&>div]:gap-2">
            <div className="min-w-0 sm:col-span-2">
              <dt>{t('file')}</dt>
              <dd className="truncate">{m.path}</dd>
            </div>
            <div>
              <dt>{t('length')}</dt>
              <dd className="num">
                {clock(m.length)}, {bytes(m.size)}
              </dd>
            </div>
            <div>
              <dt>{t('uploaded')}</dt>
              <dd>{dateTime(m.uploaded_at)}</dd>
            </div>
            <div>
              <dt>{t('played_on_air')}</dt>
              <dd>{m.plays ? t('count_last_on_date', { count: plural(m.plays, 'n_times'), date: dateTime(m.last_played!) }) : t('never')}</dd>
            </div>
            <div>
              <dt className="sr-only">{t('track')}</dt>
              <dd>
                <TrackLink of={m.id} className="font-semibold underline">
                  {t('everything_about_this_track')}
                </TrackLink>
              </dd>
            </div>
            <div>
              <dt>{t('playlists')}</dt>
              <dd>{m.playlists?.map((p) => p.name).join(', ') || t('none_lowercase')}</dd>
            </div>
          </dl>
          <div className="sm:col-span-2">
            <BoardNotes about={{ media_id: m.id }} />
          </div>
          <MissingDetails m={m} fill={(x) => f.setV((o) => ({ ...o, ...Object.fromEntries(Object.entries(x).filter(([k]) => !o[k as keyof typeof o])), ...(x.artist && !o.artist ? { artists: [x.artist], title: x.title ?? o.title } : {}) }))} />
          <div className="sm:col-span-2">
            <XraySection m={m} onReplaced={onClose} onMend={(x) => f.setV((o) => ({ ...o, cue_in: x.cue_in, cue_out: x.cue_out, start_next: x.start_next, fade_out: x.fade_out }))} />
          </div>
        </div>
      )}
      {tab === 'audio' && <Cues m={m} f={f} />}
      {tab === 'cover' && <Cover m={m} again={again} />}
    </FormDialog>
  )
}

function Cover({ m, again }: { m: Media; again: () => void }) {
  const s = useStation()
  const [at, setAt] = useState(m.art_updated_at)
  const [busy, setBusy] = useState(false)
  const put = async (file: File) => {
    setBusy(true)
    try {
      const r = await api.upload(`${s.base}/media/${m.id}/art`, file)
      setAt(r.art_updated_at)
      if (r.warning) toast(r.warning, 'error')
      again()
    } catch (e: any) {
      toast(e.message, 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="flex flex-wrap items-start gap-6">
      <Art src={mediaArt(s.overview!.station.short_name, { unique_id: m.unique_id, art_updated_at: at })} className="size-56 rounded-ctl" />
      <div className="grid flex-1 basis-56 content-start justify-items-start gap-3 text-sm">
        <p className="text-muted">{at ? t('shown_on_the_public_page_and_in_listeners') : t('this_track_has_no_cover')} {t('jpg_png_or_webp_it_gets')}</p>
        {s.can('media') && (
          <>
            <FilePick accept="image/*" onFiles={(x) => void put(x[0])}>
              <Upload className="size-4" />
              {busy ? t('uploading') : at ? t('change_the_cover') : t('upload_a_cover')}
            </FilePick>
            {at > 0 && (
              <Button
                variant="danger"
                icon={<Trash2 className="size-4" />}
                onClick={async () => {
                  const r: any = await api.del(`${s.base}/media/${m.id}/art`)
                  setAt(0)
                  if (r.warning) toast(r.warning, 'error')
                  again()
                }}
              >
                {t('remove')}
              </Button>
            )}
          </>
        )}
      </div>
    </div>
  )
}

type Mark = 'cue_in' | 'cue_out' | 'start_next' | 'vocals'
/** Waveform with draggable start, end and transition points. */
function Cues({ m, f }: { m: Media; f: { v: any; set: (k: any, x: any) => void } }) {
  const s = useStation()
  const wave = useQuery({ queryKey: [s.id, 'wave', m.id], queryFn: () => api.get<number[]>(`${s.base}/media/${m.id}/waveform`), staleTime: Infinity })
  const audio = useRef<HTMLAudioElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [pos, setPos] = useState(0)
  const [play, setPlay] = useState(false)
  const L = m.length || 1
  const v = f.v as Media
  const inp = v.cue_in ?? m.auto_cue_in ?? 0
  const out = v.cue_out ?? m.auto_cue_out ?? L
  const next = v.start_next
  const known = useQuery({ queryKey: [s.id, 'media', 'singing', 'one', m.id], queryFn: () => api.get<RunUp>(`${s.base}/media/${m.id}/singing`), staleTime: 0 }).data
  const sings = v.vocals ?? known?.at ?? -1
  const can = s.can('media')

  useEffect(() => {
    if (!play) return
    let id = 0
    const tick = () => {
      setPos(audio.current?.currentTime ?? 0)
      id = requestAnimationFrame(tick)
    }
    id = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(id)
  }, [play])

  useEffect(() => {
    const c = canvas.current
    if (!c || !wave.data) return
    const draw = () => {
      const w = c.clientWidth
      const h = c.clientHeight
      const r = devicePixelRatio || 1
      c.width = w * r
      c.height = h * r
      const g = c.getContext('2d')!
      g.scale(r, r)
      const css = getComputedStyle(document.documentElement)
      const on = css.getPropertyValue('--c-brand')
      const off = css.getPropertyValue('--c-line')
      const d = wave.data!
      const peak = Math.max(1, ...d)
      for (let x = 0; x < w; x += 3) {
        const a = Math.floor((x / w) * d.length)
        const b = Math.max(a + 1, Math.floor(((x + 3) / w) * d.length))
        const p = Math.max(...d.slice(a, b)) / peak
        const time = (x / w) * L
        g.fillStyle = time >= inp && time <= out ? on : off
        const bar = Math.max(1, p * (h - 8))
        g.fillRect(x, (h - bar) / 2, 2, bar)
      }
    }
    draw()
    const ro = new ResizeObserver(draw)
    ro.observe(c)
    return () => ro.disconnect()
  }, [wave.data, inp, out, L])

  const at = (x: number) => {
    const r = box.current!.getBoundingClientRect()
    return Math.max(0, Math.min(L, ((x - r.left) / r.width) * L))
  }
  const seek = (time: number) => {
    if (audio.current) audio.current.currentTime = time
    setPos(time)
  }
  const round = (n: number) => Math.round(n * 100) / 100
  const handle = (k: Mark, time: number, label: string, color: string) => (
    <div
      key={k}
      role="slider"
      tabIndex={can ? 0 : -1}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={Math.round(L)}
      aria-valuenow={Math.round(time)}
      aria-valuetext={clock(time)}
      title={`${label}: ${clock(time)}`}
      className="group absolute top-0 bottom-0 z-10 -ml-2 w-4 cursor-ew-resize touch-none"
      style={{ left: `${(time / L) * 100}%` }}
      onPointerDown={(e) => {
        if (!can) return
        e.stopPropagation()
        const el = e.currentTarget
        el.setPointerCapture(e.pointerId)
        const move = (ev: PointerEvent) => f.set(k, round(at(ev.clientX)))
        const up = () => {
          el.removeEventListener('pointermove', move)
          el.removeEventListener('pointerup', up)
        }
        el.addEventListener('pointermove', move)
        el.addEventListener('pointerup', up)
      }}
      onKeyDown={(e) => {
        const d = e.key === 'ArrowLeft' ? -0.1 : e.key === 'ArrowRight' ? 0.1 : 0
        if (!d) return
        e.preventDefault()
        f.set(k, round(Math.max(0, Math.min(L, time + d * (e.shiftKey ? 10 : 1)))))
      }}
    >
      <span className="absolute inset-y-0 left-1/2 w-0.5 -translate-x-1/2" style={{ background: color }} />
      <span className={cx('absolute left-1/2 size-3 -translate-x-1/2 rounded-full border-2 border-surface', k === 'start_next' || k === 'vocals' ? 'bottom-0' : 'top-0')} style={{ background: color }} />
    </div>
  )
  return (
    <div className="grid gap-5">
      <div>
        <div ref={box} className="relative h-32 cursor-pointer rounded-ctl bg-sunken" onPointerDown={(e) => seek(at(e.clientX))}>
          {wave.isLoading && <div className="absolute inset-0 grid place-items-center text-sm text-muted">{t('drawing_the_waveform')}</div>}
          {wave.error && <div className="absolute inset-0 grid place-items-center text-sm text-muted">{wave.error.message}</div>}
          <canvas ref={canvas} className="absolute inset-0 size-full" />
          <span className="pointer-events-none absolute inset-y-0 w-px bg-ink" style={{ left: `${(pos / L) * 100}%` }} />
          {handle('cue_in', inp, t('start'), 'var(--c-ok)')}
          {handle('cue_out', out, t('end'), 'var(--c-lamp)')}
          {next != null && handle('start_next', next, t('the_next_track_starts_here'), 'var(--c-amber)')}
          {sings >= 0 && handle('vocals', sings, t('the_singing_starts_here'), 'var(--c-ink)')}
        </div>
        <audio ref={audio} src={`/api${s.base}/media/${m.id}/audio`} preload="metadata" onPlay={() => setPlay(true)} onPause={() => setPlay(false)} />
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button small icon={play ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (play ? audio.current?.pause() : void audio.current?.play())}>
            {play ? t('pause') : t('listen')}
          </Button>
          <span className="num w-24 text-sm text-muted">
            {clock(pos)} / {clock(L)}
          </span>
          {can && (
            <>
              <Button small variant="plain" onClick={() => f.set('cue_in', round(pos))}>
                {t('start_here')}
              </Button>
              <Button small variant="plain" onClick={() => f.set('cue_out', round(pos))}>
                {t('end_here')}
              </Button>
              <Button small variant="plain" onClick={() => f.set('start_next', round(pos))}>
                {t('the_next_track_starts_here')}
              </Button>
              <Button small variant="plain" onClick={() => (['cue_in', 'cue_out', 'start_next', 'fade_in', 'fade_out', 'amplify'] as const).forEach((k) => f.set(k, null))}>
                {t('back_to_automatic')}
              </Button>
            </>
          )}
        </div>
      </div>
      <p className="text-sm text-muted">
        {m.analyzed ? t('silence_at_the_beginning_and_end') : t('the_track_is_waiting')}
        {t('leave_the_fields_empty_to_use')}
      </p>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('start')}>
          <NumberInput unit="s" placeholder={m.auto_cue_in != null ? dec(m.auto_cue_in) : 'auto'} {...cue(f, 'cue_in')} />
        </Field>
        <Field label={t('end')}>
          <NumberInput unit="s" placeholder={m.auto_cue_out != null ? dec(m.auto_cue_out) : 'auto'} {...cue(f, 'cue_out')} />
        </Field>
        <Field label={t('the_next_track_starts_at')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'start_next')} />
        </Field>
        <Field label={t('fade_in')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_in')} />
        </Field>
        <Field label={t('fade_out')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_out')} />
        </Field>
        <Field label={t('volume')} help={m.loudness != null ? t('measured_loudness_lufs', { loudness: dec(m.loudness) }) : undefined}>
          <NumberInput unit="dB" placeholder={m.loudness_enabled && m.loudness != null ? `auto ${dec(m.loudness_target! - m.loudness)}` : 'auto'} {...cue(f, 'amplify')} />
        </Field>
      </div>
      <Sings
        m={m}
        f={f}
        known={known}
        pos={pos}
        hear={() => {
          seek(Math.max(0, sings - 4))
          void audio.current?.play()
        }}
      />
    </div>
  )
}
/** Where the singing starts: who says so, and what to do when it is wrong. */
function Sings({ m, f, known, pos, hear }: { m: Media; f: { v: any; set: (k: any, x: any) => void }; known?: RunUp; pos: number; hear: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const [found, setFound] = useState<number | null>(null)
  const own = f.v.vocals as number | null
  const from = own == null ? known?.from : ''
  const time = clock(known?.at ?? 0)
  const find = () =>
    run('find', async () => {
      const r = await api.post<{ at: number }>(`${s.base}/media/${m.id}/singing`)
      setFound(r.at)
      f.set('vocals', r.at)
    })
  return (
    <section className="grid gap-3 border-t border-line pt-4">
      <div>
        <h3 className="text-sm font-semibold">{t('where_the_singing_starts')}</h3>
        <p className="text-note text-muted">{t('talk_until_here')}</p>
      </div>
      <div className="grid items-start gap-4 sm:grid-cols-3">
        {own !== -1 && (
          <Field label={t('the_singing_starts_at')}>
            <NumberInput unit="s" min={0} disabled={!s.can('media')} placeholder={known?.at != null ? dec(known.at) : ''} {...cue(f, 'vocals')} />
          </Field>
        )}
        <div className="sm:col-span-2 sm:pt-7">
          <Switch checked={own === -1} disabled={!s.can('media')} onChange={(x) => f.set('vocals', x ? -1 : null)} label={t('nobody_sings_in_this_track')} />
        </div>
      </div>
      <p role="status" className="text-sm text-muted">
        {own != null
          ? found === own && (own < 0 ? t('no_singing_was_found') : t('found_in_the_sound_at', { time: clock(own) }))
          : !from
            ? known && t('nobody_knows_it_yet')
            : from === 'lyrics'
              ? t('the_lyrics_say_time', { time })
              : from === 'sound'
                ? known?.at == null
                  ? t('no_singing_was_found')
                  : t('the_sound_says_time', { time })
                : ''}
      </p>
      <div className="flex flex-wrap gap-2">
        {(own ?? known?.at ?? -1) >= 0 && (
          <Button small icon={<Play className="size-4" />} onClick={hear}>
            {t('hear_the_passage')}
          </Button>
        )}
        {s.can('media') && (
          <>
            <Button small variant="plain" onClick={() => f.set('vocals', Math.round(pos * 100) / 100)}>
              {t('the_singing_starts_here')}
            </Button>
            <Button small variant="plain" icon={<Ear className="size-4" />} busy={busy === 'find'} onClick={() => void find()}>
              {t('find_it_in_the_sound')}
            </Button>
          </>
        )}
      </div>
    </section>
  )
}
const cue = (f: any, k: string) => ({ value: f.v[k] as number | null, onValue: (x: number | null) => f.set(k, x) })
