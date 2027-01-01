import { useQuery, useQueryClient } from '@tanstack/react-query'
import { LayoutDashboard, LogOut, UserRound } from 'lucide-react'
import { useEffect } from 'react'
import { Link, useNavigate } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { keptFor, listed } from '@/lib/format'
import { useMe, useStation } from '@/lib/station'
import type { RoomRules } from '@/lib/types'
import { Field, LinkButton, Loading, Notice, Page, Panel, Segmented, Select, Switch, Textarea, useForm } from '@/ui'
import { NoRoom, RoomDesk, slowChoices, slowName } from '@/ui/room'
import { ThemeButton } from '@/ui/shell'
import { SaveBar } from './settings'

export function RoomPage() {
  const s = useStation()
  return (
    <Page title={t('listeners_room_title')} intro={t('a_chat_next_to_the_player')} actions={s.room && s.can('room') && <LinkButton to={s.link('keep-order')}>{t('open_it_on_its_own')}</LinkButton>}>
      {s.room &&
        (s.can('room') ? (
          <Panel>
            <RoomDesk />
          </Panel>
        ) : (
          <Notice tone="neutral">{t('keeping_order_takes_a_permission')}</Notice>
        ))}
      {s.can('profile') ? <Rules /> : !s.room && <Panel><NoRoom /></Panel>}
    </Page>
  )
}

interface Config extends RoomRules {
  enabled: boolean
  words: string[]
}
const KEEP = [1, 6, 24, 72, 168, 720]

function Rules() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'room-settings'], queryFn: () => api.get<{ settings: Config; keepers: string[] }>(s.base + '/room/settings') })
  return q.data ? <RulesForm key={JSON.stringify(q.data.settings)} was={q.data.settings} keepers={q.data.keepers} /> : <Loading rows={4} />
}

function RulesForm({ was, keepers }: { was: Config; keepers: string[] }) {
  const s = useStation()
  const qc = useQueryClient()
  const me = useMe().data!
  const f = useForm({ ...was, words: was.words.join('\n') })
  const value = { ...f.v, words: f.v.words.split(/[\n,]+/).map((x) => x.trim()).filter(Boolean) }
  const save = async () => {
    await api.put(s.base + '/room/settings', value)
    await Promise.all([qc.invalidateQueries({ queryKey: ['me'] }), qc.invalidateQueries({ queryKey: [s.id, 'room'] }), qc.invalidateQueries({ queryKey: [s.id, 'room-settings'] })])
  }
  return (
    <Panel title={t('rules_of_the_room')}>
      <div className="grid max-w-3xl gap-6">
        <Switch {...f.flag('enabled')} label={t('turn_on_the_listeners_room')} help={t('people_choose_a_nickname_and_write')} />
        {f.v.enabled && (
          <>
            <div className="grid gap-3">
              <p className="text-sm font-semibold">{t('when_a_message_appears')}</p>
              <Segmented
                label={t('when_a_message_appears')}
                value={f.v.free ? 'free' : 'yes'}
                onChange={(x) => f.set('free', x === 'free')}
                options={[
                  { value: 'yes', label: t('after_a_yes') },
                  { value: 'free', label: t('at_once') },
                ]}
              />
              <p className="text-sm text-muted">{f.v.free ? t('a_free_room_needs_somebody') : t('nothing_appears_without_a_yes')}</p>
              <p className="text-sm">
                {t('who_keeps_order_names', { names: listed(keepers) })}{' '}
                {me.global.includes('users') && (
                  <Link to="/system/users" className="font-semibold text-brand-ink hover:underline">
                    {t('choose_who_keeps_order')}
                  </Link>
                )}
              </p>
            </div>
            <Switch {...f.flag('links')} label={t('messages_can_hold_links')} help={t('off_it_keeps_away_advertising')} />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('wait_between_two_messages')} help={t('of_the_same_person')}>
                <Select value={f.v.slow} onChange={(e) => f.set('slow', Number(e.target.value))}>
                  {slowChoices(f.v.slow).map((n) => (
                    <option key={n} value={n}>
                      {slowName(n)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('messages_are_deleted_after')} help={t('by_themselves_and_for_everybody')}>
                <Select value={f.v.keep} onChange={(e) => f.set('keep', Number(e.target.value))}>
                  {[...new Set([...KEEP, f.v.keep])]
                    .sort((a, b) => a - b)
                    .map((n) => (
                      <option key={n} value={n}>
                        {keptFor(n)}
                      </option>
                    ))}
                </Select>
              </Field>
            </div>
            <Field label={t('what_people_read_when_they_come_in')}>
              <Textarea rows={2} maxLength={300} placeholder={t('be_kind_no_phone_numbers')} {...f.text('welcome')} />
            </Field>
            <Field label={t('words_never_accepted')} help={t('one_for_each_line_with_a_star')}>
              <Textarea rows={4} {...f.text('words')} />
            </Field>
          </>
        )}
      </div>
      <SaveBar dirty={JSON.stringify(value) !== JSON.stringify(was)} onSave={save} onReset={() => f.setV({ ...was, words: was.words.join('\n') })} />
    </Panel>
  )
}

/** The room and nothing else: for a phone, and for who keeps order without the rest of the panel. */
export function RoomAlone() {
  const s = useStation()
  const nav = useNavigate()
  const qc = useQueryClient()
  const me = useMe().data!
  const name = me.stations.find((x) => x.id === s.id)?.name ?? ''
  useEffect(() => void (document.title = `${t('listeners_room_title')} – ${name}`), [name])
  const bar = 'grid size-11 shrink-0 place-items-center rounded-ctl hover:bg-white/10'
  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-20 flex items-center gap-1 bg-rail py-1.5 pr-2 pl-4 text-rail-ink">
        <div className="min-w-0 flex-1">
          <h1 className="truncate leading-tight font-bold">{t('listeners_room_title')}</h1>
          <p className="truncate text-note text-rail-muted">{name}</p>
        </div>
        {s.can('view') && (
          <Link to={s.link('room')} className={bar} aria-label={t('open_the_control_panel')} title={t('open_the_control_panel')}>
            <LayoutDashboard className="size-5" />
          </Link>
        )}
        <ThemeButton className="size-11 hover:bg-white/10" />
        <Link to="/account" className={bar} aria-label={t('my_account')} title={t('my_account')}>
          <UserRound className="size-5" />
        </Link>
        <button
          type="button"
          className={bar}
          aria-label={t('sign_out_leave')}
          title={t('sign_out_leave')}
          onClick={async () => {
            await api.post('/auth/logout').catch(() => {})
            qc.clear()
            nav('/login')
          }}
        >
          <LogOut className="size-5" />
        </button>
      </header>
      <main className="mx-auto max-w-6xl px-4 py-5 pb-16 sm:px-6">{!s.can('room') ? <Notice tone="neutral">{t('keeping_order_takes_a_permission')}</Notice> : s.room ? <RoomDesk /> : <NoRoom />}</main>
    </div>
  )
}
