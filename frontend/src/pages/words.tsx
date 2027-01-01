import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Clapperboard, Download, Music, Pause, Play, Podcast as PodcastIcon, Redo2, Scissors, Trash2, Undo2 } from 'lucide-react'
import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { useStay } from '@/lib/awake'
import { bytes, clock, dateTime, dec } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { RecordingEdit, Transcript, TranscriptState } from '@/lib/types'
import { beingWritten, cutsOf, hesitations, itemAt, itemsOf, offOf, pauses, songs, total } from '@/lib/words'
import type { Item } from '@/lib/words'
import { Button, ErrorBox, IconButton, LinkButton, Loading, Meter, Page, Panel, btn, confirm, cx, toast, useAction } from '@/ui'
import { SaidNotice } from '@/ui/said'
import { Begin } from './clips'
import { Publish } from './recordings'

/** Editing a recording by deleting its words. */
export function WordsPage() {
  const s = useStation()
  const rec = Number(useParams().recording)
  const q = useQuery({
    queryKey: [s.id, 'transcript', rec],
    queryFn: () => api.get<TranscriptState>(`${s.base}/broadcasts/${rec}/transcript`),
    refetchInterval: (x) => (beingWritten(x.state.data) ? 1500 : false),
  })
  const e = useQuery({
    queryKey: [s.id, 'edit', rec],
    queryFn: () => api.get<RecordingEdit>(`${s.base}/broadcasts/${rec}/edit`),
    refetchInterval: (x) => (['waiting', 'working'].includes(x.state.data?.state.status ?? '') ? 1000 : false),
  })
  const d = q.data
  return (
    <Page
      title={t('edit_from_the_words')}
      intro={d ? t('short_videos_of', { host: d.recording.host, when: dateTime(d.recording.start, s.overview?.station.timezone) }) : t('edit_from_the_words_intro')}
      actions={
        <>
          <LinkButton to={s.link('djs#recordings')} icon={<ArrowLeft className="size-4" />}>
            {t('recordings')}
          </LinkButton>
          <LinkButton to={s.link(`shows/recordings/${rec}/videos`)} icon={<Clapperboard className="size-4" />}>
            {t('short_videos')}
          </LinkButton>
        </>
      }
    >
      <SaidNotice show={rec} use="podcast" cut />
      {(q.error && !d) || (e.error && !e.data) ? (
        <ErrorBox error={q.error ?? e.error} />
      ) : !d || !e.data ? (
        <Loading />
      ) : d.transcript ? (
        <Editor rec={rec} from={d.recording} x={d.transcript} edit={e.data} again={() => void e.refetch()} />
      ) : (
        <Begin at={'/broadcasts/' + rec} d={d} again={() => void q.refetch()} intro={t('edit_from_the_words_intro')} action={t('write_down_what_is_said')} />
      )}
    </Page>
  )
}

type Range = { a: number; b: number }
const low = (r: Range) => Math.min(r.a, r.b)
const high = (r: Range) => Math.max(r.a, r.b)

