import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Download, Mail, MoreVertical, Pencil, RefreshCw, Send, Square, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { dateTime, day, timeOfDay } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, Notice, NumberInput, Page, Panel, SearchInput, Select, Switch, Table, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'

interface Plan {
  is_enabled: boolean
  day: number
  hour: number
  auto: boolean
  parts: string[]
  words: string
  pace: number
}
interface Part {
  kind: string
  title: string
  link: string
  open: string
  items: { title: string; text: string; link: string }[]
}
interface Issue {
  id: number
  day: string
  due_at: string
  state: 'draft' | 'ready' | 'sending' | 'sent' | 'stopped'
  title: string
  words: string
  parts: Part[]
  sent_at: string | null
  sent: number
  failed: number
  error: string
}
interface Reader {
  id: number
  email: string
  state: 'on' | 'waiting' | 'aside'
  asked_at: string
  confirmed_at: string | null
  error: string
}
interface Data {
  plan: Plan
  issues: Issue[]
  readers: { on: number; waiting: number; aside: number }
  next: string
  mail: boolean
  address: boolean
  page: boolean
}

const DAYS = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'] as const
const PARTS = [
  ['events', 'bulletin_events'],
  ['episodes', 'bulletin_episodes'],
  ['shows', 'bulletin_shows'],
  ['chart', 'bulletin_chart'],
] as const

/** The letter of the week: what it says, when it leaves and who receives it. */
export function LetterPage() {
  const s = useStation()
  const qc = useQueryClient()
  const key = [s.id, 'letter']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Data>(s.base + '/letter'), refetchInterval: (x) => (x.state.data?.issues.some((b) => b.state === 'sending') ? 5000 : false) })
  const again = () => qc.invalidateQueries({ queryKey: key })
  const d = q.data
  const now = d?.issues.find((b) => b.state === 'draft' || b.state === 'ready' || b.state === 'sending')
  const tz = s.overview?.station.timezone
  const old = d?.issues.filter((b) => b.state === 'sent' || b.state === 'stopped') ?? []
  return (
    <Page title={t('weekly_letter')} intro={t('weekly_letter_intro')}>
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !d ? (
        <Loading />
      ) : (
        <>
          {!d.mail && <Notice tone="amber">{t('first_set_up_the_email_server')}</Notice>}
          {!d.address && <Notice tone="amber">{t('first_write_the_public_address')}</Notice>}
          {d.plan.is_enabled && !d.page && <Notice tone="amber">{t('the_page_is_off_nobody_can_ask')}</Notice>}
          {d.plan.is_enabled && <Waiting d={d} b={now} again={again} />}
          {(d.plan.is_enabled || d.readers.on + d.readers.waiting + d.readers.aside > 0) && <Readers d={d} again={again} />}
          <Settings d={d} again={again} />
          {old.length > 0 && (
            <Panel title={t('letters_that_left')} flush>
              <Table head={[t('letter'), { label: t('arrived_to'), className: 'text-right' }, { label: t('did_not_arrive'), className: 'text-right max-sm:hidden' }]}>
                {old.map((b) => (
                  <tr key={b.id}>
                    <td className="w-full max-w-0">
                      <p className="flex flex-wrap items-center gap-2 font-semibold break-words">
                        {b.title}
                        {b.state === 'stopped' && <Tag>{t('stopped_by_you')}</Tag>}
                      </p>
                      <p className="text-note text-muted">{day(b.due_at, tz)}</p>
                    </td>
                    <td className="num text-right">{b.sent}</td>
                    <td className="num text-right max-sm:hidden">{b.failed}</td>
                  </tr>
                ))}
              </Table>
            </Panel>
          )}
        </>
      )}
    </Page>
  )
}

