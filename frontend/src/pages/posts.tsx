import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ExternalLink, Plug, RotateCcw, Send, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '@/lib/api'
import { dateTime, instant, listed, wall } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { useStation } from '@/lib/station'
import type { Platform, Post, PostPart, PostView, PosterShape, Visibility } from '@/lib/types'
import { Button, Checkbox, Empty, ErrorBox, Field, Input, LinkButton, Loading, Meter, Notice, Page, Panel, Segmented, Select, Switch, Tag, Textarea, btn, confirm, cx, useAction } from '@/ui'
import { posterURL, shapes } from '@/ui/poster'
import { PLATFORM, PartTag } from '@/ui/publish'

const moving = (p?: Post) => p?.state === 'ready' && p.parts.some((x) => x.state === 'making' || x.state === 'sending' || (x.state === 'waiting' && !p.at && !x.next_at))
export const visibilities = (k: Platform): { value: Visibility; label: string }[] =>
  k === 'telegram'
    ? []
    : [
        { value: 'public', label: t('everybody_sees_it') },
        { value: 'unlisted', label: k === 'youtube' ? t('only_with_the_link') : t('everybody_but_not_in_the_lists') },
        { value: 'private', label: k === 'youtube' ? t('nobody_but_you') : t('only_who_follows_you') },
      ]
const ways = (): Record<PostPart['with'], string> => ({ video: t('the_video'), sound: t('the_sound'), picture: t('poster_and_link') })

/** How long a text is for the place it goes to: the same count as the server. */
function letters(kind: Platform, link: number, text: string) {
  const s = text.trim()
  if (kind === 'youtube') return new TextEncoder().encode(s).length
  if (kind === 'telegram') return s.length
  return [...s.replace(/https?:\/\/\S+/g, (u) => (link ? 'x'.repeat(link) : u))].length
}

