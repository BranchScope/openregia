import { useQuery } from '@tanstack/react-query'
import { Blocks, Play, Settings2, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, hourSec } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useMe } from '@/lib/station'
import { Button, Checkbox, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, Loading, Notice, NumberInput, Page, Select, Switch, Tag, confirm, toast, useAction } from '@/ui'

interface Setting {
  key: string
  label: string
  type: 'text' | 'number' | 'secret' | 'yes'
  default: string
  help: string
}
interface Extension {
  id: number
  about: { name: string; version: string; description: string; author: string; home: string; hosts: string[] | null; minutes: number; when: string[] | null; settings: Setting[] | null; wants: { reads: boolean } }
  /** The names of the permissions that it asks for, and of what makes it start. */
  asks: string[]
  starts: string[]
  /** Nobody has said yes yet to all that it asks for. */
  waits: boolean
  stations: number[] | null
  is_enabled: boolean
  settings: Record<string, string>
  by: string | null
  last_run: string | null
  last_error: string
}
interface Line {
  at: string
  station_id: number
  text: string
  error: boolean
}

/** Small programs written by others: each does only what it was allowed to do. */
export function ExtensionsPage() {
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['extensions'], queryFn: () => api.get<Extension[]>('/extensions'), refetchInterval: 15_000 })
  const [open, setOpen] = useState<Extension | null>(null)
  const list = q.data ?? []
  const install = ([f]: File[]) =>
    run('new', async () => {
      const x = await api.upload<Extension>('/extensions', f)
      await q.refetch()
      if (x.waits) setOpen(x)
      else toast(t('name_version_is_installed', { name: x.about.name, version: x.about.version }))
    })
  const pick = (
    <FilePick accept=".zip,application/zip" onFiles={install}>
      <Upload className="size-4" />
      {t('install_from_a_file')}
    </FilePick>
  )
  return (
    <Page title={t('extensions')} intro={t('small_programs_that_add_what_openregia')} actions={list.length > 0 && pick}>
      {busy === 'new' && <Loading rows={1} />}
      {!q.data ? (
        q.error ? (
          <ErrorBox error={q.error} />
        ) : (
          <Loading />
        )
      ) : !list.length ? (
        <Empty icon={<Blocks />} title={t('no_extensions')} action={pick}>
          {t('an_extension_sees_and_does_only')}
        </Empty>
      ) : (
        <div className="grid gap-6">
          {list.map((x) => (
            <One key={x.id} x={x} edit={() => setOpen(x)} again={q.refetch} />
          ))}
        </div>
      )}
      {open && <Form x={open} onClose={() => setOpen(null)} again={q.refetch} />}
    </Page>
  )
}