function Waiting({ d, b, again }: { d: Data; b?: Issue; again: () => Promise<unknown> }) {
  const s = useStation()
  const [edit, setEdit] = useState(false)
  const act = useAction()
  const post = (path: string) => act.run('write', async () => (await api.post(`${s.base}/letter/issues${path}`), again()))
  const state = (x: string) => act.run(x, async () => (await api.put(`${s.base}/letter/issues/${b!.id}/state`, { state: x }), again()))
  const tz = s.overview?.station.timezone
  const when = (x: string) => dateTime(x, tz)
  if (!b)
    return (
      <Panel title={t('the_next_letter')}>
        <Empty
          title={t('it_is_not_written_yet')}
          action={
            <Button busy={!!act.busy} onClick={() => post('')}>
              {t('write_it_now')}
            </Button>
          }
        >
          {t('it_writes_itself_the_day_before', { time: when(d.next) })}
        </Empty>
      </Panel>
    )
  const leaves = b.state === 'ready' || d.plan.auto
  return (
    <Panel
      title={t('the_next_letter')}
      actions={
        b.state === 'sending' ? (
          <Button icon={<Square className="size-4" />} busy={!!act.busy} onClick={async () => (await confirm({ title: t('stop_this_letter'), body: t('who_has_it_keeps_it'), action: t('stop'), danger: true })) && state('stopped')}>
            {t('stop')}
          </Button>
        ) : (
          <div className="flex flex-wrap gap-2">
            <Button icon={<Pencil className="size-4" />} onClick={() => setEdit(true)}>
              {t('correct_it')}
            </Button>
            {b.state === 'draft' ? (
              <Button variant="primary" icon={<Check className="size-4" />} busy={!!act.busy} onClick={() => state('ready')}>
                {t('yes_send_it')}
              </Button>
            ) : (
              <Button icon={<X className="size-4" />} busy={!!act.busy} onClick={() => state('draft')}>
                {t('take_the_yes_back')}
              </Button>
            )}
            <Menu
              label={t('more_actions')}
              icon={<MoreVertical className="size-4" />}
              items={[
                { label: t('send_it_to_me_first'), icon: <Mail className="size-4" />, onClick: () => act.run('try', async () => toast(t('sent_to_address', { address: (await api.post<{ to: string }>(`${s.base}/letter/issues/${b.id}/try`)).to }))) },
                { label: t('send_it_now'), icon: <Send className="size-4" />, onClick: async () => (await confirm({ title: t('send_it_now_question'), body: plural(d.readers.on, 'it_leaves_for_n_people'), action: t('send_it_now') })) && state('sending') },
                { label: t('write_it_again'), icon: <RefreshCw className="size-4" />, onClick: async () => (await confirm({ title: t('write_it_again_question'), body: t('what_you_corrected_is_lost'), action: t('write_it_again') })) && post(`/${b.id}/again`) },
                { label: t('not_this_week'), icon: <Trash2 className="size-4" />, danger: true, onClick: async () => (await confirm({ title: t('no_letter_this_week'), body: t('the_next_one_writes_itself'), action: t('not_this_week'), danger: true })) && state('skipped') },
              ]}
            />
          </div>
        )
      }
    >
      <div className="grid gap-4">
        <p role="status" className="flex flex-wrap items-center gap-2 text-sm">
        <Tag tone={b.state === 'sending' ? 'brand' : leaves ? 'ok' : 'amber'}>{b.state === 'sending' ? t('it_is_leaving') : b.state === 'ready' ? t('you_said_yes') : t('to_be_read')}</Tag>
        {b.state === 'sending' ? plural(b.sent, 'sent_to_n_of_total', { total: d.readers.on }) : t(leaves ? 'it_leaves_on' : 'it_waits_for_your_yes_from', { time: when(b.due_at) })}
      </p>
      {b.error && <Notice tone="amber">{t('nothing_leaves_now', { error: b.error })}</Notice>}
      <article className="grid max-w-[68ch] gap-4 rounded-panel border border-line p-4 sm:p-5">
        <h3 className="text-lg font-extrabold break-words">{b.title}</h3>
        {b.words && <p className="break-words whitespace-pre-line">{b.words}</p>}
        {b.parts.map((p, i) => (
          <section key={i} className="grid gap-2">
            <h4 className="font-bold">{p.title}</h4>
            <ul className="grid gap-1.5 text-sm">
              {p.items.map((x, j) => (
                <li key={j} className="break-words">
                  <span className="font-semibold">{x.title}</span>
                  {x.text && <span className="block text-muted">{x.text}</span>}
                </li>
              ))}
            </ul>
          </section>
        ))}
      </article>
      </div>
      {edit && <Correct b={b} again={again} onClose={() => setEdit(false)} />}
    </Panel>
  )
}

