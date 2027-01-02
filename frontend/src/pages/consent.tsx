import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, MessageSquareWarning, MoreVertical, PenLine, Plus, Trash2, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, qs } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { LANGUAGES, lang as mine, plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Use } from '@/lib/types'
import { Button, Checkbox, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Pager, Panel, SearchInput, Select, Switch, Tag, Textarea, btn, confirm, useAction } from '@/ui'
import { nameOfUse } from '@/ui/said'
import { Questions } from '@/ui/questions'
import type { PastShows } from './recordings'
import { djOf } from './recordings'

interface Ask {
  on: boolean
  uses: Use[]
  texts: Record<string, string>
  since: string | null
  usual: Record<string, string>
  live: string
  questions: { id: Use; text: string }[]
}
interface Row {
  id: number
  created_at: string
  answered_at: string | null
  name: string
  way: 'page' | 'phone' | 'voice'
  lang: string
  text: string
  asked: Use[]
  agreed: Use[]
  withdrawn: Partial<Record<Use, string>> | null
  shows: { id: number; started_at: string; kept: boolean; episode_id: number | null; podcast_id: number; episode: string; clips: number }[]
}

/** What the guests of a live show are asked before they come in, and what they answered. */
export function ConsentPage() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'consent'], queryFn: () => api.get<Ask>(s.base + '/consent') })
  return (
    <Page title={t('consent_of_the_guests')} intro={t('consent_of_the_guests_intro')}>
      {q.error && !q.data ? <ErrorBox error={q.error} retry={q.refetch} /> : !q.data ? <Loading /> : <Asking key={JSON.stringify([q.data.on, q.data.uses, q.data.texts])} a={q.data} />}
      {q.data && (q.data.since ? <Answers a={q.data} /> : null)}
    </Page>
  )
}

function Asking({ a }: { a: Ask }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [on, setOn] = useState(a.on)
  const [uses, setUses] = useState(a.uses)
  const [texts, setTexts] = useState(a.texts ?? {})
  const [code, setCode] = useState(mine)
  const own = texts[code] ?? ''
  const changed = on !== a.on || uses.join() !== a.uses.join() || LANGUAGES.some((l) => (texts[l.code] ?? '').trim() !== (a.texts?.[l.code] ?? ''))
  return (
    <Panel title={t('what_guests_are_asked')}>
      <form
        className="grid max-w-3xl gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          void run('save', () => api.put(s.base + '/consent', { on, uses, texts }).then(() => Promise.all([qc.invalidateQueries({ queryKey: [s.id, 'consent'] }), qc.invalidateQueries({ queryKey: [s.id, 'overview'] })])), t('saved'))
        }}
      >
        <Switch checked={on} onChange={setOn} label={t('ask_before_they_come_in')} help={t('ask_before_they_come_in_help')} />
        <fieldset className="grid gap-2">
          <legend className="mb-2 text-sm font-semibold">{t('ask_about')}</legend>
          {a.questions.map((x) => (
            <Checkbox key={x.id} checked={uses.includes(x.id)} onChange={(v) => setUses(a.questions.map((y) => y.id).filter((y) => (y === x.id ? v : uses.includes(y))))} label={x.text} />
          ))}
          <p className="text-note text-muted">{t('live_is_not_a_question')}</p>
        </fieldset>
        <div className="grid gap-3">
          <Field label={t('the_text_in')} help={t('the_text_in_help')} className="max-w-xs">
            <Select value={code} onChange={(e) => setCode(e.target.value)}>
              {LANGUAGES.map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                  {texts[l.code]?.trim() ? ' *' : ''}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('your_words')} help={t('empty_is_the_usual_text')}>
            <Textarea rows={5} maxLength={5000} lang={code} value={own} placeholder={a.usual[code]} onChange={(e) => setTexts({ ...texts, [code]: e.target.value })} />
          </Field>
          {!own && (
            <div>
              <Button small onClick={() => setTexts({ ...texts, [code]: a.usual[code] })}>
                {t('start_from_the_usual_text')}
              </Button>
            </div>
          )}
        </div>
        <p className="max-w-[75ch] text-sm text-muted">{t('this_is_not_legal_advice')}</p>
        <div>
          <Button type="submit" variant="primary" disabled={!changed} busy={busy === 'save'}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Panel>
  )
}

