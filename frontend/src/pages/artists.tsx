import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, Check, ExternalLink, Guitar, MoreVertical, Play, SkipForward, Trash2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { api } from '@/lib/api'
import type { Artists, Submission } from '@/lib/artists'
import { ago, clock, date } from '@/lib/format'
import { LANGUAGES, lang as mine, plural, t } from '@/lib/i18n'
import { preview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Playlist } from '@/lib/types'
import { Button, CopyText, Empty, ErrorBox, Field, Fold, LinkButton, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Tag, Textarea, btn, confirm, cx, useAction, useForm } from '@/ui'

const quality = (x: Submission) => [x.kind.toUpperCase(), x.kind === 'mp3' ? x.kbps && `${x.kbps} kbps` : x.bits && `${x.bits} bit`, `${x.rate / 1000} kHz`].filter(Boolean).join(', ')

/** The mail from the artists: their tracks, one after the other, and two buttons. */
export function ArtistsPage() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'submissions'], enabled: s.can('media'), queryFn: () => api.get<Artists>(s.base + '/submissions') })
  const [setup, setSetup] = useState(false)
  if (!s.can('media')) return <Page title={t('from_the_artists')}>{<Empty title={t('you_dont_have_permission_to_do')} />}</Page>
  if (q.error && !q.data) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const d = q.data
  const on = d.settings.on
  const url = d.url.startsWith('http') ? d.url : location.origin + d.url
  return (
    <Page title={t('from_the_artists')} intro={t('from_the_artists_intro')}>
      {on && !d.page_on && (
        <Notice tone="amber" action={s.can('profile') && <LinkButton small to={s.link('public-page')}>{t('public_page')}</LinkButton>}>
          {t('the_public_page_is_off_turn')}
        </Notice>
      )}
      {d.waiting.length ? (
        <Row d={d} />
      ) : on ? (
        <Panel>
          <Empty title={t('no_track_is_waiting')} icon={<Guitar />}>
            {t('no_track_is_waiting_help')}
          </Empty>
        </Panel>
      ) : (
        !setup && (
          <Panel>
            <Empty
              title={t('the_page_of_the_artists_is_closed')}
              icon={<Guitar />}
              action={
                <Button variant="primary" onClick={() => setSetup(true)}>
                  {t('prepare_the_page')}
                </Button>
              }
            >
              {t('the_page_of_the_artists_is_closed_help')}
            </Empty>
          </Panel>
        )
      )}
      {on && (
        <Panel title={t('the_address_to_share')}>
          <div className="grid gap-3">
            <CopyText text={url} label={t('copy_the_address')} />
            <a className={cx(btn('soft'), 'justify-self-start')} href={url} target="_blank" rel="noreferrer">
              <ExternalLink className="size-4" />
              {t('open_the_page')}
            </a>
          </div>
        </Panel>
      )}
      {!!d.answered.length && <Answered d={d} />}
      {(on || setup || !!d.waiting.length) && <Setup key={JSON.stringify(d.settings)} d={d} called={setup} />}
    </Page>
  )
}

