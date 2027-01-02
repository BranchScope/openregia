import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, ExternalLink, Search, Trash2, UserSearch } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { date, dateTime, listed } from '@/lib/format'
import { LANGUAGES, plural, t } from '@/lib/i18n'
import { HOLES, NoticeText } from '@/public/notice'
import type { NoticeView } from '@/public/notice'
import { useStation } from '@/lib/station'
import { Button, Checkbox, Empty, ErrorBox, Field, Input, Loading, Notice, Page, Panel, Select, Switch, Tabs, Tag, Textarea, btn, confirm, toast, useAction } from '@/ui'

interface Privacy {
  on: boolean
  who: string
  address: string
  email: string
  officer: string
  server: string
  code: string
  more: string
  lang: string
}
interface View {
  privacy: Privacy
  notice: NoticeView
  address: string
  has_code: boolean
  locale: string
}
interface Found {
  table: string
  what: string
  stays: boolean
  ask: string
  page: string
  count: number
  cols: [string, string][] // the column, and what it is called
  rows: { key: string; said: boolean; row: Record<string, any> }[] // said: it only talks about them
}
interface Answer {
  found: Found[]
  apart: [string, string][]
  users: boolean
}

export function PrivacyPage() {
  const s = useStation()
  const people = s.can('privacy') && (useParams().view === 'people' || !s.can('profile'))
  return (
    <Page title={t('privacy_page')} intro={t('privacy_intro')}>
      {s.can('profile') && s.can('privacy') && (
        <Tabs
          items={[
            { to: s.link('privacy'), label: t('privacy_tab_notice'), end: true },
            { to: s.link('privacy/people'), label: t('privacy_tab_people') },
          ]}
        />
      )}
      {people ? <Person /> : <TheNotice />}
    </Page>
  )
}

/** What people write in the form. It starts over only when this changes on the server, not each time the page asks again. */
const typed = ({ on, who, address, email, officer, server, code, more, lang }: Privacy) => JSON.stringify([on, who, address, email, officer, server, code, more, lang])

function TheNotice() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'privacy'], queryFn: () => api.get<View>(s.base + '/privacy') })
  return q.error && !q.data ? <ErrorBox error={q.error} retry={q.refetch} /> : !q.data ? <Loading /> : <Writing key={typed(q.data.privacy)} v={q.data} />
}

