import { useQueryClient } from '@tanstack/react-query'
import { Check, ExternalLink, Hand, MessageCircleOff, MoreVertical, Plus, Square, Trash2, Users, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { useVenue } from '@/lib/venue'
import type { Applause, VenueLine, VenueNow, VenueQuestion } from '@/lib/venue'
import { Button, Field, FormDialog, IconButton, Input, LinkButton, Menu, Panel, cx, useAction } from '.'

/** The answers to a question as they come. `big`: for the screen of the venue. */
export function Answers({ q, big }: { q: VenueQuestion; big?: boolean }) {
  const most = Math.max(...q.votes)
  return (
    <ol className={cx('grid', big ? 'gap-[2vmin]' : 'gap-2', big && q.choices.length > 3 && 'lg:grid-cols-2')}>
      {q.choices.map((c, i) => {
        const share = q.total ? q.votes[i] / q.total : 0
        const first = !q.open && !!q.total && q.votes[i] === most
        return (
          <li key={i} className={cx('relative isolate flex items-center justify-between overflow-hidden rounded-ctl border', big ? 'gap-[2vmin] border-white/30 px-[2.5vmin] py-[min(1.8vmin,1vw)] text-[clamp(1.1rem,min(4vmin,2.3vw),4rem)] leading-tight' : 'gap-3 border-line px-3 py-2', first && (big ? 'border-white' : 'border-brand'))}>
            <span className={cx('absolute inset-y-0 left-0 -z-10 transition-[width] duration-500', big ? 'bg-white/20' : 'bg-brand-soft')} style={{ width: `${share * 100}%` }} aria-hidden />
            <span className={cx('min-w-0 break-words', first ? 'font-extrabold' : 'font-semibold')}>{c}</span>
            <span className="num shrink-0 font-semibold">{t('share_and_votes', { share: Math.round(share * 100), votes: q.votes[i] })}</span>
          </li>
        )
      })}
    </ol>
  )
}

/** It grows with how many clap. */
export function ApplauseBar({ a, big }: { a: Applause; big?: boolean }) {
  const words = a.people ? plural(a.people, 'n_people_are_clapping') : t('nobody_is_clapping')
  return (
    <div className={cx('grid', big ? 'gap-[1.2vmin]' : 'gap-1.5')}>
      <p className={cx('flex items-center font-semibold', big ? 'gap-[1.5vmin] text-[clamp(1rem,3vmin,3rem)]' : 'gap-2 text-sm')}>
        <Hand className={big ? 'size-[4vmin] min-h-5 min-w-5 shrink-0' : 'size-4 shrink-0'} aria-hidden /> {words}
      </p>
      <div role="meter" aria-label={t('applause')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(a.level * 100)} className={cx('overflow-hidden rounded-full', big ? 'h-[3.5vmin] min-h-3 bg-white/15' : 'h-2.5 bg-sunken')}>
        <div className={cx('h-full rounded-full transition-[width] duration-500', big ? 'bg-white' : 'bg-brand')} style={{ width: `${a.level * 100}%` }} />
      </div>
    </div>
  )
}

/** What the staff does during the evening: on the page of the room, and beside the mixer. */
export function VenueDesk({ now }: { now: VenueNow }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [ask, setAsk] = useState(false)
  const q = now.question
  const box = useRef<HTMLDivElement>(null)
  const act = (key: string, path: string, body: object) => {
    const part = document.activeElement?.closest('section') // what is pressed here goes away with what it was about: the keyboard stays in its part
    return run(key, async () => {
      await api.post(s.base + '/venue' + path, body)
      await qc.invalidateQueries({ queryKey: [s.id, 'venue'] })
      if (part && box.current?.contains(part)) setTimeout(() => (!document.activeElement || document.activeElement === document.body) && part.focus({ preventScroll: true }))
    })
  }
  const pass = (x: VenueLine, o: { yes?: boolean; quiet?: boolean }) => act(`${x.id}${!!o.yes}`, '/messages', { ids: [x.id], ...o })
  return (
    <div ref={box} className="grid gap-5">
      <div className="grid gap-3">
        <p className="flex items-center gap-2 text-sm font-semibold">
          <Users className="size-4 shrink-0" aria-hidden /> {plural(now.people, 'n_phones_in_the_room')}
        </p>
        <ApplauseBar a={now.applause} />
      </div>
      <section tabIndex={-1} aria-label={t('question_to_the_room')} className="grid gap-3 outline-none">
        {q && (
          <>
            <p className="font-bold break-words">{q.text}</p>
            <Answers q={q} />
            <p className="text-sm text-muted">{q.open ? plural(q.total, 'n_votes_so_far') : t('the_vote_is_closed_the_result_stays')}</p>
          </>
        )}
        <div className="flex flex-wrap gap-2">
          <Button variant={q ? 'soft' : 'primary'} icon={<Plus className="size-4" />} onClick={() => setAsk(true)}>
            {t('ask_the_room')}
          </Button>
          {q?.open && (
            <Button icon={<Square className="size-4" />} busy={busy === 'stop'} onClick={() => void act('stop', '/question/close', {})}>
              {t('close_the_vote')}
            </Button>
          )}
          {q && (
            <Button icon={<X className="size-4" />} busy={busy === 'away'} onClick={() => void act('away', '/question/close', { away: true })}>
              {t('take_it_off_the_screen')}
            </Button>
          )}
        </div>
      </section>
      <section tabIndex={-1} aria-label={t('messages_from_the_room')} className="grid gap-3 outline-none">
        <h3 className="text-sm font-bold">{now.waiting.length ? t('waiting_n', { n: now.waiting.length }) : t('messages_from_the_room')}</h3>
        {!now.waiting.length && <p className="text-sm text-muted">{now.write ? t('nothing_waits_for_your_yes') : t('messages_are_off')}</p>}
        <ul className="grid gap-3">
          {now.waiting.map((x) => (
            <li key={x.id} className="grid gap-3 rounded-ctl border border-line p-3">
              <div className="flex items-start gap-2">
                <Words x={x} />
                <Menu label={t('what_to_do_with_name', { name: x.name || t('somebody') })} icon={<MoreVertical className="size-5" />} items={[{ label: t('no_more_messages_from_this_phone'), icon: <MessageCircleOff />, danger: true, onClick: () => void pass(x, { quiet: true }) }]} />
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Button variant="primary" className="min-h-11 whitespace-normal px-2" icon={<Check className="size-5 shrink-0" />} busy={busy === `${x.id}true`} onClick={() => void pass(x, { yes: true })}>
                  {t('on_the_screen')}
                </Button>
                <Button className="min-h-11 whitespace-normal px-2" icon={<X className="size-5 shrink-0" />} busy={busy === `${x.id}false`} onClick={() => void pass(x, {})}>
                  {t('reject')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
        {!!now.lines.length && (
          <>
            <h3 className="text-sm font-bold">{t('on_the_screen_now')}</h3>
            <ul className="grid gap-1">
              {[...now.lines].reverse().slice(0, 8).map((x) => (
                <li key={x.id} className="flex items-start gap-2 border-b border-line/60 py-2 last:border-0">
                  <Words x={x} />
                  <IconButton label={t('take_it_off_the_screen')} onClick={() => void pass(x, {})}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </li>
              ))}
            </ul>
          </>
        )}
      </section>
      {ask && <AskDialog onClose={() => setAsk(false)} />}
    </div>
  )
}

const Words = ({ x }: { x: VenueLine }) => (
  <p className="min-w-0 flex-1 text-sm break-words">
    <span className="block">{x.text}</span>
    <span className="text-note text-muted">{[x.name || t('no_name'), ago(x.at)].join(', ')}</span>
  </p>
)

function AskDialog({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [text, setText] = useState('')
  const [choices, setChoices] = useState(['', ''])
  const set = (i: number, v: string) => setChoices(choices.map((c, k) => (k === i ? v : c)))
  return (
    <FormDialog open size="sm" title={t('ask_the_room')} action={t('put_it_on_the_screen')} onClose={onClose} onSubmit={() => api.post(s.base + '/venue/question', { text, choices }).then(() => (onClose(), qc.invalidateQueries({ queryKey: [s.id, 'venue'] })))}>
      <Field label={t('question')}>
        <Input autoFocus required maxLength={160} value={text} onChange={(e) => setText(e.target.value)} />
      </Field>
      <fieldset className="grid gap-2">
        <legend className="mb-1.5 text-sm font-semibold">{t('answers')}</legend>
        {choices.map((c, i) => (
          <Input key={i} aria-label={t('answer_n', { n: i + 1 })} required={i < 2} maxLength={60} value={c} onChange={(e) => set(i, e.target.value)} />
        ))}
        {choices.length < 6 && (
          <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setChoices([...choices, ''])}>
            {t('another_answer')}
          </Button>
        )}
      </fieldset>
    </FormDialog>
  )
}

/** Beside the mixer, only during an evening. */
export function StudioVenue() {
  const s = useStation()
  const now = useVenue().data?.now
  if (!now) return null
  return (
    <Panel title={t('audience_in_the_room')} actions={<LinkButton small to={s.link('venue')} icon={<ExternalLink className="size-4" />}>{t('open')}</LinkButton>}>
      <VenueDesk now={now} />
    </Panel>
  )
}
