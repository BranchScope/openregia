import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Ban, Check, Mail, MoreVertical, Pencil, Plus, RefreshCw, Ticket, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { ago, day, isoDay, money } from '@/lib/format'
import { plural, rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { NowPlaying, Playlist } from '@/lib/types'
import { Button, CopyText, Empty, ErrorBox, Field, FormDialog, Input, LinkButton, Loading, Menu, Notice, NumberInput, Page, Panel, SearchInput, Select, Switch, Table, Tag, confirm, copy, useAction, useForm } from '@/ui'
import { CURRENCIES } from './goals'

interface Plan {
  is_enabled: boolean
  least: number
  currency: string
  days: number
  no_ads: boolean
  playlist_id: number
  places: number
}
interface Supporter {
  id: number
  name: string
  email: string
  code: string
  until: string | null
  is_off: boolean
  most: number
  crowd_at: string | null
  seen_at: string | null
  mailed_at: string | null
  mail_error: string
  created_at: string
  gifts: number
}
interface Data {
  plan: Plan
  list: Supporter[]
  mail_ready: boolean
  qualities: NowPlaying['mounts']
  listen: string
  page: string
  thanks: string
}

const spaced = (code: string) => code.replace(/(.{4})(?=.)/g, '$1-')

/** Who gives something hears the station without ads, or better. */
export function SupportersPage() {
  const s = useStation()
  const qc = useQueryClient()
  const key = [s.id, 'supporters']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Data>(s.base + '/supporters') })
  const [edit, setEdit] = useState<Partial<Supporter> | null>(null)
  const d = q.data
  return (
    <Page
      title={t('who_supports_you')}
      intro={t('who_gives_gets_an_address')}
      actions={
        <>
          <LinkButton to={s.link('goals')} icon={<ArrowLeft className="size-4" />}>
            {t('goals_and_thanks')}
          </LinkButton>
          {d?.plan.is_enabled && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('give_an_address')}
            </Button>
          )}
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!d ? (
        !q.error && <Loading />
      ) : (
        <>
          <PlanForm key={JSON.stringify(d.plan)} d={d} saved={(x) => qc.setQueryData(key, x)} />
          {(d.plan.is_enabled || !!d.list.length) && (
            <Panel title={t('people_with_an_address')} flush>
              <People d={d} edit={setEdit} again={() => qc.invalidateQueries({ queryKey: key })} />
            </Panel>
          )}
        </>
      )}
      {edit && <PersonForm x={edit} mail={!!d?.mail_ready} days={d?.plan.days ?? 31} onClose={() => setEdit(null)} saved={() => qc.invalidateQueries({ queryKey: key })} />}
    </Page>
  )
}

