import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, BadgeEuro, Check, Copy, Download, FileText, Mail, MoreVertical, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { api } from '@/lib/api'
import { DAYS, addDays, day, dayShort, int, isoDay, money, timeOfDay, timeRange } from '@/lib/format'
import { LANGUAGES, plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Menu, NumberInput, Page, Panel, Select, Switch, Table, Tag, Textarea, confirm, useAction, useForm } from '@/ui'
import { DayButtons } from '@/ui/schedule-editor'
import { CURRENCIES } from './goals'

/** The button that goes away with its line leaves the keyboard on the one that adds another. */
const next = (b: HTMLElement) => b.closest('fieldset')?.querySelector<HTMLElement>(':scope > div:last-child button:last-child')?.focus()

interface Band {
  from: number
  to: number
  days: number[]
  price: number
}
interface Cell {
  all: number
  taken: number
  asked: number
  other: number
  free: number
}
interface Sales {
  per_hour: number
  currency: string
  bands: Band[]
  per_thousand: number
  issuer: string
  mail: string
  tax: number
  tax_name: string
  valid: number
  terms: string
}
interface Data {
  sales: Sales
  room: { from: string; to: string; bands: (Band & Cell & { people: number; based: number })[]; days: { day: string; cells: (Cell | null)[] }[] }
  mail_ready: boolean
  locale: string
}
interface Line extends Band {
  per_day: number
  text: string
  count: number
  people: number
}
interface Quote {
  id: number
  number: string
  day: string
  until: string
  state: 'draft' | 'sent' | 'yes' | 'no'
  customer: string
  address: string
  email: string
  start: string
  end: string
  lines: Line[]
  currency: string
  discount: number
  tax: number
  tax_name: string
  notes: string
  issuer: string
  terms: string
  people: boolean
  locale: string
  sponsors: number[]
  sent_at: string | null
  sums: { lines: number; discount: number; tax: number; total: number }
}

const noon = (d: string) => d + 'T12:00:00'
const HOURS = Array.from({ length: 25 }, (_, h) => h)
const daysOf = (l: number[]) => (!l.length || l.length === 7 ? t('every_day') : l.join() === '1,2,3,4,5' ? t('monday_to_friday') : l.join() === '6,7' ? t('saturday_and_sunday') : l.map((d) => DAYS[d - 1]).join(', '))
const nameOf = (b: Band) => `${daysOf(b.days)}, ${timeRange(b.from, b.to)}`
const STATE = { draft: t('not_sent_yet'), sent: t('waiting_for_an_answer'), yes: t('they_said_yes'), no: t('they_said_no') }

/** What can still be sold of the ad breaks, at what price, and the quotes for the customers. */
export function AdSalesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: [s.id, 'ad-sales'], queryFn: () => api.get<Data>(s.base + '/ad-sales') })
  const quotes = useQuery({ queryKey: [s.id, 'quotes'], queryFn: () => api.get<Quote[]>(s.base + '/quotes') })
  const [edit, setEdit] = useState<Partial<Quote> | null>(null)
  const d = q.data
  const again = () => Promise.all(['ad-sales', 'quotes'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const write = () => setEdit({})
  return (
    <Page
      title={t('ad_breaks_to_sell')}
      intro={t('the_free_breaks_of_four_weeks')}
      actions={
        <>
          <LinkButton to={s.link('sponsors')} icon={<ArrowLeft className="size-4" />}>
            {t('sponsors')}
          </LinkButton>
          {!!d?.sales.bands.length && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={write}>
              {t('new_quote')}
            </Button>
          )}
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!d ? (
        !q.error && <Loading rows={8} />
      ) : (
        <>
          {d.sales.bands.length > 0 && <Free d={d} />}
          <Panel title={t('quotes')} flush>
            {quotes.error ? <ErrorBox error={quotes.error} retry={quotes.refetch} /> : !quotes.data ? <Loading /> : <Quotes list={quotes.data} mail={d.mail_ready} edit={setEdit} again={again} priced={!!d.sales.bands.length} />}
          </Panel>
          <Prices key={JSON.stringify(d.sales)} d={d} again={again} />
        </>
      )}
      {edit && d && <QuoteForm x={edit} d={d} onClose={() => setEdit(null)} saved={again} />}
    </Page>
  )
}

