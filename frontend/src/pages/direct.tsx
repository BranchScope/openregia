import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Headphones, Hourglass, LogOut, Mic, Pencil, Plus, Send, Trash2, Undo2, Volume2 } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { BoothLine, Earpiece, READY, cueText } from '@/lib/booth'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, CopyText, Empty, Field, FormDialog, IconButton, Input, Notice, NumberInput, Page, Panel, Tag, cx } from '@/ui'
import { Meter } from '@/ui/console'
import { busyTyping } from '@/ui/pads'
import { RundownPanel } from '@/ui/rundown'
import { Messages } from './studio'

interface Own {
  text: string
  seconds: number
}

/** Who directs a live show from another place: they hear the studio, talk in the ears of the host and send cues. */
export function DirectPage() {
  const s = useStation()
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const ref = useRef<BoothLine | null>(null)
  const ear = useRef<Earpiece | null>(null)
  const [loud, setLoud] = useState(1)
  const b = ref.current
  const inside = b?.state === 'in' || (b?.state === 'connecting' && !!b.view)
  const v = b?.view
  const short = s.overview?.station.short_name
  const called = !!v?.called
  useAwake(inside)
  useEffect(() => () => (ref.current?.close(false), ear.current?.close()), [])
  useEffect(() => void (called && ear.current?.tone()), [called])
  // The button that was pressed goes away with what it was in: the keyboard goes on from the new content.
  const box = useRef<HTMLDivElement>(null)
  const was = useRef(inside)
  useEffect(() => {
    if (was.current !== inside) box.current?.focus({ preventScroll: true })
    was.current = inside
  }, [inside])
  const enter = () => {
    ear.current ??= new Earpiece()
    if (!ref.current) {
      ref.current = new BoothLine(`${location.origin}/api${s.base}/studio/booth`, 'direct')
      ref.current.onchange = draw
    }
    void ref.current.enter()
  }
  const far = !!v?.host && !v.studio // they broadcast with another program
  return (
    <Page
      title={t('direct_a_show')}
      intro={t('direct_explained')}
      actions={
        inside && (
          <Button icon={<LogOut className="size-4" />} onClick={() => b!.close()}>
            {t('leave')}
          </Button>
        )
      }
    >
      {b?.state === 'error' && <Notice tone="lamp">{b.error}</Notice>}
      <div ref={box} tabIndex={-1} className="outline-none">
      {!inside ? (
        <Panel>
          <Empty
            icon={<Headphones />}
            title={s.overview?.live ? t('name_is_live_right_now', { name: s.overview.live.name }) : t('nobody_is_live_right_now')}
            action={
              <Button variant="primary" busy={b?.state === 'connecting'} icon={<Headphones className="size-4" />} onClick={enter}>
                {t('put_the_headset_on')}
              </Button>
            }
          >
            {t('before_you_direct')}
          </Empty>
        </Panel>
      ) : (
        <div className="grid items-start gap-5 xl:grid-cols-[1fr_22rem]">
          <div className="grid gap-5">
            {called && (
              <Notice
                tone="amber"
                action={
                  <Button small icon={<Check className="size-4" />} onClick={() => b!.seen()}>
                    {t('im_here')}
                  </Button>
                }
              >
                <strong>{t('name_is_calling_you', { name: v!.host })}</strong>
              </Notice>
            )}
            <section aria-label={t('your_voice_in_their_headphones')} className={cx('grid gap-4 rounded-panel p-5 text-white transition-colors', b!.talking ? 'bg-[#1f5f63]' : 'bg-rail')}>
              <div role="status">
                <p className="wide text-2xl leading-tight font-extrabold break-words">{b!.state !== 'in' ? t('connection_lost_reconnecting') : v?.host ? t('name_is_live_right_now', { name: v.host }) : t('nobody_is_live_right_now')}</p>
                {v?.next && <p className="mt-1 font-semibold break-words">{t(v.next.ready ? 'name_is_ready_to_take_over' : 'name_comes_next', { name: v.next.name })}</p>}
                <p className="mt-1 text-white/80">{far ? t('they_use_another_program_no_voice') : b!.sound === 'here' ? t('you_hear_the_studio_as_it_is') : v?.host ? t('the_sound_of_the_studio_is_coming') : t('leave_this_page_open_it_starts')}</p>
              </div>
              {!far && (
                <>
                  <TalkButton b={b!} />
                  <Meter get={() => ref.current?.level() ?? 0} label={t('microphone_level')} />
                  {b!.deaf ? <p className="text-sm text-white/80">{t('no_microphone_you_can_listen_and_send_cues')}</p> : <p className="text-sm text-white/80 max-sm:hidden">{t('or_hold_the_space_bar')}</p>}
                  <label className="flex w-fit items-center gap-2.5 text-sm">
                    <input type="checkbox" className="size-4 accent-white" checked={b!.wide} onChange={(e) => b!.setWide(e.target.checked)} />
                    {t('the_guests_hear_me_too')}
                  </label>
                  <label className="flex items-center gap-3">
                    <Volume2 className="size-5 shrink-0" aria-hidden />
                    <span className="sr-only">{t('volume_of_the_studio')}</span>
                    <input type="range" min={0} max={1} step={0.01} value={loud} onChange={(e) => (setLoud(+e.target.value), b!.loud(+e.target.value))} className="w-full accent-white" />
                  </label>
                </>
              )}
            </section>
            {far && (
              <Notice tone={v.readers ? 'ok' : 'amber'}>
                <div className="grid gap-2">
                  <p>{v.readers ? t('the_page_of_the_cues_is_open') : t('ask_them_to_open_this_page')}</p>
                  <CopyText text={`${location.origin}/${short}/cues`} label={t('copy_the_link')} />
                </div>
              </Notice>
            )}
            <CueButtons b={b!} />
          </div>
          <div className="grid content-start gap-5">
            <RundownPanel />
            <Messages compact />
          </div>
        </div>
      )}
      </div>
    </Page>
  )
}

