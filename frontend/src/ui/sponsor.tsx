import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Download, Link2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qs } from '@/lib/api'
import { addDays, ago, clock, date, dateTime, day, fromHhmm, hhmm, int, isoDay } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useAsks } from '@/lib/sponsor'
import type { Ask, Plan, StationAsk } from '@/lib/sponsor'
import { useStation } from '@/lib/station'
import type { Campaign, CampaignReport } from '@/lib/types'
import { Button, CopyText, Dialog, ErrorBox, Field, Fold, FormDialog, Input, Loading, NumberInput, Panel, Switch, Table, Tag, Textarea, btn, confirm, useAction } from '.'
import { DayButtons, slotText } from './schedule-editor'

const noon = (d: string) => day(d + 'T12:00')
export const allDay = (x: { start_time: number; end_time: number }) => x.start_time === x.end_time
export const period = (x: Partial<Plan>) => (x.start_date && x.end_date ? t('from_start_date_to_end_date', { start_date: noon(x.start_date), end_date: noon(x.end_date) }) : x.start_date ? t('from_start_date', { start_date: noon(x.start_date) }) : x.end_date ? t('until_end_date', { end_date: noon(x.end_date) }) : '')
export const when = (x: Plan) => `${plural(x.per_day, 'n_times_a_day')}, ${allDay(x) ? (x.days?.length ? slotText({ ...x, start_time: 0, end_time: 2359, start_date: '', end_date: '', loop_once: false } as never) : t('every_day_all_day')) : slotText({ ...x, start_date: '', end_date: '', loop_once: false } as never)}`
const planText = (x: Plan) => [when(x), period(x)].filter(Boolean).join(', ')

/** How many times a day, which days, at what hours and for how long. */
export function PlanFields({ value: v, onChange }: { value: Plan; onChange: (p: Partial<Plan>) => void }) {
  const all = allDay(v)
  return (
    <>
      <Field label={t('times_a_day')} help={t('spread_over_the_hours')} className="max-w-64">
        <NumberInput required min={1} max={200} value={v.per_day} onValue={(x) => onChange({ per_day: x ?? 0 })} />
      </Field>
      <div className="grid gap-3">
        <span className="text-sm font-semibold">{t('when')}</span>
        <DayButtons days={v.days ?? []} onChange={(days) => onChange({ days })} />
        <Switch checked={all} onChange={(x) => onChange({ start_time: x ? 0 : 700, end_time: x ? 0 : 2000 })} label={t('at_any_time_of_the_day')} />
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          {!all && (
            <>
              <Field label={t('from_time')}>
                <Input type="time" required value={hhmm(v.start_time)} onChange={(e) => onChange({ start_time: fromHhmm(e.target.value) })} />
              </Field>
              <Field label={t('to_time')}>
                <Input type="time" required value={hhmm(v.end_time)} onChange={(e) => onChange({ end_time: fromHhmm(e.target.value) })} />
              </Field>
            </>
          )}
          <Field label={t('from_the_day')}>
            <Input type="date" value={v.start_date} onChange={(e) => onChange({ start_date: e.target.value })} />
          </Field>
          <Field label={t('to_the_day')}>
            <Input type="date" value={v.end_date} onChange={(e) => onChange({ end_date: e.target.value })} />
          </Field>
        </div>
      </div>
    </>
  )
}