function One({ x, edit, again }: { x: Extension; edit: () => void; again: () => Promise<unknown> }) {
  const { run, busy } = useAction()
  const stations = useMe().data!.stations
  const mine = stations.filter((s) => !x.stations?.length || x.stations.includes(s.id))
  const [at, setAt] = useState(0)
  const station = mine.some((s) => s.id === at) ? at : mine[0]?.id
  const log = useQuery({ queryKey: ['extensions', x.id, 'log'], queryFn: () => api.get<Line[]>(`/extensions/${x.id}/log`), refetchInterval: 15_000 })
  const lines = [...(log.data ?? [])].reverse().slice(0, 50)
  const a = x.about
  return (
    <section className="grid gap-3 border-t border-line pt-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid max-w-[70ch] gap-1">
          <h2 className="flex flex-wrap items-center gap-2 text-base font-bold">
            {a.name} <span className="text-note font-normal text-muted">{a.version}</span>
            {x.waits ? <Tag tone="amber">{t('waits_for_your_yes')}</Tag> : !x.is_enabled && <Tag>{t('off')}</Tag>}
          </h2>
          {a.description && <p className="text-sm">{a.description}</p>}
          <p className="text-note text-muted">
            {[a.author, x.is_enabled && (x.stations?.length ? mine.map((s) => s.name).join(', ') : t('all_stations')), x.last_run && t('last_time_when', { when: ago(x.last_run) })].filter(Boolean).join(' · ')}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {!x.waits && mine.length > 1 && (
            <Select aria-label={t('station')} value={station} onChange={(e) => setAt(Number(e.target.value))}>
              {mine.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </Select>
          )}
          {!x.waits && station && (
            <Button
              small
              icon={<Play className="size-4" />}
              busy={busy === 'run'}
              onClick={async () => {
                await run('run', () => api.post(`/extensions/${x.id}/run`, { station_id: station }))
                await Promise.all([log.refetch(), again()])
              }}
            >
              {t('run_it_now')}
            </Button>
          )}
          <Button small icon={<Settings2 className="size-4" />} onClick={edit}>
            {x.waits ? t('what_it_asks_for') : t('settings')}
          </Button>
          <IconButton
            label={t('delete_name', { name: a.name })}
            onClick={async () => {
              if (await confirm({ title: t('delete_name_question', { name: a.name }), body: t('its_settings_go_with_it_what'), action: t('delete'), danger: true })) await run('del', () => api.del(`/extensions/${x.id}`).then(again))
            }}
          >
            <Trash2 className="size-4" />
          </IconButton>
        </div>
      </div>
      {x.last_error && <Notice tone="lamp">{x.last_error}</Notice>}
      {lines.length > 0 && (
        <ol aria-label={t('what_it_has_written')} className="max-h-56 overflow-y-auto rounded-ctl bg-sunken px-4 py-2 text-note leading-relaxed">
          {lines.map((l, i) => (
            <li key={i} className={l.error ? 'text-lamp' : undefined}>
              <span className="num text-muted">{hourSec(l.at)}</span> {mine.length > 1 && <span className="text-muted">{stations.find((s) => s.id === l.station_id)?.name} </span>}
              {l.text}
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

function Form({ x, onClose, again }: { x: Extension; onClose: () => void; again: () => Promise<unknown> }) {
  const stations = useMe().data!.stations
  const a = x.about
  const fields = a.settings ?? []
  const [on, setOn] = useState(x.is_enabled || x.waits)
  const [all, setAll] = useState(!x.stations?.length)
  const [some, setSome] = useState(x.stations ?? [])
  const [v, setV] = useState<Record<string, string>>({ ...Object.fromEntries(fields.filter((f) => f.type !== 'secret').map((f) => [f.key, f.default])), ...x.settings })
  const set = (k: string, s: string) => setV({ ...v, [k]: s })
  const starts = [...x.starts, a.minutes > 0 && t('every_n_minutes', { n: a.minutes }), a.when?.includes('button') && t('when_you_press_the_button')].filter(Boolean) as string[]
  return (
    <FormDialog
      open
      title={`${a.name} ${a.version}`}
      action={x.waits ? t('allow_and_save') : t('save')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`/extensions/${x.id}`, { is_enabled: on, stations: all ? [] : some, settings: v, agreed: x.waits ? a.version : '' })
        await again()
        onClose()
      }}
    >
      {a.description && <p className="text-sm">{a.description}</p>}
      <dl className="grid gap-3 rounded-ctl bg-sunken px-4 py-3 text-sm">
        <Asked title={t('what_it_may_do')} list={x.asks.length ? x.asks : [t('nothing_it_only_sees_what_is')]} note={a.wants.reads && x.asks.length ? t('it_only_reads_and_changes_nothing') : undefined} />
        <Asked title={t('who_it_speaks_with')} list={a.hosts?.length ? a.hosts : [t('nobody_outside_this_server')]} />
        <Asked title={t('when_it_starts')} list={starts} />
      </dl>
      {x.waits && <p className="text-note text-muted">{t('it_works_in_your_name_and')}</p>}
      <Switch checked={on} onChange={setOn} label={t('on')} help={t('off_it_starts_only_with_the')} />
      {stations.length > 1 && (
        <fieldset className="grid gap-1">
          <legend className="mb-1 text-sm font-semibold">{t('where_it_works')}</legend>
          <Checkbox checked={all} onChange={setAll} label={t('all_stations')} />
          {!all && stations.map((s) => <Checkbox key={s.id} checked={some.includes(s.id)} onChange={(y) => setSome(y ? [...some, s.id] : some.filter((i) => i !== s.id))} label={s.name} />)}
        </fieldset>
      )}
      {fields.map((f) =>
        f.type === 'yes' ? (
          <Switch key={f.key} checked={v[f.key] === 'true'} onChange={(y) => set(f.key, String(y))} label={f.label} help={f.help} />
        ) : (
          <Field key={f.key} label={f.label} help={f.help}>
            {f.type === 'number' ? (
              <NumberInput step="any" value={v[f.key] ? Number(v[f.key]) : null} onValue={(n) => set(f.key, n === null ? '' : String(n))} />
            ) : (
              <Input
                type={f.type === 'secret' ? 'password' : 'text'}
                autoComplete="off"
                placeholder={f.type === 'secret' && x.settings[f.key] ? t('leave_empty_to_keep_the_password') : undefined}
                value={f.type === 'secret' && v[f.key] === '•' ? '' : (v[f.key] ?? '')}
                onChange={(e) => set(f.key, e.target.value)}
              />
            )}
          </Field>
        ),
      )}
    </FormDialog>
  )
}

const Asked = ({ title, list, note }: { title: string; list: string[]; note?: string }) => (
  <div>
    <dt className="font-semibold">{title}</dt>
    {list.map((x) => (
      <dd key={x}>{x}</dd>
    ))}
    {note && <dd className="text-note text-muted">{note}</dd>}
  </div>
)
