import { useQuery, useQueryClient } from '@tanstack/react-query'
import { NotebookPen, Trash2, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { api } from '@/lib/api'
import { ago, dayShort, hour, hourRange, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { StudioMessage } from '@/lib/types'
import { Button, Field, Fold, FormDialog, IconButton, Loading, Panel, Select, Textarea, confirm, useAction } from '.'

interface Trouble {
  kind: 'cut' | 'silence' | 'engine' | 'plan'
  how?: string
  at: string
  end: string | null
}
/** The sheet of a live show. In the lists the tracks are left out: they come when somebody opens them. */
export interface Sheet {
  id: number
  host: string
  show: string
  started_at: string
  ended_at: string
  played: number
  messages: number
  voices: number
  calls: number
  guests: number
  troubles: Trouble[] | null
  peak: number
  peak_at: string | null
  notes: string
  noted_by: string
  noted_at: string | null
  mine: boolean
  tracks?: { at: string; title: string; artist: string }[]
  marked?: StudioMessage[]
  names?: string[]
}

export const useSheets = (on = true) => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'shift-log'], enabled: on, queryFn: () => api.get<{ days: number; last: Sheet[]; more: boolean }>(s.base + '/shift-log'), staleTime: 60_000 })
}

function trouble(x: Trouble, tz?: string) {
  const long = x.end ? span(Math.max(1, (new Date(x.end).getTime() - new Date(x.at).getTime()) / 1000)) : ''
  const time = hour(x.at, tz)
  if (x.kind === 'plan') return t('at_time_in_its_place_what', { time, what: x.how ?? '' })
  if (x.kind === 'silence') return long ? t('at_time_silence_for_long', { time, long }) : t('at_time_silence', { time })
  if (x.kind === 'engine') return long ? t('at_time_the_audio_engine_stopped_for_long', { time, long }) : t('at_time_the_audio_engine_stopped', { time })
  if (!x.end) return t(x.how === 'kicked' ? 'at_time_somebody_disconnected_it' : 'at_time_it_was_cut_off_for_good', { time })
  return t(x.how === 'engine' ? 'at_time_openregia_started_again_for_long' : 'at_time_it_was_cut_off_for_long', { time, long })
}