/** When a sponsor went on air and how many people were listening. The address is the one of the station, or that of the sponsor. */
export function ReportView({ path, tz, csv }: { path: string; tz?: string; csv?: boolean }) {
  const [from, setFrom] = useState(isoDay(addDays(new Date(), -29)))
  const [to, setTo] = useState(isoDay(new Date()))
  const url = path + qs({ from, to })
  const q = useQuery({ queryKey: ['report', path, from, to], enabled: !!from && !!to, queryFn: () => api.get<CampaignReport>(url) })
  const max = Math.max(1, ...(q.data?.days ?? []).map((d) => d.plays))
  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="grid max-w-md flex-1 grid-cols-2 gap-4">
          <Field label={t('from_the_day')}>
            <Input type="date" required value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={t('to_the_day')}>
            <Input type="date" required value={to} min={from} onChange={(e) => setTo(e.target.value)} />
          </Field>
        </div>
        {csv && (
          <a className={btn('soft')} href={`/api${url}&format=csv`}>
            <Download className="size-4" />
            {t('download_csv')}
          </a>
        )}
      </div>
      {q.error && !q.data ? (
        <ErrorBox error={q.error} />
      ) : !q.data ? (
        <Loading />
      ) : !q.data.total ? (
        <p className="text-muted">{t('it_did_not_play_in_these_days')}</p>
      ) : (
        <>
          <p className="wide text-xl leading-snug font-semibold">
            {plural(q.data.total, 'n_times_on_air')}, {plural(q.data.heard, 'heard_n_times')}
          </p>
          <Table head={[t('day'), t('on_air_times'), { label: t('listeners'), className: 'text-right' }]}>
            {q.data.days.map((d) => (
              <tr key={d.day}>
                <td className="whitespace-nowrap">{date(d.day + 'T12:00', { weekday: 'short', day: 'numeric', month: 'short' })}</td>
                <td className="w-full">
                  <span className="flex items-center gap-2">
                    <span className="h-3 rounded-r-[4px] bg-brand" style={{ width: `${(d.plays / max) * 80}%` }} />
                    <span className="num text-sm">{d.plays}</span>
                  </span>
                </td>
                <td className="num text-right">{int(d.listeners)}</td>
              </tr>
            ))}
          </Table>
          {!!q.data.areas?.length && (
            <Table head={[t('area'), { label: t('listeners'), className: 'text-right' }]}>
              {q.data.areas.map((a) => (
                <tr key={a.name}>
                  <td className="w-full font-semibold">{a.name}</td>
                  <td className="num text-right">{int(a.heard)}</td>
                </tr>
              ))}
            </Table>
          )}
          <details>
            <summary className="cursor-pointer text-sm font-semibold">{t('every_time_one_by_one')}</summary>
            <ul className="mt-2 text-sm">
              {q.data.plays.map((p, i) => (
                <li key={i} className="flex flex-wrap justify-between gap-x-4 border-t border-line/60 py-2">
                  <span className="num">{dateTime(p.at, tz)}</span>
                  <span className="min-w-0 flex-1 truncate">{p.title}</span>
                  <span className="text-muted">{plural(p.listeners, 'n_listeners')}</span>
                </li>
              ))}
            </ul>
          </details>
        </>
      )}
    </div>
  )
}

/** What is asked, in words. */
export const AskText = ({ x, now }: { x: Ask; now?: Plan | null }) =>
  x.plan ? (
    <div className="grid gap-0.5 text-sm">
      <p className="font-semibold">{t('days_and_hours')}</p>
      <p>{planText(x.plan)}</p>
      {now && <p className="text-muted">{t('now_it_is_plan', { plan: planText(now) })}</p>}
    </div>
  ) : (
    <div className="grid gap-0.5 text-sm">
      <p className="font-semibold wrap-anywhere">{x.name}</p>
      <p className="text-muted">
        {clock(x.length)}, {x.instead ? t('instead_of_what_plays_now') : t('together_with_what_plays_now')}
      </p>
    </div>
  )