/** It talks for as long as it is held, with a finger, the mouse or the space bar. With Enter, or a screen reader, it stays until the next press. */
function TalkButton({ b }: { b: BoothLine }) {
  const ref = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    let tab = false // they move with the keyboard: then the space bar presses what it is on, as everywhere
    const other = () => tab && document.activeElement !== ref.current && !!document.activeElement?.matches('button, a, input, select, summary')
    const down = (e: KeyboardEvent) => {
      if (e.key === 'Tab') tab = true
      if (e.code !== 'Space' || e.ctrlKey || e.metaKey || e.altKey || busyTyping() || other()) return
      e.preventDefault()
      if (!e.repeat) b.talk(true)
    }
    const up = (e: KeyboardEvent) => {
      if (e.code !== 'Space' || busyTyping() || other()) return
      e.preventDefault()
      b.talk(false)
    }
    const hand = () => void (tab = false)
    const stop = () => b.talk(false)
    addEventListener('keydown', down)
    addEventListener('keyup', up)
    addEventListener('pointerdown', hand)
    addEventListener('blur', stop)
    return () => {
      removeEventListener('keydown', down)
      removeEventListener('keyup', up)
      removeEventListener('pointerdown', hand)
      removeEventListener('blur', stop)
      stop()
    }
  }, [b])
  return (
    <button
      ref={ref}
      type="button"
      aria-pressed={b.talking}
      disabled={b.deaf || b.sound !== 'here'}
      onPointerDown={(e) => {
        if (e.button) return
        e.currentTarget.setPointerCapture(e.pointerId)
        b.talk(true)
      }}
      onPointerUp={() => b.talk(false)}
      onPointerCancel={() => b.talk(false)}
      onLostPointerCapture={() => b.talk(false)}
      onClick={(e) => e.detail === 0 && b.talk(!b.talking)}
      onContextMenu={(e) => e.preventDefault()}
      className={cx('flex min-h-28 touch-none items-center justify-center gap-3 rounded-panel px-4 text-xl font-extrabold select-none focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-white disabled:opacity-50', b.talking ? 'bg-[#ffd24a] text-[#1b1f22]' : 'bg-white text-[#10343a]')}
    >
      <Mic className="size-7 shrink-0" />
      {b.talking ? t('only_the_headphones_hear_you') : t('hold_to_talk')}
    </button>
  )
}

