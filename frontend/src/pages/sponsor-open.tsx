import { useQuery } from '@tanstack/react-query'
import { CalendarClock, Send, Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { ago, clock } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { Ask, Plan } from '@/lib/sponsor'
import { uploadFile } from '@/lib/upload'
import { readable } from '@/public/color'
import { Button, Empty, ErrorBox, Field, FilePick, FormDialog, Loading, Meter, Panel, Switch, Tag, Textarea, confirm, toast, useAction, useTitle } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { AskText, PlanFields, ReportView, period, when } from '@/ui/sponsor'
import { AUDIO } from './music'

interface Opened {
  station: string
  timezone: string
  branding: { accent: string; logo: string }
  sponsor: string
  is_enabled: boolean
  plan: Plan
  recordings: { title: string; length: number }[]
  today: number
  total: number
  asks: Ask[]
  by_mail: boolean
  most_seconds: number
  most_bytes: number
  most_waiting: number
  kept_days: number
}

const STATE = { draft: t('not_sent_yet'), waiting: t('the_station_has_not_answered_yet'), yes: t('the_station_said_yes'), no: t('the_station_said_no') }

/** The page of a sponsor, behind an address of their own: what plays now, what they ask for, and how it goes. */
export function SponsorPage() {
  const { station, key } = useParams()
  const base = `/public/${station}/sponsor/${key}`
  const q = useQuery({ queryKey: ['sponsor', station, key], retry: false, refetchInterval: 60_000, queryFn: () => api.get<Opened>(base) })
  const { run, busy } = useAction()
  const [plan, setPlan] = useState<Plan | null>(null)
  const [note, setNote] = useState('')
  const [instead, setInstead] = useState(false)
  const [up, setUp] = useState<number | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const d = q.data
  useTitle(d ? `${d.sponsor}, ${d.station}` : '')
  if (q.error && !d) return <main className="mx-auto max-w-xl p-5">{(q.error as { status?: number }).status === 404 ? <Empty as="h1" title={t('this_link_does_not_work_any_more')}>{t('ask_the_station_for_a_new_one')}</Empty> : <ErrorBox error={q.error} retry={q.refetch} />}</main>
  if (!d) return <Loading rows={12} />
  const again = () => q.refetch()
  const draft = d.asks.find((x) => x.state === 'draft')
  const sent = d.asks.filter((x) => x.state !== 'draft')
  const full = d.asks.filter((x) => x.state === 'draft' || x.state === 'waiting').length >= d.most_waiting
  const upload = async ([file]: File[]) => {
    if (file.size > d.most_bytes) return toast(t('the_file_is_larger_than_n_mb', { n: Math.round(d.most_bytes / 1048576) }), 'error')
    setUp(0)
    try {
      if (!(await uploadFile(file, base + '/recording', {}, setUp))) throw new Error(t('upload_failed')) // an empty file
      setNote('')
      setInstead(false)
      await again()
      box.current?.scrollIntoView({ block: 'nearest' })
    } catch (e) {
      toast((e as Error).message, 'error')
    } finally {
      setUp(null)
    }
  }
  const drop = async (x: Ask) => (await confirm({ title: x.plan ? t('take_back_this_request_question') : t('delete_name_question', { name: x.name }), action: x.plan ? t('take_it_back') : t('delete'), danger: true })) && run('d' + x.id, () => api.del(`${base}/asks/${x.id}`).then(again))
  return (
    <main className="mx-auto grid max-w-3xl content-start gap-5 px-4 py-6 sm:px-6 sm:py-8">
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}`}</style>
      <header className="flex items-center gap-4">
        {d.branding.logo && <img src={d.branding.logo} alt="" className="size-14 rounded-ctl object-contain" />}
        <div className="min-w-0">
          <h1 className="wide text-[1.625rem] leading-tight font-extrabold wrap-anywhere">{d.sponsor}</h1>
          <p className="text-muted">{t('your_page_at_station', { station: d.station })}</p>
        </div>
      </header>
      <Panel title={t('what_goes_on_air')}>
        <div className="grid gap-2 text-sm">
          {!d.is_enabled ? <p>{t('at_the_moment_it_is_off')}</p> : !d.recordings.length && <p>{t('there_is_no_recording_yet')}</p>}
          <p>{[when(d.plan), period(d.plan)].filter(Boolean).join(', ')}</p>
          {d.recordings.map((r, i) => (
            <p key={i} className="flex gap-3">
              <span className="min-w-0 truncate font-semibold">{r.title}</span>
              <span className="num text-muted">{clock(r.length)}</span>
            </p>
          ))}
          <p className="text-muted">
            {plural(d.total, 'n_times_on_air')}, {t('n_today', { n: d.today })}
          </p>
        </div>
      </Panel>
      <div ref={box}>
        <Panel title={t('send_a_recording')}>
          {draft ? (
            <form
              className="grid gap-4"
              onSubmit={(e) => {
                e.preventDefault()
                void run('send', () => api.post(base + '/asks', { id: draft.id, note, instead }).then(again), t('the_station_has_it_now'))
              }}
            >
              <p className="text-sm">{t('hear_it_again_then_send_it')}</p>
              <div className="flex flex-wrap items-center gap-3 text-sm">
                <span className="min-w-0 font-semibold wrap-anywhere">{draft.name}</span>
                <span className="num text-muted">{clock(draft.length)}</span>
              </div>
              <audio controls preload="none" aria-label={t('listen_to_name', { name: draft.name })} src={`/api${base}/asks/${draft.id}/audio`} className="w-full max-w-md" />
              {!!d.recordings.length && <Switch checked={instead} onChange={setInstead} label={t('instead_of_what_plays_now')} />}
              <Field label={t('a_note_if_you_want')}>
                <Textarea rows={2} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
              </Field>
              <div className="flex flex-wrap gap-2">
                <Button type="submit" variant="primary" busy={busy === 'send'} icon={<Send className="size-4" />}>
                  {t('send_it_to_the_station')}
                </Button>
                <Button type="button" busy={busy === 'd' + draft.id} icon={<Trash2 className="size-4" />} onClick={() => void drop(draft)}>
                  {t('delete')}
                </Button>
              </div>
            </form>
          ) : (
            <div className="grid justify-items-start gap-3">
              <p className="text-sm text-muted">{t('a_recording_up_to', { minutes: d.most_seconds / 60, mb: Math.round(d.most_bytes / 1048576) })}</p>
              {!full && (
                <FilePick accept={AUDIO} onFiles={(f) => void upload(f)}>
                  <Upload className="size-4" />
                  {up === null ? t('choose_the_recording') : t('uploading')}
                </FilePick>
              )}
              {up !== null && (
                <div className="w-full">
                  <Meter progress value={up} max={1} label={t('uploading')} />
                </div>
              )}
            </div>
          )}
        </Panel>
      </div>
      <Panel title={t('ask_for_days_and_hours')}>
        <div className="grid justify-items-start gap-3">
          <p className="text-sm text-muted">{full ? t('there_are_already_n_requests_waiting', { n: d.most_waiting }) : t('nothing_changes_until_the_station_says_yes')}</p>
          {!full && (
            <Button icon={<CalendarClock className="size-4" />} onClick={() => (setNote(''), setPlan(d.plan))}>
              {t('choose_days_and_hours')}
            </Button>
          )}
        </div>
      </Panel>
      {!!sent.length && (
        <Panel title={t('what_you_asked_for')} flush>
          <ul>
            {sent.map((x) => (
              <li key={x.id} className="grid gap-2 border-b border-line/60 px-5 py-4 last:border-0">
                <p className="flex flex-wrap items-center gap-2 text-note text-muted">
                  <Tag tone={x.state === 'yes' ? 'ok' : x.state === 'waiting' ? 'amber' : 'neutral'}>{STATE[x.state]}</Tag>
                  {ago(x.answered_at ?? x.created_at)}
                </p>
                <AskText x={x} />
                {x.note && <p className="text-sm text-muted wrap-anywhere">{t('quoted_text', { text: x.note })}</p>}
                {x.answer && (
                  <p className="border-l-4 border-brand pl-3 text-sm whitespace-pre-line wrap-anywhere">
                    <span className="font-semibold">{d.station}: </span>
                    {x.answer}
                  </p>
                )}
                {x.state === 'waiting' && (
                  <div className="grid justify-items-start gap-2">
                    {!x.plan && <audio controls preload="none" aria-label={t('listen_to_name', { name: x.name })} src={`/api${base}/asks/${x.id}/audio`} className="w-full max-w-md" />}
                    <Button small busy={busy === 'd' + x.id} onClick={() => void drop(x)}>
                      {t('take_it_back')}
                    </Button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      <Panel title={t('how_it_is_going')}>
        <ReportView path={base + '/report'} tz={d.timezone} csv />
      </Panel>
      <p className="text-note leading-relaxed text-muted">
        {d.by_mail && t('the_answers_arrive_by_email_too')} {t('what_is_kept_of_a_sponsor', { days: d.kept_days })}
      </p>
      <Preferences className="border-t border-line pt-3 text-muted" />
      {plan && (
        <FormDialog
          open
          title={t('choose_days_and_hours')}
          action={t('send_it_to_the_station')}
          onClose={() => setPlan(null)}
          onSubmit={async () => {
            await api.post(base + '/asks', { plan, note })
            await again()
            setPlan(null)
          }}
        >
          <PlanFields value={plan} onChange={(v) => setPlan((o) => ({ ...o!, ...v }))} />
          <Field label={t('a_note_if_you_want')}>
            <Textarea rows={2} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
          </Field>
        </FormDialog>
      )}
    </main>
  )
}
