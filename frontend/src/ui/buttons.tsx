import { Keyboard, Pencil, Plus, Trash2, Unplug, WandSparkles } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { addDeck, buttons, called, deckSupported, dropDeck, hearButtons, isKnob, useMine } from '@/lib/buttons'
import type { Deck, Doing, Mine } from '@/lib/buttons'
import { act, keyName, learning, shown, useLearning } from '@/lib/acts'
import type { Camera } from '@/lib/camera'
import { t } from '@/lib/i18n'
import { midiSupported } from '@/lib/midi'
import type { Lane, Mixer, Side, Table } from '@/lib/mixer'
import { GAIN, LEAST, MOST, bands } from '@/lib/strip'
import type { Band } from '@/lib/strip'
import { inkOn } from '@/public/color'
import { known } from './guests'
import { COLORS } from './pads'
import { Button, Field, FormDialog, IconButton, Input, Notice, Panel, Select, cx, toast } from '.'

const LANES: Record<Lane, () => string> = { a: () => t('deck_a'), b: () => t('deck_b'), mic: () => t('microphone'), fx: () => t('jingles'), guests: () => t('guests_together') }
const BANDS: Record<Band, [() => string, () => string]> = { high: [() => t('treble'), () => t('cut_the_treble')], mid: [() => t('mids'), () => t('cut_the_mids')], low: [() => t('bass'), () => t('cut_the_bass')] }
const [RED, GREEN, BLUE, PURPLE, YELLOW, GRAY] = ['#c9281e', '#2f6f73', '#2a7de1', '#7a4fb5', '#ffd24a', '#5b6472']

