import { useQueryClient, useQuery } from '@tanstack/react-query'
import { ArrowLeft, ArrowRight, Cable, Pencil, Plus, Repeat, Sparkles, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { connectMidi, midiSupported, midiWanted, onMidi } from '@/lib/midi'
import type { Pad, Table } from '@/lib/mixer'
import { known } from './guests'
import { useStation } from '@/lib/station'
import { inkOn } from '@/public/color'
import { Button, Checkbox, Field, FormDialog, IconButton, Input, Panel, Select, confirm, cx, toast, useAction, useForm } from '.'
import { BoxDialog } from './box'
import { SongPicker } from './song-picker'

const KEYS = '1234567890qwertyuiopasdfghjklzxcvbnm'
export const COLORS = ['#e4572e', '#2f6f73', '#7a4fb5', '#c98a1b', '#2a7de1', '#c2347a', '#4b8b3b', '#5b6472']

export const busyTyping = () => {
  const el = document.activeElement as HTMLElement | null
  if (document.querySelector('dialog[open], [role=dialog]')) return true
  return !!el && (el.isContentEditable || el.matches('textarea, select, input:not([type=range]):not([type=checkbox]):not([type=radio])'))
}

type Desk = { mixer: () => Table; m: Table | null }

/** The jingles of whoever has an account: they can also be changed. */
export function StationPads(desk: Desk) {
  const s = useStation()
  const qc = useQueryClient()
  const [arrange, setArrange] = useState(false)
  const [pick, setPick] = useState(false)
  const [box, setBox] = useState(false)
  const [edit, setEdit] = useState<Pad | null>(null)
  const { run } = useAction()
  const key = [s.id, 'pads']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Pad[]>(s.base + '/studio/pads') })
  const pads = q.data ?? []
  const again = () => qc.invalidateQueries({ queryKey: key })
  const move = (i: number, by: number) => {
    const l = [...pads]
    ;[l[i], l[i + by]] = [l[i + by], l[i]]
    qc.setQueryData(key, l)
    void run('order', () => api.put(s.base + '/pads/order', l.map((p) => p.id)).then(again))
  }
  return (
    <>
      <PadGrid
        {...desk}
        pads={pads}
        arrange={arrange ? { open: setEdit, move } : undefined}
        actions={
          s.can('studio') && (
            <>
              {pads.length > 0 && (
                <Button small variant={arrange ? 'primary' : 'soft'} icon={<Pencil className="size-4" />} onClick={() => setArrange(!arrange)}>
                  {arrange ? t('done') : t('edit')}
                </Button>
              )}
              <Button small icon={<Sparkles className="size-4" />} onClick={() => setBox(true)}>
                {t('box_of_effects')}
              </Button>
              <Button small icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
                {t('add')}
              </Button>
            </>
          )
        }
      />
      {pick && (
        <SongPicker
          title={t('jingles_on_the_buttons')}
          onClose={() => setPick(false)}
          actions={[{ label: t('add'), run: (x) => api.post(s.base + '/pads', { media_id: x.id, color: COLORS[pads.length % COLORS.length] }).then(again) }]}
        />
      )}
      {edit && <PadForm pad={edit} onClose={() => setEdit(null)} saved={again} />}
      {box && <BoxDialog onClose={() => setBox(false)} />}
    </>
  )
}

/** The same for a DJ without an account: they arrive with their user name and password. */
export function DjPads({ short, creds, ...desk }: Desk & { short: string; creds: () => { user: string; password: string } }) {
  const [pads, setPads] = useState<Pad[] | null>(null)
  const { run, busy } = useAction()
  if (!pads)
    return (
      <Panel title={t('jingles_on_the_buttons')}>
        <Button busy={busy === 'pads'} onClick={() => void run('pads', async () => setPads(await api.post<Pad[]>(`/public/${short}/studio/pads`, creds())))}>
          {t('load_the_jingles_of_the_station')}
        </Button>
      </Panel>
    )
  return <PadGrid {...desk} pads={pads} />
}

