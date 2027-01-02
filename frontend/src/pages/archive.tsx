import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowLeft, ArrowUp, Ear, Eye, EyeOff, FolderOpen, Globe, ImagePlus, MoreVertical, Pause, Play, Plus, RefreshCw, Trash2, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '@/lib/api'
import { clock, date, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { seconds } from '@/lib/reel'
import { useStation } from '@/lib/station'
import { textId } from '@/lib/text-id'
import { Button, Checkbox, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Meter, Names, Notice, Page, Panel, SearchInput, Switch, Tag, Textarea, btn, confirm, cx, useAction, useForm } from '@/ui'
import { PastDay, pastDay } from '@/ui/past-day'

interface Stretch {
  from: number
  to: number
  kind: 'music' | 'both' | 'song' | 'hand'
  name?: string
  keep: boolean
}
interface Item {
  id: number
  title: string
  day: string
  story: string
  people: string[]
  pictures: { id: string; caption: string }[]
  stretches: Stretch[]
  public: boolean
  state: 'look' | 'make' | 'ready' | 'error'
  error: string
  length: number
  left_out: number
  made_at: number
  showing: boolean
  sound: boolean
  making: boolean
  done: number
}
interface Asked {
  id: number
  item: number
  title: string
  name: string
  contact: string
  text: string
  created_at: string
  done_at: string | null
  done_by: string
  took: boolean
}
interface All {
  on: boolean
  intro: string
  page: boolean
  address: string
  rows: Item[]
  asks: Asked[]
}
interface One {
  item: Item
  people: { name: string; shown: boolean }[]
  source: { tape: number; session: number; of: [number, number]; clean: boolean } | null
  changed: boolean
  against: number
}

/** Brings something of the memory in the archive, and opens its page. Nobody else sees it yet. */
export function useOpenPiece() {
  const s = useStation()
  const go = useNavigate()
  const qc = useQueryClient()
  return async (entry: number, open: number) => {
    const id = open || (await api.post<One>(s.base + '/archive', { entry })).item.id
    void qc.invalidateQueries({ queryKey: [s.id] })
    go(s.link(`archive/${id}`))
  }
}

function Seen({ x, on }: { x: Item; on: boolean }) {
  if (x.state === 'error') return <Tag tone="lamp">{t('it_did_not_work')}</Tag>
  if (x.state === 'look') return <Tag>{t('looking_for_the_music')}</Tag>
  if (x.public && x.state === 'make') return <Tag>{t('making_the_sound')}</Tag>
  return x.showing ? <Tag tone={on ? 'ok' : 'neutral'}>{t(on ? 'everybody_hears_it' : 'ready_for_when_it_opens')}</Tag> : <Tag>{t('only_you_see_it')}</Tag>
}

/** What everybody can hear of the past: the page, its pieces, and who wants to be taken out. */
export function ArchivePage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [text, setText] = useState('')
  const [intro, setIntro] = useState<string | null>(null)
  const q = useQuery({ queryKey: [s.id, 'archive', 'all'], queryFn: () => api.get<All>(s.base + '/archive'), refetchInterval: (x) => (x.state.data?.rows.some((y) => y.state === 'look' || y.state === 'make') ? 4000 : false) })
  const d = q.data
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'archive'] })
  const save = (o: { on?: boolean; intro?: string }) => run('save', () => api.put(s.base + '/archive', o).then(again), t('saved'))
  const find = text.trim().toLowerCase()
  const rows = d?.rows.filter((x) => !find || [x.title, x.day, ...x.people].join(' ').toLowerCase().includes(find))
  const waiting = d?.asks.filter((x) => !x.done_at) ?? []
  const answered = d?.asks.filter((x) => x.done_at) ?? []
  return (
    <Page title={t('open_archive')} intro={t('open_archive_intro')} actions={<LinkButton to={s.link('memory')} icon={<Plus className="size-4" />}>{t('choose_from_the_memory')}</LinkButton>}>
      {q.error && !d ? (
        <ErrorBox error={q.error} retry={() => void q.refetch()} />
      ) : !d ? (
        <Loading rows={6} />
      ) : (
        <>
          <Panel title={t('the_page_of_the_archive')}>
            <div className="grid max-w-3xl gap-5">
              <Switch checked={d.on} disabled={busy === 'save'} onChange={(on) => void save({ on })} label={t('everybody_can_open_it')} help={t('everybody_can_open_it_help')} />
              {d.on && !d.page && <Notice tone="amber">{t('the_page_of_the_station_is_off')}</Notice>}
              {d.on && d.page && <CopyText text={d.address} label={t('address_of_the_archive')} />}
              <form
                className="grid gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void save({ intro: intro ?? d.intro })
                }}
              >
                <Field label={t('words_at_the_top')} help={t('words_at_the_top_help')}>
                  <Textarea rows={3} maxLength={2000} value={intro ?? d.intro} onChange={(e) => setIntro(e.target.value)} />
                </Field>
                <Button type="submit" className="justify-self-start" busy={busy === 'save'} disabled={intro === null || intro === d.intro}>
                  {t('save')}
                </Button>
              </form>
            </div>
          </Panel>
          {!!waiting.length && (
            <Panel title={plural(waiting.length, 'n_people_want_out')} flush>
              <ul>
                {waiting.map((x) => (
                  <Ask key={x.id} x={x} here={d.rows.some((y) => y.id === x.item && y.public)} done={again} />
                ))}
              </ul>
            </Panel>
          )}
          <Panel title={t('the_pieces')} flush>
            {d.rows.length > 8 && (
              <div className="px-5 pb-4">
                <SearchInput className="max-w-md" value={text} onChange={setText} placeholder={t('a_title_or_a_year')} />
              </div>
            )}
            {!rows!.length ? (
              <Empty icon={<FolderOpen />} title={t(find ? 'nothing_about_this' : 'no_piece_in_the_archive')}>
                {!find && t('no_piece_in_the_archive_help')}
              </Empty>
            ) : (
              <ul>
                {rows!.map((x) => (
                  <li key={x.id} className="border-t border-line/60 first:border-0">
                    <Link to={s.link(`archive/${x.id}`)} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3.5 hover:bg-sunken">
                      <span className="grid min-w-0 flex-1 basis-56">
                        <span className="font-semibold wrap-anywhere">{x.title}</span>
                        <span className="num text-note text-muted">{[pastDay(x.day), span(x.length), x.left_out >= 1 && t('without_time_of_music', { time: span(x.left_out) })].filter(Boolean).join(' · ')}</span>
                      </span>
                      <Seen x={x} on={d.on && d.page} />
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
          {!!answered.length && (
            <details className="rounded-panel border border-line px-5 py-3">
              <summary className="cursor-pointer py-1 font-semibold">{plural(answered.length, 'n_requests_answered')}</summary>
              <p className="py-2 text-sm text-muted">{t('answered_requests_are_deleted')}</p>
              <ul>
                {answered.map((x) => (
                  <Ask key={x.id} x={x} here={false} done={again} />
                ))}
              </ul>
            </details>
          )}
        </>
      )}
    </Page>
  )
}

function Ask({ x, here, done }: { x: Asked; here: boolean; done: () => unknown }) {
  const s = useStation()
  const { run, busy } = useAction()
  const mail = /^\S+@\S+\.\S+$/.test(x.contact)
  const answer = (take: boolean) => run(String(take), () => api.put(`${s.base}/archive-asks/${x.id}`, { take }).then(done))
  return (
    <li className="grid gap-1.5 border-t border-line/60 px-5 py-4 first:border-0">
      <p className="text-note text-muted">
        {[date(x.created_at), x.title].join(' · ')}
        {x.done_at && ' · ' + t(x.took ? 'taken_away_by_name' : 'left_there_by_name', { name: x.done_by })}
      </p>
      <p className="max-w-[72ch] whitespace-pre-line wrap-anywhere">{x.text}</p>
      <p className="text-sm wrap-anywhere">
        {x.name || t('without_a_name')}
        {x.contact && ' · '}
        {mail ? (
          <a className="font-semibold underline underline-offset-4" href={'mailto:' + x.contact}>
            {x.contact}
          </a>
        ) : (
          x.contact
        )}
      </p>
      {!x.done_at && (
        <div className="mt-1 flex flex-wrap gap-2">
          {here && (
            <Button small variant="primary" icon={<EyeOff className="size-4" />} busy={busy === 'true'} onClick={() => void answer(true)}>
              {t('take_it_out_of_the_archive')}
            </Button>
          )}
          <Button small busy={busy === 'false'} onClick={() => void answer(false)}>
            {t(here ? 'leave_it_there' : 'done')}
          </Button>
          <LinkButton small variant="plain" to={s.link(`archive/${x.item}`)}>
            {t('open_the_piece')}
          </LinkButton>
        </div>
      )}
    </li>
  )
}

/** One piece: what is left out of it, what everybody reads, and the pictures. */
export function ArchiveItemPage() {
  const s = useStation()
  const id = useParams().id!
  const q = useQuery({ queryKey: [s.id, 'archive', 'one', id], queryFn: () => api.get<One>(`${s.base}/archive/${id}`), refetchInterval: (x) => (x.state.data && ['look', 'make'].includes(x.state.data.item.state) ? 1500 : false) })
  const back = (
    <Link to={s.link('archive')} className="flex min-h-9 w-fit items-center gap-1.5 text-sm font-semibold underline-offset-4 hover:underline">
      <ArrowLeft className="size-4" /> {t('open_archive')}
    </Link>
  )
  if (!q.data)
    return (
      <Page title={t('open_archive')}>
        {back}
        {q.error ? <ErrorBox error={q.error} retry={() => void q.refetch()} /> : <Loading rows={8} />}
      </Page>
    )
  return <Piece key={id} d={q.data} back={back} />
}

const KIND = { music: textId('music'), both: textId('talk_over_music'), song: textId('a_track_played'), hand: textId('left_out_by_you') }

function Piece({ d, back }: { d: One; back: React.ReactNode }) {
  const s = useStation()
  const qc = useQueryClient()
  const go = useNavigate()
  const { run, busy } = useAction()
  const pv = usePreview()
  const x = d.item
  const f = useForm({ title: x.title, day: x.day, story: x.story, people: x.people })
  const [captions, setCaptions] = useState<Record<string, string>>({})
  const [order, setOrder] = useState<string[] | null>(null)
  const [mine, setMine] = useState<Stretch[] | null>(null) // null: as they are on the server
  const [add, setAdd] = useState(false)
  const key = [s.id, 'archive', 'one', String(x.id)]
  const base = `${s.base}/archive/${x.id}`
  const keep = (n: One) => {
    qc.setQueryData(key, n)
    void qc.invalidateQueries({ queryKey: [s.id, 'archive', 'all'] })
  }
  const l = mine ?? x.stretches
  const pictures = (order ?? x.pictures.map((p) => p.id)).map((p) => x.pictures.find((y) => y.id === p)!).filter(Boolean)
  const save = (show: boolean) =>
    run(show === x.public ? 'save' : 'show', async () => {
      const n = await api.put<One>(base, { ...f.v, stretches: l, public: show, pictures: pictures.map((p) => ({ id: p.id, caption: captions[p.id] ?? p.caption })) })
      keep(n)
      setMine(null)
      setOrder(null)
      setCaptions({})
    }, show && !x.public ? t('soon_everybody_hears_it') : t('saved'))
  const src = d.source
  const whole = src && (src.tape ? `/api${s.base}/tapes/${src.tape}/audio?v=1` : `/api${s.base}/broadcasts/${src.session}/audio${src.clean ? '?clean=1' : '?v=1'}`)
  const hear = (from: number, until: number) => whole && preview.toggle({ src: `${whole}#t=${src.of[0] + from}`, title: x.title, from: src.of[0] + from, until: src.of[0] + until })
  const made = `/api${base}/audio?v=${x.made_at}`
  const out = l.filter((y) => !y.keep).reduce((n, y) => n + y.to - y.from, 0)
  const change = (i: number, v: boolean) => setMine(l.map((y, j) => (j === i ? { ...y, keep: v } : y)))
  const move = (i: number, by: number) => {
    const n = pictures.map((p) => p.id)
    ;[n[i], n[i + by]] = [n[i + by], n[i]]
    setOrder(n)
  }
  const rest = d.people.filter((p) => !f.v.people.includes(p.name))
  const working = x.state === 'look' || x.state === 'make'
  return (
    <Page
      title={x.title}
      intro={[pastDay(x.day), span(x.length)].join(' · ')}
      actions={
        <>
          {x.sound && !working && (
            <Button icon={pv.is(made) ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => preview.toggle({ src: made, title: x.title })}>
              {t('hear_it_as_everybody')}
            </Button>
          )}
          <Menu
            label={t('actions_for_name', { name: x.title })}
            icon={<MoreVertical className="size-4" />}
            items={[
              !!src && !working && { label: t('look_for_the_music_again'), icon: <RefreshCw />, onClick: () => void run('again', () => api.post<One>(base + '/again').then((n) => (setMine(null), keep(n)))) },
              {
                label: t('take_it_out_of_the_archive'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('take_it_out_of_the_archive') + '?', body: t('take_it_out_of_the_archive_explained'), action: t('take_it_out'), danger: true })) await run('del', () => api.del(base).then(() => (void qc.invalidateQueries({ queryKey: [s.id] }), go(s.link('archive')))))
                },
              },
            ]}
          />
        </>
      }
    >
      {back}
      {x.state === 'error' && (
        <Notice tone="lamp" action={src && <Button small onClick={() => void run('again', () => api.post<One>(base + '/again').then(keep))}>{t('try_again')}</Button>}>
          {x.error}
        </Notice>
      )}
      {working && (
        <div className="grid max-w-3xl gap-2" role="status">
          <p className="font-semibold">{t(x.state === 'look' ? 'looking_for_the_music' : 'making_the_sound')}</p>
          <Meter progress value={x.making ? x.done : 0} max={1} label={t(x.state === 'look' ? 'looking_for_the_music' : 'making_the_sound')} />
          <p className="text-sm text-muted">{t(x.state === 'look' ? 'looking_for_the_music_help' : 'making_the_sound_help')}</p>
        </div>
      )}
      {d.changed && !working && (
        <Notice tone="amber" action={<Button small onClick={() => void run('again', () => api.post<One>(base + '/again').then((n) => (setMine(null), keep(n))))}>{t('look_for_the_music_again')}</Button>}>
          {t('the_piece_has_changed')}
        </Notice>
      )}
      {d.against > 0 && <Notice tone="amber">{t('a_guest_does_not_want_it_published')}</Notice>}
      {!src && x.state !== 'error' && <Notice>{t('the_recording_is_gone_the_archive_stays')}</Notice>}
      <div className="grid items-start gap-6 xl:grid-cols-2">
        <Panel title={t('what_everybody_reads')}>
          <div className="grid gap-4">
            <Field label={t('title')}>
              <Input required maxLength={200} {...f.text('title')} />
            </Field>
            <PastDay required label={t('when_it_was')} value={f.v.day} onChange={(v) => f.set('day', v)} />
            <div className="grid gap-2">
              <Field label={t('who_was_there')} help={t('names_everybody_reads_help')}>
                <Names value={f.v.people} onChange={(v) => f.set('people', v)} add={t('another_name')} />
              </Field>
              {!!rest.length && (
                <p className="flex flex-wrap items-center gap-2 text-sm">
                  {t('the_memory_says_also')}
                  {rest.map((p) => (
                    <Button key={p.name} small icon={<UserPlus className="size-4" />} onClick={() => f.set('people', [...f.v.people, p.name])}>
                      {p.name}
                    </Button>
                  ))}
                </p>
              )}
            </div>
            <Field label={t('the_story')} help={t('the_story_for_everybody_help')}>
              <Textarea rows={7} maxLength={10000} {...f.text('story')} />
            </Field>
          </div>
        </Panel>
        <div className="grid gap-6">
          <Panel
            title={t('what_is_left_out')}
            flush
            actions={
              src &&
              x.state !== 'look' && (
                <Button small icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
                  {t('leave_out_another_part')}
                </Button>
              )
            }
          >
            <div className="grid gap-2 px-5 pb-4 text-sm">
              <p className="max-w-[72ch] text-muted">{t('music_is_left_out_because')}</p>
              {x.state !== 'look' && <p className="num font-semibold">{out >= 1 ? t('without_time_of_music', { time: span(out) }) : t('nothing_is_left_out')}</p>}
            </div>
            <ul>
              {l.map((y, i) => {
                const on = !!whole && pv.playing && pv.track?.src === `${whole}#t=${src.of[0] + y.from}`
                const time = `${clock(y.from)} – ${clock(y.to)}`
                return (
                  <li key={`${y.from} ${y.kind}`} className="flex items-center gap-3 border-t border-line/60 px-5 py-2">
                    {whole && (
                      <IconButton label={t(on ? 'pause_name' : 'listen_to_name', { name: time })} onClick={() => hear(y.from, y.to)}>
                        {on ? <Pause className="size-4" /> : <Play className="size-4" />}
                      </IconButton>
                    )}
                    <span className={cx('grid min-w-0 flex-1 text-sm', y.keep && 'text-muted')}>
                      <span className="num font-semibold">{time}</span>
                      <span className="wrap-anywhere">{[t(KIND[y.kind]), y.name].filter(Boolean).join(' · ')}</span>
                    </span>
                    {y.kind === 'hand' ? (
                      <IconButton label={t('remove_name', { name: time })} onClick={() => setMine(l.filter((_, j) => j !== i))}>
                        <Trash2 className="size-4" />
                      </IconButton>
                    ) : (
                      <Checkbox checked={y.keep} disabled={!src} onChange={(v) => change(i, v)} label={t('leave_it_in')} />
                    )}
                  </li>
                )
              })}
            </ul>
            {l.some((y) => y.keep && y.kind !== 'hand') && <p className="border-t border-line/60 px-5 py-3 text-sm font-semibold">{t('only_music_you_may_publish')}</p>}
          </Panel>
          <Panel
            title={t('the_pictures')}
            actions={
              <FilePick
                className={btn('soft', true)}
                accept="image/*"
                multiple
                onFiles={(files) =>
                  void run('picture', async () => {
                    for (const file of files) {
                      const n = await api.upload<One>(base + '/pictures', file)
                      keep(n)
                      setOrder((o) => o && [...o, n.item.pictures.at(-1)!.id])
                    }
                  })
                }
              >
                <ImagePlus className="size-4" /> {t('add_pictures')}
              </FilePick>
            }
          >
            {!pictures.length ? (
              <p className="max-w-[72ch] text-sm text-muted">{t('no_pictures_yet_help')}</p>
            ) : (
              <ul className="grid gap-4">
                {pictures.map((p, i) => (
                  <li key={p.id} className="flex flex-wrap items-start gap-3">
                    <img src={`/api${base}/pictures/${p.id}?v=1`} alt="" className="size-24 rounded-ctl object-cover" />
                    <div className="grid min-w-0 flex-1 basis-56 gap-1">
                      <Field label={t('what_it_shows_n', { n: i + 1 })}>
                        <Input maxLength={500} value={captions[p.id] ?? p.caption} onChange={(e) => setCaptions({ ...captions, [p.id]: e.target.value })} />
                      </Field>
                      <div className="flex">
                        <IconButton label={t('before_the_others', { n: i + 1 })} disabled={!i} onClick={() => move(i, -1)}>
                          <ArrowUp className="size-4" />
                        </IconButton>
                        <IconButton label={t('after_the_others', { n: i + 1 })} disabled={i === pictures.length - 1} onClick={() => move(i, 1)}>
                          <ArrowDown className="size-4" />
                        </IconButton>
                        <IconButton label={t('remove_picture_n', { n: i + 1 })} onClick={() => setOrder(pictures.filter((y) => y.id !== p.id).map((y) => y.id))}>
                          <Trash2 className="size-4" />
                        </IconButton>
                      </div>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
        </div>
      </div>
      <div className="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-3 border-t border-line bg-bg px-4 py-3 sm:-mx-8 sm:px-8">
        <Button variant={x.public ? 'primary' : 'soft'} busy={busy === 'save'} onClick={() => void save(x.public)}>
          {t('save')}
        </Button>
        {x.public ? (
          <Button icon={<EyeOff className="size-4" />} busy={busy === 'show'} onClick={() => void save(false)}>
            {t('hide_it')}
          </Button>
        ) : (
          <Button variant="primary" icon={<Globe className="size-4" />} busy={busy === 'show'} disabled={x.state === 'look' || d.against > 0 || d.changed} onClick={() => void save(true)}>
            {t('show_the_piece_to_everybody')}
          </Button>
        )}
        <span className="flex items-center gap-1.5 text-sm text-muted">
          {x.showing ? <Eye className="size-4" /> : x.public ? <Ear className="size-4" /> : <EyeOff className="size-4" />}
          {t(x.showing ? 'it_is_in_the_archive' : x.public ? 'it_is_almost_in_the_archive' : 'only_you_see_it')}
        </span>
      </div>
      {add && <Other long={src!.of[1] - src!.of[0]} onClose={() => setAdd(false)} onAdd={(y) => setMine([...l, y].sort((a, b) => a.from - b.from))} />}
    </Page>
  )
}

/** A part that the server did not find: music it took for talk, a phone number, a name. */
function Other({ long, onClose, onAdd }: { long: number; onClose: () => void; onAdd: (s: Stretch) => void }) {
  const f = useForm({ from: '0:00', to: '0:30' })
  return (
    <FormDialog
      open
      title={t('leave_out_another_part')}
      action={t('leave_it_out')}
      onClose={onClose}
      onSubmit={async () => {
        const from = seconds(f.v.from)
        const to = seconds(f.v.to)
        if (from === null || to === null || from >= to || from >= long) throw new Error(t('the_end_has_to_be_after_the_beginning'))
        onAdd({ from, to: Math.min(to, long), kind: 'hand', keep: false })
        onClose()
      }}
    >
      <p className="text-sm text-muted">{t('leave_out_another_part_help', { time: clock(long) })}</p>
      <div className="grid max-w-md grid-cols-2 gap-4">
        <Field label={t('from_minute')}>
          <Input required className="num" {...f.text('from')} />
        </Field>
        <Field label={t('to_minute')}>
          <Input required className="num" {...f.text('to')} />
        </Field>
      </div>
    </FormDialog>
  )
}
