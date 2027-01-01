import { useQuery } from '@tanstack/react-query'
import { Backpack as Icon, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, dateTime } from '@/lib/format'
import { plural, rich, t } from '@/lib/i18n'
import { Button, CopyText, Field, FormDialog, Input, Notice, NumberInput, Section, Sections, Switch, Tag, confirm, useAction, useForm } from '@/ui'
import { JoinForm } from './standby'

export interface Trip {
  since: string
  until: string | null
  sent: Record<string, number>
  error: string
  on_main_error: string
}
export interface Bag {
  name: string
  stations: number[]
  on_main: boolean
  by_itself: boolean
  usual_address: boolean
  trip: Trip | null
  last: Trip | null
}
/** What the main server knows of its backpack. */
export interface BagPeer {
  version: string
  seen: string | null
  copied: string | null
  got: { since: string | null }
}
interface State {
  main: string
  every: number
  copied: string | null
  error: string
  answers: boolean
  copying: boolean
  bag: Bag
}

const facts = 'grid max-w-xl grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-sm'

/** On the main server: the code, and how the backpack is doing. */
export function BackpackOfMain({ b, version, again }: { b: BagPeer | null; version: string; again: () => unknown }) {
  const { run, busy } = useAction()
  const [code, setCode] = useState('')
  const create = async () => {
    if (b && !(await confirm({ title: t('create_a_new_code_question'), body: t('the_backpack_paired_now_stops'), action: t('create_the_code') }))) return
    await run('bag', async () => {
      setCode((await api.post<{ code: string }>('/standby/code', { address: location.origin, backpack: true })).code)
      await again()
    })
  }
  return (
    <Section title={t('a_radio_in_a_backpack')}>
      <p className="max-w-[60ch] text-sm">{t('a_small_computer_with_a_copy')}</p>
      {b?.seen ? (
        <>
          <dl className={facts}>
            <dt className="text-muted">{t('last_heard_from')}</dt>
            <dd>{ago(b.seen)}</dd>
            <dt className="text-muted">{t('last_copy')}</dt>
            <dd>{b.copied ? ago(b.copied) : t('not_yet')}</dd>
            {b.got.since && (
              <>
                <dt className="text-muted">{t('the_last_trip')}</dt>
                <dd>{dateTime(b.got.since)}</dd>
              </>
            )}
          </dl>
          {b.version !== version && <Notice tone="lamp">{t('it_has_version_there_this_server', { there: b.version, here: version })}</Notice>}
        </>
      ) : (
        <ol className="grid max-w-[68ch] list-decimal gap-2 pl-5 text-sm">
          <li>{t('install_openregia_on_the_small_computer')}</li>
          <li>{t('create_the_code_here')}</li>
          <li>{rich('on_its_first_page_press_and_paste', { b: (x) => <strong>{x}</strong> })}</li>
        </ol>
      )}
      {code ? (
        <div className="grid gap-2">
          <CopyText text={code} label={t('copy_the_code')} />
          <p className="max-w-[60ch] text-note text-muted">{t('it_gives_access_to_everything')}</p>
        </div>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button variant="soft" busy={busy === 'bag'} onClick={() => void create()}>
            {b ? t('create_a_new_code') : t('create_the_code')}
          </Button>
          {b && (
            <Button
              variant="danger"
              onClick={async () => {
                if (await confirm({ title: t('unpair_the_backpack_question'), body: t('its_code_stops_working_and_what'), action: t('unpair'), danger: true })) await run('unbag', () => api.del('/standby/code?backpack=1').then(again))
              }}
            >
              {t('unpair')}
            </Button>
          )}
        </div>
      )}
    </Section>
  )
}

const WHAT: [string, () => string][] = [
  ['song_histories', () => t('tracks')],
  ['listeners', () => t('listeners')],
  ['live_sessions', () => t('live_shows_made')],
  ['studio_messages', () => t('messages_received')],
  ['song_requests', () => t('requests_received')],
  ['media', () => t('new_music')],
]