/** What is said with one button, and what became of it. */
function CueButtons({ b }: { b: BoothLine }) {
  const s = useStation()
  const key = [s.id, 'cues']
  const own = useQuery({ queryKey: key, queryFn: () => api.get<Own[]>(s.base + '/studio/cues') }).data ?? []
  const [text, setText] = useState('')
  const [edit, setEdit] = useState(false)
  const field = useRef<HTMLFormElement>(null)
  const v = b.view
  const off = !v?.host || (!v.studio && !v.readers)
  const big = 'min-h-16 rounded-panel px-3 py-2 text-base leading-tight font-bold transition disabled:opacity-50'
  return (
    <Panel
      title={t('cues_for_the_host')}
      actions={
        <Button small icon={<Pencil className="size-4" />} onClick={() => setEdit(true)}>
          {t('your_own_cues')}
        </Button>
      }
    >
      <div className="grid gap-4">
        <ul className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
          {Object.entries(READY).map(([kind, name]) => (
            <li key={kind} className="grid">
              <button type="button" disabled={off} onClick={() => b.cue({ kind })} className={cx(big, 'bg-sunken hover:bg-brand-soft')}>
                {name()}
              </button>
            </li>
          ))}
          {own.map((c, i) => (
            <li key={i} className="grid">
              <button type="button" disabled={off} onClick={() => b.cue(c)} className={cx(big, 'bg-brand-soft break-words hover:bg-sunken')}>
                {c.text}
                {c.seconds > 0 && <span className="num block text-note font-normal">{clock(c.seconds)}</span>}
              </button>
            </li>
          ))}
        </ul>
        <form
          ref={field}
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (text.trim()) b.cue({ text: text.trim() })
            setText('')
          }}
        >
          <Input aria-label={t('or_write_it')} placeholder={t('or_write_it')} maxLength={80} value={text} onChange={(e) => setText(e.target.value)} />
          <Button type="submit" disabled={off || !text.trim()} icon={<Send className="size-4" />}>
            {t('send')}
          </Button>
        </form>
        {off && <p className="text-note text-muted">{!v?.host ? t('cues_leave_when_somebody_is_live') : t('nobody_would_read_them_yet')}</p>}
        {!!v?.cues.length && (
          <div role="status">
          <ul aria-label={t('cues_you_sent')} className="grid border-t border-line">
            {[...v.cues].reverse().map((c) => (
              <li key={c.id} className="flex min-h-11 flex-wrap items-center gap-2 border-b border-line/60 py-1.5 text-sm">
                <span className="min-w-0 flex-auto font-semibold break-words">{cueText(c)}</span>
                {c.answer === 'yes' ? (
                  <Tag tone="ok">
                    <Check className="size-3.5" /> {t('got_it')}
                  </Tag>
                ) : c.answer === 'wait' ? (
                  <Tag tone="amber">
                    <Hourglass className="size-3.5" /> {t('in_a_moment')}
                  </Tag>
                ) : (
                  <>
                    <span className="text-note text-muted">{t('no_answer_yet')}</span>
                    <IconButton
                      label={t('take_back_what', { what: cueText(c) })}
                      className="size-8"
                      onClick={() => {
                        b.undo(c.id)
                        field.current?.querySelector('input')?.focus({ preventScroll: true })
                      }}
                    >
                      <Undo2 className="size-4" />
                    </IconButton>
                  </>
                )}
              </li>
            ))}
          </ul>
          </div>
        )}
      </div>
      {edit && <OwnCues list={own} onClose={() => setEdit(false)} />}
    </Panel>
  )
}

function OwnCues({ list, onClose }: { list: Own[]; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [l, setL] = useState<Own[]>(list.length ? list : [{ text: '', seconds: 0 }])
  const box = useRef<HTMLUListElement>(null)
  const set = (i: number, o: Partial<Own>) => setL(l.map((x, j) => (j === i ? { ...x, ...o } : x)))
  return (
    <FormDialog
      open
      size="sm"
      title={t('your_own_cues')}
      onClose={onClose}
      onSubmit={async () => {
        qc.setQueryData([s.id, 'cues'], await api.put(s.base + '/studio/cues', l))
        onClose()
      }}
    >
      <p className="text-sm text-muted">{t('your_own_cues_explained')}</p>
      <ul ref={box} className="grid gap-4">
        {l.map((c, i) => (
          <li key={i} className="grid grid-cols-[1fr_7rem_auto] items-end gap-2">
            <Field label={t('what_it_says')}>
              <Input value={c.text} maxLength={80} onChange={(e) => set(i, { text: e.target.value })} />
            </Field>
            <Field label={t('countdown')}>
              <NumberInput value={c.seconds || null} unit={t('seconds_lowercase')} onValue={(n) => set(i, { seconds: n ?? 0 })} />
            </Field>
            <IconButton
              label={t('remove_title', { title: c.text || String(i + 1) })}
              onClick={() => {
                setL(l.filter((_, j) => j !== i))
                setTimeout(() => (box.current?.querySelector('input') ?? box.current?.parentElement?.querySelector<HTMLElement>('button'))?.focus())
              }}
            >
              <Trash2 className="size-4" />
            </IconButton>
          </li>
        ))}
      </ul>
      <div>
        <Button
          small
          icon={<Plus className="size-4" />}
          onClick={() => {
            setL([...l, { text: '', seconds: 0 }])
            setTimeout(() => box.current?.querySelector<HTMLElement>('li:last-child input')?.focus())
          }}
        >
          {t('add_a_cue')}
        </Button>
      </div>
    </FormDialog>
  )
}
