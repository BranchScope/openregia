import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { instant, wall } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Checkbox, CopyText, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Page, Panel, Switch, Textarea, confirm, useAction, useForm } from '@/ui'
import { PARTS, Parts, Stops, Whole, Works } from '@/ui/how-it-is'
import type { HowItIs, Part, Stop, Work } from '@/ui/how-it-is'

interface Card {
  on: boolean
  hide: string[]
  line: string
  line_at: string | null
  address: string
  silence: boolean
  video: boolean
  view: HowItIs | null
}

/** The page that says to everybody whether the station works: what it speaks of, and what the station writes on it. */
export function StatusPagePage() {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const key = [s.id, 'status-page']
  const q = useQuery({ queryKey: key, refetchInterval: 15_000, queryFn: () => api.get<Card>(s.base + '/status-page') })
  const works = useQuery({ queryKey: [s.id, 'planned-works'], queryFn: () => api.get<Work[]>(s.base + '/planned-works') })
  const [line, setLine] = useState<string | null>(null)
  const [work, setWork] = useState<Partial<Work> | null>(null)
  const [stop, setStop] = useState<Stop | null>(null)
  const d = q.data
  const save = (k: string, x: Partial<Card>, said?: string) => run(k, async () => qc.setQueryData(key, await api.put<Card>(s.base + '/status-page', x)), said)
  const again = () => Promise.all([key, [s.id, 'planned-works']].map((queryKey) => qc.invalidateQueries({ queryKey })))
  const tz = s.overview?.station.timezone
  const fresh = () => {
    const at = Math.ceil(Date.now() / 3_600_000) * 3_600_000
    setWork({ begins: new Date(at + 86_400_000).toISOString(), ends: new Date(at + 90_000_000).toISOString(), parts: ['air', 'page'], text: '' })
  }
  if (!d) return <Page title={t('status_page')} intro={t('status_page_intro')}>{q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading />}</Page>
  const url = new URL(d.address, location.origin).href
  const says = (k: 'sound' | 'video') => (on: boolean) => save(k, { hide: on ? d.hide.filter((x) => x !== k) : [...d.hide, k] })
  const coming = (works.data ?? []).filter((w) => Date.parse(w.ends) > Date.now()).sort((a, b) => Date.parse(a.begins) - Date.parse(b.begins))
  const written = line ?? d.line
  return (
    <Page title={t('status_page')} intro={t('status_page_intro')}>
      <Panel>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
          <Switch checked={d.on} disabled={busy === 'on'} onChange={(on) => save('on', { on })} label={t('status_page_open')} help={t('status_page_open_help')} />
          {d.on && (
            <div className="flex flex-wrap items-end gap-3">
              <div className="grid min-w-0 flex-1 basis-72 gap-1.5">
                <span className="text-sm font-semibold">{t('status_page_address')}</span>
                <CopyText text={url} />
              </div>
              <a href={url} target="_blank" rel="noreferrer" className="inline-flex min-h-10 items-center gap-2 text-sm font-semibold underline underline-offset-4">
                <ExternalLink className="size-4" />
                {t('open_the_status_page')}
              </a>
            </div>
          )}
        </div>
      </Panel>
      {d.on && d.view && (
        <>
          <Whole v={d.view} />
          <Panel title={t('a_line_from_you')}>
            <form
              className="grid gap-3"
              onSubmit={(e) => {
                e.preventDefault()
                void save('line', { line: written }, t('saved')).then(() => setLine(null))
              }}
            >
              <Field label={t('a_line_from_you')} help={t('a_line_from_you_help')}>
                <Textarea rows={2} maxLength={500} placeholder={t('a_line_from_you_example')} value={written} onChange={(e) => setLine(e.target.value)} />
              </Field>
              <div className="flex flex-wrap gap-2">
                <Button type="submit" variant="primary" disabled={written === d.line} busy={busy === 'line'}>
                  {t('save')}
                </Button>
                {d.line && <Button onClick={() => void save('line', { line: '' }, t('saved')).then(() => setLine(null))}>{t('take_it_away')}</Button>}
              </div>
            </form>
          </Panel>
          <Panel
            title={t('planned_maintenance')}
            actions={
              <Button small icon={<Plus className="size-4" />} onClick={fresh}>
                {t('plan_a_maintenance')}
              </Button>
            }
          >
            <div className="grid gap-4">
              <p className="text-sm text-muted">{t('planned_maintenance_help')}</p>
              {!coming.length && <p>{t('nothing_planned')}</p>}
              {coming.map((w) => (
                <div key={w.id} className="flex items-start justify-between gap-3">
                  <Works v={{ ...d.view!, works: [w] }} />
                  <span className="flex shrink-0 gap-1">
                    <IconButton label={t('edit')} onClick={() => setWork(w)}>
                      <Pencil className="size-4" />
                    </IconButton>
                    <IconButton
                      label={t('delete')}
                      onClick={async () => {
                        if (await confirm({ title: t('take_this_maintenance_away'), body: t('people_do_not_read_it_any_more'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/planned-works/${w.id}`).then(again), t('deleted'))
                      }}
                    >
                      <Trash2 className="size-4" />
                    </IconButton>
                  </span>
                </div>
              ))}
            </div>
          </Panel>
          <Panel title={t('what_stopped')}>
            <p className="mb-4 text-sm text-muted">{t('what_stopped_intro')}</p>
            <Stops
              v={d.view}
              act={(x) => (
                <Button small icon={<Pencil className="size-4" />} onClick={() => setStop(x)}>
                  {x.note ? t('edit') : t('write_why')}
                </Button>
              )}
            />
          </Panel>
          <Panel title={t('the_last_ninety_days')}>
            <Parts v={d.view} />
          </Panel>
          <Panel title={t('what_the_page_speaks_of')}>
            <div className="grid gap-3">
              <p className="text-sm text-muted">{t('what_the_page_speaks_of_help')}</p>
              {d.silence ? (
                <Switch checked={!d.hide.includes('sound')} onChange={says('sound')} label={t('whether_there_is_sound')} help={t('whether_there_is_sound_help')} />
              ) : (
                <p className="text-sm">
                  {t('the_silence_alarm_is_off')}{' '}
                  <Link to={s.link('settings')} className="font-semibold underline underline-offset-4">
                    {t('settings')}
                  </Link>
                </p>
              )}
              {d.video && <Switch checked={!d.hide.includes('video')} onChange={says('video')} label={t('how_the_live_video_is_doing')} help={t('how_the_live_video_is_doing_help')} />}
              <p className="text-note text-muted">{d.view.spare ? t('another_server_is_ready') : t('this_page_is_on_the_same_server')}</p>
            </div>
          </Panel>
        </>
      )}
      {work && <WorkForm x={work} tz={tz} onClose={() => setWork(null)} onSaved={again} />}
      {stop && <WhyForm x={stop} onClose={() => setStop(null)} onSaved={again} />}
    </Page>
  )
}

function WorkForm({ x, tz, onClose, onSaved }: { x: Partial<Work>; tz?: string; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm({ parts: [] as Part[], ...x })
  const when = (k: 'begins' | 'ends') => ({
    value: wall(new Date(f.v[k]!), tz),
    onChange: (e: { target: { value: string } }) => {
      if (!e.target.value) return
      const at = instant(e.target.value, tz)
      if (k === 'begins') f.set('ends', new Date(+at + Math.max(0, Date.parse(f.v.ends!) - Date.parse(f.v.begins!))).toISOString()) // it lasts as long as before
      f.set(k, at.toISOString())
    },
  })
  return (
    <FormDialog
      open
      title={x.id ? t('planned_maintenance') : t('plan_a_maintenance')}
      onClose={onClose}
      onSubmit={async () => {
        await (x.id ? api.put(`${s.base}/planned-works/${x.id}`, f.v) : api.post(s.base + '/planned-works', f.v))
        await onSaved()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('it_begins')}>
          <Input type="datetime-local" required {...when('begins')} />
        </Field>
        <Field label={t('it_ends')}>
          <Input type="datetime-local" required {...when('ends')} />
        </Field>
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-1.5 text-sm font-semibold">{t('what_may_stop')}</legend>
        {(Object.keys(PARTS) as Part[]).map((p) => (
          <Checkbox key={p} label={PARTS[p]} checked={f.v.parts.includes(p)} onChange={(on) => f.set('parts', on ? [...f.v.parts, p] : f.v.parts.filter((y) => y !== p))} />
        ))}
      </fieldset>
      <Field label={t('why_or_what_changes')}>
        <Textarea rows={3} maxLength={500} {...f.text('text')} />
      </Field>
    </FormDialog>
  )
}

function WhyForm({ x, onClose, onSaved }: { x: Stop; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm({ note: x.note })
  return (
    <FormDialog
      open
      size="sm"
      title={t('write_why')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`${s.base}/status-page/stops/${x.id}`, f.v)
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('write_why')} help={t('write_why_help')}>
        <Textarea rows={3} maxLength={300} {...f.text('note')} />
      </Field>
    </FormDialog>
  )
}