function Sent({ x }: { x: Trip }) {
  const l = WHAT.filter(([k]) => x.sent[k])
  if (!l.length) return <p className="text-sm text-muted">{t('it_leaves_as_soon_as_the')}</p>
  return (
    <dl className={facts}>
      {l.map(([k, name]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{name()}</dt>
          <dd className="tabular-nums">{x.sent[k]}</dd>
        </div>
      ))}
    </dl>
  )
}

/** On the backpack itself. */
export function BackpackPage({ s, now, again }: { s: State; now: string; again: () => unknown }) {
  const { run, busy } = useAction()
  const [edit, setEdit] = useState(false)
  const [pair, setPair] = useState(false)
  const act = (what: string) => run(what, () => api.post(`/standby/${what}`).then(again))
  const { trip, last } = s.bag
  const out = trip && !trip.until
  const wrong = Math.abs(+new Date(now) - Date.now()) > 90_000
  return (
    <>
      <Sections>
        <Section title={t('now')}>
          <div className="flex flex-wrap items-center gap-2">
            {out ? <Tag tone="lamp">{t('out')}</Tag> : trip ? <Tag tone="lamp">{t('it_is_telling_the_main_server')}</Tag> : <Tag tone="brand">{t('at_home')}</Tag>}
            {s.answers ? <Tag>{t('the_main_server_answers')}</Tag> : <Tag tone={trip ? undefined : 'lamp'}>{t('the_main_server_doesnt_answer')}</Tag>}
          </div>
          {wrong && <Notice tone="lamp">{t('the_clock_here_says_time', { time: dateTime(now) })}</Notice>}
          <dl className={facts}>
            <dt className="text-muted">{t('main_server')}</dt>
            <dd>
              <a className="font-semibold text-brand-ink hover:underline" href={s.main} target="_blank" rel="noreferrer">
                {s.main}
              </a>
            </dd>
            <dt className="text-muted">{t('last_copy')}</dt>
            <dd>{s.copying ? t('in_progress') : s.copied ? ago(s.copied) : t('not_yet')}</dd>
            {out && (
              <>
                <dt className="text-muted">{t('out')}</dt>
                <dd>{t('since_date', { date: dateTime(trip.since) })}</dd>
              </>
            )}
          </dl>
          {s.error && !trip && <Notice tone="lamp">{t('the_last_copy_failed_error', { error: s.error })}</Notice>}
          {trip?.error && <Notice tone="lamp">{t('it_wasnt_possible_to_tell_it', { error: trip.error })}</Notice>}
          {trip?.on_main_error && <Notice tone="lamp">{t('the_main_server_doesnt_have_it', { error: trip.on_main_error })}</Notice>}
          <div className="flex flex-wrap gap-2">
            {!trip && (
              <>
                <Button
                  variant="primary"
                  icon={<Icon className="size-4" />}
                  disabled={!s.copied}
                  busy={busy === 'leave'}
                  onClick={async () => {
                    if (await confirm({ title: t('take_it_out_question'), body: t('from_now_on_this_is_the'), action: t('take_it_out') })) await act('leave')
                  }}
                >
                  {t('take_it_out')}
                </Button>
                <Button icon={<RefreshCw className="size-4" />} busy={busy === 'copy' || s.copying} disabled={!s.answers} onClick={() => void act('copy')}>
                  {t('copy_now')}
                </Button>
              </>
            )}
            {out && (
              <Button
                variant="primary"
                busy={busy === 'home'}
                onClick={async () => {
                  if (await confirm({ title: t('is_the_trip_over'), body: t('the_stations_stop_here_and_as'), action: t('i_am_back') })) await act('home')
                }}
              >
                {t('i_am_back')}
              </Button>
            )}
            {trip && (
              <Button
                variant="danger"
                busy={busy === 'forget'}
                onClick={async () => {
                  if (await confirm({ title: `${t('forget_this_trip')}?`, body: t('nothing_of_it_goes_to_the'), action: t('forget_this_trip'), danger: true })) await act('forget')
                }}
              >
                {t('forget_this_trip')}
              </Button>
            )}
          </div>
        </Section>
        {trip && (
          <Section title={t('what_the_main_server_knows')}>
            <Sent x={trip} />
          </Section>
        )}
        {!trip && last?.until && (
          <Section title={t('the_last_trip')}>
            <p className="text-sm">{t('from_date_to_date', { from: dateTime(last.since), to: dateTime(last.until) })}</p>
            <Sent x={last} />
          </Section>
        )}
        <Section title={t('how_it_travels')}>
          <ul className="grid max-w-[60ch] list-disc gap-1 pl-5 text-sm">
            {s.bag.on_main && <li>{t('when_there_is_a_network_it')}</li>}
            {s.bag.by_itself && <li>{t('turned_on_away_from_home_it')}</li>}
            {s.bag.usual_address && <li>{t('the_usual_address_works_nearby_too')}</li>}
            <li>
              {t('copies_everything_every')} {plural(s.every, 'n_minutes')}
            </li>
          </ul>
          <p className="max-w-[60ch] text-sm text-muted">{t('lives_bots_notices_and_backups_go')}</p>
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setEdit(true)}>{t('edit')}</Button>
            {!trip && (
              <Button variant="plain" onClick={() => setPair(true)}>
                {t('i_have_a_new_code')}
              </Button>
            )}
          </div>
        </Section>
      </Sections>
      {pair && <JoinForm onClose={() => setPair(false)} />}
      {edit && <EditForm s={s} onClose={() => setEdit(false)} again={again} />}
    </>
  )
}