/** The tracks that wait. The first one is heard; the answer brings the next one, which begins by itself. */
function Row({ d }: { d: Artists }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [at, setAt] = useState(d.waiting[0].id)
  const [words, setWords] = useState('')
  const [going, setGoing] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const sound = useRef<HTMLAudioElement>(null)
  const i = Math.max(0, d.waiting.findIndex((x) => x.id === at))
  const x = d.waiting[i]
  const next = d.waiting[(i + 1) % d.waiting.length]
  useEffect(() => preview.stop(), []) // one thing at a time
  useEffect(() => {
    if (going) void sound.current?.play().catch(() => {})
  }, [x.id]) // eslint-disable-line
  const go = (id: number, play = going) => (setWords(''), setGoing(play), setAt(id))
  const answer = (yes: boolean) =>
    !busy &&
    void run(yes ? 'yes' : 'no', async () => {
      await api.post(`${s.base}/submissions/${x.id}/answer`, { yes, answer: words })
      qc.setQueryData<Artists>([s.id, 'submissions'], (o) => o && { ...o, waiting: o.waiting.filter((y) => y.id !== x.id) })
      if (next.id !== x.id) go(next.id)
      box.current?.focus()
      void Promise.all(['submissions', 'overview', ...(yes ? ['media', 'playlists'] : [])].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
    })
  const keys = (e: KeyboardEvent) => {
    if (e.ctrlKey || e.metaKey || e.altKey || (e.target as HTMLElement).closest('input, textarea, select, button, a, summary, audio')) return
    const a = sound.current
    const k = e.key.toLowerCase()
    if (k === 'y' || k === 'n') answer(k === 'y')
    else if (k === ' ' && a) void (a.paused ? a.play().catch(() => {}) : a.pause())
    else if (k === 'arrowright' && next.id !== x.id) go(next.id)
    else return
    e.preventDefault()
  }
  return (
    <div ref={box} tabIndex={-1} onKeyDown={keys} className="outline-none">
      <Panel title={plural(d.waiting.length, 'n_tracks_are_waiting')} flush>
        <div className="grid gap-4 px-5 py-5" aria-live="polite">
          <div>
            <p className="text-note text-muted">{ago(x.sent_at)}</p>
            <h3 className="wide text-2xl leading-tight font-extrabold wrap-anywhere">{x.title}</h3>
            <p className="text-lg wrap-anywhere">{x.artist}</p>
          </div>
          {x.there ? (
            <audio ref={sound} key={x.id} controls preload="metadata" onPlay={() => setGoing(true)} aria-label={t('listen_to_name', { name: x.title })} src={`/api${s.base}/submissions/${x.id}/audio`} className="w-full" />
          ) : (
            <Notice tone="amber">{t('the_track_is_gone')}</Notice>
          )}
          <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
            <dt className="text-muted">{t('who_owns_the_rights')}</dt>
            <dd className="font-semibold wrap-anywhere">{x.owner}</dd>
            <dt className="text-muted">{t('email')}</dt>
            <dd className="wrap-anywhere">
              <a className="underline underline-offset-4" href={`mailto:${x.email}`}>
                {x.email}
              </a>
            </dd>
            {x.link && (
              <>
                <dt className="text-muted">{t('link')}</dt>
                <dd className="wrap-anywhere">
                  <a className="underline underline-offset-4" href={x.link} target="_blank" rel="noopener noreferrer nofollow">
                    {x.link}
                  </a>
                </dd>
              </>
            )}
            {x.isrc && (
              <>
                <dt className="text-muted">ISRC</dt>
                <dd className="num">{x.isrc}</dd>
              </>
            )}
            <dt className="text-muted">{t('file')}</dt>
            <dd className="num">
              {clock(x.length)}, {quality(x)}
            </dd>
          </dl>
          {x.note && <p className="max-w-[70ch] border-l-4 border-line pl-3 text-sm whitespace-pre-line wrap-anywhere">{x.note}</p>}
          <Fold title={t('what_they_stated')}>
            <p lang={x.locale} className="max-w-[70ch] text-sm leading-relaxed whitespace-pre-line wrap-anywhere">
              {x.terms}
            </p>
          </Fold>
          <Field label={t('a_few_words_if_you_want')} help={!d.settings.quiet && d.mail_ready ? t('the_artist_reads_them_by_email') : t('the_artist_reads_them_on_the_page')}>
            <Textarea rows={2} maxLength={1000} value={words} onChange={(e) => setWords(e.target.value)} />
          </Field>
        </div>
        <div className="sticky bottom-0 grid grid-cols-2 gap-3 border-t border-line bg-surface px-5 py-4 sm:flex sm:flex-wrap sm:items-center">
          <Button variant="primary" className="min-h-14! text-base! sm:min-w-44" busy={busy === 'yes'} disabled={!x.there} icon={<Check className="size-5" />} onClick={() => answer(true)}>
            {t('say_yes')}
          </Button>
          <Button className="min-h-14! text-base! sm:min-w-44" busy={busy === 'no'} icon={<X className="size-5" />} onClick={() => answer(false)}>
            {t('say_no')}
          </Button>
          {next.id !== x.id && (
            <Button variant="plain" className="col-span-2" icon={<SkipForward className="size-4" />} onClick={() => go(next.id)}>
              {t('decide_later')}
            </Button>
          )}
          <p className="hidden text-note text-muted lg:block">{t('keys_of_the_artists')}</p>
        </div>
        {d.waiting.length > 1 && (
          <ul className="border-t border-line">
            {d.waiting.map((y) => (
              <li key={y.id} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0', y.id === x.id && 'bg-brand-soft')}>
                <button type="button" className="grid size-9 shrink-0 place-items-center rounded-full hover:bg-sunken" aria-label={t('listen_to_name', { name: y.title })} aria-current={y.id === x.id || undefined} onClick={() => (go(y.id, true), y.id === x.id && void sound.current?.play().catch(() => {}), box.current?.scrollIntoView({ block: 'start' }))}>
                  <Play className="size-4" />
                </button>
                <span className="min-w-0 flex-1 text-sm">
                  <strong className="block truncate">{y.title}</strong>
                  <span className="block truncate text-muted">{y.artist}</span>
                </span>
                <span className="num text-note text-muted">{clock(y.length)}</span>
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </div>
  )
}

function Answered({ d }: { d: Artists }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'submissions'] })
  return (
    <Fold title={t('answers_given_to_the_artists')} note={String(d.answered.length)}>
      <p className="mb-3 max-w-[75ch] text-sm text-muted">{t('what_stays_of_the_artists', { heard: d.heard_days, days: d.kept_days })}</p>
      <ul className="-mx-4">
        {d.answered.map((x) => (
          <li key={x.id} className="grid grid-cols-[1fr_auto] gap-2 border-b border-line/60 px-4 py-3 last:border-0">
            <div className="grid min-w-0 gap-1">
              <p className="flex flex-wrap items-center gap-2 text-note text-muted">
                <Tag tone={x.state === 'yes' ? 'ok' : 'neutral'}>{x.state === 'yes' ? t('answered_yes') : t('answered_no')}</Tag>
                {x.blocked && <Tag tone="lamp">{t('takes_nothing_more_from_them')}</Tag>}
                {t('name_when', { name: x.answered_by, when: ago(x.answered_at!) })}
                {x.mailed_at && `, ${t('email_sent')}`}
              </p>
              <p className="text-sm wrap-anywhere">
                <strong>{x.title}</strong>, {x.artist}
              </p>
              <p className="text-note text-muted wrap-anywhere">
                {t('who_owns_the_rights')}: {x.owner}, {x.email}, {date(x.sent_at)}
              </p>
              {x.answer && <p className="text-sm whitespace-pre-line wrap-anywhere">{t('quoted_text', { text: x.answer })}</p>}
              {x.there && <audio controls preload="none" aria-label={t('listen_to_name', { name: x.title })} src={`/api${s.base}/submissions/${x.id}/audio`} className="w-full max-w-md" />}
              <details className="text-sm">
                <summary className="cursor-pointer text-note font-semibold text-muted">{t('what_they_stated')}</summary>
                <p lang={x.locale} className="mt-1 max-w-[70ch] leading-relaxed whitespace-pre-line wrap-anywhere">
                  {x.terms}
                </p>
              </details>
            </div>
            <Menu
              label={t('actions_for_name', { name: x.title })}
              icon={<MoreVertical className="size-4" />}
              items={[
                x.blocked
                  ? { label: t('take_tracks_from_them_again'), icon: <Check />, onClick: () => void run('b', () => api.put(`${s.base}/submissions/${x.id}`, { blocked: false }).then(again)) }
                  : {
                      label: t('take_nothing_more_from_them'),
                      icon: <Ban />,
                      onClick: async () => {
                        if (await confirm({ title: t('take_nothing_more_from_name_question', { name: x.artist }), body: t('take_nothing_more_from_them_help'), action: t('take_nothing_more_from_them'), danger: true })) await run('b', () => api.put(`${s.base}/submissions/${x.id}`, { blocked: true }).then(again))
                      },
                    },
                {
                  label: t('delete'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('delete_name_question', { name: x.title }), body: t('delete_what_an_artist_sent_help'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/submissions/${x.id}`).then(again))
                  },
                },
              ]}
            />
          </li>
        ))}
      </ul>
    </Fold>
  )
}

function Setup({ d, called }: { d: Artists; called: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const f = useForm({ ...d.settings, terms: d.settings.terms ?? {} })
  const [code, setCode] = useState(mine)
  const lists = useQuery({ queryKey: [s.id, 'playlists'], queryFn: () => api.get<Playlist[]>(s.base + '/playlists') }).data ?? []
  const own = f.v.terms[code] ?? ''
  const form = useRef<HTMLFormElement>(null)
  useEffect(() => void (called && form.current?.querySelector('input')?.focus()), []) // the button that opened it is not there any more
  return (
    <Panel title={t('the_page_of_the_artists')}>
      <form
        ref={form}
        className="grid max-w-3xl gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          void run('save', async () => qc.setQueryData([s.id, 'submissions'], await api.put<Artists>(s.base + '/submissions/settings', f.v)), t('saved'))
        }}
      >
        <Switch {...f.flag('on')} label={t('take_tracks_from_who_makes_music')} help={t('take_tracks_from_who_makes_music_help')} />
        <Field label={t('what_you_look_for')} help={t('what_you_look_for_help')}>
          <Textarea rows={4} maxLength={2000} {...f.text('words')} />
        </Field>
        <div className="grid gap-3">
          <Field label={t('the_statement_in')} help={t('the_statement_in_help')} className="max-w-xs">
            <Select value={code} onChange={(e) => setCode(e.target.value)}>
              {LANGUAGES.map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                  {f.v.terms[l.code]?.trim() ? ' *' : ''}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('your_words')} help={t('empty_is_the_usual_text')}>
            <Textarea rows={6} maxLength={4000} lang={code} value={own} placeholder={d.usual[code]} onChange={(e) => f.set('terms', { ...f.v.terms, [code]: e.target.value })} />
          </Field>
          {!own && (
            <div>
              <Button small onClick={() => f.set('terms', { ...f.v.terms, [code]: d.usual[code] })}>
                {t('start_from_the_usual_text')}
              </Button>
            </div>
          )}
          <p className="max-w-[75ch] text-sm text-muted">{t('the_statement_is_not_legal_advice')}</p>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('a_yes_also_puts_it_in')} help={t('a_yes_also_puts_it_in_help')}>
            <Select value={f.v.playlist_id} onChange={(e) => f.set('playlist_id', Number(e.target.value))}>
              <option value={0}>{t('no_playlist_only_music')}</option>
              {lists
                .filter((p) => p.source === 'songs')
                .map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
            </Select>
          </Field>
          <Field label={t('the_largest_file')} help={t('the_largest_file_help')}>
            <NumberInput min={5} max={d.most_mb} unit="MB" {...f.num('most_mb')} />
          </Field>
        </div>
        <Switch checked={!f.v.quiet} onChange={(v) => f.set('quiet', !v)} label={t('send_the_answer_by_email')} help={d.mail_ready ? t('send_the_answer_by_email_help') : t('the_mail_server_is_not_set')} />
        <div>
          <Button type="submit" variant="primary" busy={busy === 'save'}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Panel>
  )
}
