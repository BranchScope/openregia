import { Headphones, RotateCcw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { dec } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { Lane } from '@/lib/mixer'
import { canChooseOutput } from '@/lib/headphones'
import { GAIN, LEAST, MOST, bands, flat } from '@/lib/strip'
import type { Band, Knobs } from '@/lib/strip'
import { Meter } from './console'
import { Act, useKeyed } from './desk-tools'
import type { Tool } from './desk-tools'
import { Field, IconButton, Panel, Select, cx } from '.'

const lanes: [Lane, () => string][] = [
  ['a', () => t('deck_a')],
  ['b', () => t('deck_b')],
  ['mic', () => t('microphone')],
  ['fx', () => t('jingles')],
  ['guests', () => t('guests_together')],
]
const names: Record<Band, [() => string, () => string]> = {
  high: [() => t('treble'), () => t('cut_the_treble')],
  mid: [() => t('mids'), () => t('cut_the_mids')],
  low: [() => t('bass'), () => t('cut_the_bass')],
}
const db = (v: number) => t('n_db', { n: (v > 0 ? '+' : '') + dec(v, 0) })

/** Gain, three bands that can be cut and a filter for every channel, and one deck in the headphones while the other is on air. */
export function FullMixer(desk: Tool) {
  return (
    <Panel title={t('full_mixer')}>
      <p className="mb-4 max-w-[75ch] text-sm leading-relaxed text-muted">{t('full_mixer_help')}</p>
      <ul className="grid grid-cols-[repeat(auto-fit,minmax(13rem,1fr))] gap-4">
        {lanes.map(([lane, name]) => (
          <Channel key={lane} {...desk} lane={lane} name={name()} />
        ))}
      </ul>
      <Ears {...desk} />
    </Panel>
  )
}

function Channel({ mixer, m, lane, name }: Tool & { lane: Lane; name: string }) {
  const k = m?.strips[lane].now ?? flat()
  const set = (v: Partial<Knobs>) => {
    const x = mixer()
    x.strips[lane].set(v)
    x.onchange()
  }
  const deck = lane === 'a' || lane === 'b' ? lane : null
  return (
    <li className="grid content-start gap-3 rounded-ctl border border-line p-4">
      <div className="flex min-h-8 items-center justify-between gap-2">
        <h3 className="text-sm font-bold">{name}</h3>
        <IconButton className="size-8" label={t('put_name_back', { name })} disabled={!m?.strips[lane].used} onClick={() => set(flat())}>
          <RotateCcw className="size-4" />
        </IconButton>
      </div>
      <Meter get={m ? () => m.strips[lane].level() : undefined} label={t('level_of_name', { name })} />
      <Knob id={lane + ':gain'} name={name} label={t('gain')} value={k.gain} min={-GAIN} max={GAIN} show={db} onChange={(gain) => set({ gain })} />
      {bands.map((b) => {
        const off = k.cut.includes(b)
        return (
          <div key={b} className="grid grid-cols-[1fr_auto] items-end gap-2">
            <Knob id={`${lane}:${b}`} name={name} label={names[b][0]()} value={k[b]} min={LEAST} max={MOST} show={off ? () => t('cut_off') : db} onChange={(v) => set({ [b]: v })} />
            <Act id={`${lane}:${b}:cut`} label={`${names[b][1]()}, ${name}`} on={off} className="min-h-8! px-2! text-note!" onPress={() => set({ cut: off ? k.cut.filter((x) => x !== b) : [...k.cut, b] })}>
              {t('cut_it_off')}
            </Act>
          </div>
        )
      })}
      <Knob
        id={lane + ':filter'}
        name={name}
        label={t('filter')}
        value={k.filter}
        min={-1}
        max={1}
        step={0.01}
        show={(v) => (!v ? t('filter_open') : t(v < 0 ? 'only_deep_sounds' : 'only_sharp_sounds', { n: Math.round(Math.abs(v) * 100) }))}
        onChange={(filter) => set({ filter: Math.abs(filter) < 0.04 ? 0 : filter })}
      />
      {deck && (
        <Act id={lane + ':hear'} on={!!m?.phones.on[deck]} onPress={() => mixer().hear(deck, !m?.phones.on[deck])}>
          <Headphones className="size-4" />
          {t('in_my_headphones')}
        </Act>
      )}
    </li>
  )
}

function Knob({ id, name, label, value, min, max, step = 0.5, show, onChange }: { id: string; name: string; label: string; value: number; min: number; max: number; step?: number; show: (v: number) => string; onChange: (v: number) => void }) {
  // In the middle of a knob of the controller nothing changes, whatever the two ends are.
  const k = useKeyed(id, (_, v) => v !== undefined && onChange(Math.abs(v - 0.5) < 0.012 ? 0 : v < 0.5 ? min * (1 - 2 * v) : max * (2 * v - 1)))
  return (
    <div className={cx('grid gap-1 text-note', k.learns && 'outline-2 outline-offset-2 outline-dashed', k.picked ? 'outline-lamp' : k.learns && 'outline-brand')}>
      <span className="flex justify-between gap-2">
        {k.learns ? (
          <button type="button" aria-pressed={k.picked} className="font-semibold underline underline-offset-4" onClick={k.pick}>
            {label}
          </button>
        ) : (
          <span className="font-semibold">{label}</span>
        )}
        <span className="num text-muted">{(k.learns && k.key) || show(value)}</span>
      </span>
      <input type="range" aria-label={`${label}, ${name}`} aria-valuetext={show(value)} min={min} max={max} step={step} value={value} onChange={(e) => onChange(+e.target.value)} onDoubleClick={() => onChange(0)} className="w-full accent-(--c-brand)" />
    </div>
  )
}

/** Where the track that is being prepared is heard. */
function Ears({ mixer, m }: Tool) {
  const [outs, setOuts] = useState<MediaDeviceInfo[]>([])
  const mic = !!m?.micOn
  useEffect(() => {
    if (!canChooseOutput()) return
    const look = () => void navigator.mediaDevices.enumerateDevices().then((l) => setOuts(l.filter((d) => d.kind === 'audiooutput' && d.label)))
    look()
    navigator.mediaDevices.addEventListener('devicechange', look)
    return () => navigator.mediaDevices.removeEventListener('devicechange', look)
  }, [mic])
  const now = m?.phones.output ?? ''
  const there = outs.some((d) => d.deviceId === now)
  return (
    <div className="mt-5 grid gap-4 border-t border-line pt-4 sm:grid-cols-2">
      <Field label={t('where_you_hear_the_track_you_prepare')} help={!canChooseOutput() ? t('this_browser_has_one_output') : outs.length ? t('the_other_output_is_a_little_late') : t('open_the_microphone_to_see_the_outputs')}>
        <Select value={there ? now : ''} onChange={(e) => void mixer().phones.setOutput(e.target.value).then(() => mixer().onchange())}>
          <option value="">{t('left_ear_track_right_ear_show')}</option>
          {outs.map((d) => (
            <option key={d.deviceId} value={d.deviceId}>
              {d.label}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('how_loud_you_hear_it')}>
        <input type="range" min={0} max={2} step={0.05} value={m?.phones.volume ?? 1} onChange={(e) => (mixer().phones.setVolume(+e.target.value), mixer().onchange())} className="w-full accent-(--c-brand)" />
      </Field>
      <p className="text-note leading-snug text-muted sm:col-span-2">{t('headphones_help')}</p>
    </div>
  )
}