interface Desk {
  /** The desk in use, which may be the one of another host. */
  table: () => Table
  m: Table | null
  /** The one that is here. */
  mixer: () => Mixer
  own: Mixer | null
  far: boolean
  mic: (on: boolean) => Promise<void>
  camera?: () => Camera
  c: Camera | null
}
/** All that a button can do on this desk, with what is on now. */
function useDoings({ table, m, mixer, own, far, mic, camera, c }: Desk): Doing[] {
  const want = useRef(false) // a microphone that opens slowly may arrive after the key went up
  const hold = async (on: boolean) => {
    want.current = on
    await mic(on)
    if (on && !want.current) await mic(false)
  }
  const cough = async (down: boolean) => {
    const back = want.current
    want.current = down && !!own?.micOn
    if (down ? want.current : back) await mic(!down)
  }
  const press = (f: () => unknown) => (down: boolean) => void (down && f())
  const side = (['a', 'b'] as const).find((k) => m?.plays(k))
  const deck = (k: Side) => LANES[k]()
  const cut = (how: 'all' | 'auto' | 'one', id = '') => camera?.().cut(how, id)
  const live = t('microphone')
  const list: Doing[] = [
    { id: 'mic', group: live, name: t('microphone_on_off'), color: RED, on: !!own?.micOn, run: press(() => mic(!own?.micOn)) },
    { id: 'mic:hold', group: live, name: t('talk_while_you_hold_it'), color: RED, on: !!own?.micOn, run: (down) => void hold(down) },
    { id: 'mic:cough', group: live, name: t('silent_while_you_hold_it'), color: GRAY, off: !own?.micOn, run: (down) => void cough(down) },
    { id: 'next', group: t('tracks'), name: t('next_track'), color: GREEN, off: !m, run: press(() => (side ? m!.next(side) : table().play('a'))) },
    ...(['a', 'b'] as const).flatMap((k) => [
      { id: 'play:' + k, group: t('tracks'), name: t('play_or_pause_name', { name: deck(k) }), color: GREEN, on: !!m?.plays(k), run: press(() => (m?.plays(k) ? m.pause(k) : table().play(k))) },
      { id: 'next:' + k, group: t('tracks'), name: t('next_of_name', { name: deck(k) }), color: GREEN, run: press(() => m?.next(k)) },
    ]),
    ...known.pads.map((p) => ({ id: 'pad:' + p.id, group: t('jingles_on_the_buttons'), name: p.label || p.title, color: p.color, on: !!m?.isPlaying(p.id), run: (down: boolean) => void (down ? table().press(p) : m?.release(p)) })),
    { id: 'hush', group: t('jingles_on_the_buttons'), name: t('stop_them_all'), color: GRAY, run: press(() => m?.hush()) },
    ...(camera && !far
      ? [
          ...Array.from({ length: Math.max(4, c?.able.length ?? 0) }, (_, i): Doing => {
            const f = c?.able[i]
            return { id: 'scene:' + (i + 1), group: t('cameras'), name: f?.name || t('camera_n', { n: i + 1 }), color: BLUE, on: !!f && c!.cutting !== 'all' && c!.faces.includes(f), off: !f, run: press(() => f && cut('one', f.id)) }
          }),
          { id: 'scene:auto', group: t('cameras'), name: t('who_is_speaking'), color: BLUE, on: c?.cutting === 'auto', run: press(() => c && cut('auto')) },
          { id: 'scene:all', group: t('cameras'), name: t('all_the_cameras_together'), color: BLUE, on: !!c && c.cutting === 'all', run: press(() => c && cut('all')) },
        ]
      : []),
    { id: 'rescue', group: t('during_the_show'), name: t('throw_away_what_was_just_said'), color: YELLOW, on: !!m?.safety, run: press(() => m?.safety && table().rescue()) },
    { id: 'summon', group: t('during_the_show'), name: t('call_who_directs'), color: PURPLE, on: !!m?.booth?.directors.length, run: press(() => m?.booth && m.summon()) },
    { id: 'cue', group: t('during_the_show'), name: t('got_it'), color: PURPLE, on: !!m?.booth?.cues.some((x) => !x.answer), run: press(() => m?.booth?.cues.filter((x) => !x.answer).slice(-1).forEach((x) => m.answer(x.id, true))) },
  ]
  const volume = (id: 'a' | 'b' | 'mic', name: string) => {
    const most = id === 'mic' ? 2 : 1
    const to = (v: number) => (id === 'mic' ? mixer() : table()).setVol(id, Math.min(most, Math.max(0, v)))
    const at = () => (id === 'mic' ? own : m)?.vol[id] ?? 1 // asked at every click: a dial is faster than the page
    list.push({ id: 'vol:' + id, group: t('mixer'), name: id === 'mic' ? t('microphone_volume') : t('volume_of_name', { name }), color: GREEN, value: at() / most, run: (_, v, turns = 0) => to(v !== undefined ? v * most : at() + turns * 0.04 * most) })
  }
  for (const k of ['a', 'b', 'mic'] as const) volume(k, LANES[k]())
  if (!far)
    for (const lane of Object.keys(LANES) as Lane[]) {
      const k = own?.strips[lane].now
      const put = (v: object) => (mixer().strips[lane].set(v), mixer().onchange())
      const knob = (id: 'gain' | 'filter' | Band, name: string, min: number, max: number) => {
        // In the middle nothing changes, whatever the two ends are.
        const to = (v: number) => put({ [id]: Math.abs(v - 0.5) < 0.012 ? 0 : v < 0.5 ? min * (1 - 2 * v) : max * (2 * v - 1) })
        const is = (at = own?.strips[lane].now[id] ?? 0) => (at < 0 ? 0.5 - at / min / 2 : 0.5 + at / max / 2)
        list.push({ id: `${lane}:${id}`, group: t('mixer'), name: `${name}, ${LANES[lane]()}`, color: GREEN, value: is(), run: (_, v, turns = 0) => to(v ?? Math.min(1, Math.max(0, is() + turns * 0.025))) })
      }
      knob('gain', t('gain'), -GAIN, GAIN)
      for (const b of bands) knob(b, BANDS[b][0](), LEAST, MOST)
      knob('filter', t('filter'), -1, 1)
      for (const b of bands) list.push({ id: `${lane}:${b}:cut`, group: t('mixer'), name: `${BANDS[b][1]()}, ${LANES[lane]()}`, color: GREEN, on: !!k?.cut.includes(b), run: press(() => put({ cut: k?.cut.includes(b) ? k.cut.filter((x) => x !== b) : [...(k?.cut ?? []), b] })) })
      if (lane === 'a' || lane === 'b') list.push({ id: lane + ':hear', group: t('mixer'), name: `${t('in_my_headphones')}, ${LANES[lane]()}`, color: GREEN, on: !!own?.phones.on[lane], run: press(() => mixer().hear(lane, !own?.phones.on[lane])) })
    }
  const has = new Set(list.map((x) => x.id))
  for (const id of shown()) if (!has.has(id)) list.push({ id, group: t('in_the_open_panels'), name: actName(id), color: GRAY, run: press(() => act(id)) })
  return list
}

