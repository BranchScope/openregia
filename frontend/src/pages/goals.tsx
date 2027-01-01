import { useQuery, useQueryClient } from '@tanstack/react-query'
import { EyeOff, Heart, HandCoins, Megaphone, MoreVertical, Pencil, Play, Plug, Plus, RefreshCw, Ticket, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { dateTime, money } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Gift, Goal } from '@/lib/types'
import { Button, CopyText, Dialog, Empty, ErrorBox, Field, FormDialog, Input, LinkButton, Loading, Menu, Meter, Notice, NumberInput, Page, Panel, Segmented, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'

const EMPTY: Partial<Goal> = { title: '', target: 0, currency: '', before: 0, link: '', page: true, video: 'sometimes', thanks: true, amounts: false, ask: true, is_enabled: true }
export const CURRENCIES = ['EUR', 'USD', 'GBP', 'CHF', 'AUD', 'BRL', 'CAD', 'CNY', 'CZK', 'DKK', 'HUF', 'INR', 'JPY', 'MXN', 'NOK', 'PLN', 'RON', 'RUB', 'SEK', 'TRY', 'UAH']

const useGoals = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'goals'], queryFn: () => api.get<Goal[]>(s.base + '/goals') })
}
const useGifts = (goal?: number) => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'gifts', goal], enabled: !!goal && s.can('studio'), queryFn: () => api.get<Gift[]>(`${s.base}/gifts?goal=${goal}`) })
}
const useAgain = () => {
  const s = useStation()
  const qc = useQueryClient()
  return () => Promise.all([qc.invalidateQueries({ queryKey: [s.id, 'goals'] }), qc.invalidateQueries({ queryKey: [s.id, 'gifts'] })])
}

export function GoalsPage() {
  const s = useStation()
  const q = useGoals()
  const [edit, setEdit] = useState<Partial<Goal> | null>(null)
  const [doors, setDoors] = useState(false)
  const [add, setAdd] = useState(false)
  const can = s.can('studio')
  const list = [...(q.data ?? [])].sort((a, b) => Number(b.is_enabled) - Number(a.is_enabled) || b.id - a.id)
  const on = list.find((g) => g.is_enabled)
  return (
    <Page
      title={t('goals_and_thanks')}
      intro={t('say_what_you_need_money_for')}
      actions={
        <>
          {s.can('profile') && (
            <LinkButton to={s.link('supporters')} icon={<Ticket className="size-4" />}>
              {t('who_supports_you')}
            </LinkButton>
          )}
          {s.can('webhooks') && (
            <Button icon={<Plug className="size-4" />} onClick={() => setDoors(true)}>
              {t('connect_a_service')}
            </Button>
          )}
          {can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
              {t('new_goal')}
            </Button>
          )}
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !list.length ? (
        <Panel>
          <Empty title={t('no_goals_yet')} icon={<HandCoins />}>
            {t('write_what_you_need_and_how_much')}
          </Empty>
        </Panel>
      ) : (
        <>
          <ul className="grid gap-4 lg:grid-cols-2">
            {list.map((g) => (
              <li key={g.id} className="rounded-panel bg-surface p-5">
                <GoalCard g={g} edit={() => setEdit(g)} />
              </li>
            ))}
          </ul>
          {on && can && (
            <Panel
              title={t('who_gave_something')}
              flush
              actions={
                <Button small icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
                  {t('write_down_a_gift')}
                </Button>
              }
            >
              <Gifts goal={on} />
            </Panel>
          )}
        </>
      )}
      {edit && <GoalForm x={edit} onClose={() => setEdit(null)} />}
      {doors && <Doors onClose={() => setDoors(false)} />}
      {add && on && <GiftForm goal={on} onClose={() => setAdd(false)} />}
    </Page>
  )
}