/** One sheet, as whoever comes next reads it. */
export function SheetView({ x, tz, load, children }: { x: Sheet; tz?: string; load?: () => Promise<Sheet>; children?: React.ReactNode }) {
  const [open, setOpen] = useState(false)
  const more = useQuery({ queryKey: ['sheet', x.id, x.noted_at], enabled: open && !!load, queryFn: load })
  const d = load ? more.data : x
  const facts = [
    plural(x.played, 'n_tracks'),
    plural(x.messages, 'n_messages') + (x.voices ? ` (${plural(x.voices, 'n_recorded')})` : ''),
    !!x.calls && plural(x.calls, 'n_calls'),
    !!x.guests && plural(x.guests, 'n_guests'),
    !!x.peak && t('at_most_n_listening_at', { n: plural(x.peak, 'n_people'), time: hour(x.peak_at!, tz) }),
  ].filter(Boolean)
  return (
    <div className="grid gap-2 text-sm">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className="font-semibold wrap-anywhere">{x.show && x.show !== x.host ? `${x.host}, ${x.show}` : x.host}</p>
          <p className="num text-note text-muted">
            {dayShort(x.started_at, tz)}, {hourRange(x.started_at, x.ended_at, tz)}
          </p>
        </div>
        {children}
      </div>
      {x.notes && (
        <blockquote className="border-l-2 border-brand pl-3">
          <p className="whitespace-pre-line wrap-anywhere">{x.notes}</p>
          <p className="text-note text-muted">{t('name_when', { name: x.noted_by, when: ago(x.noted_at!) })}</p>
        </blockquote>
      )}
      <p className="text-muted">{facts.join(' · ')}</p>
      {x.troubles?.length ? (
        <ul className="grid gap-1">
          {x.troubles.map((y, i) => (
            <li key={i} className="flex gap-2">
              <TriangleAlert className="mt-0.5 size-4 shrink-0 text-amber" />
              <span className="wrap-anywhere">{trouble(y, tz)}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-muted">{t('nothing_broke')}</p>
      )}
      {(x.played > 0 || x.messages > 0 || x.guests > 0) && (
        <details onToggle={(e) => setOpen(e.currentTarget.open)}>
          <summary className="cursor-pointer py-1 font-semibold">{t('what_went_on_air_and_who_wrote')}</summary>
          {!d ? (
            <Loading rows={2} />
          ) : (
            <div className="grid gap-3 pt-1">
              {!!d.names?.length && <p>{t('guests_names', { names: d.names.join(', ') })}</p>}
              {!!d.marked?.length && (
                <ul className="grid gap-1.5">
                  {d.marked.map((m) => (
                    <li key={m.id} className="wrap-anywhere">
                      <strong>{m.name || t('anonymous')}</strong> {m.text || t('voice')}
                    </li>
                  ))}
                </ul>
              )}
              {!!d.tracks?.length && (
                <ol className="grid gap-1">
                  {d.tracks.map((y, i) => (
                    <li key={i} className="flex gap-3">
                      <span className="num shrink-0 text-muted">{hour(y.at, tz)}</span>
                      <span className="min-w-0 wrap-anywhere">{[y.artist, y.title].filter(Boolean).join(' – ')}</span>
                    </li>
                  ))}
                </ol>
              )}
              {x.played > (d.tracks?.length ?? 0) && <p className="text-muted">{t('and_n_more_tracks', { n: x.played - (d.tracks?.length ?? 0) })}</p>}
            </div>
          )}
        </details>
      )}
    </div>
  )
}

/** Two lines for who comes next. */
export function SheetNote({ x, save, onClose }: { x: Sheet; save: (notes: string) => Promise<unknown>; onClose: () => void }) {
  const [v, setV] = useState(x.notes)
  return (
    <FormDialog open size="sm" onClose={onClose} title={t('two_lines_for_who_comes_next')} onSubmit={() => save(v).then(onClose)}>
      <Field label={t('what_should_they_know')}>
        <Textarea rows={4} maxLength={1000} value={v} onChange={(e) => setV(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

function Row({ x }: { x: Sheet }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const [note, setNote] = useState(false)
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'shift-log'] })
  return (
    <>
      <SheetView x={x} tz={s.overview?.station.timezone} load={() => api.get<Sheet>(`${s.base}/shift-log/${x.id}`)}>
        {s.can('studio') && (
          <IconButton label={x.notes ? t('change_the_words_of_name', { name: x.host }) : t('add_two_lines_to_the_sheet_of_name', { name: x.host })} onClick={() => setNote(true)}>
            <NotebookPen className="size-4" />
          </IconButton>
        )}
        {s.can('profile') && (
          <IconButton
            label={t('delete_the_sheet_of_name', { name: x.host })}
            onClick={async () => {
              if (await confirm({ title: t('delete_this_sheet_question'), body: t('the_recording_of_the_show_stays'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/shift-log/${x.id}`).then(again))
            }}
          >
            <Trash2 className="size-4" />
          </IconButton>
        )}
      </SheetView>
      {note && <SheetNote x={x} save={(notes) => api.put(`${s.base}/shift-log/${x.id}`, { notes }).then(again)} onClose={() => setNote(false)} />}
    </>
  )
}

/** In the Studio: what the last show left. Without the log there is nothing here. */
export function LastSheet() {
  const s = useStation()
  const d = useSheets().data
  const x = d?.last[0]
  const [note, setNote] = useState(false)
  const qc = useQueryClient()
  if (!d?.days || !x || s.overview?.live) return null
  return (
    <Panel title={x.mine ? t('your_last_show') : t('from_who_was_here_before')}>
      <Row x={x} />
      {x.mine && !x.notes && (
        <Button className="mt-3" icon={<NotebookPen className="size-4" />} onClick={() => setNote(true)}>
          {t('two_lines_for_who_comes_next')}
        </Button>
      )}
      {note && <SheetNote x={x} save={(notes) => api.put(`${s.base}/shift-log/${x.id}`, { notes }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'shift-log'] }))} onClose={() => setNote(false)} />}
    </Panel>
  )
}

const KEEP = [7, 30, 90, 365]

/** On the board of the team: the sheets of the last shows, and for how long they are kept. */
export function ShiftLog() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useSheets()
  const [old, setOld] = useState<Sheet[]>([])
  const [more, setMore] = useState<boolean | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const d = q.data
  const can = s.can('profile')
  if (!d || (!d.days && !can)) return null
  const keep = (days: number) =>
    run('keep', async () => {
      await api.put(s.base + '/shift-log', { days })
      await qc.invalidateQueries({ queryKey: [s.id, 'shift-log'] })
      if (!days !== !d?.days) setTimeout(() => box.current?.focus({ preventScroll: true })) // the button that was pressed is not there any more
    })
  const list = [...d.last, ...old.filter((x) => !d.last.some((y) => y.id === x.id))]
  return (
    <Panel title={t('the_log_of_the_shift')}>
      <div ref={box} tabIndex={-1} className="grid gap-4 outline-none">
        <p className="text-sm text-muted">{t('the_log_of_the_shift_help')}</p>
        {!d.days ? (
          <Button className="justify-self-start" icon={<NotebookPen className="size-4" />} busy={!!busy} onClick={() => void keep(30)}>
            {t('write_a_sheet_for_each_show')}
          </Button>
        ) : (
          <>
            {!list.length && <p className="text-sm">{t('the_first_sheet_comes_with_the_next_show')}</p>}
            {!!list.length && (
              <ul className="grid gap-4">
                {list.map((x) => (
                  <li key={x.id} className="border-b border-line/60 pb-4 last:border-0 last:pb-0">
                    <Row x={x} />
                  </li>
                ))}
              </ul>
            )}
            {(more ?? d.more) && (
              <Button
                className="justify-self-start"
                onClick={() =>
                  void run('more', async () => {
                    const r = await api.get<{ last: Sheet[]; more: boolean }>(`${s.base}/shift-log?before=${list[list.length - 1].id}`)
                    setOld((l) => [...l, ...r.last])
                    setMore(r.more)
                  })
                }
              >
                {t('older_ones')}
              </Button>
            )}
            {can && (
              <Fold title={t('how_long_they_are_kept')} note={plural(d.days, 'n_days')}>
                <Field label={t('keep_them_for')} help={t('then_they_are_deleted')}>
                  <Select value={d.days} onChange={(e) => void keep(Number(e.target.value))}>
                    {[...new Set([...KEEP, d.days])]
                      .sort((a, b) => a - b)
                      .map((n) => (
                        <option key={n} value={n}>
                          {plural(n, 'n_days')}
                        </option>
                      ))}
                  </Select>
                </Field>
                <Button className="justify-self-start" onClick={() => void keep(0)}>
                  {t('write_no_more_sheets')}
                </Button>
              </Fold>
            )}
          </>
        )}
      </div>
    </Panel>
  )
}
