import { Headphones, ListPlus, Play, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { clock, dec, hourSec } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { Pad } from '@/lib/mixer'
import { safetyKeys } from '@/lib/safety'
import { useStation } from '@/lib/station'
import { KEPT, Tape, cut, picture, wav } from '@/lib/tape'
import { uploadFile } from '@/lib/upload'
import { Act } from './desk-tools'
import type { Tool } from './desk-tools'
import { known } from './guests'
import { COLORS } from './pads'
import { Button, Field, FormDialog, Input, Panel, Segmented, Select, toast } from '.'

const KEY = 'openregia-again'
const BARS = 150
const SHORT = 15 // seconds: a jingle longer than this is not an introduction
type Long = '5' | '10' | '20' | '30'
interface Clip {
  sound: AudioBuffer
  at: number
  bars: number[]
  from: number
  to: number
}

/** The last thirty seconds of the show, ready to go on air once more. They are here and nowhere else. */
export function Again({ mixer, m }: Tool) {
  const [long, jingle] = (localStorage.getItem(KEY) ?? '10 0').split(' ')
  const [, draw] = useState(0)
  const [clip, setClip] = useState<Clip | null>(null)
  const [save, setSave] = useState(false)
  const s = useStation() as ReturnType<typeof useStation> | null
  const tape = useRef<Tape | null>(null)
  const mine = useRef<AudioBufferSourceNode | null>(null)
  useEffect(() => {
    if (!m) return
    const x = (tape.current = new Tape(m.ctx, m.program))
    const id = setInterval(() => draw((n) => n + 1), 500)
    return () => (clearInterval(id), x.close(), mine.current?.stop())
  }, [m])
  useEffect(() => {
    tape.current?.forget()
    mine.current?.stop()
    setClip(null)
  }, [m?.thrown])
  const pads = known.pads.filter((p) => p.length <= SHORT)
  const before = pads.find((p) => p.id === +jingle)
  const choose = (v: string, j: number | string) => (localStorage.setItem(KEY, `${v} ${j}`), draw((n) => n + 1))
  const catchIt = (seconds: number): Clip | null => {
    const sound = tape.current?.take()
    if (!sound) return null
    const to = sound.duration
    const x = { sound, at: Date.now(), bars: picture(sound, BARS), from: Math.max(0, to - seconds), to }
    setClip(x)
    return x
  }
  const air = async (x: Clip | null) => {
    const desk = mixer()
    if (!x) return toast(t('nothing_to_repeat_yet'), 'error')
    try {
      await desk.again(cut(desk.ctx, x.sound, x.from, x.to, before && (await desk.sound(before))))
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  const plays = !!m?.againPlays
  const go = () => (plays ? m!.againStop() : void air(catchIt(+long)))
  const hear = () => {
    const x = mine.current
    mine.current = null
    draw((n) => n + 1)
    if (x) return x.stop()
    const src = m!.ctx.createBufferSource()
    src.buffer = cut(m!.ctx, clip!.sound, clip!.from, clip!.to)
    src.connect(m!.phones.program)
    src.onended = () => mine.current === src && ((mine.current = null), draw((n) => n + 1))
    src.start()
    mine.current = src
  }
  const there = Math.floor(tape.current?.seconds ?? 0)
  return (
    <Panel title={t('play_that_again')}>
      <p className="mb-4 max-w-[75ch] text-sm leading-relaxed text-muted">{t('play_that_again_help')}</p>
      <div className="flex flex-wrap items-end gap-4">
        <Act id="again" keys={safetyKeys.on ? undefined : 'Backspace'} on={plays} disabled={!m || !there} onPress={go} className="min-h-14! px-5! text-base!">
          {plays ? <Square className="size-5" /> : <Play className="size-5" />}
          {plays ? t('stop_it') : t('the_last_n_seconds_again', { n: long })}
          {!safetyKeys.on && <kbd aria-hidden className="text-note font-normal max-sm:hidden">⌫</kbd>}
        </Act>
        <Segmented<Long> label={t('how_many_seconds')} value={long as Long} onChange={(v) => choose(v, jingle)} options={(['5', '10', '20', '30'] as const).map((value) => ({ value, label: t('n_s', { n: value }) }))} />
        {pads.length > 0 && (
          <Field label={t('a_jingle_before_it')} className="min-w-44">
            <Select value={before?.id ?? 0} onChange={(e) => choose(long, e.target.value)}>
              <option value={0}>{t('no_jingle')}</option>
              {pads.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.label || p.title}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </div>
      <p role="status" className="mt-3 text-note text-muted">
        {!m || !there ? t('it_begins_to_listen_when_the_desk_plays') : clip ? t('these_are_the_seconds_before_time', { time: hourSec(clip.at) }) : there < KEPT ? t('n_seconds_are_ready', { n: there }) : t('the_last_thirty_seconds_are_ready')}
      </p>
      {!clip ? (
        <Button small className="mt-3" disabled={!there} onClick={() => catchIt(+long)}>
          {t('choose_on_the_wave')}
        </Button>
      ) : (
        <div className="mt-3 grid gap-3">
          <div
            aria-hidden
            className="relative h-20 cursor-pointer touch-none overflow-hidden rounded-ctl bg-sunken"
            onPointerDown={(e) => {
              const r = e.currentTarget.getBoundingClientRect()
              const from = ((e.clientX - r.left) / r.width) * clip.sound.duration
              setClip({ ...clip, from, to: from > clip.to - 0.5 ? clip.sound.duration : clip.to })
            }}
          >
            <svg viewBox={`0 0 ${BARS} 100`} preserveAspectRatio="none" className="absolute inset-0 size-full">
              <path d={clip.bars.map((v, i) => `M${i + 0.5} ${50 - v * 46}V${50 + v * 46 + 0.5}`).join('')} className="stroke-muted" strokeWidth={0.7} />
            </svg>
            <span className="absolute inset-y-0 border-x-2 border-brand bg-brand/25" style={{ left: `${(clip.from / clip.sound.duration) * 100}%`, width: `${((clip.to - clip.from) / clip.sound.duration) * 100}%` }} />
          </div>
          <div className="grid gap-x-6 gap-y-2 sm:grid-cols-2">
            {(['from', 'to'] as const).map((e) => (
              <label key={e} className="flex items-center gap-3 text-sm">
                <span className="w-24 shrink-0 font-semibold">{t(e === 'from' ? 'it_begins' : 'it_ends')}</span>
                <input type="range" min={0} max={clip.sound.duration} step={0.1} value={clip[e]} aria-valuetext={clock(clip[e])} onChange={(x) => setClip({ ...clip, [e]: e === 'from' ? Math.min(+x.target.value, clip.to - 0.2) : Math.max(+x.target.value, clip.from + 0.2) })} className="w-full accent-(--c-brand)" />
                <span className="num w-14 text-right text-muted">{t('n_s', { n: dec(clip[e]) })}</span>
              </label>
            ))}
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" icon={<Play className="size-4" />} onClick={() => void air(clip)}>
              {t('this_piece_on_air', { n: dec(clip.to - clip.from) })}
            </Button>
            <Button icon={mine.current ? <Square className="size-4" /> : <Headphones className="size-4" />} onClick={hear}>
              {mine.current ? t('stop_it') : t('only_in_my_headphones')}
            </Button>
            {s?.can('media') && s.can('studio') && (
              <Button icon={<ListPlus className="size-4" />} onClick={() => setSave(true)}>
                {t('save_it_among_the_jingles')}
              </Button>
            )}
            <Button variant="plain" onClick={() => setClip(null)}>
              {t('forget_this_piece')}
            </Button>
          </div>
        </div>
      )}
      {save && clip && <Save clip={clip} ctx={m!.ctx} onClose={() => setSave(false)} />}
    </Panel>
  )
}

function Save({ clip, ctx, onClose }: { clip: Clip; ctx: AudioContext; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const key = [s.id, 'pads']
  return (
    <FormDialog
      open
      size="sm"
      title={t('save_it_among_the_jingles')}
      onClose={onClose}
      onSubmit={async () => {
        const label = name.trim() || t('moment_of_time', { time: hourSec(clip.at) })
        const file = new File([wav(cut(ctx, clip.sound, clip.from, clip.to))], label.replace(/[\\/:*?"<>|]/g, '-') + '.wav')
        const r = await uploadFile(file, s.base + '/media/upload', { dir: t('jingles') }, () => undefined)
        const n = (qc.getQueryData<Pad[]>(key) ?? []).length
        await api.post(s.base + '/pads', { media_id: r.media.id, label: label.slice(0, 40), color: COLORS[n % COLORS.length] })
        await qc.invalidateQueries({ queryKey: key })
        toast(t('it_is_on_the_last_button'))
        onClose()
      }}
    >
      <Field label={t('name')} help={t('it_goes_in_your_music_and_on_a_button')}>
        <Input autoFocus value={name} maxLength={40} placeholder={t('the_goal_of_the_evening')} onChange={(e) => setName(e.target.value)} />
      </Field>
    </FormDialog>
  )
}
