import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, Check, Clock, Eraser, Maximize2, MessagesSquare, MoreVertical, Pause, Play, Send, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, hour, keptFor } from '@/lib/format'
import { useMe, useStation } from '@/lib/station'
import type { DeskLine, RoomDesk as Data } from '@/lib/types'
import { Button, Empty, IconButton, Input, LinkButton, Loading, Menu, Panel, Segmented, Select, Tag, confirm, cx, useAction } from '.'

/** What who keeps order in the listeners' room sees. It asks nothing where there is no room. */
export function useDesk() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'room'], enabled: s.room && s.can('room'), queryFn: () => api.get<Data>(s.base + '/room') })
}

const SLOW = [0, 5, 10, 30, 60, 300]
export const slowName = (n: number) => (!n ? t('no_wait') : n % 60 ? plural(n, 'n_seconds') : plural(n / 60, 'n_minutes'))
export const slowChoices = (now: number) => [...new Set([...SLOW, now])].sort((a, b) => a - b)

/** The room to keep in order: what waits for a yes, what is on the page, who cannot write. `narrow`: one list at a time. */
export function RoomDesk({ narrow }: { narrow?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const d = useDesk().data
  const [tab, setTab] = useState<'wait' | 'room' | 'out'>('wait')
  if (!d) return <Loading rows={3} />
  const act = (key: string, path: string, body: object, ok?: string) => run(key, () => api.post(`${s.base}/room${path}`, body).then(() => qc.invalidateQueries({ queryKey: [s.id, 'room'] })), ok)
  const pass = (l: DeskLine[], yes: boolean) => act(`${l[0].id}${yes}`, '/messages', { ids: l.map((x) => x.id), yes })
  const out = (id: number, o: { mute?: number; ban?: number }) => act(`out${id}`, `/people/${id}`, o)
  const people = (x: DeskLine) => (
    <Menu
      label={t('what_to_do_with_name', { name: x.nick })}
      icon={<MoreVertical className="size-5" />}
      items={[
        ...[10, 60, 1440].map((m) => ({ label: t('mute_for_time', { time: m < 60 ? plural(m, 'n_minutes') : keptFor(m / 60) }), icon: <Clock />, onClick: () => void out(x.person, { mute: m }) })),
        ...[1, 30, 365].map((n) => ({
          label: t('ban_for_time', { time: keptFor(n * 24) }),
          icon: <Ban />,
          danger: true,
          onClick: () => void confirm({ title: t('ban_name_question', { name: x.nick }), body: t('everything_they_wrote_goes_away'), action: t('ban'), danger: true }).then((ok) => ok && out(x.person, { ban: n })),
        })),
      ]}
    />
  )
  const clean = async () => {
    if (await confirm({ title: t('empty_the_room_question'), body: t('all_the_messages_are_deleted_for_everybody'), action: t('empty_the_room'), danger: true })) await act('empty', '/empty', {}, t('the_room_is_empty'))
  }
  // Until somebody waits, the list that says something is the other one.
  const list = tab === 'wait' && d.free && !d.count ? 'room' : tab
  const show = (x: typeof tab) => cx('min-w-0', list !== x && (narrow ? 'hidden' : 'max-lg:hidden'))
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button icon={d.paused ? <Play className="size-4" /> : <Pause className="size-4" />} variant={d.paused ? 'primary' : undefined} busy={busy === 'paused'} onClick={() => void act('paused', '/state', { paused: !d.paused })}>
          {d.paused ? t('let_people_write_again') : t('stop_the_room')}
        </Button>
        <Select className="w-auto" aria-label={t('wait_between_two_messages')} value={d.slow} onChange={(e) => void act('slow', '/state', { slow: Number(e.target.value) })}>
          {slowChoices(d.slow).map((n) => (
            <option key={n} value={n}>
              {n ? t('one_message_every_time', { time: slowName(n) }) : t('no_wait')}
            </option>
          ))}
        </Select>
        <Button icon={<Eraser className="size-4" />} busy={busy === 'empty'} onClick={() => void clean()}>
          {t('empty_the_room')}
        </Button>
      </div>
      <div className={cx(!narrow && 'lg:hidden')}>
        <Segmented
          label={t('which_messages')}
          value={list}
          onChange={setTab}
          options={[
            { value: 'wait', label: d.count ? t('waiting_n', { n: d.count }) : t('waiting') },
            { value: 'room', label: t('what_is_on_the_page') },
            { value: 'out', label: d.people.length ? t('cannot_write_n', { n: d.people.length }) : t('cannot_write') },
          ]}
        />
      </div>
      <div className={cx('grid items-start gap-x-8 gap-y-5', !narrow && 'lg:grid-cols-2')}>
        <section aria-label={t('waiting')} className={cx(show('wait'), 'grid gap-3')}>
          {!narrow && <Head n={d.count}>{t('waiting')}</Head>}
          {d.waiting.length > 1 && (
            <Button className="justify-self-start" icon={<Check className="size-4" />} busy={busy === `${d.waiting[0].id}true`} onClick={() => void pass(d.waiting, true)}>
              {t('let_all_n_through', { n: d.waiting.length })}
            </Button>
          )}
          {!d.waiting.length && <p className="text-sm text-muted">{d.free ? t('in_a_free_room_few_wait') : t('nothing_waits_for_your_yes')}</p>}
          <ul className="grid gap-3">
            {d.waiting.map((x) => (
              <li key={x.id} className="grid gap-3 rounded-panel border border-line p-3">
                <div className="flex items-start gap-2">
                  <Words x={x} />
                  {people(x)}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <Button variant="primary" className="min-h-12 justify-center" icon={<Check className="size-5" />} busy={busy === `${x.id}true`} onClick={() => void pass([x], true)}>
                    {t('let_it_through')}
                  </Button>
                  <Button className="min-h-12 justify-center" icon={<X className="size-5" />} busy={busy === `${x.id}false`} onClick={() => void pass([x], false)}>
                    {t('reject')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </section>
        <div className={cx('grid gap-5', !narrow && 'lg:gap-8', list === 'wait' && (narrow ? 'hidden' : 'max-lg:hidden'))}>
          <section aria-label={t('what_is_on_the_page')} className={cx(show('room'), 'grid gap-3')}>
            {!narrow && <Head>{t('what_is_on_the_page')}</Head>}
            <Write />
            {!d.lines.length && <p className="text-sm text-muted">{t('nobody_wrote_yet')}</p>}
            <ul className="max-h-[32rem] overflow-y-auto" tabIndex={d.lines.length ? 0 : undefined} aria-label={t('messages_in_the_room')}>
              {d.lines.map((x) => (
                <li key={x.id} className="flex items-start gap-1 border-b border-line/60 py-2 last:border-0">
                  <Words x={x} />
                  <IconButton label={t('delete_the_message_of_name', { name: x.nick })} onClick={() => void pass([x], false)}>
                    <Trash2 className="size-4.5" />
                  </IconButton>
                  {!x.staff && people(x)}
                </li>
              ))}
            </ul>
          </section>
          {(list === 'out' || d.people.length > 0) && (
            <section aria-label={t('cannot_write')} className={cx(show('out'), 'grid gap-3')}>
              {!narrow && <Head n={d.people.length}>{t('cannot_write')}</Head>}
              {!d.people.length && <p className="text-sm text-muted">{t('everybody_can_write')}</p>}
              <ul>
                {d.people.map((x) => (
                  <li key={x.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-line/60 py-2.5 last:border-0">
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-semibold">{x.nick || t('somebody_who_left')}</span>
                      <span className="block text-note text-muted">{t(x.banned_until ? 'banned_until_when' : 'muted_until_when', { when: new Date(x.banned_until ?? x.muted_until!).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }) })}</span>
                    </span>
                    <Button small busy={busy === `out${x.id}`} onClick={() => void out(x.id, {})}>
                      {t('let_them_write')}
                    </Button>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </div>
    </div>
  )
}

const Head = ({ n, children }: { n?: number; children: ReactNode }) => (
  <h2 className="text-base font-bold max-lg:hidden">
    {children}
    {!!n && <span className="num ml-2 text-muted">{n}</span>}
  </h2>
)

const Words = ({ x }: { x: DeskLine }) => (
  <div className="min-w-0 flex-1">
    <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
      <span className="font-bold break-words">{x.nick}</span>
      {x.staff && <Tag tone="brand">{t('the_station')}</Tag>}
      <span className="num text-note text-muted" title={hour(x.at)}>
        {ago(x.at)}
      </span>
    </p>
    <p className="leading-snug wrap-anywhere">{x.text}</p>
    {x.again && <p className="mt-1 text-note text-lamp">{t('from_the_connection_of_somebody_banned')}</p>}
  </div>
)

/** A message of the station: it appears at once, also when nobody else can write. */
function Write() {
  const s = useStation()
  const me = useMe().data!
  const station = me.stations.find((x) => x.id === s.id)?.name
  const { run, busy } = useAction()
  const [v, setV] = useState('')
  const [mine, setMine] = useState(false)
  return (
    <form
      className="grid gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        void run('write', () => api.post(s.base + '/room/write', { text: v, me: mine })).then((ok) => ok && setV(''))
      }}
    >
      <div className="flex gap-2">
        <Input required maxLength={300} autoComplete="off" enterKeyHint="send" aria-label={t('write_in_the_room_yourself')} placeholder={t('write_in_the_room_yourself')} value={v} onChange={(e) => setV(e.target.value)} />
        <Button type="submit" aria-label={t('send')} title={t('send')} busy={busy === 'write'} icon={<Send className="size-4" />} />
      </div>
      {me.user.name && (
        <Select className="w-auto max-w-full justify-self-start text-sm" aria-label={t('with_which_name')} value={mine ? 'me' : 'station'} onChange={(e) => setMine(e.target.value === 'me')}>
          <option value="station">{t('as_name', { name: station })}</option>
          <option value="me">{t('as_name', { name: me.user.name })}</option>
        </Select>
      )}
    </form>
  )
}

/** The room among the things of who is live. */
export function StudioRoom() {
  const s = useStation()
  if (!s.room || !s.can('room')) return null
  return (
    <Panel
      title={t('listeners_room_title')}
      actions={
        <LinkButton small to={s.link('keep-order')}>
          <Maximize2 className="size-4" />
          {t('on_its_own')}
        </LinkButton>
      }
    >
      <RoomDesk narrow />
    </Panel>
  )
}

export const NoRoom = ({ children }: { children?: ReactNode }) => (
  <Empty title={t('the_room_is_off')} icon={<MessagesSquare />}>
    {children ?? t('when_the_station_turns_it_on')}
  </Empty>
)