function Answers({ a }: { a: Ask }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const tz = s.overview?.station.timezone
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const [write, setWrite] = useState<Partial<Row> | null>(null)
  const q = useQuery({ queryKey: [s.id, 'consents', text, offset], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Row[] }>(`${s.base}/consents${qs({ q: text, offset, limit: 20 })}`) })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'consents'] })
  return (
    <Panel
      flush
      title={t('their_answers')}
      actions={
        <>
          <Button small icon={<Plus className="size-4" />} onClick={() => setWrite({})}>
            {t('write_an_answer')}
          </Button>
          <a className={btn('soft', true)} href={`/api${s.base}/consents?format=csv`} download>
            <Download className="size-4" />
            {t('download_csv')}
          </a>
        </>
      }
    >
      {q.data && (q.data.total > 0 || text) && (
        <div className="px-5 pb-3">
          <SearchInput className="max-w-sm" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder={t('look_for_a_name')} />
        </div>
      )}
      {q.error && !q.data ? (
        <div className="px-5 pb-4">
          <ErrorBox error={q.error} retry={q.refetch} />
        </div>
      ) : !q.data ? (
        <Loading />
      ) : !q.data.rows.length ? (
        <Empty title={t(text ? 'nobody_with_this_name' : 'no_answers_yet')} icon={<MessageSquareWarning />}>
          {!text && t('no_answers_yet_explained')}
        </Empty>
      ) : (
        <ul>
          {q.data.rows.map((x) => (
            <li key={x.id} className="flex flex-wrap items-start gap-x-4 gap-y-2 border-b border-line/60 px-5 py-3.5 last:border-0">
              <div className="grid min-w-0 flex-1 basis-60 gap-1.5">
                <p className="font-semibold wrap-anywhere">{x.name || t('someone_on_the_phone')}</p>
                <p className="num text-note text-muted">{x.answered_at ? t('answered_how_when', { how: t(x.way === 'page' ? 'on_the_page' : 'by_voice'), when: dateTime(x.answered_at, tz) }) : t('on_the_phone_when', { when: dateTime(x.created_at, tz) })}</p>
                <p className="flex flex-wrap gap-1.5">
                  {!x.answered_at ? (
                    <Tag tone="amber">{t('not_asked_yet')}</Tag>
                  ) : (
                    x.asked.map((u) => {
                      const gone = x.withdrawn?.[u]
                      const yes = x.agreed.includes(u) && !gone
                      return (
                        <Tag key={u} tone={yes ? 'ok' : 'amber'}>
                          {t('use_and_answer', { use: nameOfUse(u), answer: gone ? t('withdrawn_on', { date: dateTime(gone, tz) }) : t(yes ? 'answer_yes' : 'answer_no') })}
                        </Tag>
                      )
                    })
                  )}
                </p>
                {x.shows.map((y) => (
                  <p key={y.id} className="text-note text-muted">
                    {t('in_the_show_of', { when: dateTime(y.started_at, tz) })}
                    {y.episode_id ? (
                      <>
                        {' · '}
                        <Link className="underline underline-offset-4" to={s.link(`podcasts/${y.podcast_id}`)}>
                          {t('episode_named', { title: y.episode })}
                        </Link>
                      </>
                    ) : null}
                    {y.clips > 0 && (
                      <>
                        {' · '}
                        <Link className="underline underline-offset-4" to={s.link(`shows/recordings/${y.id}/videos`)}>
                          {plural(y.clips, 'n_short_videos')}
                        </Link>
                      </>
                    )}
                  </p>
                ))}
                {x.text && (
                  <details className="text-note text-muted">
                    <summary className="cursor-pointer">{t('what_they_read')}</summary>
                    <p lang={x.lang} className="mt-1 max-w-[75ch] whitespace-pre-line">
                      {x.text}
                    </p>
                  </details>
                )}
              </div>
              <Menu
                label={t('actions_for_name', { name: x.name || t('someone_on_the_phone') })}
                icon={<MoreVertical className="size-4" />}
                items={[
                  !x.answered_at && { label: t('write_their_answer'), icon: <PenLine />, onClick: () => setWrite(x) },
                  ...x.agreed
                    .filter((u) => x.answered_at && !x.withdrawn?.[u])
                    .map((u) => ({
                      label: t('withdraw_use', { use: nameOfUse(u) }),
                      icon: <Undo2 />,
                      onClick: async () => {
                        if (await confirm({ title: t('withdraw_use', { use: nameOfUse(u) }) + '?', body: t('withdraw_for_them'), action: t('withdraw'), danger: true })) await run('w', () => api.post(`${s.base}/consents/${x.id}/withdraw`, { use: u }).then(again), t('withdrawn'))
                      },
                    })),
                  {
                    label: t('delete'),
                    icon: <Trash2 />,
                    danger: true,
                    onClick: async () => {
                      if (await confirm({ title: t('delete_this_answer'), body: t('delete_this_answer_explained'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/consents/${x.id}`).then(again), t('answer_deleted'))
                    },
                  },
                ]}
              />
            </li>
          ))}
        </ul>
      )}
      {q.data && <Pager total={q.data.total} limit={20} offset={offset} onChange={setOffset} />}
      {write && <Write a={a} x={write} onClose={() => setWrite(null)} again={again} />}
    </Panel>
  )
}

/** An answer given by voice: who called on the phone, or was in the studio in person. */
function Write({ a, x, onClose, again }: { a: Ask; x: Partial<Row>; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const [name, setName] = useState(x.name ?? '')
  const [show, setShow] = useState(0)
  const [answers, setAnswers] = useState<Partial<Record<Use, boolean>>>({})
  const shows = useQuery({ queryKey: [s.id, 'broadcasts', 'last'], queryFn: () => api.get<PastShows>(`${s.base}/broadcasts?limit=50`), enabled: !x.id && s.can('reports') }).data?.rows
  return (
    <FormDialog
      open
      title={t(x.id ? 'write_their_answer' : 'write_an_answer')}
      onClose={onClose}
      onSubmit={async () => {
        await (x.id ? api.put(`${s.base}/consents/${x.id}`, { name, answers }) : api.post(s.base + '/consents', { name, show, answers }))
        await again()
        onClose()
      }}
    >
      <p className="text-sm text-muted">{t('read_it_to_them')}</p>
      <Field label={t('name_of_the_guest')}>
        <Input autoFocus required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {!x.id && !!shows?.length && (
        <Field label={t('in_which_live_show')}>
          <Select value={show} onChange={(e) => setShow(Number(e.target.value))}>
            <option value={0}>{t('in_none_of_these')}</option>
            {shows.map((l) => (
              <option key={l.id} value={l.id}>
                {djOf(l)}, {dateTime(l.started_at, s.overview?.station.timezone)}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <Questions list={a.questions.filter((u) => a.uses.includes(u.id))} value={answers} onChange={setAnswers} />
    </FormDialog>
  )
}