function Free({ d }: { d: Data }) {
  const { room: r, sales: x } = d
  const worth = r.bands.reduce((n, b) => n + b.free * b.price, 0)
  const free = r.bands.reduce((n, b) => n + b.free, 0)
  return (
    <Panel title={t('from_day_to_day', { from: day(noon(r.from)), to: day(noon(r.to)) })}>
      <div className="grid gap-5">
        <p>
          <b>{plural(free, 'n_free_breaks')}</b>
          {worth > 0 && ` ${t('they_are_worth', { amount: money(worth, x.currency) })}`}
        </p>
        <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {r.bands.map((b, i) => (
            <li key={i} className="grid content-start gap-1 rounded-ctl border border-line p-4">
              <b>{nameOf(b)}</b>
              <span>{t('n_free_of_all', { free: int(b.free), all: int(b.all) })}</span>
              <span className="h-2 overflow-hidden rounded-full bg-sunken" aria-hidden>
                <span className="block h-full rounded-full bg-brand" style={{ width: `${b.all ? (b.free / b.all) * 100 : 0}%` }} />
              </span>
              <span className="text-sm text-muted">
                {[b.taken > 0 && t('n_taken', { n: int(b.taken) }), b.asked > 0 && t('n_in_quotes', { n: int(b.asked) }), b.other > 0 && t('n_lost_to_live_shows', { n: int(b.other) })].filter(Boolean).join(', ')}
              </span>
              <span className="text-sm">{b.price ? t('amount_an_ad', { amount: money(b.price, x.currency) }) : t('no_price_yet')}</span>
              <span className="text-sm text-muted">{b.people >= 1 ? plural(Math.round(b.people), 'n_listening_from_n_days', { days: b.based }) : t(b.people > 0 ? 'less_than_one_listening' : 'too_few_days_to_say', { n: b.based })}</span>
            </li>
          ))}
        </ul>
        <details className="group">
          <summary className="min-h-9 cursor-pointer font-semibold underline underline-offset-4">{t('day_by_day_title')}</summary>
          <div className="mt-3 overflow-x-auto" tabIndex={0} role="region" aria-label={t('free_breaks_day_by_day')}>
            <table className="w-full text-sm">
              <thead>
                <tr className="text-left align-bottom text-muted">
                  <th scope="col" className="py-2 pr-3 font-semibold">
                    {t('day')}
                  </th>
                  {r.bands.map((b, i) => (
                    <th key={i} scope="col" className="px-2 py-2 font-semibold">
                      {timeRange(b.from, b.to)}
                      {b.days.length > 0 && <span className="block text-xs font-normal">{daysOf(b.days)}</span>}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {r.days.map((x) => (
                  <tr key={x.day} className="border-t border-line/60">
                    <th scope="row" className="py-1.5 pr-3 text-left font-normal whitespace-nowrap">
                      {dayShort(noon(x.day))}
                    </th>
                    {x.cells.map((c, i) => (
                      <td key={i} className="num px-2 py-1.5 whitespace-nowrap">
                        {c ? c.free ? <b>{t('free_of_all', { free: c.free, all: c.all })}</b> : <span className="text-muted">{t('none_free')}</span> : <span className="text-muted">–</span>}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
        <p className="text-note text-muted">{t('how_the_breaks_are_counted', { n: x.per_hour })}</p>
      </div>
    </Panel>
  )
}

function Prices({ d, again }: { d: Data; again: () => Promise<unknown> }) {
  const s = useStation()
  const f = useForm(d.sales)
  const { run, busy } = useAction()
  const put = (i: number, b: Partial<Band>) => f.set('bands', f.v.bands.map((x, j) => (i === j ? { ...x, ...b } : x)))
  const known = (b: Band) => d.room.bands.find((x) => x.from === b.from && x.to === b.to && x.days.join() === b.days.join())
  const suggested = (b: Band) => {
    const n = known(b)?.people ?? 0
    return n >= 1 && f.v.per_thousand ? Math.max(1, Math.round((n * f.v.per_thousand) / 1e5)) * 100 : 0
  }
  const start: Band[] = [
    { from: 7, to: 10, days: [1, 2, 3, 4, 5], price: 0 },
    { from: 10, to: 17, days: [1, 2, 3, 4, 5], price: 0 },
    { from: 17, to: 20, days: [1, 2, 3, 4, 5], price: 0 },
    { from: 20, to: 24, days: [1, 2, 3, 4, 5], price: 0 },
    { from: 8, to: 20, days: [6, 7], price: 0 },
  ]
  return (
    <Panel title={t('prices_and_your_data')}>
      <form
        className="grid max-w-4xl gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          void run('save', () => api.put(s.base + '/ad-sales', f.v).then(again), t('saved'))
        }}
      >
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label={t('ads_in_an_hour_at_most')} help={t('one_at_a_time_with_music_between')}>
            <NumberInput required min={1} max={12} value={f.v.per_hour} onValue={(v) => f.set('per_hour', v ?? 4)} />
          </Field>
          <Field label={t('currency')}>
            <Select value={f.v.currency} onChange={(e) => f.set('currency', e.target.value)}>
              {[...new Set([f.v.currency, ...CURRENCIES])].map((c) => (
                <option key={c}>{c}</option>
              ))}
            </Select>
          </Field>
          <Field label={t('a_thousand_people_are_worth')} help={t('only_to_suggest_the_prices')}>
            <NumberInput min={0} step="any" unit={f.v.currency} value={f.v.per_thousand / 100} onValue={(v) => f.set('per_thousand', Math.round((v ?? 0) * 100))} />
          </Field>
        </div>
        <fieldset className="grid gap-3">
          <legend className="mb-2 font-semibold">{t('the_price_of_an_ad')}</legend>
          {!f.v.bands.length && (
            <p className="text-sm text-muted">
              {t('without_prices_there_is_nothing_to_count')}{' '}
              <button type="button" className="font-semibold underline underline-offset-4" onClick={() => f.set('bands', start)}>
                {t('begin_with_five_common_ones')}
              </button>
            </p>
          )}
          {f.v.bands.map((b, i) => (
            <div key={i} role="group" aria-label={nameOf(b)} className="grid gap-3 rounded-ctl border border-line p-3">
              <div className="flex flex-wrap items-end gap-3">
                <Field label={t('from_time')} className="w-28">
                  <Select value={b.from} onChange={(e) => put(i, { from: +e.target.value, to: Math.max(b.to, +e.target.value + 1) })}>
                    {HOURS.slice(0, 24).map((h) => (
                      <option key={h} value={h}>{timeOfDay(h)}</option>
                    ))}
                  </Select>
                </Field>
                <Field label={t('to_time')} className="w-28">
                  <Select value={b.to} onChange={(e) => put(i, { to: +e.target.value })}>
                    {HOURS.slice(b.from + 1).map((h) => (
                      <option key={h} value={h}>{timeOfDay(h)}</option>
                    ))}
                  </Select>
                </Field>
                <Field label={t('an_ad_costs')} className="w-40">
                  <NumberInput required min={0} step="any" unit={f.v.currency} value={b.price / 100} onValue={(v) => put(i, { price: Math.round((v ?? 0) * 100) })} />
                </Field>
                {suggested(b) > 0 && suggested(b) !== b.price && (
                  <Button small type="button" className="mb-1" onClick={(e) => (e.currentTarget.parentElement?.querySelector('input')?.focus(), put(i, { price: suggested(b) }))}>
                    {t('use_amount', { amount: money(suggested(b), f.v.currency) })}
                  </Button>
                )}
                <IconButton type="button" className="mb-0.5 ml-auto" label={t('take_it_off')} onClick={(e) => (next(e.currentTarget), f.set('bands', f.v.bands.filter((_, j) => j !== i)))}>
                  <X className="size-4" />
                </IconButton>
              </div>
              <DayButtons days={b.days} onChange={(days) => put(i, { days })} />
            </div>
          ))}
          <div>
            <Button type="button" icon={<Plus className="size-4" />} onClick={() => f.set('bands', [...f.v.bands, { from: 7, to: 10, days: [], price: 0 }])}>
              {t('add_a_price')}
            </Button>
          </div>
        </fieldset>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('who_sells')} help={t('name_address_and_tax_number')} className="sm:col-span-2">
            <Textarea rows={3} maxLength={600} {...f.text('issuer')} />
          </Field>
          <Field label={t('email_for_the_answers')} help={t('who_gets_a_quote_answers_there')}>
            <Input type="email" {...f.text('mail')} />
          </Field>
          <Field label={t('a_quote_is_good_for')}>
            <NumberInput required min={1} max={366} unit={t('days_lowercase')} value={f.v.valid} onValue={(v) => f.set('valid', v ?? 30)} />
          </Field>
          <Field label={t('tax_percent')} help={t('zero_if_you_add_none')}>
            <NumberInput min={0} max={100} step="any" unit="%" value={f.v.tax / 100} onValue={(v) => f.set('tax', Math.round((v ?? 0) * 100))} />
          </Field>
          <Field label={t('name_of_the_tax')} help={t('such_as_vat')}>
            <Input maxLength={20} {...f.text('tax_name')} />
          </Field>
          <Field label={t('conditions')} help={t('how_to_pay_and_what_is_included')} className="sm:col-span-2">
            <Textarea rows={3} maxLength={3000} {...f.text('terms')} />
          </Field>
        </div>
        <div>
          <Button type="submit" variant="primary" busy={busy === 'save'}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Panel>
  )
}

function Quotes({ list, mail, edit, again, priced }: { list: Quote[]; mail: boolean; edit: (q: Partial<Quote>) => void; again: () => Promise<unknown>; priced: boolean }) {
  const s = useStation()
  const go = useNavigate()
  const { run } = useAction()
  const [send, setSend] = useState<Quote | null>(null)
  const at = (q: Quote) => `${s.base}/quotes/${q.id}`
  const say = (q: Quote, state: string) => run('state', () => api.put(at(q) + '/state', { state }).then(again))
  if (!list.length)
    return (
      <Empty title={t('no_quotes_yet')} icon={<FileText />}>
        {t(priced ? 'a_quote_is_a_pdf_ready_to_send' : 'first_write_the_prices_below')}
      </Empty>
    )
  return (
    <>
      <Table head={[t('customer'), { label: t('period'), className: 'max-md:hidden' }, { label: t('quote_total'), className: 'text-right' }, '']}>
        {list.map((q) => (
          <tr key={q.id}>
            <td className="w-full max-w-0">
              <p className="flex flex-wrap items-center gap-2 font-semibold wrap-anywhere">
                {q.customer}
                <Tag tone={q.state === 'yes' ? 'ok' : q.state === 'sent' ? 'amber' : 'neutral'}>{STATE[q.state]}</Tag>
              </p>
              <p className="text-note text-muted">
                {q.number}, {day(noon(q.day))}
                {q.state === 'sent' && q.until < isoDay(new Date()) && `, ${t('it_is_over')}`}
              </p>
            </td>
            <td className="whitespace-nowrap text-muted max-md:hidden">{t('from_day_to_day', { from: day(noon(q.start)), to: day(noon(q.end)) })}</td>
            <td className="num text-right whitespace-nowrap">{money(q.sums.total, q.currency)}</td>
            <td>
              <div className="flex items-center justify-end gap-1">
                <a href={`/api${at(q)}/pdf`} download title={t('download_the_pdf')} aria-label={t('download_the_pdf_of_name', { name: q.customer })} className="grid size-9 place-items-center rounded-ctl hover:bg-sunken">
                  <Download className="size-4" />
                </a>
                <Menu
                  label={t('actions_for_name', { name: q.customer })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    q.state === 'draft' && { label: t('edit'), icon: <Pencil />, onClick: () => edit(q) },
                    mail && !!q.email && q.state !== 'yes' && { label: t('send_it_by_email'), icon: <Mail />, onClick: () => setSend(q) },
                    q.state === 'draft' && { label: t('i_sent_it_myself'), icon: <Check />, onClick: () => void say(q, 'sent') },
                    q.state !== 'yes' && { label: t('they_said_yes'), icon: <Check />, onClick: () => void say(q, 'yes') },
                    q.state !== 'no' && !q.sponsors.length && { label: t('they_said_no'), icon: <X />, onClick: () => void say(q, 'no') },
                    q.state === 'yes' &&
                      !q.sponsors.length &&
                      s.can('playlists') && {
                        label: t('make_it_a_sponsor'),
                        icon: <BadgeEuro />,
                        onClick: async () => {
                          if (await confirm({ title: t('make_it_a_sponsor_question', { name: q.customer }), body: t('it_plays_nothing_until_it_has_a_recording'), action: t('make_it_a_sponsor') })) await run('sponsor', () => api.post(at(q) + '/sponsors').then(again).then(() => go(s.link('sponsors'))))
                        },
                      },
                    { label: t('copy_it_to_a_new_one'), icon: <Copy />, onClick: () => edit({ ...q, id: undefined, number: '', until: undefined }) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: q.number }), body: t('its_number_is_not_used_again'), action: t('delete'), danger: true })) await run('del', () => api.del(at(q)).then(again))
                      },
                    },
                  ]}
                />
              </div>
            </td>
          </tr>
        ))}
      </Table>
      {send && <SendQuote q={send} onClose={() => setSend(null)} saved={again} />}
    </>
  )
}