function Writing({ v }: { v: View }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const below = useRef<HTMLDivElement>(null) // the keyboard goes on from here when the notice above goes away
  const [p, setP] = useState(v.privacy)
  const set = (x: Partial<Privacy>) => setP({ ...p, ...x })
  const save = (x: Privacy, seen = false) =>
    run(seen ? 'seen' : 'save', async () => {
      qc.setQueryData([s.id, 'privacy'], await api.put<View>(s.base + '/privacy', { ...x, seen }))
      await qc.invalidateQueries({ queryKey: [s.id, 'overview'] })
    })
  const fresh = v.notice.parts.filter((x) => x.new).length
  const text = (k: 'who' | 'address' | 'email' | 'officer' | 'server') => ({ value: p[k], onChange: (e: { target: { value: string } }) => set({ [k]: e.target.value }) })
  const own = LANGUAGES.find((l) => l.code === v.locale)?.name ?? 'English'
  return (
    <>
      {fresh > 0 && (
        <Notice
          tone="amber"
          action={
            <Button small busy={busy === 'seen'} onClick={() => (below.current?.focus({ preventScroll: true }), void save(v.privacy, true))}>
              {t('privacy_i_read')}
            </Button>
          }
        >
          {plural(fresh, 'privacy_news')}
        </Notice>
      )}
      <div ref={below} tabIndex={-1} className="grid items-start gap-6 outline-none xl:grid-cols-2">
        <Panel title={t('privacy_only_you_know')}>
          <form
            className="grid max-w-3xl gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              void save(p)
            }}
          >
            <p className="text-sm text-muted">{t('privacy_only_you_know_help')}</p>
            <Field label={t('privacy_who')} help={t('privacy_who_help')}>
              <Input maxLength={200} {...text('who')} />
            </Field>
            <Field label={t('privacy_address')}>
              <Input maxLength={300} {...text('address')} />
            </Field>
            <Field label={t('privacy_email')}>
              <Input type="email" maxLength={200} {...text('email')} />
            </Field>
            <Field label={t('privacy_server')} help={t('privacy_server_help')}>
              <Input maxLength={300} {...text('server')} />
            </Field>
            <Field label={t('privacy_officer')} help={t('privacy_officer_help')}>
              <Input maxLength={300} {...text('officer')} />
            </Field>
            {v.has_code && (
              <Field label={t('privacy_code')} help={t('privacy_code_help')}>
                <Textarea maxLength={3000} value={p.code} onChange={(e) => set({ code: e.target.value })} />
              </Field>
            )}
            <Field label={t('privacy_more')}>
              <Textarea rows={4} maxLength={10000} value={p.more} onChange={(e) => set({ more: e.target.value })} />
            </Field>
            <Field label={t('privacy_lang')}>
              <Select value={p.lang} onChange={(e) => set({ lang: e.target.value })}>
                <option value="">{t('privacy_lang_same', { language: own })}</option>
                {LANGUAGES.map((l) => (
                  <option key={l.code} value={l.code}>
                    {l.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Switch checked={p.on} onChange={(on) => set({ on })} label={t('privacy_open')} help={t('privacy_open_help')} />
            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" variant="primary" busy={busy === 'save'}>
                {t('save')}
              </Button>
              {v.address && (
                <a className={btn('soft')} href={v.address} target="_blank" rel="noreferrer">
                  <ExternalLink className="size-4" />
                  {t('privacy_see_page')}
                </a>
              )}
            </div>
            <p className="text-note text-muted">{t('privacy_not_legal')}</p>
          </form>
        </Panel>
        <Panel title={t('privacy_as_it_is')}>
          <div className="grid gap-6">
            {v.notice.missing.length > 0 && <Notice>{t('privacy_missing', { what: listed(v.notice.missing.map((x) => t(HOLES[x]))) })}</Notice>}
            <NoticeText n={v.notice} h="h3" />
          </div>
        </Panel>
      </div>
    </>
  )
}

/** A value of a table, for people. */
function plain(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (Array.isArray(v)) return v.map(plain).join(', ')
  if (typeof v === 'string') return /^\d{4}-\d\d-\d\dT\d\d:\d\d/.test(v) ? (v.length > 10 ? dateTime(v) : date(v)) : v
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}

function Person() {
  const s = useStation()
  const { busy, run } = useAction()
  const [typed, setTyped] = useState('')
  const [q, setQ] = useState('') // what the results below are about
  const [a, setA] = useState<Answer>()
  const [pick, setPick] = useState<Record<string, string[]>>({}) // of each table the rows. An empty list: all of them
  const look = async (q: string) => {
    const r = await api.post<Answer>(s.base + '/people/find', { q })
    setA(r)
    setQ(q)
    // What others wrote about them is not chosen by itself.
    setPick(
      Object.fromEntries(
        r.found.flatMap((f) => {
          const own = f.rows.filter((x) => !x.said)
          return f.ask || f.page || !own.length || (own.length < f.rows.length && f.count > f.rows.length) ? [] : [[f.table, own.length < f.rows.length ? own.map((x) => x.key) : []]]
        }),
      ),
    )
  }
  const count = a?.found.reduce((n, f) => n + (pick[f.table] ? pick[f.table].length || f.count : 0), 0) ?? 0
  const save = async () => {
    const r = await fetch(`/api${s.base}/people/export`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ q }) })
    if (!r.ok) throw new Error((await r.json().catch(() => null))?.error ?? r.statusText)
    const l = document.createElement('a')
    l.href = URL.createObjectURL(await r.blob())
    l.download = 'your-data.zip'
    l.click()
    setTimeout(() => URL.revokeObjectURL(l.href), 10_000)
  }
  const drop = async () => {
    if (!(await confirm({ title: t('person_delete_sure'), body: plural(count, 'person_delete_body'), action: t('delete'), danger: true }))) return
    await run('delete', async () => {
      const { deleted } = await api.post<{ deleted: Record<string, number> }>(s.base + '/people/delete', { q, pick })
      toast(plural(Object.values(deleted).reduce((x, y) => x + y, 0), 'person_deleted'))
      await look(q)
    })
  }
  return (
    <>
      <Panel title={t('person_find')}>
        <form
          className="grid max-w-3xl gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void run('find', () => look(typed))
          }}
        >
          <Field label={t('person_find_label')} help={t('person_find_help')}>
            <Input autoComplete="off" value={typed} maxLength={200} required onChange={(e) => setTyped(e.target.value)} />
          </Field>
          <Button type="submit" variant="primary" className="justify-self-start" icon={<Search className="size-4" />} busy={busy === 'find'}>
            {t('search')}
          </Button>
          <p className="text-note text-muted">{t('person_sure')}</p>
        </form>
      </Panel>
      {a && (
        <div className="grid gap-6" aria-live="polite">
          {!a.found.length ? (
            <Empty icon={<UserSearch />} title={t('person_nothing')}>
              {t('person_nothing_help')}
            </Empty>
          ) : (
            <>
              <div className="flex flex-wrap items-center gap-3">
                <h2 className="mr-auto text-lg font-bold">{plural(a.found.reduce((n, f) => n + f.count, 0), 'person_found')}</h2>
                <Button icon={<Download className="size-4" />} busy={busy === 'save'} onClick={() => void run('save', save)}>
                  {t('person_download')}
                </Button>
                <Button variant="danger" icon={<Trash2 className="size-4" />} disabled={!count} busy={busy === 'delete'} onClick={() => void drop()}>
                  {t('person_delete')}
                </Button>
              </div>
              {a.found.map((f) => (
                <Table key={f.table} f={f} picked={pick[f.table]} onPick={(l) => setPick(({ [f.table]: _, ...rest }) => (l ? { ...rest, [f.table]: l } : rest))} />
              ))}
            </>
          )}
          <details className="text-sm">
            <summary className="font-semibold">{t('person_apart')}</summary>
            <ul className="mt-3 grid max-w-[75ch] list-disc gap-2 pl-5 text-muted">
              {a.apart.map(([what, why]) => (
                <li key={what + why}>
                  <strong className="text-ink">{what}.</strong> {why}
                </li>
              ))}
              {!a.users && <li>{t('person_no_users')}</li>}
            </ul>
          </details>
        </div>
      )}
    </>
  )
}