function GoalCard({ g, edit }: { g: Goal; edit: () => void }) {
  const s = useStation()
  const again = useAgain()
  const { run, busy } = useAction()
  const [who, setWho] = useState(false)
  const can = s.can('studio')
  const tried = [t('a_name_to_try'), t('another_name_to_try')]
  return (
    <div className="grid content-start gap-3">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className="text-lg leading-tight font-bold break-words">{g.title}</p>
          <p className="text-sm text-muted">{[g.page && t('on_the_page_of_the_station'), g.video && t('in_the_live_video')].filter(Boolean).join(', ') || t('nobody_sees_it_for_now')}</p>
        </div>
        {g.is_enabled && <Tag tone="ok">{t('active')}</Tag>}
        {can && (
          <Menu
            label={t('actions_for_name', { name: g.title })}
            icon={<MoreVertical className="size-4" />}
            items={[
              { label: t('edit'), icon: <Pencil />, onClick: edit },
              {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name_question', { name: g.title }), body: g.gifts ? t('who_gave_for_it_goes_too') : undefined, action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/goals/${g.id}`).then(again))
                },
              },
            ]}
          />
        )}
      </div>
      <Sum g={g} />
      <div className="flex flex-wrap items-center gap-2">
        {can && !g.is_enabled && (
          <Button variant="soft" busy={busy === 'on'} icon={<Play className="size-4" />} onClick={() => void run('on', () => api.put(`${s.base}/goals/${g.id}`, { is_enabled: true }).then(again))}>
            {t('make_it_the_active_goal')}
          </Button>
        )}
        {can && g.is_enabled && (g.page || g.video) && (
          <Button busy={busy === 'try'} icon={<Megaphone className="size-4" />} onClick={() => void run('try', () => api.post(`${s.base}/goals/${g.id}/try`, { name: tried[Date.now() % 2] }), t('the_thanks_are_on_the_page_and'))}>
            {t('try_the_thanks')}
          </Button>
        )}
        {can && !g.is_enabled && !!g.gifts && (
          <button className="min-h-8 text-sm font-semibold underline underline-offset-4" onClick={() => setWho(true)}>
            {plural(g.gifts, 'n_gifts')}
          </button>
        )}
      </div>
      {who && (
        <Dialog open size="lg" title={g.title} onClose={() => setWho(false)}>
          <Gifts goal={g} />
        </Dialog>
      )}
    </div>
  )
}

function Sum({ g }: { g: Goal }) {
  return (
    <div className="grid gap-1.5">
      <p className="flex flex-wrap items-baseline justify-between gap-x-4">
        <span className="num text-lg font-bold">{money(g.got, g.currency)}</span>
        {g.target > 0 && <span className="num text-sm text-muted">{g.got >= g.target ? t('goal_reached') : t('amount_to_go', { amount: money(g.target - g.got, g.currency) })}</span>}
      </p>
      {g.target > 0 && <Meter progress value={g.got} max={g.target} label={g.title} />}
    </div>
  )
}

const from = (service: string) => ({ hand: t('written_by_hand'), kofi: 'Ko-fi', stripe: 'Stripe', paypal: 'PayPal', coffee: 'Buy Me a Coffee' })[service] ?? t('another_service')

