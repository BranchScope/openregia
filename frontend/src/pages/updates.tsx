import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, RefreshCw } from 'lucide-react'
import { Fragment, type ReactNode, useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { ago, dateTime, day, fromHhmm, hour, showHhmm, timeOfDay } from '@/lib/format'
import { rich, t } from '@/lib/i18n'
import { releaseOf, useStatus } from '@/lib/station'
import { Button, Choice, CopyText, ErrorBox, Field, Loading, Notice, Page, Section, Select, Switch, confirm, useAction } from '@/ui'
import { LogText } from './settings'

interface News {
  version: string
  title: string
  date: string
  notes: string
  url: string
}
export interface Updates {
  version: string
  latest: string
  news: News[]
  checked_at: string | null
  error: string
  way: 'button' | 'command'
  state: '' | 'running' | 'done' | 'failed'
  target: string
  bots: '' | 'running' | 'done' | 'failed' // turning on the container of the voice and of the calls
  http3: '' | 'running' | 'done' | 'failed' // and of that of HTTP/3
  log: string
  night: Night | null
  cuts: boolean // it disconnects whoever is listening or live, this once
  live: string[] // the stations where somebody would notice
}
interface Night {
  version: string
  next: string
  clock: string
  why: string
  refused: boolean
  last: { version: string; from: string; at: string; result: '' | 'heard' | 'silent' | 'back' | 'missing'; silent?: string[] } | null
}
interface Auto {
  update_check: boolean
  auto_update: '' | 'fixes' | 'all'
  auto_update_from: number
  auto_update_to: number
}

/** The little Markdown that the notes of a version use: lists, bold and links. */
function Notes({ text }: { text: string }) {
  const line = (s: string): ReactNode[] =>
    s.split(/(\*\*[^*]+\*\*|!?\[[^\]]*\]\([^)\s]+\))/).map((x, i) => {
      if (/^\*\*/.test(x)) return <strong key={i}>{x.slice(2, -2)}</strong>
      const [, text, href] = /^\[([^\]]*)\]\((https:\/\/[^)]+)\)$/.exec(x) ?? []
      if (href) return <a key={i} className="font-medium text-brand-ink underline" href={href} target="_blank" rel="noreferrer">{text}</a>
      return <Fragment key={i}>{x.replace(/^!?\[([^\]]*)\]\(.*\)$/, (_, w) => (x.startsWith('!') ? '' : w))}</Fragment>
    })
  const lines = text.split('\n').map((x) => x.trim()).filter((x) => x && !/^(!\[|<|#)/.test(x)) // pictures and headings stay on GitHub
  const items = lines.filter((x) => /^[-*] /.test(x))
  return (
    <div lang="en" className="grid gap-2 text-sm">
      {lines.filter((x) => !/^[-*] /.test(x)).map((x, i) => <p key={i}>{line(x)}</p>)}
      <ul className="grid gap-1.5">{items.map((x, i) => <li key={i}>{line(x.slice(2))}</li>)}</ul>
    </div>
  )
}

/** The new versions installed without asking, in the hour with the fewest listeners. */
function AtNight({ u, s, save }: { u: Updates; s: Auto; save: (v: Partial<Auto>) => void }) {
  const n = u.night
  const hours = Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{timeOfDay(h)}</option>)
  const last = n?.last
  const names = last?.silent?.join(', ')
  const next = n ? `${n.next.slice(0, 19)}Z` : '' // as the clock of the server says it, like the hours above
  return (
    <Section title={t('by_itself_at_night')} intro={t('openregia_installs_new_versions_by_itself')}>
      {u.way !== 'button' && (
        <Notice tone={s.auto_update ? 'amber' : 'neutral'}>
          <p>{t('it_needs_the_button_first')}</p>
          <CopyText text="./openregia.sh updates on" />
        </Notice>
      )}
      <Choice
        name="auto_update"
        value={s.auto_update}
        onChange={(v) => save({ auto_update: v })}
        options={[
          { value: '', label: t('never_i_press_the_button') },
          { value: 'fixes', label: t('only_the_fixes'), help: t('from_1_14_0_to_1_14_1') },
          { value: 'all', label: t('fixes_and_new_versions'), help: t('also_from_1_14_to_1_15') },
        ]}
      />
      {s.auto_update && n && (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('not_before')} help={t('the_server_says_it_is_time', { time: showHhmm(fromHhmm(n.clock)) })}>
              <Select value={s.auto_update_from} onChange={(e) => save({ auto_update_from: +e.target.value })}>{hours}</Select>
            </Field>
            <Field label={t('not_after')}>
              <Select value={s.auto_update_to} onChange={(e) => save({ auto_update_to: +e.target.value })}>{hours}</Select>
            </Field>
          </div>
          <p className="text-sm">
            {n.version ? t('version_will_be_installed_when', { version: n.version, when: dateTime(next, 'UTC') }) : t('nothing_to_install_now_it_would_be_at', { time: hour(next, 'UTC') })} {t('it_is_the_hour_with_the_fewest_listeners')}
          </p>
          {n.why && <Notice tone="neutral">{t('last_time_it_waited', { why: n.why })}</Notice>}
          {n.refused && !n.version && <Notice tone="amber">{t('this_version_was_tried_and_stays_out', { version: u.latest })}</Notice>}
        </>
      )}
      {last?.result && last.result !== 'silent' && (
        <p className="text-sm text-muted">
          {last.result === 'heard' ? t('on_date_it_moved_to_version', { date: dateTime(last.at), version: last.version }) : last.result === 'back' ? t('on_date_it_went_back', { date: dateTime(last.at), version: last.version, from: last.from }) : t('on_date_it_could_not_install', { date: dateTime(last.at), version: last.version })}
          {names && <> {t('stations_not_heard', { names })}</>}
        </p>
      )}
    </Section>
  )
}