function PadGrid({ mixer, m, pads, arrange, actions }: Desk & { pads: Pad[]; arrange?: { open: (p: Pad) => void; move: (i: number, by: number) => void }; actions?: React.ReactNode }) {
  const now = useRef({ pads, arrange: !!arrange })
  now.current = { pads, arrange: !!arrange }
  const [midi, setMidi] = useState(false)
  useEffect(() => (m?.prepare(pads), void (known.pads = pads)), [m, pads])
  useEffect(() => {
    const at = (e: KeyboardEvent) => {
      const digit = /^(?:Digit|Numpad)(\d)$/.exec(e.code)
      const i = KEYS.indexOf(digit ? digit[1] : e.key.toLowerCase())
      return e.key.length === 1 && i >= 0 ? now.current.pads[i] : undefined
    }
    const down = (e: KeyboardEvent) => {
      if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || now.current.arrange || busyTyping()) return
      if (e.key === 'Escape') return mixer().hush()
      const p = at(e)
      if (!p) return
      e.preventDefault()
      void mixer().press(p)
    }
    const up = (e: KeyboardEvent) => {
      const p = at(e)
      if (p) mixer().release(p)
    }
    addEventListener('keydown', down)
    addEventListener('keyup', up)
    const off = onMidi((key, on) => {
      const p = now.current.pads.find((x) => x.midi === key)
      if (!p || now.current.arrange || document.querySelector('dialog[open]')) return
      if (on) void mixer().press(p)
      else mixer().release(p)
    })
    if (midiWanted()) void connectMidi().then(() => setMidi(true), () => undefined)
    return () => {
      removeEventListener('keydown', down)
      removeEventListener('keyup', up)
      off()
    }
  }, [mixer])
  return (
    <Panel
      title={t('jingles_on_the_buttons')}
      actions={
        <div className="flex flex-wrap gap-2">
          {m?.isPlaying() && (
            <Button small icon={<Square className="size-4" />} onClick={() => m.hush()}>
              {t('stop_them_all')}
            </Button>
          )}
          {!midi && pads.length > 0 && midiSupported() && (
            <Button
              small
              icon={<Cable className="size-4" />}
              onClick={() =>
                void connectMidi().then(
                  (names) => {
                    setMidi(true)
                    toast(names.length ? t('connected_name', { name: names.join(', ') }) : t('no_midi_controller_found_plug_it_in'))
                  },
                  () => toast(t('the_browser_did_not_allow_midi'), 'error'),
                )
              }
            >
              MIDI
            </Button>
          )}
          {actions}
        </div>
      }
    >
      {pads.length === 0 ? (
        <p className="max-w-[68ch] text-sm leading-relaxed text-muted">{t('put_here_jingles_and_effects')}</p>
      ) : (
        <>
          <ul className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 xl:grid-cols-6">
            {pads.map((p, i) => (
              <li key={p.id} className="grid gap-1.5">
                <PadButton p={p} m={m} letter={KEYS[i]} onDown={() => (arrange ? arrange.open(p) : void mixer().press(p))} onUp={() => !arrange && m?.release(p)} />
                {arrange && (
                  <div className="flex justify-between">
                    <IconButton label={t('move_name_before', { name: p.label || p.title })} disabled={i === 0} onClick={() => arrange.move(i, -1)}>
                      <ArrowLeft className="size-4" />
                    </IconButton>
                    <IconButton label={t('move_name_after', { name: p.label || p.title })} disabled={i === pads.length - 1} onClick={() => arrange.move(i, 1)}>
                      <ArrowRight className="size-4" />
                    </IconButton>
                  </div>
                )}
              </li>
            ))}
          </ul>
          <p className="mt-3 text-note leading-snug text-muted">{arrange ? t('press_a_button_to_change_it') : m?.state === 'live' ? t('they_go_on_air_and_in_your_headphones') : t('now_only_you_hear_them')}</p>
        </>
      )}
    </Panel>
  )
}

function PadButton({ p, m, letter, onDown, onUp }: { p: Pad; m: Table | null; letter?: string; onDown: () => void; onUp: () => void }) {
  const on = !!m?.isPlaying(p.id)
  const left = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    if (!on) return
    let id = requestAnimationFrame(function f() {
      if (left.current) left.current.style.transform = `scaleX(${m!.padLeft(p.id)})`
      id = requestAnimationFrame(f)
    })
    return () => cancelAnimationFrame(id)
  }, [on, m, p.id])
  const ink = inkOn(p.color)
  return (
    <button
      type="button"
      aria-pressed={p.mode === 'loop' ? on : undefined}
      onPointerDown={(e) => {
        if (e.button) return
        onDown()
      }}
      onPointerUp={onUp}
      onPointerLeave={onUp}
      onPointerCancel={onUp}
      onClick={(e) => e.detail === 0 && onDown()} // Enter, or a screen reader
      onContextMenu={(e) => e.preventDefault()}
      style={{ background: p.color, color: ink }}
      className={cx('relative min-h-20 w-full touch-manipulation overflow-hidden rounded-panel p-3 text-left transition select-none active:scale-[.97]', on && 'ring-3 ring-ink ring-offset-2 ring-offset-surface')}
    >
      <span className="line-clamp-2 text-sm leading-tight font-bold break-words">{p.label || p.title}</span>
      <span className="mt-1 flex items-center gap-1.5 text-note">
        {letter && <kbd className="rounded-[4px] border border-current/40 px-1.5 font-semibold uppercase max-sm:hidden">{letter}</kbd>}
        <span className="num">{clock(p.length)}</span>
        {p.mode === 'loop' && <Repeat className="size-3.5" aria-label={t('it_repeats')} />}
      </span>
      {on && <span ref={left} aria-hidden className="absolute inset-x-0 bottom-0 h-1.5 origin-left" style={{ background: ink }} />}
    </button>
  )
}

