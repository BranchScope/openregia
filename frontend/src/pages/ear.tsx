import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ear as EarIcon, Play, Shuffle, Smartphone, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { locale, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { EarPlayer, silent } from '@/lib/ear'
import type { EarTrial } from '@/lib/ear'
import { useStation } from '@/lib/station'
import type { Ear, Mount, Station } from '@/lib/types'
import { Button, Choice, Dialog, Field, Fold, Loading, Notice, Panel, Segmented, Select, Switch, confirm, cx, toast, useAction } from '@/ui'
import { AsHeard } from '@/ui/as-heard'
import { PhoneLink } from '@/ui/qr'
import { SaveBar } from './settings'

const FLAT: Ear = { eq: [0, 0, 0, 0, 0, 0], squeeze: [0, 0, 0], speed: 5, louder: 0, even: false }
type Draft = Pick<EarTrial, 'sound' | 'ear'>
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** How people call what changes the sound of the station. */
export const processing = (p: string) => ({ none: t('no_processing'), soft: t('light_sound_processing'), radio: t('fm_radio'), voice: t('speech'), ear: t('set_by_ear') })[p] ?? 'Stereo Tool'

const STARTS: Record<string, [string, string]> = {
  clear: [t('clear_voice'), t('clear_voice_help')],
  warm: [t('warm_sound'), t('warm_sound_help')],
  fm: [t('like_fm'), t('like_fm_help')],
  soft: [t('soft_sound'), t('soft_sound_help')],
}
const BANDS = [t('deep_bass'), t('bass'), t('body_of_the_sound'), t('voice_band'), t('clearness'), t('air_band')]
const PARTS = [t('bass'), t('voices_and_instruments'), t('treble')]

const hz = (v: number) => (v < 1000 ? `${v} Hz` : `${(v / 1000).toLocaleString(locale)} kHz`)
const db = (v: number) => `${v > 0 ? '+' : ''}${v.toLocaleString(locale, { maximumFractionDigits: 1 })} dB`

/** One sound of the station, or of one of its addresses, moved while one listens. */
export function ByEar() {
  const s = useStation()
  const qc = useQueryClient()
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), staleTime: 0, refetchOnWindowFocus: false })
  const mounts = useQuery({ queryKey: [s.id, 'mounts'], queryFn: () => api.get<Mount[]>(s.base + '/mounts') })
  const ready = useQuery({ queryKey: [s.id, 'ear'], staleTime: Infinity, queryFn: () => api.get<{ starts: { id: string; ear: Ear }[]; bands: number[]; split: number[] }>(s.base + '/ear') })
  const whole = s.can('profile')
  const [params, setParams] = useSearchParams()
  const target = params.get('of') ?? ''
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [after, setAfter] = useState(true)
  const [even, setEven] = useState(true)
  const [view, setView] = useState(silent)
  const [address, setAddress] = useState('') // of the test channel
  const { busy, run } = useAction()
  const player = useRef<EarPlayer>(null)
  useEffect(() => () => player.current?.stop(), [])

  const b = st.data?.broadcast
  const own = (mounts.data ?? []).filter((m) => !m.relay_url)
  const all = [...(whole ? ['station'] : []), ...own.map((x) => String(x.id)), ...(whole && st.data?.enable_hls ? ['auto'] : [])]
  const at = all.includes(target) ? target : (all[0] ?? '')
  const m = own.find((x) => String(x.id) === at)
  const saved = (id: string): Draft => {
    const x = own.find((y) => String(y.id) === id)
    const [sound, ear] = id === 'station' ? [b?.processing === 'ear' ? 'ear' : '', b?.ear] : id === 'auto' ? [b?.hls_sound ?? '', b?.hls_ear] : [x?.sound ?? '', x?.ear]
    return { sound: sound as Draft['sound'], ear: !ear || (sound !== 'ear' && !ear.speed) ? FLAT : ear }
  }
  const d = drafts[at] ?? saved(at)
  const dirty = Object.keys(drafts).filter((id) => !same(drafts[id], saved(id)))

  const put = (x: Draft) => {
    setDrafts((o) => ({ ...o, [at]: x }))
    player.current?.change({ target: at, ...x })
  }
  const set = (x: Partial<Ear>) => put({ sound: 'ear', ear: { ...d.ear, ...x } })
  const listen = (id = at, x: Draft = d) => {
    player.current?.stop()
    player.current = new EarPlayer(`${location.origin}/api${s.base}/ear/try`, b?.sample_rate || 44100, { target: id, ...x }, after, even, setView)
  }
  const stop = () => {
    player.current?.stop()
    player.current = null
  }
  // What goes on air from now, with this sound, where the headphones of the computer do not get.
  const elsewhere = () => run('phone', async () => setAddress(location.origin + (await api.post<{ path: string }>(s.base + '/channel', { kind: 'time', at: new Date().toISOString(), sound: 'ear', ear: d.ear, hours: 1 })).path))
  if (!b || !mounts.data || !ready.data || !at) return st.data && mounts.data && !at ? <Notice>{t('add_an_address_first')}</Notice> : <Loading rows={8} />

  const save = async () => {
    for (const id of dirty) {
      const { sound, ear } = drafts[id]
      if (id === 'station') await api.put(s.base, { broadcast: { ear, processing: sound === 'ear' ? 'ear' : sound === 'plain' ? 'none' : b.processing } })
      else if (id === 'auto') await api.put(s.base, { broadcast: { hls_sound: sound, hls_ear: ear } })
      else await api.put(`${s.base}/mounts/${id}`, { sound, ear })
    }
    const now = await api.get<Station>(s.base)
    qc.setQueryData([s.id, 'station'], now)
    await qc.invalidateQueries({ queryKey: [s.id, 'mounts'] })
    setDrafts({})
    void qc.invalidateQueries({ queryKey: [s.id, 'overview'] })
    if (player.current && view.on !== 'off') listen() // what was new is now what there was before
    if (!now.needs_restart || !now.is_running) return toast(now.is_running ? t('saved_and_on_air') : t('saved'))
    if (!s.can('broadcast')) return toast(t('saved_it_is_heard_after_a_restart'))
    if (await confirm({ title: t('put_the_new_sound_on_air_question'), body: t('the_first_time_the_station_restarts'), action: t('restart_now') })) {
      await api.post(s.base + '/restart')
      toast(t('the_new_sound_is_on_air'))
    }
    void qc.invalidateQueries({ queryKey: [s.id, 'overview'] })
  }

  const name = (x: Mount) => x.display_name || x.name
  const how = (id: string) => {
    const x = (drafts[id] ?? saved(id)).sound
    return x === 'ear' ? t('its_own_sound') : x === 'plain' ? t('untouched_sound') : t('as_the_station')
  }
  const station = d.sound === 'plain' ? 'none' : b.processing
  const options: { value: Draft['sound']; label: string; help?: string }[] =
    at === 'station'
      ? [b.processing === 'ear' ? { value: 'plain', label: t('no_processing'), help: t('the_sound_stays') } : { value: '', label: t('as_it_is_now'), help: processing(station) }, { value: 'ear', label: t('set_by_ear'), help: t('the_one_you_set_below') }]
      : [
          { value: '', label: t('as_the_station'), help: processing(b.processing) },
          { value: 'plain', label: t('untouched_sound'), help: t('untouched_sound_help') },
          { value: 'ear', label: t('its_own_sound'), help: t('the_one_you_set_below') },
        ]
  const playing = view.on !== 'off'
  const more = Math.round(view.louder * 2) / 2
  const rests = at === 'auto' || (!!m && (b.encode_on_demand || b.sleep_minutes > 0) && ['mp3', 'aac', 'aacplus'].includes(m.format))
  return (
    <>
      <div className="grid gap-5">
        <p className="max-w-[72ch] text-muted">{t('by_ear_intro')}</p>
        <Field label={t('which_sound')} help={at !== 'station' ? t(rests ? 'it_costs_a_little_while_listened' : 'it_costs_a_little_always') : undefined} className="max-w-xl">
          <Select
            value={at}
            onChange={(e) => {
              setParams({ of: e.target.value }, { replace: true })
              if (playing) listen(e.target.value, drafts[e.target.value] ?? saved(e.target.value))
            }}
          >
            {whole && <option value="station">{t('the_whole_station')}</option>}
            {own.map((x) => (
              <option key={x.id} value={x.id}>
                {name(x)} – {how(String(x.id))}
              </option>
            ))}
            {whole && st.data!.enable_hls && (
              <option value="auto">
                {t('automatic_quality_hls')} – {how('auto')}
              </option>
            )}
          </Select>
        </Field>
        <Choice value={d.sound} onChange={(sound) => put({ ...d, sound })} columns={options.length as 2 | 3} options={options} />
      </div>

      {/* It stays in sight while the sliders move. */}
      <section aria-label={t('listen')} className="sticky top-2 z-10 grid gap-3 rounded-panel border border-line bg-surface p-4 shadow-lg sm:px-5">
        <div className="flex flex-wrap items-center gap-3">
          <Button variant={playing ? undefined : 'primary'} busy={view.on === 'starting'} icon={playing ? <Square className="size-4" /> : <Play className="size-4" />} onClick={() => (playing ? stop() : listen())}>
            {playing ? t('stop') : t('listen')}
          </Button>
          <Segmented
            label={t('which_one_you_hear')}
            value={after ? 'after' : 'before'}
            onChange={(x) => {
              setAfter(x === 'after')
              player.current?.hear(x === 'after')
            }}
            options={[
              { value: 'before', label: t('before') },
              { value: 'after', label: t('after') },
            ]}
          />
          {view.on === 'playing' && (
            <>
              <p className="min-w-0 flex-1 basis-40 truncate text-sm">
                <span className="font-semibold">{view.title}</span>
                {view.artist && <span className="text-muted"> {view.artist}</span>}
              </p>
              <Button small icon={<Shuffle className="size-4" />} onClick={() => player.current?.another()}>
                {t('another_track')}
              </Button>
            </>
          )}
        </div>
        {view.error ? (
          <Notice tone="amber">{view.error}</Notice>
        ) : playing ? (
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-note">
            <p aria-live="polite">{!more ? t('as_loud_as_before') : more > 0 ? t('louder_than_before', { db: more.toLocaleString(locale) }) : t('quieter_than_before', { db: (-more).toLocaleString(locale) })}</p>
            <Switch
              checked={even}
              onChange={(x) => {
                setEven(x)
                player.current?.same(x)
              }}
              label={t('compare_at_the_same_volume')}
            />
          </div>
        ) : (
          <p className="flex items-start gap-2 text-note leading-snug text-muted">
            <EarIcon className="mt-0.5 size-4 shrink-0" />
            {t('only_you_hear_it')}
          </p>
        )}
        {d.sound === 'ear' && s.can('playlists') && (
          <Button small className="justify-self-start" icon={<Smartphone className="size-4" />} busy={busy === 'phone'} onClick={elsewhere}>
            {t('hear_it_on_the_test_channel')}
          </Button>
        )}
        {view.cut && playing && d.sound === 'ear' && <Notice tone="amber">{t('the_highest_peaks_are_cut')}</Notice>}
      </section>

      <Panel title={t('where_to_start')}>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-5">
          {[...ready.data.starts, { id: 'flat', ear: FLAT }].map((x) => {
            const on = d.sound === 'ear' && same(d.ear, x.ear)
            const [title, help] = STARTS[x.id] ?? [t('from_zero'), t('from_zero_help')]
            return (
              <button key={x.id} type="button" aria-pressed={on} onClick={() => put({ sound: 'ear', ear: x.ear })} className={cx('grid content-start gap-0.5 rounded-ctl border p-3 text-left transition', on ? 'border-brand bg-brand-soft/50' : 'border-line hover:bg-sunken/60')}>
                <span className="text-sm font-semibold">{title}</span>
                <span className="text-note leading-snug text-muted">{help}</span>
              </button>
            )
          })}
        </div>
      </Panel>

      <div className="grid gap-3">
        <Fold title={t('equalizer')} note={t('equalizer_note')}>
          {BANDS.map((l, i) => (
            <Slide key={i} label={l} note={hz(ready.data.bands[i])} min={-12} max={12} step={0.5} value={d.ear.eq[i]} say={db} onChange={(v) => set({ eq: d.ear.eq.map((x, k) => (k === i ? v : x)) })} />
          ))}
        </Fold>
        <Fold title={t('compressor')} note={t('compressor_note')}>
          <p className="max-w-[72ch] text-note leading-snug text-muted">{t('compressor_help')}</p>
          {PARTS.map((l, i) => (
            <Slide key={i} label={l} note={[t('below_hz', { hz: hz(ready.data.split[0]) }), t('between_hz', { from: hz(ready.data.split[0]), to: hz(ready.data.split[1]) }), t('above_hz', { hz: hz(ready.data.split[1]) })][i]} min={0} max={10} step={0.5} value={d.ear.squeeze[i]} say={(v) => (v ? v.toLocaleString(locale) : t('off'))} onChange={(v) => set({ squeeze: d.ear.squeeze.map((x, k) => (k === i ? v : x)) })} />
          ))}
          <Slide label={t('how_soon_it_acts')} note={t('how_soon_it_acts_note')} min={0} max={10} step={0.5} value={d.ear.speed} say={(v) => v.toLocaleString(locale)} onChange={(speed) => set({ speed })} />
        </Fold>
        <Fold title={t('volume')} note={t('volume_by_ear_note')}>
          <Slide label={t('louder_sound')} note={t('louder_sound_note')} min={-6} max={8} step={0.5} value={d.ear.louder} say={db} onChange={(louder) => set({ louder })} />
          <Switch checked={d.ear.even} onChange={(x) => set({ even: x })} label={t('even_out_slowly')} help={t('even_out_slowly_help')} />
        </Fold>
      </div>
      <AsHeard quiet={playing} onPlay={stop} />
      <SaveBar dirty={dirty.length > 0} onSave={save} note={t('only_you_hear_it_until_you_save')} onReset={() => { setDrafts({}); player.current?.change({ target: at, ...saved(at) }) }} />
      <Dialog open={!!address} onClose={() => setAddress('')} title={t('hear_it_on_the_test_channel')} size="sm">
        {address && <PhoneLink url={address} label={t('this_sound_for_an_hour')} />}
      </Dialog>
    </>
  )
}

function Slide({ label, note, value, say, onChange, ...p }: { label: string; note: string; min: number; max: number; step: number; value: number; say: (v: number) => string; onChange: (v: number) => void }) {
  return (
    <label className="grid grid-cols-[1fr_auto] items-center gap-x-4 gap-y-1 sm:grid-cols-[14rem_1fr_4.5rem]">
      <span className="text-sm">
        <span className="font-semibold">{label}</span> <span className="text-note text-muted">{note}</span>
      </span>
      <input type="range" {...p} value={value} aria-valuetext={say(value)} onChange={(e) => onChange(Number(e.target.value))} className="h-6 w-full accent-(--c-brand) max-sm:order-3 max-sm:col-span-2" />
      <span className="num text-right text-sm font-semibold">{say(value)}</span>
    </label>
  )
}