/** Makes the buttons work while the desk is on the page. */
export function useButtons(d: Desk) {
  const list = useDoings(d)
  useEffect(() => buttons.know(list)) // the lights follow whatever changed on the page
  useEffect(hearButtons, [])
}

// ---------------------------------------------------------------- the page

/** In the order in which most people want them. */
const USUAL = ['mic', 'mic:cough', 'play:a', 'play:b', 'next', 'rescue', 'summon', 'hush']

export function YourButtons() {
  const { list, learns, decks } = useMine()
  const [edit, setEdit] = useState<Mine | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const all = buttons.doings
  useEffect(() => () => buttons.stop(), [])
  const open = (from: string) => setEdit(list.find((x) => x.from === from) ?? { from, does: '' })
  const learn = () => {
    buttons.learn(open)
    setTimeout(() => box.current?.focus({ preventScroll: true }))
  }
  useEffect(() => {
    if (!learns) return
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && (e.stopPropagation(), buttons.stop())
    addEventListener('keydown', esc, true)
    return () => removeEventListener('keydown', esc, true)
  }, [learns])
  const fill = (d: Deck) => {
    const has = new Set(list.filter((x) => x.from.startsWith(`deck:${d.m.kind}:`)).map((x) => x.does))
    const free = Array.from({ length: d.m.across * d.m.down }, (_, i) => `deck:${d.m.kind}:${i}`).filter((f) => !list.some((x) => x.from === f))
    const pads = [...all.keys()].filter((x) => x.startsWith('pad:'))
    const turns = ['vol:a', 'vol:b', 'vol:mic', 'mic:gain'].flatMap((does, i) => (i < d.m.dials && !list.some((x) => x.from === `deck:${d.m.kind}:turn:${i}`) ? [{ from: `deck:${d.m.kind}:turn:${i}`, does }] : []))
    const want = (d.m.size ? [...USUAL.slice(0, 5), ...pads, ...USUAL.slice(5)] : ['mic:hold', 'next', 'hush']).filter((x) => all.has(x) && !has.has(x))
    buttons.put(...turns, ...free.slice(0, want.length).map((from, i) => ({ from, does: want[i] })))
  }
  const rest = list.filter((x) => !decks.some((d) => x.from.startsWith(`deck:${d.m.kind}:`)))
  return (
    <Panel title={t('your_buttons')}>
      <div className="grid gap-5">
        <p className="max-w-[75ch] text-sm leading-relaxed text-muted">{t('your_buttons_explained')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="primary" icon={<Plus className="size-4" />} disabled={learns} onClick={learn}>
            {t('add_a_button')}
          </Button>
          {deckSupported() && (
            <Button icon={<Keyboard className="size-4" />} onClick={() => void addDeck().then((n) => !n && !decks.length && toast(t('no_stream_deck_was_chosen')), () => toast(t('the_stream_deck_did_not_answer'), 'error'))}>
              {t('connect_a_stream_deck')}
            </Button>
          )}
        </div>
        {(!deckSupported() || !midiSupported()) && <p className="text-note text-muted">{midiSupported() ? t('stream_deck_needs_chrome') : t('midi_and_stream_deck_need_chrome')}</p>}
        <div ref={box} tabIndex={-1} role="status" className="outline-none empty:hidden">
          {learns && (
            <Notice
              action={
                <Button small onClick={() => buttons.stop()}>
                  {t('cancel')}
                </Button>
              }
            >
              <strong>{t('now_press_the_button')}</strong> {t('now_press_the_button_help')}
            </Notice>
          )}
        </div>
        {decks.map((d) => (
          <DeckMap key={d.m.kind} d={d} list={list} open={open} fill={() => fill(d)} />
        ))}
        {rest.length > 0 && (
          <ul className="grid border-t border-line" aria-label={t('your_buttons')}>
            {rest.map((x) => (
              <Row key={x.from} from={called(x.from)} does={all.get(x.does)?.name ?? t('something_that_is_not_here_now')} color={x.color || all.get(x.does)?.color} on={all.get(x.does)?.on} edit={() => setEdit(x)} drop={() => (buttons.put({ from: x.from, does: '' }), box.current?.focus({ preventScroll: true }))} />
            ))}
          </ul>
        )}
        <Elsewhere />
      </div>
      {edit && <Form x={edit} onClose={() => setEdit(null)} />}
    </Panel>
  )
}

function Row({ from, does, color, on, edit, drop }: { from: string; does: string; color?: string; on?: boolean; edit?: () => void; drop: () => void }) {
  return (
    <li className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-1 border-b border-line/60 py-1.5 text-sm">
      <span aria-hidden className={cx('size-4 shrink-0 rounded-[4px]', !on && 'opacity-45')} style={{ background: color ?? '#5b6472' }} />
      <span className="min-w-0 flex-auto">
        <strong className="break-words">{does}</strong> <span className="block text-note text-muted">{from}</span>
      </span>
      {edit && (
        <IconButton label={t('change_what', { what: from })} onClick={edit}>
          <Pencil className="size-4" />
        </IconButton>
      )}
      <IconButton label={t('remove_title', { title: from })} onClick={drop}>
        <Trash2 className="size-4" />
      </IconButton>
    </li>
  )
}

/** The Stream Deck as it is on the table: touching a key here says what the real one does. */
function DeckMap({ d, list, open, fill }: { d: Deck; list: Mine[]; open: (from: string) => void; fill: () => void }) {
  const key = (from: string, label: string, small = false) => {
    const x = list.find((y) => y.from === from)
    const does = x && buttons.doings.get(x.does)
    const color = x?.color || does?.color || '#5b6472'
    return (
      <button
        key={from}
        type="button"
        onClick={() => open(from)}
        aria-label={`${called(from)}: ${x ? x.name || does?.name || t('something_that_is_not_here_now') : t('free')}`}
        style={x && { background: color, color: inkOn(color) }}
        className={cx('grid place-items-center overflow-hidden rounded-ctl p-1 text-center text-[.7rem] leading-tight font-bold break-words sm:text-note', small ? 'min-h-11' : 'aspect-square', x ? does?.on && 'ring-3 ring-white' : 'bg-white/10 font-normal text-white/80 hover:bg-white/20')}
      >
        <span className="line-clamp-3 max-w-full">{x ? x.name || does?.name || '?' : label}</span>
      </button>
    )
  }
  const { m } = d
  const n = (k: number) => Array.from({ length: k }, (_, i) => i)
  return (
    <section aria-label={m.name} className="grid w-full gap-3 rounded-panel bg-[#14181a] p-4 text-white" style={{ maxWidth: `${m.across * 6 + 2}rem` }}>
      <h3 className="text-sm font-bold">{m.name}</h3>
      <div className="grid gap-2" style={{ gridTemplateColumns: `repeat(${m.across}, minmax(0, 1fr))` }}>
        {n(m.across * m.down).map((i) => key(`deck:${m.kind}:${i}`, m.size ? String(i + 1) : [t('left_pedal'), t('middle_pedal'), t('right_pedal')][i]))}
        {n(m.dials).map((i) => key(`deck:${m.kind}:turn:${i}`, t('turn_dial_n', { n: i + 1 }), true))}
        {n(m.dials).map((i) => key(`deck:${m.kind}:push:${i}`, t('press_dial_n', { n: i + 1 }), true))}
      </div>
      <p className="text-note text-white/75">{t('touch_a_key_to_choose')}</p>
      <div className="flex flex-wrap gap-2">
        <Button small icon={<WandSparkles className="size-4" />} onClick={fill}>
          {t('fill_the_free_keys')}
        </Button>
        <Button small icon={<Unplug className="size-4" />} onClick={() => void dropDeck(d)}>
          {t('disconnect')}
        </Button>
      </div>
    </section>
  )
}

function Form({ x, onClose }: { x: Mine; onClose: () => void }) {
  const [v, setV] = useState(x)
  const knob = isKnob(x.from)
  const drawn = x.from.startsWith('deck:') && !x.from.startsWith('deck:pedal')
  const groups = useMemo(() => {
    const g = new Map<string, Doing[]>()
    for (const d of buttons.doings.values()) if (knob || d.value === undefined) g.set(d.group, [...(g.get(d.group) ?? []), d])
    return [...g].sort((a, b) => +!!b[1].some((d) => d.value !== undefined) * +knob - +!!a[1].some((d) => d.value !== undefined) * +knob)
  }, []) // eslint-disable-line
  const d = buttons.doings.get(v.does)
  return (
    <FormDialog
      open
      size="sm"
      title={called(x.from)}
      onClose={onClose}
      onSubmit={async () => {
        buttons.put(v)
        onClose()
      }}
      extra={
        x.does ? (
          <Button
            variant="lamp"
            onClick={() => {
              buttons.put({ from: x.from, does: '' })
              onClose()
            }}
          >
            {t('remove')}
          </Button>
        ) : undefined
      }
    >
      <Field label={t('what_it_does')}>
        <Select autoFocus value={v.does} onChange={(e) => setV({ ...v, does: e.target.value })}>
          <option value="">{t('it_does_nothing')}</option>
          {groups.map(([name, l]) => (
            <optgroup key={name} label={name}>
              {l.map((y) => (
                <option key={y.id} value={y.id}>
                  {y.name}
                </option>
              ))}
            </optgroup>
          ))}
          {v.does && !d && <option value={v.does}>{t('something_that_is_not_here_now')}</option>}
        </Select>
      </Field>
      {drawn && (
        <>
          <Field label={t('name_on_the_key')}>
            <Input value={v.name ?? ''} maxLength={40} placeholder={d?.name} onChange={(e) => setV({ ...v, name: e.target.value })} />
          </Field>
          <fieldset>
            <legend className="mb-2 text-sm font-semibold">{t('color')}</legend>
            <div className="flex flex-wrap gap-2">
              {COLORS.map((c) => (
                <button key={c} type="button" aria-label={c} aria-pressed={(v.color || d?.color) === c} onClick={() => setV({ ...v, color: c })} style={{ background: c }} className={cx('size-10 rounded-ctl', (v.color || d?.color) === c && 'ring-3 ring-ink ring-offset-2 ring-offset-surface')} />
              ))}
              <input type="color" aria-label={t('another_color')} className="h-10 w-14 rounded-ctl border border-line bg-surface p-1" value={v.color || d?.color || '#5b6472'} onChange={(e) => setV({ ...v, color: e.target.value })} />
            </div>
          </fieldset>
        </>
      )}
    </FormDialog>
  )
}

/** The keys of a controller that were given out elsewhere on the desk, so that all of them are in one place. */
function Elsewhere() {
  const { keys } = useLearning()
  const pads = known.pads.filter((p) => p.midi > 0)
  const ids = Object.keys(keys)
  if (!ids.length && !pads.length) return null
  return (
    <div className="grid gap-1">
      <h3 className="text-sm font-bold">{t('midi_keys_given_out_elsewhere')}</h3>
      <p className="text-note text-muted">{t('midi_keys_given_out_elsewhere_help')}</p>
      <ul className="grid border-t border-line">
        {ids.map((id) => (
          <Row key={id} from={t('midi_key_n', { n: keyName(keys[id]) })} does={actName(id)} drop={() => learning.forget(id)} />
        ))}
        {pads.map((p) => (
          <li key={p.id} className="flex min-h-12 items-center gap-3 border-b border-line/60 py-1.5 text-sm">
            <span aria-hidden className="size-4 shrink-0 rounded-[4px]" style={{ background: p.color }} />
            <span className="min-w-0">
              <strong className="break-words">{p.label || p.title}</strong> <span className="block text-note text-muted">{t('midi_key_n', { n: keyName(p.midi) })}</span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
/** What the panels under the decks call their own things: see acts.ts. */
function actName(id: string) {
  const same = buttons.doings.get(id)
  if (same) return same.name
  const [lane, what, n] = id.split(':')
  if (lane === 'bed') return t('bed_n', { n: what })
  if (lane === 'again') return t('play_that_again')
  const name = LANES[lane as Lane]?.() ?? lane
  return what === 'point' ? t('point_n_of_name', { n, name }) : what === 'loop' ? t('repeat_n_of_name', { n, name }) : `${t('points_and_loops')}, ${name}`
}
