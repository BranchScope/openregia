import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeftRight, BellRing, CalendarPlus, Pin } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import type { BoardItem } from '@/lib/board'
import { ago, dayShort, hourRange } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Streamer, Turn } from '@/lib/types'
import { Button, CopyText, Field, FormDialog, Input, Panel, Select, Tag, Textarea, useAction } from '.'
import { SheetNote, SheetView } from './shift-log'
import type { Sheet } from './shift-log'

export const remindTimes = (now: number): [number, string][] =>
  [...new Set([0, 15, 30, 60, 120, 1440, now])]
    .sort((a, b) => a - b)
    .map((n) => [n, !n ? t('never') : n === 1440 ? t('a_day_before') : n % 60 ? t('n_minutes_before', { n }) : plural(n / 60, 'n_hours_before')])

const When = ({ x, tz }: { x: Turn; tz?: string }) => (
  <p className="num font-semibold">
    {dayShort(x.start, tz)}, {hourRange(x.start, x.end, tz)}
  </p>
)

/** The next shifts of everybody, for who runs the station. */
export function Shifts({ djs }: { djs: Streamer[] }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'shifts'], queryFn: () => api.get<Turn[]>(s.base + '/shifts?days=14') })
  const tz = s.overview?.station.timezone
  if (!q.data?.length) return null
  const give = (id: number, dj: number) => run('g' + id, () => api.post(`${s.base}/shifts/${id}/give`, { dj }).then(() => qc.invalidateQueries({ queryKey: [s.id] })))
  return (
    <Panel title={t('next_shifts')} flush>
      <ul className="max-h-96 overflow-y-auto">
        {q.data.map((x) => (
          <li key={x.dj + x.start} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line/60 px-5 py-2.5 text-sm last:border-0">
            <div className="min-w-0 flex-1 basis-56">
              <When x={x} tz={tz} />
              <p className="text-muted">
                {x.name}
                {x.for && ` (${t('in_place_of_name', { name: x.for })})`}
                {x.note && ` ${t('quoted_text', { text: x.note })}`}
              </p>
            </div>
            {!!x.asking && (
              <>
                <Tag tone="amber">{t('looks_for_somebody')}</Tag>
                {s.can('streamers') && (
                  <Select aria-label={t('choose_who_takes_a_shift')} className="w-auto" disabled={busy === 'g' + x.asking} value="" onChange={(e) => void give(x.asking, Number(e.target.value))}>
                    <option value="">{t('give_it_to')}</option>
                    {djs
                      .filter((d) => d.is_active)
                      .map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.id === x.dj ? t('leave_it_to_name', { name: x.name }) : d.display_name || d.username}
                        </option>
                      ))}
                  </Select>
                )}
              </>
            )}
          </li>
        ))}
      </ul>
    </Panel>
  )
}