export function UpdatesPage() {
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [going, setGoing] = useState('') // the version being installed
  const q = useQuery({ queryKey: ['updates'], queryFn: () => api.get<Updates>('/system/updates'), refetchInterval: (x) => (going || x.state.data?.state === 'running' ? 3000 : 60_000), retry: !going })
  const set = useQuery({ queryKey: ['settings'], queryFn: () => api.get<Auto>('/settings') })
  const live = useStatus().data?.version
  const u = q.data
  useEffect(() => {
    if (u?.state === 'running' && !going) setGoing(u.target || u.latest)
    if (going && u && u.version === going) location.reload() // these pages belong to the old version
    if (going && u?.state === 'failed') setGoing('')
  }, [u, going])
  if (!u) return q.error ? <ErrorBox error={q.error} /> : <Loading rows={6} />
  const start = async () => {
    if (!(await confirm({ title: t('update_to_version', { version: u.latest }), body: [t('a_backup_is_saved_first'), u.cuts && t('this_update_disconnects_once'), u.cuts && u.live.length > 0 && t('live_now_names', { names: u.live.join(', ') })].filter(Boolean).join(' '), action: t('update') }))) return
    await run('go', async () => {
      await api.post('/system/updates', { version: u.latest })
      setGoing(u.latest)
    })
  }
  const save = (v: Partial<Auto>) =>
    run('set', async () => {
      await api.put('/settings', v)
      await Promise.all(['settings', 'updates'].map((k) => qc.invalidateQueries({ queryKey: [k] })))
    })
  return (
    <Page
      title={t('updates')}
      intro={rich('this_server_runs_version', { version: <a className="font-semibold text-brand-ink hover:underline" href={releaseOf(live ?? u.version)} target="_blank" rel="noreferrer">OpenRegia {u.version}</a> })}
      actions={
        <Button icon={<RefreshCw className="size-4" />} busy={busy === 'look'} disabled={!!going} onClick={() => run('look', async () => qc.setQueryData(['updates'], await api.post<Updates>('/system/updates/check')))}>
          {t('look_for_updates')}
        </Button>
      }
    >
      {going ? (
        <Notice tone="neutral">
          <p className="font-semibold">{t('updating_to_version', { version: going })}</p>
          <p>{q.error ? t('openregia_is_restarting_with_the_new') : t('the_backup_and_the_download_take')}</p>
        </Notice>
      ) : u.state === 'failed' ? (
        <Notice tone="lamp">
          <p className="font-semibold">{t('the_update_to_version_did_not', { version: u.target })}</p>
          <p>{t('openregia_went_back_to_the_version')}</p>
        </Notice>
      ) : u.error ? (
        <Notice tone="amber">{u.error}</Notice>
      ) : null}
      {(going || u.state === 'failed') && u.log && <LogText text={u.log} follow />}
      {!going && !u.latest && !u.error && <p className="text-muted">{u.checked_at ? t('you_have_the_latest_version_checked', { time: ago(u.checked_at) }) : t('not_checked_yet')}</p>}
      {u.latest && !going && (
        <section className="grid justify-items-start gap-4 rounded-panel border border-line bg-surface p-5">
          <h2 className="text-lg font-bold">{t('version_version_is_out', { version: u.latest })}</h2>
          {u.way === 'button' ? (
            <Button variant="primary" busy={busy === 'go'} icon={<Download className="size-4" />} onClick={start}>
              {t('update')}
            </Button>
          ) : (
            <div className="grid w-full gap-3 text-sm">
              <p>{t('on_the_server_in_the_folder')}</p>
              <CopyText text="./openregia.sh update" />
              <p className="text-muted">{t('to_have_a_button_here_run')}</p>
              <CopyText text="./openregia.sh updates on" />
            </div>
          )}
        </section>
      )}
      {u.news.map((n) => (
        <article key={n.version} className="grid gap-2 border-t border-line pt-4">
          <h2 className="font-bold">
            <a className="hover:underline" href={n.url} target="_blank" rel="noreferrer">{n.title || n.version}</a> <span className="text-sm font-normal text-muted">{day(n.date)}</span>
          </h2>
          <Notes text={n.notes} />
        </article>
      ))}
      {set.data && (
        <Switch
          checked={set.data.update_check || !!set.data.auto_update}
          disabled={!!set.data.auto_update}
          onChange={(v) => save({ update_check: v })}
          label={t('ask_github_once_a_day')}
          help={t('it_says_nothing_about_your_server')}
        />
      )}
      {set.data && <AtNight u={u} s={set.data} save={save} />}
    </Page>
  )
}