function Correct({ b, again, onClose }: { b: Issue; again: () => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const f = useForm({ title: b.title, words: b.words, parts: b.parts })
  const part = (i: number, x: Partial<Part>) => f.set('parts', f.v.parts.map((p, k) => (k === i ? { ...p, ...x } : p)))
  const item = (i: number, j: number, x: Partial<Part['items'][0]>) => part(i, { items: f.v.parts[i].items.map((y, k) => (k === j ? { ...y, ...x } : y)) })
  return (
    <FormDialog
      open
      size="lg"
      title={t('correct_the_letter')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`${s.base}/letter/issues/${b.id}`, f.v)
        await again()
        onClose()
      }}
    >
      <Field label={t('title')}>
        <Input required maxLength={150} {...f.text('title')} />
      </Field>
      <Field label={t('how_it_begins')}>
        <Textarea rows={4} maxLength={5000} {...f.text('words')} />
      </Field>
      {f.v.parts.map((p, i) => (
        <fieldset key={i} className="grid gap-3 rounded-ctl border border-line p-3">
          <legend className="px-1 text-sm font-semibold">{p.title}</legend>
          {p.items.map((x, j) => (
            <div key={j} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
              <div className="grid gap-2 sm:grid-cols-2">
                <Input aria-label={t('title_of_item', { n: j + 1 })} maxLength={200} value={x.title} onChange={(e) => item(i, j, { title: e.target.value })} />
                <Input aria-label={t('text_of_item', { n: j + 1 })} maxLength={400} value={x.text} onChange={(e) => item(i, j, { text: e.target.value })} />
              </div>
              <IconButton label={t('take_out_title', { title: x.title })} onClick={() => part(i, { items: p.items.filter((_, k) => k !== j) })}>
                <X className="size-4" />
              </IconButton>
            </div>
          ))}
          {!p.items.length && <p className="text-sm text-muted">{t('this_part_stays_out')}</p>}
        </fieldset>
      ))}
    </FormDialog>
  )
}