function Editor({ rec, from: show, x, edit, again }: { rec: number; from: { host: string; start: string }; x: Transcript; edit: RecordingEdit; again: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const items = useMemo(() => itemsOf(x), [x])
  const saved = useMemo(() => offOf(items, edit.cuts), [items, edit.cuts])
  const [steps, setSteps] = useState<{ list: Uint8Array[]; at: number }>({ list: [saved], at: 0 })
  const off = steps.list[steps.at]
  const [sel, setSel] = useState<Range | null>(null)
  const [now, setNow] = useState(-1)
  const [playing, setPlaying] = useState(false)
  const [publish, setPublish] = useState(false)
  const sound = useRef<HTMLAudioElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const drag = useRef(false)
  const cuts = useMemo(() => cutsOf(items, off), [items, off])
  const gone = total(cuts)
  const changed = useMemo(() => off.some((v, i) => v !== saved[i]), [off, saved])
  const making = edit.state.status === 'waiting' || edit.state.status === 'working'
  useStay(changed)

  const change = (list: number[], value: 0 | 1) => {
    const next = off.slice()
    let n = 0
    for (const i of list) if (next[i] !== value) [next[i], n] = [value, n + 1]
    if (n) setSteps((o) => ({ list: [...o.list.slice(0, o.at + 1), next], at: o.at + 1 }))
    return n
  }
  const chosen = () => (sel ? Array.from({ length: high(sel) - low(sel) + 1 }, (_, i) => low(sel) + i) : [])
  const step = (by: number) => setSteps((o) => ({ ...o, at: Math.max(0, Math.min(o.list.length - 1, o.at + by)) }))
  const all = (list: number[]) => {
    const n = change(list, 1)
    toast(n ? plural(n, 'n_pieces_taken_out') : t('nothing_to_take_out'))
  }

  // While it plays, what was taken out is skipped.
  useEffect(() => {
    if (!playing) return
    let id = 0
    const look = () => {
      const el = sound.current
      if (el) {
        const c = cuts.find(([a, b]) => el.currentTime >= a && el.currentTime < b - 0.02)
        if (c && !el.seeking) el.currentTime = c[1]
        setNow(itemAt(items, el.currentTime))
      }
      id = requestAnimationFrame(look)
    }
    id = requestAnimationFrame(look)
    return () => cancelAnimationFrame(id)
  }, [playing, cuts, items])
  const play = (from?: number) => {
    const el = sound.current
    if (!el) return
    if (from !== undefined) el.currentTime = from
    void el.play().catch(() => {})
  }
  const toggle = () => (playing ? sound.current?.pause() : play(sel ? Math.max(0, items[low(sel)].from - 0.05) : undefined))

  const at = (e: { target: EventTarget }) => {
    const i = (e.target as HTMLElement).closest<HTMLElement>('[data-i]')?.dataset.i
    return i === undefined ? -1 : Number(i)
  }
  const down = (e: PointerEvent) => {
    const i = at(e)
    if (i < 0 || e.button) return
    const mouse = e.pointerType === 'mouse'
    // With a finger there is no dragging: the first tap is where the piece begins, the second where it ends.
    setSel((o) => (o && (e.shiftKey || (!mouse && o.a === o.b && o.a !== i)) ? { a: o.a, b: i } : { a: i, b: i }))
    drag.current = mouse && !e.shiftKey
  }
  const over = (e: PointerEvent) => {
    if (!drag.current) return
    const i = at(e)
    if (i >= 0) setSel((o) => (o && o.b !== i ? { ...o, b: i } : o))
  }
  useEffect(() => {
    const up = () => (drag.current = false)
    addEventListener('pointerup', up)
    return () => removeEventListener('pointerup', up)
  }, [])
  const reveal = (i: number, block: ScrollLogicalPosition = 'nearest') => box.current?.querySelector(`[data-i="${i}"]`)?.scrollIntoView({ block })
  // From a search: that sentence, chosen and ready to be heard.
  const [sp] = useSearchParams()
  const start = Number(sp.get('at') ?? -1)
  useEffect(() => {
    const a = start < 0 ? -1 : items.findIndex((i) => i.kind === 'word' && i.to > start)
    if (a < 0) return
    const end = x.phrases.find((p) => p.to > items[a].from)?.to ?? items[a].to
    let b = a
    while (b + 1 < items.length && items[b + 1].kind === 'word' && items[b + 1].from < end) b++
    setSel({ a, b })
    reveal(a, 'center')
    if (sound.current) sound.current.currentTime = items[a].from
  }, [start, items]) // eslint-disable-line
  const key = (e: KeyboardEvent) => {
    const ctrl = e.ctrlKey || e.metaKey
    const move = (by: number) => {
      const i = Math.max(0, Math.min(items.length - 1, (sel?.b ?? -1) + by))
      setSel((o) => (e.shiftKey && o ? { ...o, b: i } : { a: i, b: i }))
      reveal(i)
    }
    if (e.key === 'Delete' || e.key === 'Backspace') change(chosen(), 1)
    else if (ctrl && e.key.toLowerCase() === 'z') step(e.shiftKey ? 1 : -1)
    else if (ctrl && e.key.toLowerCase() === 'y') step(1)
    else if (e.key === ' ') toggle()
    else if (e.key === 'ArrowRight') move(1)
    else if (e.key === 'ArrowLeft') move(-1)
    else if (e.key === 'ArrowDown') move(10)
    else if (e.key === 'ArrowUp') move(-10)
    else return
    e.preventDefault()
  }
  const some = chosen()
  const file = here(`/api${s.base}/broadcasts/${rec}/audio`)
  const paragraphs = useMemo(() => split(items), [items])

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(18rem,22rem)]">
      <audio ref={sound} preload="metadata" src={edit.clean ? file + '?clean=1' : file} className="hidden" onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} onEnded={() => setPlaying(false)} />
      <Panel title={t('everything_that_was_said')} className="max-lg:order-2">
        <p className="mb-3 text-muted">{t('choose_words_and_take_them_out')}</p>
        <div className="sticky top-15 z-10 -mx-1 mb-4 flex flex-wrap items-center gap-2 bg-surface px-1 py-2" role="toolbar" aria-label={t('edit_from_the_words')}>
          <button type="button" className={btn('soft', true)} onClick={toggle}>
            {playing ? <Pause className="size-4 fill-current" /> : <Play className="size-4 fill-current" />} <span className="max-sm:sr-only">{t(playing ? 'pause' : 'listen')}</span>
          </button>
          <button type="button" className={btn('primary', true)} disabled={!some.some((i) => !off[i])} onClick={() => change(some, 1)}>
            <Scissors className="size-4" /> {t('take_out')}
          </button>
          <button type="button" className={btn('soft', true)} disabled={!some.some((i) => off[i])} onClick={() => change(some, 0)}>
            {t('put_back')}
          </button>
          <IconButton label={t('undo')} disabled={!steps.at} onClick={() => step(-1)}>
            <Undo2 className="size-5" />
          </IconButton>
          <IconButton label={t('redo')} disabled={steps.at >= steps.list.length - 1} onClick={() => step(1)}>
            <Redo2 className="size-5" />
          </IconButton>
        </div>
        {!items.length ? (
          <p className="text-muted">{t('no_words_in_this_recording')}</p>
        ) : (
          <div
            ref={box}
            role="textbox"
            aria-readonly
            aria-multiline
            aria-label={t('everything_that_was_said')}
            tabIndex={0}
            className="grid max-h-[68vh] gap-3 overflow-y-auto pr-1 select-none"
            onPointerDown={down}
            onPointerOver={over}
            onDoubleClick={(e) => at(e) >= 0 && play(items[at(e)].from)}
            onKeyDown={key}
          >
            {paragraphs.map(([a, b]) => (
              <Paragraph key={a} items={items} a={a} b={b} off={off.subarray(a, b).join('')} from={sel ? Math.max(low(sel), a) : -1} to={sel ? Math.min(high(sel), b - 1) : -2} now={now >= a && now < b ? now : -1} />
            ))}
          </div>
        )}
      </Panel>
      {/* On a phone: what works by itself, the text, then the copy made from it. */}
      <div className="grid gap-6 max-lg:contents lg:sticky lg:top-20">
        <Panel title={t('all_at_once')} className="max-lg:order-1">
          <div className="grid gap-2">
            <Button icon={<Music className="size-4" />} onClick={() => all(songs(items))}>
              {t('take_out_the_songs')}
            </Button>
            <Button onClick={() => all(pauses(items))}>{t('shorten_the_pauses')}</Button>
            <Button onClick={() => all(hesitations(items))}>{t('take_out_the_hesitations')}</Button>
          </div>
        </Panel>
        <Panel title={t('the_edited_copy')} className="max-lg:order-3">
          <div className="grid gap-4">
            <p className="text-lg font-bold tabular-nums">
              {clock(Math.max(0, x.length - gone))} <span className="text-base font-normal text-muted">{t('of_length', { length: clock(x.length) })}</span>
            </p>
            <p className="text-muted">{t('the_recording_stays_as_it_is')}</p>
            {edit.state.status === 'error' && <ErrorBox error={new Error(edit.state.error)} />}
            {making ? (
              <div className="grid gap-2">
                <Meter value={edit.state.progress} max={1} label={t('making_the_copy')} progress />
                <p className="text-muted">
                  {t('making_the_copy')} {Math.round(edit.state.progress * 100)}%
                </p>
              </div>
            ) : (
              <Button
                variant="primary"
                icon={<Scissors className="size-4" />}
                busy={busy === 'save'}
                disabled={!cuts.length || (!changed && edit.ready)}
                onClick={() =>
                  run('save', async () => {
                    await api.put(`${s.base}/broadcasts/${rec}/edit`, { cuts })
                    sound.current?.pause()
                    again()
                  })
                }
              >
                {t('make_the_copy')}
              </Button>
            )}
            {edit.ready && !making && (
              <div className="grid gap-3 border-t border-line/60 pt-4">
                <audio controls preload="none" src={`${file}?edited=1&v=${edit.size}`} className="w-full" />
                <div className="flex flex-wrap gap-2">
                  <a className={btn('soft', true)} href={`${file}?edited=1&download=1`} download>
                    <Download className="size-4" /> {t('download')} ({bytes(edit.size)})
                  </a>
                  <button
                    type="button"
                    className={btn('plain', true)}
                    disabled={!!busy}
                    onClick={async () => {
                      if (!(await confirm({ title: t('delete_the_edited_copy'), body: t('the_recording_stays'), action: t('delete'), danger: true }))) return
                      void run('del', async () => {
                        await api.del(`${s.base}/broadcasts/${rec}/edit`)
                        again()
                      }, t('edited_copy_deleted'))
                    }}
                  >
                    <Trash2 className="size-4" /> {t('delete')}
                  </button>
                </div>
                {edit.episode ? (
                  <Button
                    busy={busy === 'episode'}
                    onClick={() =>
                      run(
                        'episode',
                        async () => {
                          await api.post(`${s.base}/broadcasts/${rec}/edit/episode`)
                          await qc.invalidateQueries({ queryKey: [s.id, 'episodes'] })
                        },
                        t('the_episode_has_the_edited_copy'),
                      )
                    }
                  >
                    {t('put_it_in_the_episode')}
                  </Button>
                ) : (
                  <Button icon={<PodcastIcon className="size-4" />} onClick={() => setPublish(true)}>
                    {t('publish_as_an_episode')}
                  </Button>
                )}
              </div>
            )}
          </div>
        </Panel>
      </div>
      {publish && <Publish l={{ id: rec, ...show }} onClose={() => (setPublish(false), again())} />}
    </div>
  )
}

