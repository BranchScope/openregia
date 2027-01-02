import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Dices, Gift, MoreVertical, Pencil, Play, Plus, Square, Trash2, Trophy } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, clock, dateTime } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Quiz, QuizAnswer } from '@/lib/types'
import { Button, Dialog, Empty, ErrorBox, Field, Fold, FormDialog, Input, Loading, Menu, NumberInput, Page, Panel, Segmented, Switch, Table, Tag, Textarea, confirm, useAction, useForm } from '@/ui'

const EMPTY: Partial<Quiz> = { question: '', choices: [], answers: [], prize: '', mode: 'draw', minutes: 10, contact: true, chat: true, video: true }

const useQuizzes = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'quizzes'], queryFn: () => api.get<Quiz[]>(s.base + '/quizzes'), refetchInterval: (q) => (q.state.data?.some((x) => x.status === 'open') ? 5000 : 60_000) })
}

export function QuizzesPage() {
  const s = useStation()
  const q = useQuizzes()
  const [edit, setEdit] = useState<Partial<Quiz> | null>(null)
  const can = s.can('studio')
  const rank = { open: 0, draft: 1, closed: 2 }
  const list = [...(q.data ?? [])].sort((a, b) => rank[a.status] - rank[b.status] || b.id - a.id)
  return (
    <Page
      title={t('quizzes')}
      intro={t('ask_a_question_on_air_people')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
            {t('new_quiz')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !list.length ? (
        <Panel>
          <Empty
            title={t('no_quizzes_yet')}
            icon={<Gift />}
            action={
              can && (
                <Button variant="primary" onClick={() => setEdit(EMPTY)}>
                  {t('new_quiz')}
                </Button>
              )
            }
          >
            {t('prepare_the_questions_first_then')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {list.map((x) => (
            <li key={x.id} className="rounded-panel bg-surface p-5">
              <QuizCard x={x} edit={() => setEdit(x)} />
            </li>
          ))}
        </ul>
      )}
      {edit && <QuizForm x={edit} onClose={() => setEdit(null)} />}
    </Page>
  )
}

/** The quizzes that are ready, next to the desk of who is live. */
export function StudioQuizzes() {
  const q = useQuizzes()
  const list = q.data?.filter((x) => x.status === 'open' || x.status === 'draft' || Date.now() - Date.parse(x.closed_at!) < 30 * 60_000)
  if (!list?.length) return null
  const open = list.filter((x) => x.status === 'open')
  return (
    <Panel title={t('quizzes')} flush>
      <ul>
        {[...open, ...list.filter((x) => x.status !== 'open')].map((x) => (
          <li key={x.id} className="border-b border-line/60 px-5 py-4 last:border-0">
            <QuizCard x={x} small />
          </li>
        ))}
      </ul>
    </Panel>
  )
}

function QuizCard({ x, edit, small }: { x: Quiz; edit?: () => void; small?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const now = useNow()
  const [answers, setAnswers] = useState(false)
  const can = s.can('studio')
  const act = (what: string, done?: string) => run(what, () => api.post(`${s.base}/quizzes/${x.id}/${what}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'quizzes'] })), done)
  const left = x.closes_at ? Math.max(0, (Date.parse(x.closes_at) - now) / 1000) : 0
  return (
    <div className="grid content-start gap-3">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className={small ? 'font-bold break-words' : 'text-lg leading-tight font-bold break-words'}>{x.question}</p>
          {!small && <p className="text-sm text-muted">{[x.prize && t('the_prize_is', { prize: x.prize }), x.answers.length ? t('right_answer_is', { answer: x.answers.join(', ') }) : can && t('every_answer_takes_part')].filter(Boolean).join(' ')}</p>}
        </div>
        {x.status === 'open' ? <Tag tone="lamp">{x.closes_at ? <span className="num">{clock(left)}</span> : t('quiz_open')}</Tag> : x.status === 'closed' && <Tag>{t('closed')}</Tag>}
        {edit && can && x.status !== 'open' && (
          <Menu
            label={t('actions_for_name', { name: x.question })}
            icon={<MoreVertical className="size-4" />}
            items={[
              { label: t('edit'), icon: <Pencil />, onClick: edit },
              {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name_question', { name: x.question }), body: t('its_answers_go_too'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/quizzes/${x.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'quizzes'] })))
                },
              },
            ]}
          />
        )}
      </div>
      {x.status === 'closed' && (
        <div className="flex items-start gap-3 rounded-ctl bg-sunken px-4 py-3 text-sm">
          <Trophy className="mt-0.5 size-4 shrink-0" />
          {x.winner ? (
            <p className="min-w-0 break-words">
              <strong>{t('name_wins', { name: x.winner.name })}</strong>
              <span className="block text-muted">{[x.winner.text, x.winner.contact || t('answered_from_place', { place: placeOf(x.winner) })].join(', ')}</span>
            </p>
          ) : (
            <p>{t('nobody_guessed_it')}</p>
          )}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {can && x.status !== 'open' && (
          <Button small={small} variant={x.status === 'draft' ? 'primary' : 'soft'} busy={busy === 'open'} icon={<Play className="size-4" />} onClick={() => void act('open', t('the_question_is_out'))}>
            {x.status === 'draft' ? t('ask_it_now') : t('ask_it_again')}
          </Button>
        )}
        {can && x.status === 'open' && (
          <Button small={small} variant="lamp" busy={busy === 'close'} icon={<Square className="size-4" />} onClick={() => void act('close')}>
            {x.mode === 'draw' ? t('close_and_draw') : t('close_it')}
          </Button>
        )}
        {can && x.status === 'closed' && x.right > 1 && (
          <Button small={small} busy={busy === 'again'} icon={<Dices className="size-4" />} onClick={() => void act('again')}>
            {x.mode === 'draw' ? t('draw_another') : t('the_next_who_guessed')}
          </Button>
        )}
        {can && x.status !== 'draft' && (
          <button className="min-h-8 text-sm font-semibold underline underline-offset-4" onClick={() => setAnswers(true)}>
            {plural(x.total, 'n_answers')}
          </button>
        )}
      </div>
      {answers && <Answers x={x} onClose={() => setAnswers(false)} />}
    </div>
  )
}

const placeOf = (a: QuizAnswer) => (a.place === 'page' ? t('the_page') : a.place === 'room' ? t('the_room_of_the_venue') : a.place[0].toUpperCase() + a.place.slice(1))

function Answers({ x, onClose }: { x: Quiz; onClose: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'quizzes', x.id, 'answers', x.total], placeholderData: (o) => o, queryFn: () => api.get<QuizAnswer[]>(`${s.base}/quizzes/${x.id}/answers`) })
  return (
    <Dialog open size="lg" title={t('answers')} onClose={onClose}>
      <p className="text-sm text-muted">{t('names_and_contacts_are_deleted')}</p>
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={t('nobody_has_answered_yet')} />
      ) : (
        <Table head={[t('name'), t('answer'), t('when')]}>
          {q.data.map((a) => (
            <tr key={a.id}>
              <td>
                <p className="font-semibold">{a.name}</p>
                <p className="text-note text-muted">{a.contact || placeOf(a)}</p>
              </td>
              <td>
                {a.text} {x.answers.length > 0 && a.right && <Tag tone="ok">{t('right_answer')}</Tag>}
              </td>
              <td className="whitespace-nowrap text-muted" title={dateTime(a.created_at)}>
                {ago(a.created_at)}
              </td>
            </tr>
          ))}
        </Table>
      )}
    </Dialog>
  )
}

function QuizForm({ x, onClose }: { x: Partial<Quiz>; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const f = useForm(x)
  const [kind, setKind] = useState<'write' | 'pick'>(x.choices?.length ? 'pick' : 'write')
  const choices = f.v.choices ?? []
  const answers = f.v.answers ?? []
  const setChoice = (i: number, v: string) => {
    const l = [...choices, ...Array<string>(4).fill('')].slice(0, 4)
    if (answers[0] === l[i]) f.set('answers', [v])
    l[i] = v
    f.set('choices', l)
  }
  const save = async () => {
    const pick = kind === 'pick'
    const b = { ...f.v, choices: pick ? choices.map((c) => c.trim()).filter(Boolean) : [], answers: answers.map((a) => a.trim()).filter(Boolean) }
    await (x.id ? api.put(`${s.base}/quizzes/${x.id}`, b) : api.post(s.base + '/quizzes', b))
    await qc.invalidateQueries({ queryKey: [s.id, 'quizzes'] })
    onClose()
  }
  return (
    <FormDialog open title={x.id ? t('edit_the_quiz') : t('new_quiz')} onClose={onClose} onSubmit={save}>
      <Field label={t('question')}>
        <Textarea required rows={2} maxLength={300} {...f.text('question')} />
      </Field>
      <Segmented
        label={t('how_people_answer')}
        value={kind}
        onChange={setKind}
        options={[
          { value: 'write', label: t('they_write_it') },
          { value: 'pick', label: t('they_pick_one') },
        ]}
      />
      {kind === 'write' ? (
        <Field label={t('right_answers_one_per_line')} help={t('small_slips_are_forgiven_empty')}>
          <Textarea rows={2} value={answers.join('\n')} onChange={(e) => f.set('answers', e.target.value.split('\n'))} />
        </Field>
      ) : (
        <fieldset className="grid gap-2">
          <legend className="mb-1.5 text-sm font-semibold">{t('choices_and_the_right_one')}</legend>
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="flex items-center gap-3">
              <input type="radio" name="right" className="size-5 accent-(--c-brand)" aria-label={t('choice_n_is_right', { n: i + 1 })} disabled={!choices[i]} checked={!!choices[i] && answers[0] === choices[i]} onChange={() => f.set('answers', [choices[i]])} />
              <Input className="flex-1" maxLength={120} aria-label={t('choice_n', { n: i + 1 })} placeholder={t('choice_n', { n: i + 1 })} value={choices[i] ?? ''} onChange={(e) => setChoice(i, e.target.value)} />
            </div>
          ))}
          <p className="text-note text-muted">{t('without_a_right_one_everybody')}</p>
        </fieldset>
      )}
      <Segmented
        label={t('who_wins')}
        value={f.v.mode!}
        onChange={(v) => f.set('mode', v)}
        options={[
          { value: 'draw', label: t('a_name_drawn_among_the_right') },
          { value: 'first', label: t('the_first_who_guesses') },
        ]}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('prize_optional')}>
          <Input maxLength={200} {...f.text('prize')} />
        </Field>
        <Field label={t('it_closes_after')} help={t('zero_you_close_it')}>
          <NumberInput unit="min" min={0} max={10080} {...f.num('minutes')} />
        </Field>
      </div>
      <Fold title={t('contacts_comments_and_video')}>
        <Switch {...f.flag('contact')} label={t('ask_how_to_reach_them')} help={t('phone_or_email_of_those_who')} />
        <Switch {...f.flag('chat')} label={t('answers_from_the_comments_too')} help={t('the_comments_of_youtube_and')} />
        <Switch {...f.flag('video')} label={t('show_it_in_the_live_video')} help={t('the_question_then_who_won')} />
      </Fold>
    </FormDialog>
  )
}

