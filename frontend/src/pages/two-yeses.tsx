import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ShieldCheck, X } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import { Button, Checkbox, Empty, ErrorBox, Field, Loading, Notice, NumberInput, Page, Panel, Tag, confirm, useAction } from '@/ui'

type Kind = 'station' | 'tracks' | 'backup' | 'restore' | 'admins'
interface Ask {
  id: number
  kind: string
  what: string
  user_name: string
  created_at: string
  expires_at: string
  result: '' | 'yes' | 'no' | 'late' | 'error'
  error: string
  second_name: string
  done_at: string | null
  mine: boolean
  can: boolean
  why: string
}
interface All {
  rule: { kinds: Kind[]; many: number }
  server: Kind[] // what the server wants for every station
  kinds: Kind[]
  can: Record<Kind, boolean>
  rows: Ask[]
}
const NAMES: Record<Kind, () => string> = {
  station: () => t('two_for_a_station'),
  tracks: () => t('two_for_many_tracks'),
  backup: () => t('two_for_a_backup'),
  restore: () => t('two_for_going_back'),
  admins: () => t('two_for_administrators'),
}

export function TwoYesesPage() {
  const me = useMe().data!
  return <TwoYeses path="/two-yeses" edit={me.user.is_admin} />
}

export function StationTwoYesesPage() {
  const s = useStation()
  return <TwoYeses path={s.base + '/two-yeses'} edit={s.can('profile')} station />
}