/** What the sponsors sent from their page: nothing of it is on air until somebody here says yes. */
export function SponsorAsks() {
  const s = useStation()
  const qc = useQueryClient()
  const a = useAsks()
  const [say, setSay] = useState<{ x: StationAsk; yes: boolean } | null>(null)
  const [answer, setAnswer] = useState('')
  const [instead, setInstead] = useState(false)
  const open = (x: StationAsk, yes: boolean) => (setAnswer(''), setInstead(x.instead), setSay({ x, yes }))
  if (!a || (!a.waiting.length && !a.answered.length)) return null
  return (
    <div className="mb-5 grid gap-4">
      {!!a.waiting.length && (
        <Panel title={t('the_sponsors_wait_for_your_yes')} flush>
          <ul>
            {a.waiting.map((x) => (
              <li key={x.id} className="grid gap-3 border-b border-line/60 px-5 py-4 last:border-0">
                <p className="text-note text-muted">{t('name_when', { name: x.sponsor, when: ago(x.created_at) })}</p>
                <AskText x={x} now={x.now} />
                {x.note && <p className="text-sm whitespace-pre-line wrap-anywhere">{t('quoted_text', { text: x.note })}</p>}
                {!x.plan && <audio controls preload="none" aria-label={t('listen_to_name', { name: x.name })} src={`/api${s.base}/sponsor-asks/${x.id}/audio`} className="w-full max-w-md" />}
                <div className="flex flex-wrap gap-2">
                  <Button variant="primary" small icon={<Check className="size-4" />} onClick={() => open(x, true)}>
                    {t('say_yes')}
                  </Button>
                  <Button small icon={<X className="size-4" />} onClick={() => open(x, false)}>
                    {t('say_no')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {!!a.answered.length && (
        <Fold title={t('answers_given_to_the_sponsors')}>
          <ul className="-mx-4">
            {a.answered.map((x) => (
              <li key={x.id} className="grid gap-1 border-b border-line/60 px-4 py-3 last:border-0">
                <p className="flex flex-wrap items-center gap-2 text-note text-muted">
                  <Tag tone={x.state === 'yes' ? 'ok' : 'neutral'}>{x.state === 'yes' ? t('answered_yes') : t('answered_no')}</Tag>
                  {x.sponsor}, {t('name_when', { name: x.answered_by ?? '', when: ago(x.answered_at!) })}
                </p>
                <AskText x={x} />
                {x.answer && <p className="text-sm whitespace-pre-line wrap-anywhere">{t('quoted_text', { text: x.answer })}</p>}
              </li>
            ))}
          </ul>
        </Fold>
      )}
      {say && (
        <FormDialog
          open
          size="sm"
          title={say.yes ? t('say_yes_to_name', { name: say.x.sponsor }) : t('say_no_to_name', { name: say.x.sponsor })}
          action={say.yes ? t('say_yes') : t('say_no')}
          onClose={() => setSay(null)}
          onSubmit={async () => {
            await api.post(`${s.base}/sponsor-asks/${say.x.id}/answer`, { yes: say.yes, answer, instead })
            await Promise.all(['sponsor-asks', 'campaigns', 'media'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
            setSay(null)
          }}
        >
          <AskText x={say.x} now={say.x.now} />
          <p className="text-sm text-muted">{say.yes ? (say.x.plan ? t('from_now_it_follows_these_days') : t('it_goes_in_your_music_and_on_air')) : say.x.plan ? t('nothing_changes') : t('the_recording_is_deleted')}</p>
          {say.yes && !say.x.plan && <Switch checked={instead} onChange={setInstead} label={t('instead_of_what_plays_now')} />}
          <Field label={t('a_few_words_if_you_want')} help={t('the_sponsor_reads_them')}>
            <Textarea rows={3} maxLength={1000} value={answer} onChange={(e) => setAnswer(e.target.value)} />
          </Field>
        </FormDialog>
      )}
    </div>
  )
}

interface Door {
  url: string
  mail: string
  seen_at: string | null
  mail_ready: boolean
}
/** The address a sponsor opens by themselves. */
export function SponsorDoor({ x, onClose }: { x: Campaign; onClose: () => void }) {
  const s = useStation()
  const url = `${s.base}/campaigns/${x.id}/page`
  const q = useQuery({ queryKey: [s.id, 'sponsor-page', x.id], queryFn: () => api.get<Door>(url) })
  const [d, setD] = useState<Door | null>(null)
  const [mail, setMail] = useState('')
  const { run, busy } = useAction()
  const take = (v: Door) => (setD(v), setMail(v.mail))
  useEffect(() => void (q.data && take(q.data)), [q.data])
  const address = d && (d.url.startsWith('http') ? d.url : location.origin + d.url)
  return (
    <Dialog open onClose={onClose} title={t('the_page_of_name', { name: x.name })} footer={<Button onClick={onClose}>{t('close')}</Button>}>
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !d ? (
        <Loading />
      ) : (
        <div className="grid gap-5">
          <p className="text-sm leading-relaxed">{t('from_there_they_send_and_ask')}</p>
          {d.url ? (
            <div className="grid gap-2">
              <CopyText text={address!} label={t('copy_the_address')} />
              <p className="text-note text-muted">
                {t('whoever_has_the_address_gets_in')} {d.seen_at ? t('opened_last_when', { when: ago(d.seen_at) }) : t('nobody_opened_it_yet')}
              </p>
              <div className="flex flex-wrap gap-2">
                <Button small busy={busy === 'new'} onClick={async () => (await confirm({ title: t('change_the_address_question'), body: t('the_old_address_stops_working'), action: t('change_the_address') })) && run('new', () => api.post<Door>(url).then(take))}>
                  {t('change_the_address')}
                </Button>
                <Button small busy={busy === 'off'} onClick={async () => (await confirm({ title: t('close_the_page_question'), body: t('the_old_address_stops_working'), action: t('close_the_page'), danger: true })) && run('off', () => api.del(url).then((v) => take(v as Door)))}>
                  {t('close_the_page')}
                </Button>
              </div>
            </div>
          ) : (
            <div>
              <Button variant="primary" busy={busy === 'new'} icon={<Link2 className="size-4" />} onClick={() => void run('new', () => api.post<Door>(url).then(take))}>
                {t('open_the_page')}
              </Button>
            </div>
          )}
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              void run('mail', () => api.put<Door>(url, { mail }).then(take), t('saved'))
            }}
          >
            <Field label={t('email_for_the_answers')} help={d.mail_ready ? t('without_it_they_read_them_on_the_page') : t('this_server_sends_no_email_yet')} className="min-w-56 flex-1">
              <Input type="email" value={mail} onChange={(e) => setMail(e.target.value)} />
            </Field>
            <Button type="submit" busy={busy === 'mail'} disabled={mail === d.mail} className="mb-6">
              {t('save')}
            </Button>
          </form>
        </div>
      )}
    </Dialog>
  )
}