function PlanForm({ d, saved }: { d: Data; saved: (x: Data) => void }) {
  const s = useStation()
  const f = useForm(d.plan)
  const { run, busy } = useAction()
  const lists = useQuery({ queryKey: [s.id, 'playlists'], enabled: f.v.is_enabled && f.v.no_ads, queryFn: () => api.get<Playlist[]>(s.base + '/playlists') }).data
  return (
    <Panel title={t('what_who_gives_receives')}>
      <form
        className="grid max-w-3xl gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          void run('save', () => api.put<Data>(s.base + '/supporters', f.v).then(saved), t('saved'))
        }}
      >
        <Switch {...f.flag('is_enabled')} label={t('give_an_address_to_who_gives')} help={t('the_gifts_are_those_of_the_goals')} />
        {f.v.is_enabled && (
          <>
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label={t('from_this_amount')} help={t('a_smaller_gift_gives_only_thanks')}>
                <NumberInput required min={0} step="any" unit={f.v.currency} value={f.v.least / 100} onValue={(v) => f.set('least', Math.round((v ?? 0) * 100))} />
              </Field>
              <Field label={t('currency')} help={t('other_currencies_do_not_count_here')}>
                <Select value={f.v.currency} onChange={(e) => f.set('currency', e.target.value)}>
                  {[...new Set([f.v.currency, ...CURRENCIES])].map((c) => (
                    <option key={c}>{c}</option>
                  ))}
                </Select>
              </Field>
              <Field label={t('it_lasts')} help={t('another_gift_makes_it_longer')}>
                <NumberInput required min={1} max={3660} unit={t('days_lowercase')} value={f.v.days} onValue={(v) => f.set('days', v ?? 31)} />
              </Field>
            </div>
            <Switch {...f.flag('no_ads')} label={t('without_ads')} help={t('they_hear_music_while_the_others')} />
            {f.v.no_ads && (
              <Field label={t('the_music_in_place_of_the_ads')} help={t('better_music_you_have_the_rights_to')}>
                <Select value={f.v.playlist_id} onChange={(e) => f.set('playlist_id', Number(e.target.value))}>
                  <option value={0}>{t('any_track_of_the_station')}</option>
                  {lists?.filter((p) => p.source === 'songs').map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <div className="grid gap-1 text-sm">
              <p className="font-semibold">{t('a_quality_only_for_them')}</p>
              <p className="text-muted">{d.qualities.length ? t('they_also_get_names', { names: d.qualities.map((x) => x.name).join(', ') }) : rich('choose_it_in_audio', { a: (x) => <Link className="font-semibold underline underline-offset-4" to={s.link('audio')}>{x}</Link> })}</p>
            </div>
            <Field label={t('tell_me_when_one_address_plays_in_more_than')} help={t('zero_never_tells')}>
              <NumberInput min={0} max={1000} unit={t('places_unit')} value={f.v.places} onValue={(v) => f.set('places', v ?? 0)} />
            </Field>
            <div className="grid gap-1.5">
              <p className="text-sm font-semibold">{t('the_page_where_they_find_it')}</p>
              <p className="text-note text-muted">{t(d.mail_ready ? 'the_address_goes_by_email_or_there' : 'without_an_email_server_only_there')}</p>
              <CopyText text={new URL(d.thanks, location.origin).href} />
              <p className="text-note text-muted">{t('on_stripe_write_it_as_the_page_after')}</p>
              <CopyText text={new URL(d.thanks, location.origin).href + '?ref={CHECKOUT_SESSION_ID}'} />
            </div>
          </>
        )}
        <div>
          <Button type="submit" variant="primary" busy={busy === 'save'}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Panel>
  )
}

const MANY = 100
function People({ d, edit, again }: { d: Data; edit: (x: Supporter) => void; again: () => Promise<void> }) {
  const s = useStation()
  const { run } = useAction()
  const [search, setSearch] = useState('')
  const at = (x: Supporter) => `${s.base}/supporters/${x.id}`
  if (!d.list.length) return <Empty title={t('nobody_has_an_address_yet')} icon={<Ticket />}>{t('the_first_gift_makes_one', { amount: money(d.plan.least, d.plan.currency) })}</Empty>
  const words = search.toLowerCase().split(/\s+/).filter(Boolean)
  const found = d.list.filter((x) => words.every((w) => `${x.name} ${x.email}`.toLowerCase().includes(w) || x.code.includes(w.replaceAll('-', '').toUpperCase()))).sort((a, b) => Number(!!b.crowd_at) - Number(!!a.crowd_at)) // first those that ask for an answer
  return (
    <>
    {d.list.length > 20 && (
      <div className="grid gap-2 px-5 py-4">
        <SearchInput value={search} onChange={setSearch} />
        {found.length > MANY && <p className="text-note text-muted">{t('only_the_first_are_shown', { n: MANY, total: found.length })}</p>}
        {!found.length && <p className="text-sm text-muted">{t('nothing_found')}</p>}
      </div>
    )}
    {found.length > 0 && <Table head={[t('name'), { label: t('good_until'), className: 'max-sm:hidden' }, { label: t('last_used'), className: 'max-md:hidden' }, '']}>
      {found.slice(0, MANY).map((x) => {
        const over = !!x.until && Date.parse(x.until) < Date.now()
        const until = x.until ? day(x.until) : t('for_good')
        return (
          <tr key={x.id}>
            <td className="w-full max-w-0">
              <p className="flex flex-wrap items-center gap-2 font-semibold break-words">
                {x.name || t('they_did_not_say_their_name')}
                {x.is_off ? <Tag tone="lamp">{t('turned_off')}</Tag> : over && <Tag>{t('it_is_over')}</Tag>}
              </p>
              {x.email && <p className="text-note break-all text-muted">{x.email}</p>}
              <p className="num text-note text-muted">
                {x.code ? spaced(x.code) : t('a_key_is_locked')}
                {!!x.gifts && `, ${plural(x.gifts, 'n_gifts')}`}
              </p>
              <p className="text-note text-muted sm:hidden">{t('good_until_day', { day: until })}</p>
              {x.mail_error && <p className="text-note text-danger">{t('the_email_did_not_leave', { error: x.mail_error })}</p>}
              {x.crowd_at && (
                <div className="mt-2">
                  <Notice
                    tone="amber"
                    action={
                      <Button small icon={<Check className="size-4" />} onClick={() => void run('seen', () => api.put(at(x), { seen: true }).then(again))}>
                        {t('i_have_seen_it')}
                      </Button>
                    }
                  >
                    {t('this_address_played_in_n_places', { n: x.most })}
                  </Notice>
                </div>
              )}
            </td>
            <td className="whitespace-nowrap max-sm:hidden">{until}</td>
            <td className="whitespace-nowrap text-muted max-md:hidden">{x.seen_at ? ago(x.seen_at) : t('never_used')}</td>
            <td>
              <Menu
                label={t('actions_for_name', { name: x.name || spaced(x.code) })}
                icon={<MoreVertical className="size-4" />}
                items={[
                  { label: t('edit'), icon: <Pencil />, onClick: () => edit(x) },
                  !!x.code && { label: t('copy_the_address'), icon: <Ticket />, onClick: () => void copy(new URL(d.listen + x.code, location.origin).href) },
                  !!x.email && d.mail_ready && { label: t('send_it_again'), icon: <Mail />, onClick: () => void run('mail', () => api.post(at(x) + '/mail').then(again), t('it_is_leaving')) },
                  {
                    label: t('give_a_new_address'),
                    icon: <RefreshCw />,
                    onClick: async () => {
                      if (await confirm({ title: t('give_a_new_address_question'), body: t('the_old_one_stops_now'), action: t('give_a_new_address') })) await run('new', () => api.post(at(x) + '/address').then(again))
                    },
                  },
                  { label: x.is_off ? t('turn_on') : t('turn_off'), icon: <Ban />, onClick: () => void run('off', () => api.put(at(x), { is_off: !x.is_off }).then(again)) },
                  {
                    label: t('delete'),
                    icon: <Trash2 />,
                    danger: true,
                    onClick: async () => {
                      if (await confirm({ title: t('delete_name_question', { name: x.name || spaced(x.code) }), body: t('their_address_stops_and_their_email_goes'), action: t('delete'), danger: true })) await run('del', () => api.del(at(x)).then(again))
                    },
                  },
                ]}
              />
            </td>
          </tr>
        )
      })}
    </Table>}
    </>
  )
}

function PersonForm({ x, mail, days, onClose, saved }: { x: Partial<Supporter>; mail: boolean; days: number; onClose: () => void; saved: () => Promise<void> }) {
  const s = useStation()
  const f = useForm({ name: x.name ?? '', email: x.email ?? '', until: x.id ? (x.until ? isoDay(new Date(x.until)) : '') : isoDay(new Date(Date.now() + days * 864e5)) })
  const save = async () => {
    const b = { ...f.v, until: f.v.until ? new Date(f.v.until + 'T23:59:59').toISOString() : null }
    await (x.id ? api.put(`${s.base}/supporters/${x.id}`, b) : api.post(s.base + '/supporters', b))
    await saved()
    onClose()
  }
  return (
    <FormDialog open title={x.id ? t('edit') : t('give_an_address')} onClose={onClose} onSubmit={save}>
      <Field label={t('name')}>
        <Input maxLength={60} {...f.text('name')} />
      </Field>
      <Field label={t('email')} help={mail ? (x.id ? undefined : t('the_address_goes_there_at_once')) : t('no_email_server_give_it_yourself')}>
        <Input type="email" {...f.text('email')} />
      </Field>
      <Field label={t('good_until')} help={t('empty_it_never_ends')}>
        <Input type="date" {...f.text('until')} />
      </Field>
    </FormDialog>
  )
}
