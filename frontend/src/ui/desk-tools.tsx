import { Cable, ChevronRight, ListMusic, Music2, RotateCcw, SlidersVertical } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import type { ComponentType, CSSProperties, ReactNode } from 'react'
import { act, hearMidi, keyName, learning, useAct, useLearning } from '@/lib/acts'
import { t } from '@/lib/i18n'
import { midiSupported } from '@/lib/midi'
import type { Mixer } from '@/lib/mixer'
import { pointKeys } from '@/lib/points'
import { safetyKeys } from '@/lib/safety'
import { Again } from './again'
import { Beds, bedKeys } from './beds'
import { FullMixer } from './full-mixer'
import { busyTyping } from './pads'
import { PointsAndLoops } from './points'
import { Button, IconButton, cx, toast } from '.'

// What only some people need, under the decks: folded until somebody opens it, and then it stays as they left it.

export interface Tool {
  mixer: () => Mixer
  m: Mixer | null
  dj?: { short: string; creds: () => { user: string; password: string } } // who has no account
}
const KEY = 'openregia-desk'
const tools: [string, () => string, ReactNode, ComponentType<Tool>][] = [
  ['mixer', () => t('full_mixer'), <SlidersVertical className="size-4" />, FullMixer],
  ['points', () => t('points_and_loops'), <ListMusic className="size-4" />, PointsAndLoops],
  ['beds', () => t('music_beds'), <Music2 className="size-4" />, Beds],
  ['again', () => t('play_that_again'), <RotateCcw className="size-4" />, Again],
]

export function DeskTools({ mixer, m, dj }: Tool) {
  const [open, setOpen] = useState<string[]>(() => (localStorage.getItem(KEY) ?? '').split(' ').filter((x) => tools.some(([id]) => id === x)))
  const id = useId()
  const any = open.length > 0
  const learn = useLearning()
  useEffect(() => {
    if (!any) return
    const off = hearMidi()
    const down = (e: KeyboardEvent) => {
      if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || busyTyping()) return
      const k = e.key.length === 1 ? e.key.toUpperCase() : '-'
      const side = (['a', 'b'] as const).find((x) => pointKeys[x].includes(k)) // the numbers with Shift are the cameras: see cuts.tsx
      const what = !e.shiftKey ? (e.key === 'Backspace' && !safetyKeys.on ? 'again' : '') : side ? `${side}:point:${pointKeys[side].indexOf(k) + 1}` : ''
      const what = !e.shiftKey ? (e.key === 'Backspace' ? 'again' : '') : side ? `${side}:point:${pointKeys[side].indexOf(k) + 1}` : bedKeys.includes(k) ? `bed:${bedKeys.indexOf(k) + 1}` : ''
      if (!what || !act(what)) return
      e.preventDefault()
      e.stopImmediatePropagation() // the jingles have the same letters, without Shift
    }
    addEventListener('keydown', down, true)
    return () => (removeEventListener('keydown', down, true), learning.stop(), off())
  }, [any])
  const turn = (x: string) => {
    const l = open.includes(x) ? open.filter((y) => y !== x) : [...open, x]
    localStorage.setItem(KEY, l.join(' '))
    setOpen(l)
    if (l.length > open.length) mixer()
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 rounded-panel bg-surface px-3 py-2">
        {tools.map(([x, name, icon]) => (
          <button key={x} type="button" aria-expanded={open.includes(x)} aria-controls={open.includes(x) ? id + x : undefined} onClick={() => turn(x)} className={cx('inline-flex min-h-10 items-center gap-2 rounded-ctl px-3 text-sm font-semibold', open.includes(x) ? 'bg-sunken' : 'hover:bg-sunken/60')}>
            <ChevronRight className={cx('size-4 text-muted transition', open.includes(x) && 'rotate-90')} />
            {icon}
            {name()}
          </button>
        ))}
        {any && midiSupported() && (
          <Button
            small
            variant={learn.on ? 'primary' : 'soft'}
            icon={<Cable className="size-4" />}
            onClick={() => (learn.on ? learning.stop() : void learning.start().then((l) => !l.length && toast(t('no_midi_controller_found_plug_it_in')), () => toast(t('the_browser_did_not_allow_midi'), 'error')))}
          >
            {learn.on ? t('done') : t('midi_keys')}
          </Button>
        )}
      </div>
      {learn.on && (
        <p role="status" className="-mt-2 flex flex-wrap items-center gap-3 rounded-ctl bg-brand-soft px-4 py-3 text-sm">
          {learn.pick ? t('now_touch_the_controller') : t('touch_what_wants_a_key')}
          {learn.pick && learn.keys[learn.pick] && (
            <Button small onClick={() => learning.forget(learn.pick)}>
              {t('take_its_key_away')}
            </Button>
          )}
        </p>
      )}
      {tools.map(([x, , , Body]) => open.includes(x) && (
        <div key={x} id={id + x}>
          <Body mixer={mixer} m={m} dj={dj} />
        </div>
      ))}
    </>
  )
}

/** Something that a key of a controller can do too. While the keys are given out, touching it asks for one. */
export function useKeyed(id: string, f: (down: boolean, value?: number) => void) {
  useAct(id, f)
  const { on, pick, keys } = useLearning()
  return {
    learns: on,
    picked: on && pick === id,
    pick: () => learning.pick(id),
    key: keys[id] ? keyName(keys[id]) : '',
  }
}
/** A button of that kind. */
export function Act({ id, label, on, disabled, onPress, children, className, icon, keys, style }: { id: string; style?: CSSProperties; label?: string; keys?: string; on?: boolean; disabled?: boolean; onPress: () => void; children: ReactNode; className?: string; icon?: boolean }) {
  const k = useKeyed(id, (down) => down && !disabled && onPress())
  const p = {
    'aria-pressed': k.learns ? k.picked : on,
    'aria-keyshortcuts': keys,
    disabled: !k.learns && disabled,
    style,
    onClick: k.learns ? k.pick : onPress,
    className: cx(className, k.learns && 'outline-2 outline-offset-1 outline-dashed', k.picked ? 'outline-lamp' : k.learns && 'outline-brand'),
  }
  const note = k.learns && k.key && <span className="num text-note font-normal">{k.key}</span>
  return icon ? (
    <IconButton label={label!} {...p}>
      {children}
      {note}
    </IconButton>
  ) : (
    <button type="button" aria-label={label} {...p} className={cx('inline-flex min-h-10 items-center justify-center gap-2 rounded-ctl border px-3 text-sm font-semibold disabled:opacity-50', on ? 'border-brand bg-brand text-on-brand' : 'border-line hover:bg-sunken', p.className)}>
      {children}
      {note}
    </button>
  )
}