function SendQuote({ q, onClose, saved }: { q: Quote; onClose: () => void; saved: () => Promise<unknown> }) {
  const s = useStation()
  const [words, setWords] = useState('')
  return (
    <FormDialog
      open
      title={t('send_it_to_address', { address: q.email })}
      action={t('send')}
      onClose={onClose}
      onSubmit={async () => {
        await api.post(`${s.base}/quotes/${q.id}/mail`, { words })
        await saved()
        onClose()
      }}
    >
      <p className="text-sm">{t('the_pdf_goes_with_it')}</p>
      <Field label={t('message')} help={t('empty_two_words_of_ours')}>
        <Textarea rows={5} maxLength={3000} value={words} onChange={(e) => setWords(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

const daysIn = (start: string, end: string, days: number[]) => {
  let n = 0
  if (!start || !end) return 0
  for (let d = new Date(noon(start)), k = 0; isoDay(d) <= end && k < 367; d = addDays(d, 1), k++) if (!days.length || days.includes(d.getDay() || 7)) n++
  return n
}

function QuoteForm({ x, d, onClose, saved }: { x: Partial<Quote>; d: Data; onClose: () => void; saved: () => Promise<unknown> }) {
  const s = useStation()
  const a = d.sales
  const now = new Date()
  const f = useForm({
    customer: x.customer ?? '',
    address: x.address ?? '',
    email: x.email ?? '',
    start: x.start ?? isoDay(addDays(now, 7)),
    end: x.end ?? isoDay(addDays(now, 34)),
    until: x.until ?? isoDay(addDays(now, a.valid)),
    lines: x.lines ?? ([] as Line[]),
    discount: x.discount ?? 0,
    notes: x.notes ?? '',
    people: x.people ?? false,
    locale: x.locale ?? '',
    currency: x.id ? x.currency! : a.currency,
    tax: x.id ? x.tax! : a.tax,
    tax_name: x.id ? x.tax_name! : a.tax_name,
    issuer: x.id ? x.issuer! : a.issuer,
    terms: x.id ? x.terms! : a.terms,
  })
  const v = f.v
  const same = (l: Line, b: Band) => !l.text && l.from === b.from && l.to === b.to && l.days.join() === b.days.join()
  const put = (i: number, l: Partial<Line>) => f.set('lines', v.lines.map((y, j) => (i === j ? { ...y, ...l } : y)))
  const drop = (i: number) => f.set('lines', v.lines.filter((_, j) => j !== i))
  const count = (l: Line) => (l.text || !l.per_day ? l.count : daysIn(v.start, v.end, l.days) * l.per_day)
  const lines = v.lines.reduce((n, l) => n + count(l) * l.price, 0)
  const off = Math.round((lines * v.discount) / 100)
  const tax = Math.round(((lines - off) * v.tax) / 10000)
  const save = async () => {
    await (x.id ? api.put(`${s.base}/quotes/${x.id}`, v) : api.post(s.base + '/quotes', v))
    await saved()
    onClose()
  }
  const left = d.room.bands.filter((b) => !v.lines.some((l) => same(l, b)))
  return (
    <FormDialog open size="lg" title={x.id ? t('quote_number', { number: x.number! }) : t('new_quote')} onClose={onClose} onSubmit={save}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('customer')}>
          <Input required maxLength={120} {...f.text('customer')} />
        </Field>
        <Field label={t('email')}>
          <Input type="email" {...f.text('email')} />
        </Field>
        <Field label={t('address_and_tax_number')} className="sm:col-span-2">
          <Textarea rows={2} maxLength={400} {...f.text('address')} />
        </Field>
        <Field label={t('from_the_day')}>
          <Input type="date" required {...f.text('start')} />
        </Field>
        <Field label={t('to_the_day')}>
          <Input type="date" required min={v.start} {...f.text('end')} />
        </Field>
      </div>
      <fieldset className="grid gap-3">
        <legend className="mb-2 text-sm font-semibold">{t('what_you_offer')}</legend>
        {v.lines.map((l, i) => {
          const other = !l.per_day
          const b = d.room.bands.find((y) => same(l, y))
          return (
            <div key={i} role="group" aria-label={other ? l.text || t('something_else') : nameOf(l)} className="grid gap-3 rounded-ctl border border-line p-3">
              <div className="flex items-start justify-between gap-2">
                {other ? (
                  <Field label={t('what_it_is')} help={t('such_as_making_the_recording')} className="flex-1">
                    <Input required maxLength={200} value={l.text} onChange={(e) => put(i, { text: e.target.value })} />
                  </Field>
                ) : (
                  <b className="text-sm">{nameOf(l)}</b>
                )}
                <IconButton type="button" label={t('take_it_off')} onClick={(e) => (next(e.currentTarget), drop(i))}>
                  <X className="size-4" />
                </IconButton>
              </div>
              <div className="flex flex-wrap items-end gap-3">
                <Field label={other ? t('how_many') : t('times_a_day')} className="w-32">
                  <NumberInput required min={1} max={other ? 1000 : 200} value={other ? l.count : l.per_day} onValue={(n) => put(i, other ? { count: n || 1 } : { per_day: n || 1 })} />
                </Field>
                <Field label={other ? t('quote_each') : t('an_ad_costs')} className="w-40">
                  <NumberInput required min={0} step="any" unit={v.currency} value={l.price / 100} onValue={(n) => put(i, { price: Math.round((n ?? 0) * 100) })} />
                </Field>
                <p className="pb-2 text-sm">
                  {!other && `${plural(count(l), 'n_ads')}, `}
                  <b>{money(count(l) * l.price, v.currency)}</b>
                </p>
              </div>
              {b && b.free < count(l) && v.start <= d.room.to && v.end >= d.room.from && <p className="text-sm text-muted">{t('only_n_free_in_four_weeks', { n: int(b.free) })}</p>}
            </div>
          )
        })}
        <div className="flex flex-wrap gap-2">
          {left.map((b, i) => (
            <Button key={i} small type="button" icon={<Plus className="size-4" />} onClick={() => f.set('lines', [...v.lines, { from: b.from, to: b.to, days: b.days, price: b.price, per_day: 2, text: '', count: 0, people: 0 }])}>
              {nameOf(b)}
            </Button>
          ))}
          <Button small type="button" icon={<Plus className="size-4" />} onClick={() => f.set('lines', [...v.lines, { from: 0, to: 24, days: [], price: 0, per_day: 0, text: '', count: 1, people: 0 }])}>
            {t('something_else')}
          </Button>
        </div>
      </fieldset>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('discount')}>
          <NumberInput min={0} max={100} unit="%" value={v.discount} onValue={(n) => f.set('discount', n ?? 0)} />
        </Field>
        <Field label={t('good_until')}>
          <Input type="date" required {...f.text('until')} />
        </Field>
        <Field label={t('language')}>
          <Select {...f.text('locale')}>
            <option value="">{t('the_language_of_the_server')}</option>
            {LANGUAGES.map((l) => (
              <option key={l.code} value={l.code}>
                {l.name}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <Switch {...f.flag('people')} label={t('say_how_many_people_listen')} help={t('the_average_at_those_hours')} />
      <Field label={t('notes_for_the_customer')}>
        <Textarea rows={2} maxLength={2000} {...f.text('notes')} />
      </Field>
      <p className="text-right text-lg font-bold" aria-live="polite">
        {t('quote_total')}: {money(lines - off + tax, v.currency)}
        {tax > 0 && <span className="block text-sm font-normal text-muted">{t('of_which_tax', { tax: v.tax_name || t('quote_tax'), amount: money(tax, v.currency) })}</span>}
      </p>
    </FormDialog>
  )
}