function TwoYeses({ path, edit, station }: { path: string; edit: boolean; station?: boolean }) {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['two', path], queryFn: () => api.get<All>(path), refetchInterval: (x) => (x.state.data?.rows.some((r) => !r.result) ? 15_000 : false) })
  const { busy, run } = useAction()
  const d = q.data
  const again = () => {
    void qc.invalidateQueries({ queryKey: ['two'] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const say = async (x: Ask, yes: boolean) => {
    if (yes && !(await confirm({ title: t('do_you_say_yes_to_name', { name: x.user_name }), body: t('what_it_is_done_right_away', { what: x.what }), action: t('yes_do_it'), danger: true }))) return
    await run('say' + x.id, () => api.post(`/two-yeses/${x.id}`, { yes }), yes ? t('done') : x.mine ? t('withdrawn') : t('you_said_no'))
    again()
  }
  const waiting = d?.rows.filter((x) => !x.result) ?? []
  const past = d?.rows.filter((x) => x.result) ?? []
  return (
    <Page title={t('two_yeses')} intro={t('two_yeses_intro')}>
      {q.error && <ErrorBox error={q.error} />}
      {!d ? (
        <Loading />
      ) : (
        <>
          <Panel flush title={t('they_wait_for_a_yes')}>
            {!waiting.length ? (
              <Empty title={t('nothing_is_waiting')} icon={<ShieldCheck />}>
                {t('when_somebody_asks_you_find_it_here')}
              </Empty>
            ) : (
              <ul className="divide-y divide-line">
                {waiting.map((x) => (
                  <li key={x.id} className="grid gap-3 px-5 py-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
                    <div className="grid gap-1">
                      <p className="font-semibold break-words">{x.what}</p>
                      <p className="text-note text-muted">{t('asked_by_name_until', { name: x.mine ? t('you') : x.user_name, time: dateTime(x.expires_at) })}</p>
                      {!x.can && x.why && <p className="text-note text-muted">{x.why}</p>}
                    </div>
                    <div className="flex flex-wrap gap-2">
                      {x.mine ? (
                        <Button small busy={busy === 'say' + x.id} onClick={() => void say(x, false)}>
                          {t('withdraw')}
                        </Button>
                      ) : (
                        x.can && (
                          <>
                            <Button small icon={<X className="size-4" />} disabled={!!busy} onClick={() => void say(x, false)}>
                              {t('say_no')}
                            </Button>
                            <Button small variant="primary" icon={<Check className="size-4" />} disabled={!!busy} onClick={() => void say(x, true)}>
                              {t('say_yes')}
                            </Button>
                          </>
                        )
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
          {edit && <Rule key={JSON.stringify(d.rule)} d={d} path={path} station={station} again={again} />}
          {!!past.length && (
            <Panel flush title={t('in_the_last_30_days')}>
              <ul className="divide-y divide-line">
                {past.map((x) => (
                  <li key={x.id} className="grid gap-1 px-5 py-3 text-sm">
                    <p className="flex flex-wrap items-center gap-2">
                      <Tag tone={x.result === 'yes' ? 'ok' : x.result === 'error' ? 'lamp' : undefined}>{x.result === 'yes' ? t('two_said_yes') : x.result === 'no' ? (x.second_name === x.user_name ? t('withdrawn') : t('two_said_no')) : x.result === 'late' ? t('nobody_answered') : t('yes_but_it_did_not_work')}</Tag>
                      <span className="min-w-0 break-words">{x.what}</span>
                    </p>
                    <p className="text-note text-muted">{[t('asked_by_name_at', { name: x.user_name, time: dateTime(x.created_at) }), x.second_name && x.second_name !== x.user_name && t('answered_by_name_at', { name: x.second_name, time: dateTime(x.done_at!) }), x.error].filter(Boolean).join('. ')}</p>
                  </li>
                ))}
              </ul>
            </Panel>
          )}
        </>
      )}
    </Page>
  )
}

function Rule({ d, path, station, again }: { d: All; path: string; station?: boolean; again: () => void }) {
  const [kinds, setKinds] = useState<Kind[]>(d.rule.kinds)
  const [many, setMany] = useState(d.rule.many)
  const { busy, run } = useAction()
  const choose = (k: Kind, on: boolean) => {
    const next = on ? [...kinds, k] : kinds.filter((x) => x !== k)
    setKinds(!station && next.length && !next.includes('admins') ? [...next, 'admins'] : next) // one cannot be without the other: see api/two.go
  }
  const alone = d.kinds.every((k) => !d.can[k])
  return (
    <Panel title={station ? t('what_takes_two_yeses_here') : t('what_takes_two_yeses')}>
      <form
        className="grid gap-4"
        onSubmit={async (e) => {
          e.preventDefault()
          if (!(await run('save', () => api.put(path, { kinds, many }), t('saved')))) { // also when it waits for a second person: until then it stays as it was
            setKinds(d.rule.kinds)
            setMany(d.rule.many)
          }
          again()
        }}
      >
        {alone && <Notice tone="neutral">{t('there_is_no_second_person_yet')}</Notice>}
        <fieldset className="grid gap-3">
          <legend className="sr-only">{t('what_takes_two_yeses')}</legend>
          {d.kinds.map((k) => {
            const server = station && d.server.includes(k)
            return (
              <Checkbox
                key={k}
                label={server ? t('what_the_server_wants_it', { what: NAMES[k]() }) : NAMES[k]()}
                checked={server || kinds.includes(k)}
                disabled={server || (!d.can[k] && !kinds.includes(k)) || (k === 'admins' && kinds.length > 1)}
                onChange={(v) => choose(k, v)}
              />
            )
          })}
        </fieldset>
        {kinds.includes('tracks') && (
          <Field label={t('from_how_many_tracks')} help={t('also_a_few_at_a_time_within_an_hour')} className="max-w-96">
            <NumberInput min={2} max={100000} unit={t('tracks_lowercase')} value={many} onValue={(v) => setMany(v ?? 50)} />
          </Field>
        )}
        <p className="text-note text-muted">{t('to_ask_for_less_takes_two_yeses_too')}</p>
        <Button type="submit" variant="primary" className="justify-self-start" busy={!!busy}>
          {t('save')}
        </Button>
      </form>
    </Panel>
  )
}