/** Where each paragraph starts and ends. */
function split(items: Item[]): [number, number][] {
  const out: [number, number][] = []
  let a = 0
  for (let i = 0; i < items.length; i++) {
    const x = items[i]
    const next = items[i + 1]
    if (!next || x.kind === 'gap' || next.kind === 'gap' || (i - a > 40 && /[.?!…。？！]$/.test(x.text)) || i - a > 90) {
      out.push([a, i + 1])
      a = i + 1
    }
  }
  return out
}

const Paragraph = memo(function Paragraph({ items, a, b, off, from, to, now }: { items: Item[]; a: number; b: number; off: string; from: number; to: number; now: number }) {
  const name = useCallback((x: Item) => (x.kind === 'gap' ? t('without_words_for', { time: clock(x.to - x.from) }) : `${dec(x.to - x.from)} s`), [])
  return (
    <div className="grid grid-cols-[3.5rem_minmax(0,1fr)] gap-3 [contain-intrinsic-size:auto_6rem] [content-visibility:auto]">
      <span className="pt-1 text-sm text-muted tabular-nums">{clock(items[a].from)}</span>
      <p className="leading-loose">
        {items.slice(a, b).map((x, k) => {
          const i = a + k
          const cut = off[k] === '1'
          const on = i >= from && i <= to
          return (
            <span
              key={i}
              data-i={i}
              className={cx(
                'inline-block max-w-full cursor-pointer leading-normal break-words py-0.5',
                x.kind === 'word' ? 'px-[0.15em]' : 'mx-1 rounded-full border border-dashed border-line px-2.5 text-sm text-muted',
                cut && 'text-muted line-through decoration-2 opacity-60',
                x.music && x.kind === 'word' && !cut && 'text-muted italic',
                on ? 'bg-brand-soft' : 'hover:bg-sunken',
                i === now && 'underline decoration-2 underline-offset-4',
              )}
            >
              {x.kind === 'word' ? x.text : name(x)}
            </span>
          )
        })}
      </p>
    </div>
  )
})