function Table({ f, picked, onPick }: { f: Found; picked?: string[]; onPick: (l?: string[]) => void }) {
  const s = useStation()
  const all = picked?.length === 0
  const each = !f.page && f.count === f.rows.length // one by one only when they are all in sight
  const cols = f.cols.filter(([c]) => f.rows.some((r) => plain(r.row[c])))
  const turn = (key: string, on: boolean) => {
    const now = (all ? f.rows.map((r) => r.key) : (picked ?? [])).filter((k) => k !== key)
    const next = on ? [...now, key] : now
    onPick(!next.length ? undefined : next.length === f.count ? [] : next)
  }
  return (
    <Panel
      title={`${f.what} (${f.count})`}
      actions={
        f.page ? (
          <Link className={btn('soft', true)} to={f.page.startsWith('/') ? f.page : s.link(f.page)}>
            {t('person_by_hand')}
          </Link>
        ) : undefined
      }
    >
      <div className="grid gap-3">
        {!f.page && <Checkbox checked={all} mixed={!!picked?.length} onChange={(v) => onPick(v ? [] : undefined)} label={t('select_all')} />}
        {f.ask && <p className="text-sm text-muted">{f.ask}</p>}
        {f.rows.some((r) => r.said) && <p className="text-sm text-muted">{t('person_said_help')}</p>}
        {f.stays && !f.ask && <p className="text-sm text-muted">{t('person_stays')}</p>}
        <div className="max-h-96 overflow-auto" tabIndex={0} role="region" aria-label={f.what}>
          <table className="w-full text-left text-sm">
            <thead>
              <tr>
                {each && <td />}
                {cols.map(([c, name]) => (
                  <th key={c} scope="col" className="py-2 pr-4 font-semibold whitespace-nowrap">
                    {name || c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {f.rows.map((r) => (
                <tr key={r.key} className="border-t border-line/60 align-top">
                  {each && (
                    <td className="py-1.5 pr-3">
                      <Checkbox checked={all || !!picked?.includes(r.key)} onChange={(v) => turn(r.key, v)} label={<span className="sr-only">{cols.map(([c]) => plain(r.row[c])).join(', ')}</span>} />
                    </td>
                  )}
                  {cols.map(([c], i) => (
                    <td key={c} className="max-w-[40ch] py-2 pr-4 break-words">
                      {plain(r.row[c])} {!i && r.said && <Tag>{t('person_said')}</Tag>}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {f.count > f.rows.length && <p className="text-note text-muted">{plural(f.rows.length, 'person_first')}</p>}
      </div>
    </Panel>
  )
}