function EditForm({ s, onClose, again }: { s: State; onClose: () => void; again: () => unknown }) {
  const { name, stations, on_main, by_itself, usual_address } = s.bag
  const f = useForm({ name, stations, on_main, by_itself, usual_address, every: s.every })
  const all = useQuery({ queryKey: ['stations'], queryFn: () => api.get<{ id: number; name: string }[]>('/stations') }).data ?? []
  const { every, ...bag } = f.v
  const takes = (id: number) => f.v.stations.length === 0 || f.v.stations.includes(id)
  const turn = (id: number, on: boolean) => {
    const l = all.filter((x) => (x.id === id ? on : takes(x.id))).map((x) => x.id)
    if (l.length) f.set('stations', l.length === all.length ? [] : l)
  }
  return (
    <FormDialog open title={t('how_it_travels')} onClose={onClose} onSubmit={() => api.put('/standby', { every, bag }).then(again).then(onClose)}>
      <Switch checked={f.v.by_itself} onChange={(v) => f.set('by_itself', v)} label={t('turned_on_away_from_home_it')} help={t('if_the_main_server_doesnt_answer')} />
      <Switch checked={f.v.on_main} onChange={(v) => f.set('on_main', v)} label={t('when_there_is_a_network_it')} help={t('like_the_live_show_of_a')} />
      {f.v.on_main && (
        <Field label={t('name_on_the_main_server')} help={t('for_example_live_from_the_square')}>
          <Input maxLength={60} placeholder={t('the_radio_in_the_backpack')} {...f.text('name')} />
        </Field>
      )}
      <Switch checked={f.v.usual_address} onChange={(v) => f.set('usual_address', v)} label={t('the_usual_address_works_nearby_too')} help={t('the_certificate_of_the_main_server')} />
      {all.length > 1 && (
        <fieldset className="grid gap-1">
          <legend className="text-sm font-semibold">{t('stations_to_take_along')}</legend>
          {all.map((x) => (
            <Switch key={x.id} checked={takes(x.id)} onChange={(v) => turn(x.id, v)} label={x.name} />
          ))}
        </fieldset>
      )}
      <p className="text-sm text-muted">{t('the_recordings_and_the_tv_stay')}</p>
      <Field label={t('copies_everything_every')}>
        <NumberInput unit="min" {...f.num('every')} />
      </Field>
    </FormDialog>
  )
}