interface Mine {
  name: string
  turns: Turn[]
  open: Turn[]
  calendar: string
  bot: string
  connected: boolean
  remind_minutes: number
  timezone: string
  board: BoardItem[]
  sheets: Sheet[]
}
/** The page of a DJ: their shifts, the ones left by the others, the calendar and the reminders. */
export function MyShifts({ short, creds }: { short: string; creds: () => { user: string; password: string } }) {
  const [v, setV] = useState<Mine | null>(null)
  const [ask, setAsk] = useState<Turn | null>(null)
  const [note, setNote] = useState('')
  const [link, setLink] = useState('')
  const [hand, setHand] = useState(false)
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const { run, busy } = useAction()
  const go = (what = '', more: object = {}) => api.post<Mine>(`/public/${short}/studio/shifts${what && '/' + what}`, { ...creds(), ...more }).then(setV)
  if (!v)
    return (
      <div>
        <Button busy={busy === 'open'} icon={<CalendarPlus className="size-4" />} onClick={() => void run('open', () => go())}>
          {t('my_shifts')}
        </Button>
      </div>
    )
  const tz = v.timezone
  const url = location.origin + v.calendar
  return (
    <Panel title={t('shifts_of_name', { name: v.name })} flush>
      <div className="grid gap-3 border-b border-line/60 px-5 py-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">{t('for_this_shift')}</h3>
          <Button small icon={<Pin className="size-4" />} onClick={() => (setNote(''), setHand(true))}>
            {t('leave_word')}
          </Button>
        </div>
        {v.board.length ? (
          v.board.map((x) => (
            <div key={x.id} className="flex flex-wrap items-start gap-3 text-sm">
              <div className="min-w-0 flex-1 basis-56">
                <p className="whitespace-pre-line wrap-anywhere">{x.text}</p>
                <p className="text-note text-muted">
                  {t('name_when', { name: x.by_name, when: ago(x.created_at) })}
                  {x.track && `, ${[x.track.artist, x.track.title].filter(Boolean).join(' – ')}`}
                </p>
              </div>
              <Button small busy={busy === 'b' + x.id} onClick={() => void run('b' + x.id, () => go('done', { id: x.id }))}>
                {t('done')}
              </Button>
            </div>
          ))
        ) : (
          <p className="text-sm text-muted">{t('nobody_left_anything_for_you')}</p>
        )}
      </div>
      {v.sheets.map((x) => (
        <div key={x.id} className="border-b border-line/60 px-5 py-3">
          <SheetView x={x} tz={tz}>
            {x.mine && (
              <Button small onClick={() => setSheet(x)}>
                {x.notes ? t('edit') : t('add_two_lines')}
              </Button>
            )}
          </SheetView>
        </div>
      ))}
      {sheet && <SheetNote x={sheet} save={(note) => go('sheet', { id: sheet.id, note })} onClose={() => setSheet(null)} />}
      {!v.turns.length ? (
        <p className="px-5 pb-4 text-sm text-muted">{t('no_shifts_in_the_next_four_weeks')}</p>
      ) : (
        <ul>
          {v.turns.map((x) => (
            <li key={x.start} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line/60 px-5 py-2.5 text-sm">
              <div className="min-w-0 flex-1 basis-56">
                <When x={x} tz={tz} />
                {x.for && <p className="text-muted">{t('in_place_of_name', { name: x.for })}</p>}
              </div>
              {x.asking ? (
                <>
                  <Tag tone="amber">{t('looks_for_somebody')}</Tag>
                  <Button small busy={busy === 't' + x.asking} onClick={() => void run('t' + x.asking, () => go('take', { id: x.asking }))}>
                    {t('i_can_make_it_after_all')}
                  </Button>
                </>
              ) : (
                !x.for && (
                  <Button small icon={<ArrowLeftRight className="size-4" />} onClick={() => (setNote(''), setAsk(x))}>
                    {t('i_cannot_make_it')}
                  </Button>
                )
              )}
            </li>
          ))}
        </ul>
      )}
      {!!v.open.length && (
        <div className="border-b border-line/60 bg-brand-soft/60 px-5 py-4">
          <p className="mb-2 text-sm font-semibold">{t('who_can_take_these')}</p>
          <ul className="grid gap-3">
            {v.open.map((x) => (
              <li key={x.asking} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
                <div className="min-w-0 flex-1 basis-56">
                  <When x={x} tz={tz} />
                  <p className="text-muted">
                    {x.name}
                    {x.note && ` ${t('quoted_text', { text: x.note })}`}
                  </p>
                </div>
                <Button small variant="primary" busy={busy === 't' + x.asking} onClick={() => void run('t' + x.asking, () => go('take', { id: x.asking }), t('the_shift_is_yours'))}>
                  {t('i_take_it')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="grid gap-5 px-5 py-4 sm:grid-cols-2">
        <div className="grid content-start gap-2">
          <p className="text-sm font-semibold">{t('in_the_calendar_of_your_phone')}</p>
          <a className="inline-flex items-center gap-2 text-sm font-semibold underline underline-offset-4" href={url.replace(/^https?/, 'webcal')}>
            <CalendarPlus className="size-4" /> {t('subscribe_to_the_calendar')}
          </a>
          <CopyText text={url} label={t('copy')} />
          <p className="text-note leading-snug text-muted">{t('keep_this_address_for_yourself')}</p>
        </div>
        {v.bot && (
          <div className="grid content-start gap-2">
            <p className="text-sm font-semibold">{t('reminders_on_telegram')}</p>
            {v.connected ? (
              <>
                <Field label={t('when')}>
                  <Select value={v.remind_minutes} onChange={(e) => void run('r', () => go('remind', { minutes: Number(e.target.value) }))}>
                    {remindTimes(v.remind_minutes).map(([n, l]) => (
                      <option key={n} value={n}>
                        {l}
                      </option>
                    ))}
                  </Select>
                </Field>
                <button type="button" className="justify-self-start text-sm font-semibold underline underline-offset-4" onClick={() => void run('r', () => go('remind', { minutes: -1 }))}>
                  {t('disconnect_telegram')}
                </button>
              </>
            ) : link ? (
              <a className="text-sm font-semibold underline underline-offset-4" href={link} target="_blank" rel="noreferrer" onClick={() => setTimeout(() => void go(), 8000)}>
                {t('open_the_bot_and_press_start')}
              </a>
            ) : (
              <Button
                className="justify-self-start"
                busy={busy === 'tg'}
                icon={<BellRing className="size-4" />}
                onClick={() => void run('tg', () => api.post<{ url: string }>(`/public/${short}/studio/shifts/telegram`, creds()).then((r) => setLink(r.url)))}
              >
                {t('remind_me_on_telegram')}
              </Button>
            )}
            <p className="text-note leading-snug text-muted">{t('requests_of_the_others_arrive_there')}</p>
          </div>
        )}
      </div>
      {ask && (
        <FormDialog
          open
          size="sm"
          title={t('look_for_somebody_in_your_place')}
          action={t('ask_the_others')}
          onClose={() => setAsk(null)}
          onSubmit={async () => {
            await go('ask', { start: ask.start, note })
            setAsk(null)
          }}
        >
          <When x={ask} tz={tz} />
          <Field label={t('a_note_if_you_want')}>
            <Input autoFocus maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} />
          </Field>
          <p className="text-sm text-muted">{t('until_somebody_takes_it_it_stays_yours')}</p>
        </FormDialog>
      )}
      {hand && (
        <FormDialog
          open
          size="sm"
          title={t('for_the_next_shift')}
          action={t('leave_word')}
          onClose={() => setHand(false)}
          onSubmit={async () => {
            await go('hand', { note })
            setHand(false)
          }}
        >
          <Field label={t('text')} help={t('whoever_goes_on_air_next_is_told')}>
            <Textarea autoFocus required rows={4} maxLength={2000} value={note} onChange={(e) => setNote(e.target.value)} />
          </Field>
        </FormDialog>
      )}
    </Panel>
  )
}
