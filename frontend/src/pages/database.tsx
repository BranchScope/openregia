import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, dateTime, span } from '@/lib/format'
import { Button, Notice, Panel, Switch, Table, Tag, useAction } from '@/ui'

interface DB {
  on: boolean
  version: string
  size: number
  memory: number
  own: boolean
  busy: boolean
  settings: { name: string; value: string; wanted: string; theirs: boolean; waiting: boolean }[]
  last: { at: string; seconds: number; tables: number; error: string; indexes: { name: string; before: number; after: number }[] } | null
}

/** The database of this server, and what OpenRegia does for it. */
export function DatabasePanel() {
  const q = useQuery({ queryKey: ['database'], queryFn: () => api.get<DB>('/system/database'), refetchInterval: (x) => (x.state.data?.busy ? 2000 : 60_000) })
  const { run } = useAction()
  const [all, setAll] = useState(false)
  const d = q.data
  if (!d) return null
  const waiting = d.settings.some((x) => x.waiting)
  const saved = d.last?.indexes.reduce((n, x) => n + x.before - x.after, 0) ?? 0
  return (
    <Panel
      title={t('database')}
      actions={
        <Button small disabled={d.busy} onClick={() => void run('care', () => api.post('/system/database/care').then(() => q.refetch()))}>
          {d.busy ? t('looking_after_the_database') : t('look_after_it_now')}
        </Button>
      }
    >
      <div className="grid max-w-[80ch] gap-3">
        <p className="text-sm text-muted">{t('postgresql_version_size', { version: d.version, size: bytes(d.size) })}</p>
        <Switch label={t('the_database_looks_after_itself')} help={t('every_night_in_the_hour_with_the_fewest_listeners')} checked={d.on} onChange={(on) => void run('database', () => api.put('/system/database', { on }).then(() => q.refetch()))} />
        {d.last && (
          <p className="text-sm">
            {t('last_time_date_it_took_time', { date: dateTime(d.last.at), time: span(Math.max(d.last.seconds, 1)) })} {plural(d.last.tables, 'n_tables_cleaned')}
            {d.last.indexes.length > 0 && ' ' + plural(d.last.indexes.length, 'n_indexes_made_again', { size: bytes(Math.max(saved, 0)) })}
          </p>
        )}
        {d.last?.error && <Notice tone="amber">{t('it_did_not_get_to_the_end_error', { error: d.last.error })}</Notice>}
        {waiting && <Notice>{rich('some_settings_wait_for_the_database_to_start_again', { c: (x) => <code>{x}</code> })}</Notice>}
        {d.own && (
          <p>
            <Button small variant="plain" aria-expanded={all} onClick={() => setAll(!all)}>
              {all ? t('hide_its_settings') : t('show_its_settings')}
            </Button>
          </p>
        )}
      </div>
      {all && (
        <Table head={[t('setting'), t('now'), t('suggested_with_n_of_memory', { size: bytes(d.memory * 1024 * 1024) })]}>
          {d.settings.map((x) => (
            <tr key={x.name}>
              <td>
                <code className="break-all">{x.name}</code>
              </td>
              <td className="num">
                {x.value} {x.theirs ? <Tag>{t('chosen_by_you')}</Tag> : x.waiting ? <Tag tone="amber">{t('at_the_next_start')}</Tag> : null}
              </td>
              <td className="num">{x.theirs ? '–' : x.wanted}</td>
            </tr>
          ))}
        </Table>
      )}
    </Panel>
  )
}
