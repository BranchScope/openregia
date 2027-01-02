import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { Fragment, useState } from 'react'
import { api, qs } from '@/lib/api'
import { date, dateTime, hour } from '@/lib/format'
import { inside, rich, t } from '@/lib/i18n'
import { putBack } from '@/lib/undo'
import { Button, Empty, Loading, Page, Pager, Panel, SearchInput, confirm } from '@/ui'

interface Entry {
  id: number
  created_at: string
  user_name: string
  operation: string
  class: string
  target: string
  changes: Record<string, any> | null
  change: number
  can_undo: boolean
  undone_at: string | null
}
const YESES = ['ask', 'confirm', 'refuse', 'expire'] // what they are about says it all
/** A sentence for each: languages put who, what and the verb in different places. */
const said = (op: string, parts: Parameters<typeof rich>[1]) =>
  op === 'create' ? rich('who_created_what', parts) : op === 'delete' ? rich('who_deleted_what', parts) : op === 'action' ? rich('who_ran_what', parts) : op === 'undo' ? rich('who_put_what_back', parts) : op === 'ask' ? rich('who_asked_for_a_second_yes', parts) : op === 'confirm' ? rich('who_gave_the_second_yes', parts) : op === 'refuse' ? rich('who_said_no_or_withdrew', parts) : op === 'expire' ? rich('nobody_gave_the_second_yes', parts) : rich('who_edited_what', parts)
const show = (v: any): string => (v === null || v === undefined || v === '' ? t('empty') : v === true ? t('yes_lowercase') : v === false ? t('no') : typeof v === 'object' ? JSON.stringify(v).slice(0, 160) : String(v).slice(0, 160))

export function AuditPage() {
  return (
    <Page title={t('activity_log')} intro={t('who_changed_what_and_when')}>
      <Activity base="/audit" />
    </Page>
  )
}

/** What people did, day by day, with the way back. */
export function Activity({ base, tz }: { base: string; tz?: string }) {
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: ['audit', base, text, offset], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Entry[] }>(`${base}${qs({ q: text, offset, limit: 50 })}`) })
  const back = async (a: Entry) => {
    if (await confirm({ title: t('put_this_back_as_it_was'), body: t('what_was_changed_goes_back'), action: t('put_it_back') })) await putBack(a.change)
  }
  const dayOf = (x: Date | string) => date(x, { weekday: 'long', day: 'numeric', month: 'long', timeZone: tz })
  const named = (d: string) => (d === dayOf(new Date()) ? t('today') : d === dayOf(new Date(Date.now() - 864e5)) ? t('yesterday') : d)
  return (
    <>
      <SearchInput className="max-w-sm" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder={t('person_object_or_type')} />
      <Panel flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title={t('no_activity')} />
        ) : (
          <ul>
            {q.data.rows.map((a, i) => {
              const day = dayOf(a.created_at)
              const ch = a.operation === 'undo' ? [] : Object.entries(a.changes ?? {})
              const line = (
                <span className="flex min-w-0 flex-1 flex-wrap gap-x-4 py-1">
                  <span className="num w-20 shrink-0 whitespace-nowrap text-muted">{hour(a.created_at, tz)}</span>
                  <span className="min-w-0 flex-1 basis-56">
                    {said(a.operation, {
                      b: (x) => <strong>{x}</strong>,
                      who: a.user_name || t('system'),
                      what: (
                        <>
                          {!YESES.includes(a.operation) && inside(a.class)} <strong className="font-semibold">{a.target}</strong>
                        </>
                      ),
                    })}
                    {a.undone_at && <span className="block text-note text-muted">{t('put_back_on_date', { date: dateTime(a.undone_at, tz) })}</span>}
                  </span>
                </span>
              )
              return (
                <Fragment key={a.id}>
                  {(!i || day !== dayOf(q.data.rows[i - 1].created_at)) && <li className="border-b border-line/60 bg-sunken px-5 py-2 text-sm font-bold first-letter:uppercase">{named(day)}</li>}
                  <li className="flex flex-wrap items-start justify-end gap-x-2 border-b border-line/60 px-5 py-1.5 text-sm last:border-0">
                    {ch.length ? (
                      <details className="min-w-0 flex-1 basis-72">
                        <summary className="flex cursor-pointer rounded-ctl hover:bg-brand-soft/40">{line}</summary>
                        <dl className="grid gap-1 pt-1 pb-3 text-note sm:pl-24">
                          {ch.map(([k, v]) => (
                            <div key={k} className="flex flex-wrap gap-x-2">
                              <dt className="text-muted">{k}:</dt>
                              <dd className="break-all">{Array.isArray(v) && v.length === 2 ? t('from_show_to_show2', { show: show(v[0]), show2: show(v[1]) }) : show(v)}</dd>
                            </div>
                          ))}
                        </dl>
                      </details>
                    ) : (
                      <div className="flex min-w-0 flex-1 basis-72">{line}</div>
                    )}
                    {a.can_undo && (
                      <Button small icon={<Undo2 className="size-4" />} onClick={() => void back(a)}>
                        {t('put_it_back')}
                      </Button>
                    )}
                  </li>
                </Fragment>
              )
            })}
          </ul>
        )}
        {q.data && <Pager total={q.data.total} limit={50} offset={offset} onChange={setOffset} />}
      </Panel>
    </>
  )
}