export function PostList() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'posts', ''], queryFn: () => api.get<Post[]>(s.base + '/posts'), refetchInterval: (x) => (x.state.data?.some(moving) ? 3000 : false) })
  if (!q.data) return q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading />
  if (!q.data.length)
    return (
      <Panel>
        <Empty title={t('no_posts_yet')} icon={<Send />}>
          {t('how_to_make_the_first_post')}
        </Empty>
      </Panel>
    )
  return (
    <ul className="grid gap-3">
      {q.data.map((p) => (
        <li key={p.id} className="rounded-panel bg-surface">
          <Link to={s.link('social/posts/' + p.id)} className="grid gap-2 rounded-panel px-5 py-4 hover:bg-sunken/60">
            <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <span className="min-w-0 flex-1 font-bold wrap-anywhere">{p.title}</span>
              <span className="text-note text-muted">
                {p.state === 'draft' ? t('draft_by', { name: p.by }) : p.state === 'ready' && p.at ? t('leaves_on', { when: dateTime(p.at, tz) }) : p.approved_at ? dateTime(p.approved_at, tz) : ''}
              </span>
            </span>
            <span className="flex flex-wrap gap-x-4 gap-y-1.5 text-sm">
              {p.state === 'draft' ? (
                <Tag tone="amber">{t('it_waits_for_your_yes')}</Tag>
              ) : (
                p.parts
                  .filter((x) => x.on)
                  .map((x) => (
                    <span key={x.id} className="flex items-center gap-1.5">
                      {PLATFORM[x.kind]} <PartTag x={x} />
                    </span>
                  ))
              )}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

export function PostPage() {
  const s = useStation()
  const id = Number(useParams().post)
  const q = useQuery({ queryKey: [s.id, 'posts', id], queryFn: () => api.get<PostView>(`${s.base}/posts/${id}`), refetchInterval: (x) => (moving(x.state.data) ? 2000 : false) })
  const p = q.data
  return (
    <Page
      title={p?.title ?? t('posts')}
      intro={!p || p.state === 'draft' ? t('post_intro') : undefined}
      actions={
        <LinkButton to={s.link('social/posts')} icon={<ArrowLeft className="size-4" />}>
          {t('posts')}
        </LinkButton>
      }
    >
      {!p ? q.error ? <ErrorBox error={q.error} /> : <Loading /> : p.state === 'draft' ? <Draft key={p.id} p={p} /> : <Sent p={p} />}
    </Page>
  )
}

/** What goes out: the same picture or video that the others will see. */
function Seen({ p, shape }: { p: Post; shape: PosterShape }) {
  const s = useStation()
  const [kind, id] = p.about.split('-')
  return kind === 'clip' ? (
    <video controls preload="metadata" src={`/api${s.base}/clips/${id}/video`} className="max-h-[60vh] max-w-full rounded-ctl bg-black" aria-label={p.title} />
  ) : (
    <img src={posterURL(s.base, { key: p.about, version: '' }, shape, { lang: p.lang })} alt={t('poster_of_name', { name: p.title })} className="max-h-[60vh] max-w-full rounded-ctl" />
  )
}

function Draft({ p }: { p: PostView }) {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const { busy, run } = useAction()
  const tz = s.overview?.station.timezone
  const [parts, setParts] = useState(p.parts)
  const [shape, setShape] = useState(p.shape)
  const [at, setAt] = useState(p.at)
  const [sure, setSure] = useState<string[]>([])
  const body = { at, shape, parts: parts.map(({ id, on, title, text, visibility, with: w }) => ({ id, on, title, text, visibility, with: w })) }
  const [saved, setSaved] = useState(() => JSON.stringify(body))
  const changed = JSON.stringify(body) !== saved
  useLeave(changed)
  const keep = (n: PostView) => {
    qc.setQueryData([s.id, 'posts', p.id], n)
    setParts(n.parts)
  }
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'posts'] })
  const change = (x: PostPart, v: Partial<PostPart>) => setParts((l) => l.map((y) => (y.id === x.id ? { ...y, ...v } : y)))
  const on = parts.filter((x) => x.on)
  const doubts = on.some((x) => x.with !== 'picture') ? (p.subject?.guests?.length ? ['music', 'guests'] : ['music']) : []
  const tooLong = on.some((x) => p.limits[x.account_id] && letters(x.kind, p.limits[x.account_id].link, x.text) > p.limits[x.account_id].text)
  if (!parts.length)
    return (
      <Panel>
        <Empty
          title={t('first_connect_an_account')}
          icon={<Plug />}
          action={
            <LinkButton to={s.link('social/accounts')} variant="primary">
              {t('social_accounts')}
            </LinkButton>
          }
        >
          {p.about.startsWith('clip-') || p.about.startsWith('episode-') ? t('first_connect_an_account_how') : t('pictures_go_to_telegram_and_mastodon')}
        </Empty>
      </Panel>
    )
  const yes = async () => {
    const where = on.map((x) => `${PLATFORM[x.kind]}, ${x.name}${x.kind !== 'telegram' ? ` (${visibilities(x.kind).find((v) => v.value === x.visibility)?.label.toLowerCase()})` : ''}`)
    if (!(await confirm({ title: at ? t('publish_at_question', { when: dateTime(at, tz) }) : t('publish_now_question'), body: listed(where), action: t('yes_publish') }))) return
    await run('yes', async () => {
      await api.post(`${s.base}/posts/${p.id}/yes`, { ...body, sure })
      await again()
    })
  }
  return (
    <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="grid gap-4">
        {p.gone && <Notice tone="lamp">{p.gone}</Notice>}
        {parts.map((x) => {
          const l = p.limits[x.account_id]
          const n = letters(x.kind, l?.link ?? 0, x.text)
          const over = !!l && n > l.text
          const w = p.ways[x.account_id] ?? []
          return (
            <Panel key={x.id} className={cx(!x.on && 'opacity-80')}>
              <div className="grid gap-4">
                <Switch checked={x.on} onChange={(v) => change(x, { on: v })} disabled={!!l?.error} label={`${PLATFORM[x.kind]}, ${x.name}`} help={l?.error || undefined} />
                {x.on && (
                  <>
                    <div className="flex flex-wrap gap-4">
                      {w.length > 1 && (
                        <Field label={t('what_goes_there')}>
                          <Select value={x.with} onChange={(e) => change(x, { with: e.target.value as PostPart['with'] })}>
                            {w.map((v) => (
                              <option key={v} value={v}>
                                {ways()[v]}
                              </option>
                            ))}
                          </Select>
                        </Field>
                      )}
                      {x.kind !== 'telegram' && (
                        <Field label={t('who_sees_it')}>
                          <Select value={x.visibility} onChange={(e) => change(x, { visibility: e.target.value as Visibility })}>
                            {visibilities(x.kind).map((v) => (
                              <option key={v.value} value={v.value}>
                                {v.label}
                              </option>
                            ))}
                          </Select>
                        </Field>
                      )}
                    </div>
                    {x.kind === 'youtube' && (
                      <Field label={t('title')} error={[...x.title].length > 100 ? t('n_letters_at_most', { n: 100 }) : undefined}>
                        <Input value={x.title} onChange={(e) => change(x, { title: e.target.value })} />
                      </Field>
                    )}
                    <Field label={t('text')} error={over ? t('too_long_by', { n: n - l.text }) : undefined} help={over || !l ? undefined : t('n_of_max_letters', { n, max: l.text })}>
                      <Textarea rows={x.kind === 'mastodon' ? 6 : 8} value={x.text} onChange={(e) => change(x, { text: e.target.value })} />
                    </Field>
                    <Button
                      small
                      variant="plain"
                      className="justify-self-start"
                      icon={<RotateCcw className="size-4" />}
                      onClick={() =>
                        void run('words' + x.id, async () => {
                          const n = await api.post<PostView>(`${s.base}/posts/${p.id}/words`, { part: x.id })
                          const y = n.parts.find((y) => y.id === x.id)
                          if (y) change(x, { title: y.title, text: y.text })
                        })
                      }
                    >
                      {t('propose_the_words_again')}
                    </Button>
                  </>
                )}
              </div>
            </Panel>
          )
        })}
      </div>
      <div className="grid gap-4 xl:sticky xl:top-20">
        <Panel>
          <div className="grid justify-items-center gap-3">
            <Seen p={p} shape={shape} />
            {on.some((x) => x.with === 'picture') && (
              <Field label={t('size_of_the_picture')} className="w-full">
                <Select value={shape} onChange={(e) => setShape(e.target.value as PosterShape)}>
                  {shapes().map((z) => (
                    <option key={z.value} value={z.value}>
                      {z.label}, {z.size}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
          </div>
        </Panel>
        <Panel title={t('when_line')}>
          <div className="grid gap-4">
            <Segmented
              label={t('when_line')}
              value={at ? 'later' : 'now'}
              onChange={(v) => setAt(v === 'now' ? null : (p.subject?.until ?? new Date(Math.ceil(Date.now() / 3_600_000 + 1) * 3_600_000).toISOString()))}
              options={[
                { value: 'now', label: t('as_soon_as_you_say_yes') },
                { value: 'later', label: t('at_a_day_and_time') },
              ]}
            />
            {at && (
              <Field label={t('day_and_time')} help={tz}>
                <Input type="datetime-local" value={wall(new Date(at), tz)} onChange={(e) => e.target.value && setAt(instant(e.target.value, tz).toISOString())} />
              </Field>
            )}
            {p.subject?.until && <p className="text-note text-muted">{t('it_waits_until_the_episode_comes_out', { when: dateTime(p.subject.until, tz) })}</p>}
            {doubts.length > 0 && (
              <div className="grid gap-3 border-t border-line pt-4 text-sm">
                <Checkbox
                  checked={sure.includes('music')}
                  onChange={(v) => setSure((l) => (v ? [...l, 'music'] : l.filter((d) => d !== 'music')))}
                  label={p.subject?.music ? t('i_may_publish_the_music_there_is') : t('i_may_publish_the_music_if_any')}
                />
                {doubts.includes('guests') && <Checkbox checked={sure.includes('guests')} onChange={(v) => setSure((l) => (v ? [...l, 'guests'] : l.filter((d) => d !== 'guests')))} label={t('these_guests_agree', { names: listed(p.subject!.guests!.map((g) => g || t('someone_on_the_phone'))) })} />}
              </div>
            )}
            <Button variant="primary" icon={<Send className="size-4" />} busy={busy === 'yes'} disabled={!on.length || tooLong || !!p.gone || doubts.some((d) => !sure.includes(d))} onClick={() => void yes()}>
              {plural(on.length, 'publish_in_n_places')}
            </Button>
            <div className="flex flex-wrap gap-2">
              <Button
                small
                busy={busy === 'save'}
                disabled={!changed}
                onClick={() =>
                  void run(
                    'save',
                    async () => {
                      keep(await api.put<PostView>(`${s.base}/posts/${p.id}`, body))
                      setSaved(JSON.stringify(body))
                      void again()
                    },
                    t('saved'),
                  )
                }
              >
                {t('keep_the_draft')}
              </Button>
              <Button
                small
                variant="danger"
                icon={<Trash2 className="size-4" />}
                onClick={async () => {
                  if (!(await confirm({ title: t('throw_this_draft_away'), action: t('delete'), danger: true }))) return
                  await run('del', async () => {
                    await api.del(`${s.base}/posts/${p.id}`)
                    setSaved(JSON.stringify(body))
                    await nav(s.link('social/posts'))
                    void again()
                  })
                }}
              >
                {t('delete')}
              </Button>
            </div>
            <p className="text-note text-muted">{t('nothing_leaves_before_your_yes')}</p>
          </div>
        </Panel>
      </div>
    </div>
  )
}

/** After the yes: how it is going in each place. */
function Sent({ p }: { p: PostView }) {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const { busy, run } = useAction()
  const tz = s.overview?.station.timezone
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'posts'] })
  const list = p.parts.filter((x) => x.on)
  useEffect(() => {
    if (p.state === 'done') void qc.invalidateQueries({ queryKey: [s.id, 'posts', ''] })
  }, [p.state, s.id, qc])
  return (
    <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="grid gap-4">
        {p.state === 'ready' && p.at && list.every((x) => x.state === 'waiting') && <Notice>{t('it_leaves_on_by_itself', { when: dateTime(p.at, tz) })}</Notice>}
        {list.map((x) => (
          <Panel
            key={x.id}
            title={`${PLATFORM[x.kind]}, ${x.name}`}
            actions={
              <>
                <PartTag x={x} />
                {x.url && (
                  <a href={x.url} target="_blank" rel="noopener noreferrer" className={btn('soft', true)}>
                    <ExternalLink className="size-4" />
                    {t('see_it_there')}
                  </a>
                )}
              </>
            }
          >
            <div className="grid gap-3" aria-live="polite">
              {(x.state === 'making' || x.state === 'sending') && <Meter value={x.progress} max={1} label={x.state === 'making' ? t('post_making') : t('post_sending')} progress />}
              {x.error && (
                <p className="text-sm font-medium">
                  {x.error} {x.state === 'waiting' && x.next_at && t('it_tries_again_at', { when: dateTime(x.next_at, tz) })}
                </p>
              )}
              {x.state === 'sent' && x.kind === 'youtube' && x.visibility !== 'public' && <p className="text-note text-muted">{t('on_youtube_it_is', { how: visibilities('youtube').find((v) => v.value === x.visibility)?.label.toLowerCase() ?? '' })}</p>}
              {x.title && <p className="font-semibold wrap-anywhere">{x.title}</p>}
              <p className="text-sm whitespace-pre-line wrap-anywhere text-muted">{x.text}</p>
              {(x.state === 'error' || x.state === 'unsure') && (
                <Button
                  small
                  className="justify-self-start"
                  busy={busy === 'again' + x.id}
                  icon={<RotateCcw className="size-4" />}
                  onClick={async () => {
                    if (x.state === 'unsure' && !(await confirm({ title: t('send_it_again_question'), body: t('look_first_or_it_will_be_there_twice'), action: t('send_it_again') }))) return
                    await run('again' + x.id, () => api.post(`${s.base}/posts/${p.id}/parts/${x.id}/again`).then(again))
                  }}
                >
                  {t('send_it_again')}
                </Button>
              )}
            </div>
          </Panel>
        ))}
      </div>
      <div className="grid gap-4">
        <Panel>
          <div className="grid justify-items-center gap-3">
            <Seen p={p} shape={p.shape} />
            {p.approved_by && p.approved_at && <p className="text-center text-note text-muted">{t('yes_said_by', { name: p.approved_by, when: dateTime(p.approved_at, tz) })}</p>}
            {p.state === 'ready' ? (
              <Button busy={busy === 'stop'} onClick={() => void run('stop', () => api.post<PostView>(`${s.base}/posts/${p.id}/stop`).then(again))}>
                {t('stop_it')}
              </Button>
            ) : (
              <Button
                variant="plain"
                icon={<Trash2 className="size-4" />}
                onClick={async () => {
                  if (!(await confirm({ title: t('take_it_off_this_list'), body: t('what_was_published_stays_there'), action: t('delete'), danger: true }))) return
                  await run('del', async () => {
                    await api.del(`${s.base}/posts/${p.id}`)
                    await nav(s.link('social/posts'))
                    void again()
                  })
                }}
              >
                {t('take_off_the_list')}
              </Button>
            )}
          </div>
        </Panel>
      </div>
    </div>
  )
}