function Settings({ d, again }: { d: Data; again: () => Promise<unknown> }) {
  const s = useStation()
  const f = useForm(d.plan)
  const act = useAction()
  return (
    <Panel title={t('how_it_goes')}>
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          void act.run('save', async () => (await api.put(s.base + '/letter', f.v), again()), t('saved'))
        }}
      >
        <Switch {...f.flag('is_enabled')} label={t('write_a_letter_every_week')} help={t('people_ask_for_it_on_your_page')} />
        {f.v.is_enabled && (
          <>
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label={t('it_leaves_every')}>
                <Select value={f.v.day} onChange={(e) => f.set('day', +e.target.value)}>
                  {DAYS.map((x, i) => (
                    <option key={x} value={i + 1}>
                      {t(x)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('at_what_time')}>
                <Select value={f.v.hour} onChange={(e) => f.set('hour', +e.target.value)}>
                  {Array.from({ length: 24 }, (_, h) => (
                    <option key={h} value={h}>
                      {timeOfDay(h)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('emails_in_a_minute')} help={t('slower_is_safer')}>
                <NumberInput required min={1} max={300} value={f.v.pace} onValue={(v) => f.set('pace', v ?? 20)} />
              </Field>
            </div>
            <Switch {...f.flag('auto')} label={t('it_leaves_without_a_yes')} help={t('otherwise_it_waits_for_you')} />
            <fieldset className="grid gap-1">
              <legend className="mb-1 text-sm font-semibold">{t('what_is_in_it')}</legend>
              {PARTS.map(([k, label]) => (
                <Switch key={k} checked={f.v.parts.includes(k)} onChange={(on) => f.set('parts', on ? [...f.v.parts, k] : f.v.parts.filter((x) => x !== k))} label={t(label)} />
              ))}
            </fieldset>
            <Field label={t('how_every_letter_begins')} help={t('such_as_hello_from_all_of_us')}>
              <Textarea rows={3} maxLength={2000} {...f.text('words')} />
            </Field>
          </>
        )}
        <Button type="submit" variant="primary" busy={!!act.busy} className="justify-self-start">
          {t('save')}
        </Button>
      </form>
    </Panel>
  )
}

function Readers({ d, again }: { d: Data; again: () => Promise<unknown> }) {
  const s = useStation()
  const [search, setSearch] = useState('')
  const [state, setState] = useState('')
  const q = useQuery({ queryKey: [s.id, 'letter', 'readers', search, state], queryFn: () => api.get<Reader[]>(`${s.base}/letter/readers${qs({ search, state })}`) })
  const act = useAction()
  const n = d.readers
  const tz = s.overview?.station.timezone
  return (
    <Panel
      title={t('who_receives_it')}
      actions={
        n.on > 0 && (
          <a href={`/api${s.base}/letter/readers?format=csv`} download className={btn('soft')}>
            <Download className="size-4" />
            {t('download_the_list')}
          </a>
        )
      }
    >
      <div className="grid gap-4">
      <p className="text-sm">
        {plural(n.on, 'n_people_receive_it')}
        {n.waiting > 0 && ` ${plural(n.waiting, 'n_have_not_confirmed')}`}
        {n.aside > 0 && ` ${plural(n.aside, 'n_addresses_do_not_work')}`}
      </p>
      <p className="max-w-[68ch] text-note text-muted">{t('these_addresses_are_only_for_this')}</p>
      {n.on + n.waiting + n.aside > 0 && (
        <>
          <div className="flex flex-wrap gap-3">
            <SearchInput value={search} onChange={setSearch} placeholder={t('search_an_address')} className="min-w-56 flex-1" />
            <Select aria-label={t('which_ones')} value={state} onChange={(e) => setState(e.target.value)} className="w-auto">
              <option value="">{t('everybody')}</option>
              <option value="on">{t('who_receives_it')}</option>
              <option value="waiting">{t('not_confirmed_yet')}</option>
              <option value="aside">{t('set_aside')}</option>
            </Select>
          </div>
          {q.error ? (
            <ErrorBox error={q.error} />
          ) : !q.data ? (
            <Loading />
          ) : !q.data.length ? (
            <p className="text-sm text-muted">{t('nothing_found')}</p>
          ) : (
            <Table head={[t('address'), { label: t('since'), className: 'max-sm:hidden' }, '']}>
              {q.data.map((r) => (
                <tr key={r.id}>
                  <td className="w-full max-w-0">
                    <p className="flex flex-wrap items-center gap-2 font-semibold break-all">
                      {r.email}
                      {r.state === 'waiting' ? <Tag>{t('not_confirmed_yet')}</Tag> : r.state === 'aside' && <Tag tone="amber">{t('set_aside')}</Tag>}
                    </p>
                    {r.error && <p className="text-note break-words text-muted">{r.error}</p>}
                  </td>
                  <td className="num whitespace-nowrap max-sm:hidden">{day(r.confirmed_at ?? r.asked_at, tz)}</td>
                  <td>
                    <IconButton
                      label={t('remove_address', { address: r.email })}
                      onClick={async () => (await confirm({ title: t('remove_address_question', { address: r.email }), body: t('they_can_ask_again'), action: t('remove'), danger: true })) && act.run('remove', async () => (await api.del(`${s.base}/letter/readers/${r.id}`), again()))}
                    >
                      <Trash2 className="size-4" />
                    </IconButton>
                  </td>
                </tr>
              ))}
            </Table>
          )}
          {q.data?.length === 200 && <p className="text-note text-muted">{t('only_the_last_200')}</p>}
        </>
      )}
      </div>
    </Panel>
  )
}