function Gifts({ goal }: { goal: Goal }) {
  const s = useStation()
  const again = useAgain()
  const q = useGifts(goal.id)
  const { run, busy } = useAction()
  const [edit, setEdit] = useState<Gift | null>(null)
  const show = (g: Gift, shown: boolean) => void run('s' + g.id, () => api.put(`${s.base}/gifts/${g.id}`, { shown }).then(again), shown ? t('the_thanks_are_on_their_way') : undefined)
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading />
  if (!q.data.length) return <Empty title={t('nobody_has_given_yet')}>{t('gifts_arrive_here_by_themselves')}</Empty>
  return (
    <>
      {goal.others > 0 && (
        <div className="p-5 pb-0">
          <Notice tone="amber">{t('some_gifts_are_in_another_currency', { currency: goal.currency })}</Notice>
        </div>
      )}
      <Table head={[t('name'), { label: t('amount'), className: 'text-right' }, { label: t('when'), className: 'max-sm:hidden' }, '']}>
        {q.data.map((g) => (
          <tr key={g.id}>
            <td className="w-full max-w-0">
              <p className="font-semibold break-words">{g.name || t('they_did_not_say_their_name')}</p>
              {g.text && <p className="text-note break-words text-muted">{g.text}</p>}
              <p className="text-note text-muted">{from(g.service)}</p>
            </td>
            <td className="num text-right whitespace-nowrap">
              {money(g.amount, g.currency)}
              {g.counts !== g.amount && <span className="block text-note text-muted">{g.counts ? t('it_counts_as_amount', { amount: money(g.counts, goal.currency) }) : t('it_does_not_count')}</span>}
            </td>
            <td className="whitespace-nowrap text-muted max-sm:hidden">{dateTime(g.created_at)}</td>
            <td>
              <div className="flex items-center justify-end gap-1">
                {goal.is_enabled && goal.thanks && !g.shown && (
                  <Button small variant="primary" busy={busy === 's' + g.id} icon={<Heart className="size-4" />} onClick={() => show(g, true)}>
                    {t('say_thanks')}
                  </Button>
                )}
                <Menu
                  label={t('actions_for_name', { name: g.name || t('they_did_not_say_their_name') })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    g.shown && { label: t('take_the_name_away'), icon: <EyeOff />, onClick: () => show(g, false) },
                    { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(g) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('remove_this_gift'), body: t('only_from_here_the_money_stays'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/gifts/${g.id}`).then(again))
                      },
                    },
                  ]}
                />
              </div>
            </td>
          </tr>
        ))}
      </Table>
      {edit && <GiftForm goal={goal} x={edit} onClose={() => setEdit(null)} />}
    </>
  )
}

const cents = (v: number | null) => Math.round((v ?? 0) * 100)

function GiftForm({ goal, x, onClose }: { goal: Goal; x?: Gift; onClose: () => void }) {
  const s = useStation()
  const again = useAgain()
  const f = useForm({ name: x?.name ?? '', text: '', amount: x ? x.counts : 0, shown: x?.shown ?? goal.thanks })
  const save = async () => {
    await (x ? api.put(`${s.base}/gifts/${x.id}`, { name: f.v.name, counts: f.v.amount }) : api.post(s.base + '/gifts', f.v))
    await again()
    onClose()
  }
  return (
    <FormDialog open title={x ? t('edit_the_gift') : t('write_down_a_gift')} onClose={onClose} onSubmit={save}>
      <Field label={t('name')} help={t('leave_it_empty_for_who_wants')}>
        <Input maxLength={40} {...f.text('name')} />
      </Field>
      <Field label={x && x.currency !== goal.currency ? t('how_much_it_counts_for_the_goal') : t('amount')} help={x && x.currency !== goal.currency ? t('they_gave_amount', { amount: money(x.amount, x.currency) }) : undefined}>
        <NumberInput unit={goal.currency} value={f.v.amount ? f.v.amount / 100 : null} onValue={(v) => f.set('amount', cents(v))} />
      </Field>
      {!x && goal.thanks && <Switch {...f.flag('shown')} label={t('say_thanks_right_away')} help={t('the_name_goes_on_the_page_and')} />}
    </FormDialog>
  )
}

function GoalForm({ x, onClose }: { x: Partial<Goal>; onClose: () => void }) {
  const s = useStation()
  const again = useAgain()
  const f = useForm(x)
  const currency = f.v.currency || (navigator.language.endsWith('US') ? 'USD' : 'EUR')
  const save = async () => {
    const { id: _id, got: _got, gifts: _gifts, others: _others, ...b } = { ...f.v, currency }
    await (x.id ? api.put(`${s.base}/goals/${x.id}`, b) : api.post(s.base + '/goals', b))
    await again()
    onClose()
  }
  const amount = (k: 'target' | 'before') => ({ value: f.v[k] ? f.v[k]! / 100 : null, onValue: (v: number | null) => f.set(k, cents(v)), unit: currency })
  return (
    <FormDialog open title={x.id ? t('edit_the_goal') : t('new_goal')} onClose={onClose} onSubmit={save}>
      <Field label={t('what_you_need')} help={t('for_example_a_new_microphone')}>
        <Input required maxLength={80} {...f.text('title')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('how_much_you_need')} help={t('empty_there_is_no_sum_to_reach')}>
          <NumberInput {...amount('target')} />
        </Field>
        <Field label={t('currency')}>
          <Select value={currency} onChange={(e) => f.set('currency', e.target.value)}>
            {[...new Set([currency, ...CURRENCIES])].map((c) => (
              <option key={c}>{c}</option>
            ))}
          </Select>
        </Field>
      </div>
      <Field label={t('what_you_already_have')} help={t('for_example_what_you_collected')}>
        <NumberInput {...amount('before')} />
      </Field>
      <Field label={t('where_to_give')} help={t('the_address_of_your_page_on')}>
        <Input type="url" placeholder="https://" {...f.text('link')} />
      </Field>
      <Switch {...f.flag('page')} label={t('show_it_on_the_public_page')} />
      <Segmented
        label={t('in_the_live_video')}
        value={f.v.video ?? ''}
        onChange={(v) => f.set('video', v)}
        options={[
          { value: '', label: t('camera_never') },
          { value: 'sometimes', label: t('now_and_then') },
          { value: 'always', label: t('always') },
        ]}
      />
      {f.v.video === 'sometimes' && <p className="-mt-2 text-note text-muted">{t('every_five_minutes_and_when')}</p>}
      <Switch {...f.flag('thanks')} label={t('thank_who_gives_by_name')} help={t('on_the_page_and_in_the_video')} />
      {f.v.thanks && (
        <>
          <Switch {...f.flag('ask')} label={t('first_i_check_the_name')} help={t('people_can_write_anything_as')} />
          <Switch {...f.flag('amounts')} label={t('say_how_much_they_gave_too')} />
        </>
      )}
    </FormDialog>
  )
}

interface DoorsData {
  addresses: Record<string, string>
  set: Record<string, boolean>
}
/** Where to tell each service to knock. */
function Doors({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const key = [s.id, 'gift-services']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<DoorsData>(s.base + '/gifts/services') })
  const [open, setOpen] = useState('kofi')
  const [secret, setSecret] = useState('')
  const { run, busy } = useAction()
  const list = [
    { id: 'kofi', name: 'Ko-fi', how: t('how_to_connect_kofi'), secret: t('verification_token') },
    { id: 'paypal', name: 'PayPal', how: t('how_to_connect_paypal'), secret: '' },
    { id: 'stripe', name: 'Stripe', how: t('how_to_connect_stripe'), secret: t('signing_secret') },
    { id: 'coffee', name: 'Buy Me a Coffee', how: t('how_to_connect_coffee'), secret: t('signing_secret') },
    { id: 'other', name: t('another_service'), how: t('how_to_connect_other'), secret: '' },
  ]
  const x = list.find((y) => y.id === open)!
  const put = (v: string) => run('save', () => api.put<DoorsData>(s.base + '/gifts/services', { [open]: v }).then((r) => (qc.setQueryData(key, r), setSecret(''))), t('saved'))
  return (
    <Dialog open title={t('connect_a_service')} onClose={onClose}>
      <div className="grid gap-4">
        <p className="text-sm text-muted">{t('the_money_goes_straight_to_you')}</p>
        {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
        {!q.data ? (
          <Loading />
        ) : (
          <>
            <Field label={t('where_people_give')}>
              <Select value={open} onChange={(e) => (setOpen(e.target.value), setSecret(''))}>
                {list.map((y) => (
                  <option key={y.id} value={y.id}>
                    {y.name}
                  </option>
                ))}
              </Select>
            </Field>
            <p className="text-sm leading-relaxed whitespace-pre-line">{x.how}</p>
            <div className="grid gap-1.5">
              <p className="text-sm font-semibold">{t('address_to_paste_there')}</p>
              <CopyText text={new URL(q.data.addresses[open], location.origin).href} />
            </div>
            {x.secret && (
              <form
                className="grid gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void put(secret)
                }}
              >
                <Field label={x.secret} help={q.data.set[open] ? t('it_is_saved_write_another_to') : t('it_tells_the_true_messages_from')}>
                  <Input type="password" autoComplete="off" value={secret} placeholder={q.data.set[open] ? '••••••••' : ''} onChange={(e) => setSecret(e.target.value)} />
                </Field>
                <div className="flex flex-wrap gap-2">
                  <Button type="submit" variant="primary" disabled={!secret} busy={busy === 'save'}>
                    {t('save')}
                  </Button>
                  {q.data.set[open] && <Button onClick={() => void put('')}>{t('remove_it')}</Button>}
                </div>
              </form>
            )}
            {open === 'other' && <Textarea readOnly rows={3} className="font-mono text-note" aria-label={t('example')} value={'{"id": "1234", "name": "Anna", "amount": "5.00",\n "currency": "EUR", "message": "Hello!"}'} />}
            <div className="border-t border-line pt-4">
              <button
                className="flex min-h-9 items-center gap-2 text-sm font-semibold underline underline-offset-4"
                onClick={async () => {
                  if (await confirm({ title: t('make_new_addresses_question'), body: t('the_old_ones_stop_working'), action: t('make_new_addresses') })) await run('new', () => api.post<DoorsData>(s.base + '/gifts/services').then((r) => (qc.setQueryData(key, r), toast(t('saved')))))
                }}
              >
                <RefreshCw className="size-4" />
                {t('make_new_addresses')}
              </button>
            </div>
          </>
        )}
      </div>
    </Dialog>
  )
}

/** The goal and the names to thank, next to the desk of who is live. */
export function StudioGoal() {
  const s = useStation()
  const again = useAgain()
  const goal = useGoals().data?.find((g) => g.is_enabled)
  const gifts = useGifts(goal?.id).data
  const { run, busy } = useAction()
  const [add, setAdd] = useState(false)
  if (!goal || !s.can('studio')) return null
  const waiting = goal.thanks ? (gifts ?? []).filter((g) => !g.shown).slice(0, 5) : []
  return (
    <Panel
      title={goal.title}
      actions={
        <Button small icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
          {t('write_down_a_gift')}
        </Button>
      }
    >
      <Sum g={goal} />
      {!!waiting.length && (
        <ul className="mt-4 grid gap-3">
          {waiting.map((g) => (
            <li key={g.id} className="flex items-center gap-3">
              <span className="min-w-0 flex-1">
                <span className="block font-semibold break-words">{g.name || t('they_did_not_say_their_name')}</span>
                <span className="num text-note text-muted">{money(g.amount, g.currency)}</span>
              </span>
              <Button small variant="primary" busy={busy === 's' + g.id} icon={<Heart className="size-4" />} onClick={() => void run('s' + g.id, () => api.put(`${s.base}/gifts/${g.id}`, { shown: true }).then(again), t('the_thanks_are_on_their_way'))}>
                {t('say_thanks')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {add && <GiftForm goal={goal} onClose={() => setAdd(false)} />}
    </Panel>
  )
}