function PadForm({ pad, onClose, saved }: { pad: Pad; onClose: () => void; saved: () => unknown }) {
  const s = useStation()
  const f = useForm(pad)
  const { v } = f
  const [learn, setLearn] = useState(false)
  useEffect(() => {
    if (!learn) return
    return onMidi((key, down) => {
      if (!down) return
      f.set('midi', key)
      setLearn(false)
    })
  }, [learn]) // eslint-disable-line
  return (
    <FormDialog
      open
      size="sm"
      title={v.label || v.title}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`${s.base}/pads/${pad.id}`, { label: v.label, color: v.color, mode: v.mode, volume: v.volume, duck: v.duck, midi: v.midi })
        await saved()
        onClose()
      }}
      extra={
        <Button
          variant="lamp"
          onClick={async () => {
            if (!(await confirm({ title: t('remove_this_button'), body: t('the_track_stays_in_your_music'), action: t('remove'), danger: true }))) return
            await api.del(`${s.base}/pads/${pad.id}`)
            await saved()
            onClose()
          }}
        >
          {t('remove')}
        </Button>
      }
    >
      <Field label={t('name')}>
        <Input value={v.label} maxLength={40} placeholder={v.title} onChange={(e) => f.set('label', e.target.value)} />
      </Field>
      <fieldset>
        <legend className="mb-2 text-sm font-semibold">{t('color')}</legend>
        <div className="flex flex-wrap gap-2">
          {COLORS.map((c) => (
            <button key={c} type="button" aria-label={c} aria-pressed={v.color === c} onClick={() => f.set('color', c)} style={{ background: c }} className={cx('size-10 rounded-ctl', v.color === c && 'ring-3 ring-ink ring-offset-2 ring-offset-surface')} />
          ))}
          <input type="color" aria-label={t('another_color')} className="h-10 w-14 rounded-ctl border border-line bg-surface p-1" value={v.color} onChange={(e) => f.set('color', e.target.value)} />
        </div>
      </fieldset>
      <Field label={t('when_you_press_it')}>
        <Select value={v.mode} onChange={(e) => f.set('mode', e.target.value as Pad['mode'])}>
          <option value="once">{t('it_plays_from_the_beginning')}</option>
          <option value="loop">{t('it_repeats_until_you_press_it_again')}</option>
          <option value="hold">{t('it_plays_only_while_you_hold_it')}</option>
        </Select>
      </Field>
      <Field label={t('volume')}>
        <input type="range" min={0} max={2} step={0.05} value={v.volume} onChange={(e) => f.set('volume', Number(e.target.value))} className="w-full accent-(--c-brand)" />
      </Field>
      <Checkbox checked={v.duck} onChange={(x) => f.set('duck', x)} label={t('lower_the_music_while_it_plays')} />
      {midiSupported() && (
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <Button
            small
            icon={<Cable className="size-4" />}
            onClick={() =>
              void connectMidi().then(
                () => setLearn(true),
                () => toast(t('the_browser_did_not_allow_midi'), 'error'),
              )
            }
          >
            {learn ? t('press_a_key_of_the_controller') : v.midi ? t('change_the_midi_key') : t('assign_a_midi_key')}
          </Button>
          {v.midi > 0 && !learn && (
            <>
              <span className="num text-muted">{v.midi > 128 ? `CC ${v.midi - 129}` : v.midi - 1}</span>
              <Button small onClick={() => f.set('midi', 0)}>
                {t('remove')}
              </Button>
            </>
          )}
        </div>
      )}
    </FormDialog>
  )
}
