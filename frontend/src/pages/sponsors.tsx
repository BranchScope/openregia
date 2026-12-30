import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, BadgeEuro, ChartColumn, Download, MoreVertical, Pencil, Plus, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { addDays, clock, date, dateTime, day, fromHhmm, hhmm, int, isoDay } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Campaign, CampaignReport, Media } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Button, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, Loading, Menu, Meter, NumberInput, Page, Panel, Switch, Table, Tag, Textarea, btn, confirm, useAction, useForm } from '@/ui'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { SongPicker, mediaTitle } from '@/ui/song-picker'
import { AUDIO } from './music'

const EMPTY: Partial<Campaign> = { name: '', sector: '', start_date: '', end_date: '', days: [], start_time: 0, end_time: 0, per_day: 6, spots: [], files: [], notes: '', is_enabled: true }

export function SponsorsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'campaigns'], refetchInterval: 60_000, queryFn: () => api.get<Campaign[]>(s.base + '/campaigns') })
  const [edit, setEdit] = useState<Partial<Campaign> | null>(null)
  const [report, setReport] = useState<Campaign | null>(null)
  const can = s.can('playlists')
  const again = () => Promise.all(['campaigns', 'queue'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const today = isoDay(new Date())
  return (
    <Page
      title={t('sponsors')}
      intro={t('sponsors_intro')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
            {t('new_sponsor')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_sponsors_yet')} icon={<BadgeEuro />}>
            {t('add_the_recordings_and_choose')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {q.data.map((x) => {
            const over = !!x.end_date && x.end_date < today
            const soon = !!x.start_date && x.start_date > today
            const on = x.is_enabled && !over && !soon && !!x.files.length
            return (
              <li key={x.id} className="grid content-start gap-3 rounded-panel bg-surface p-5">
                <div className="flex items-start gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="text-lg leading-tight font-bold break-words">{x.name}</p>
                    <p className="text-sm text-muted">{[x.sector, period(x)].filter(Boolean).join(', ')}</p>
                  </div>
                  {!x.is_enabled ? <Tag>{t('off')}</Tag> : over ? <Tag>{t('finished')}</Tag> : soon ? <Tag>{t('not_started_yet')}</Tag> : !x.files.length ? <Tag tone="amber">{t('no_recordings')}</Tag> : <Tag tone="ok">{t('active')}</Tag>}
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('report'), icon: <ChartColumn />, onClick: () => setReport(x) },
                      can && { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                      can && {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_files_stay_in_your_music'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/campaigns/${x.id}`).then(again), t('sponsor_deleted'))
                        },
                      },
                    ]}
                  />
                </div>
                <p className="text-sm">{when(x)}</p>
                {on && <Meter value={x.today} max={x.per_day} progress label={t('played_n_of_max_today', { n: x.today, max: x.per_day })} />}
                <button className="justify-self-start text-sm font-semibold underline underline-offset-4" onClick={() => setReport(x)}>
                  {plural(x.total, 'n_times_on_air')}
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {edit && <SponsorForm x={edit} sectors={[...new Set((q.data ?? []).map((c) => c.sector).filter(Boolean))]} onClose={() => setEdit(null)} onSaved={again} />}
      {report && <Report x={report} onClose={() => setReport(null)} />}
    </Page>
  )
}

const noon = (d: string) => day(d + 'T12:00')
const period = (x: Partial<Campaign>) => (x.start_date && x.end_date ? t('from_start_date_to_end_date', { start_date: noon(x.start_date), end_date: noon(x.end_date) }) : x.start_date ? t('from_start_date', { start_date: noon(x.start_date) }) : x.end_date ? t('until_end_date', { end_date: noon(x.end_date) }) : '')
const allDay = (x: { start_time: number; end_time: number }) => x.start_time === x.end_time
const when = (x: Campaign) => `${plural(x.per_day, 'n_times_a_day')}, ${allDay(x) ? (x.days?.length ? slotText({ ...x, start_time: 0, end_time: 2359, start_date: '', end_date: '', loop_once: false } as never) : t('every_day_all_day')) : slotText({ ...x, start_date: '', end_date: '', loop_once: false } as never)}`

function SponsorForm({ x, sectors, onClose, onSaved }: { x: Partial<Campaign>; sectors: string[]; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const qc = useQueryClient()
  const f = useForm(x)
  const [files, setFiles] = useState(x.files ?? [])
  const [pick, setPick] = useState(false)
  const [left, setLeft] = useState(0)
  const all = allDay(f.v as Campaign)
  const add = (m: { id: number; title: string; length: number }) => setFiles((o) => (o.some((y) => y.id === m.id) ? o : [...o, m]))
  const move = (i: number, d: number) =>
    setFiles((o) => {
      const l = [...o]
      ;[l[i], l[i + d]] = [l[i + d], l[i]]
      return l
    })
  const upload = (list: File[]) => {
    setLeft((n) => n + list.length)
    const done = (r: { media: Media }) => {
      setLeft((n) => Math.max(0, n - 1))
      add({ id: r.media.id, title: mediaTitle(r.media), length: r.media.length })
      void qc.invalidateQueries({ queryKey: [s.id, 'media'] })
    }
    uploadFiles(list.map((file) => ({ file, params: { dir: t('sponsors') } })), s.base + '/media/upload', done)
  }
  return (
    <>
      <FormDialog
        open
        size="lg"
        title={x.id ? t('edit_title', { title: x.name! }) : t('new_sponsor')}
        action={x.id ? t('save') : t('add_the_sponsor')}
        onClose={onClose}
        onSubmit={async () => {
          const body = { ...f.v, spots: files.map((m) => m.id) }
          await (x.id ? api.put(`${s.base}/campaigns/${x.id}`, body) : api.post(s.base + '/campaigns', body))
          await onSaved()
          onClose()
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('name')}>
            <Input autoFocus required {...f.text('name')} />
          </Field>
          <Field label={t('sector')} help={t('two_sponsors_of_the_same_sector')}>
            <Input list="sectors" {...f.text('sector')} />
          </Field>
          <datalist id="sectors">
            {sectors.map((y) => (
              <option key={y} value={y} />
            ))}
          </datalist>
        </div>
        <div className="grid gap-2">
          <span className="text-sm font-semibold">{t('recordings_to_play')}</span>
          {!!files.length && (
            <ul className="rounded-ctl border border-line">
              {files.map((m, i) => (
                <li key={m.id} className="flex items-center gap-2 border-b border-line/60 py-1 pr-1 pl-3 last:border-0">
                  <span className="min-w-0 flex-1 truncate text-sm font-semibold">{m.title}</span>
                  <span className="num text-sm text-muted">{clock(m.length)}</span>
                  {files.length > 1 && (
                    <>
                      <IconButton type="button" label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                        <ArrowUp className="size-4" />
                      </IconButton>
                      <IconButton type="button" label={t('move_down')} disabled={i === files.length - 1} onClick={() => move(i, 1)}>
                        <ArrowDown className="size-4" />
                      </IconButton>
                    </>
                  )}
                  <IconButton type="button" label={t('remove_name', { name: m.title })} onClick={() => setFiles((o) => o.filter((y) => y.id !== m.id))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </li>
              ))}
            </ul>
          )}
          <div className="flex flex-wrap gap-2">
            <FilePick accept={AUDIO} multiple onFiles={upload}>
              <Upload className="size-4" />
              {left ? t('uploading') : t('upload_recordings')}
            </FilePick>
            <Button type="button" onClick={() => setPick(true)}>
              {t('choose_from_your_music')}
            </Button>
          </div>
          <p className="text-note text-muted">{t('with_more_than_one_they_take_turns')}</p>
        </div>
        <Field label={t('times_a_day')} help={t('spread_over_the_hours')} className="max-w-64">
          <NumberInput required min={1} max={200} {...f.num('per_day')} />
        </Field>
        <div className="grid gap-3">
          <span className="text-sm font-semibold">{t('when')}</span>
          <DayButtons days={f.v.days ?? []} onChange={(d) => f.set('days', d)} />
          <Switch checked={all} onChange={(v) => f.setV((o) => ({ ...o, start_time: v ? 0 : 700, end_time: v ? 0 : 2000 }))} label={t('at_any_time_of_the_day')} />
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            {!all && (
              <>
                <Field label={t('from_time')}>
                  <Input type="time" required value={hhmm(f.v.start_time ?? 0)} onChange={(e) => f.set('start_time', fromHhmm(e.target.value))} />
                </Field>
                <Field label={t('to_time')}>
                  <Input type="time" required value={hhmm(f.v.end_time ?? 0)} onChange={(e) => f.set('end_time', fromHhmm(e.target.value))} />
                </Field>
              </>
            )}
            <Field label={t('from_the_day')}>
              <Input type="date" {...f.text('start_date')} />
            </Field>
            <Field label={t('to_the_day')}>
              <Input type="date" {...f.text('end_date')} />
            </Field>
          </div>
        </div>
        <Field label={t('notes')} help={t('only_you_see_them')}>
          <Textarea rows={2} {...f.text('notes')} />
        </Field>
        <Switch {...f.flag('is_enabled')} label={t('active')} />
      </FormDialog>
      {pick && <SongPicker title={t('choose_from_your_music')} onClose={() => setPick(false)} actions={[{ label: t('add'), run: (m) => add({ id: m.id, title: mediaTitle(m), length: m.length }) }]} />}
    </>
  )
}

/** When it went on air and how many people were listening, to hand to the sponsor. */
function Report({ x, onClose }: { x: Campaign; onClose: () => void }) {
  const s = useStation()
  const [from, setFrom] = useState(isoDay(addDays(new Date(), -29)))
  const [to, setTo] = useState(isoDay(new Date()))
  const url = `${s.base}/campaigns/${x.id}/report${qs({ from, to })}`
  const q = useQuery({ queryKey: [s.id, 'campaigns', x.id, 'report', from, to], enabled: !!from && !!to, queryFn: () => api.get<CampaignReport>(url) })
  const tz = s.overview?.station.timezone
  const max = Math.max(1, ...(q.data?.days ?? []).map((d) => d.plays))
  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      title={t('report_for_name', { name: x.name })}
      footer={
        <a className={btn('primary')} href={`/api${url}&format=csv`}>
          <Download className="size-4" />
          {t('download_csv')}
        </a>
      }
    >
      <div className="grid gap-5">
        <div className="grid max-w-md grid-cols-2 gap-4">
          <Field label={t('from_the_day')}>
            <Input type="date" required value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={t('to_the_day')}>
            <Input type="date" required value={to} min={from} onChange={(e) => setTo(e.target.value)} />
          </Field>
        </div>
        {q.error ? (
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
    </Dialog>
  )
}
