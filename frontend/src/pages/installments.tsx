import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, BookOpen, CalendarClock, Check, Combine, FastForward, MoreVertical, Pencil, Play, Plus, Power, Scissors, Sparkles, Split, Square, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, day, dayShort, fromHhmm, hhmm, hour, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Button, Choice, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Tag, Textarea, confirm, cx, useAction, useForm } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { SongPicker } from '@/ui/song-picker'
import { VoicePick, firstVoice, useVoices, voiceName } from '@/ui/voice-pick'

interface Part {
  from: number
  to: number
  title: string
  recap: string
}
interface Serial {
  id: number
  media_id: number
  title: string
  length: number
  marks: { at: number; title: string }[]
  quiet: [number, number][] | null // where, and how bad a cut would be
  parts: Part[]
  minutes: number
  by_chapters: boolean
  time: number
  days: number[]
  begins: string
  voice: string
  speed: number
  is_on: boolean
  next: number
  at: number
  state: 'dividing' | 'ready' | 'making' | 'failed'
  error: string
  mute: boolean
  file_id: number | null
  last_at: string | null
  next_at: string | null
  ends_at: string | null
}
interface Idea {
  part: number
  status: 'none' | 'waiting' | 'downloading' | 'listening' | 'paused' | 'ready' | 'error'
  progress: number
  error: string
  text: string
}
interface Whole extends Serial {
  artist: string
  ideas: Idea[]
  hears: boolean
}

const when = (x: Serial) => slotText({ days: x.days, start_time: x.time, end_time: x.time, start_date: '', end_date: '', loop_once: false })
const partName = (p: Part, i: number) => p.title || t('part_n', { n: i + 1 })

/** Long recordings that go on air a part at a time. */
export function InstallmentsPage() {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const go = useNavigate()
  const [pick, setPick] = useState(false)
  const q = useQuery({ queryKey: [s.id, 'serials'], queryFn: () => api.get<Serial[]>(s.base + '/serials'), refetchInterval: 60_000 })
  const add = s.can('playlists') && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
      {t('choose_a_recording')}
    </Button>
  )
  return (
    <Page title={t('in_installments')} intro={t('in_installments_intro')} actions={add}>
      {q.error && <ErrorBox error={q.error} retry={() => void q.refetch()} />}
      {!q.data ? (
        !q.error && <Loading />
      ) : (
        <Panel flush>
          {q.data.length ? (
            <ul>
              {q.data.map((x) => (
                <li key={x.id} className="relative flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line/60 px-5 py-4 last:border-0 hover:bg-sunken/40">
                  <div className="min-w-0 flex-1 basis-60">
                    <Link to={s.link('installments/' + x.id)} className="font-bold wrap-anywhere after:absolute after:inset-0">
                      {x.title}
                    </Link>
                    <p className="text-sm text-muted">{x.state === 'dividing' ? t('looking_for_the_pauses') : [plural(x.parts.length, 'n_parts'), when(x)].join(' · ')}</p>
                  </div>
                  {x.next_at && <span className="num text-sm">{t('part_n_on_day', { n: x.next + 1, day: `${dayShort(x.next_at, tz)} ${hour(x.next_at, tz)}` })}</span>}
                  <State x={x} />
                </li>
              ))}
            </ul>
          ) : (
            <Empty icon={<BookOpen />} title={t('nothing_in_installments_yet')} action={add}>
              {t('nothing_in_installments_yet_help')}
            </Empty>
          )}
        </Panel>
      )}
      {pick && (
        <SongPicker
          title={t('choose_a_recording')}
          hint={t('upload_it_first_in_the_library')}
          onClose={() => setPick(false)}
          actions={[
            {
              label: t('divide_it'),
              run: async (m) => {
                const x = await api.post<Serial>(s.base + '/serials', { media_id: m.id, minutes: m.length > 4 * 3600 ? 30 : m.length > 5400 ? 20 : 15 })
                go(s.link('installments/' + x.id))
              },
            },
          ]}
        />
      )}
    </Page>
  )
}

function State({ x }: { x: Serial }) {
  if (x.state === 'dividing') return <Tag tone="brand">{t('being_divided')}</Tag>
  if (x.state === 'failed') return <Tag tone="lamp">{t('it_stopped')}</Tag>
  if (x.parts.length && x.next >= x.parts.length) return <Tag>{t('it_is_over')}</Tag>
  return x.is_on ? <Tag tone="ok">{t('on')}</Tag> : <Tag>{t('off')}</Tag>
}

/** One of them: its parts, and when they go on air. */
export function InstallmentPage() {
  const s = useStation()
  const { id } = useParams()
  const qc = useQueryClient()
  const go = useNavigate()
  const { run, busy } = useAction()
  const voices = useVoices().data
  const tz = s.overview?.station.timezone
  const key = [s.id, 'serials', id]
  const url = `${s.base}/serials/${id}`
  const q = useQuery({
    queryKey: key,
    queryFn: () => api.get<Whole>(url),
    refetchInterval: (q) => (q.state.data && (q.state.data.state === 'dividing' || q.state.data.state === 'making' || q.state.data.ideas.some((x) => !['ready', 'error'].includes(x.status))) ? 2500 : 60_000),
  })
  const got = useCallback((x: Whole) => qc.setQueryData(key, x), [id, s.id]) // eslint-disable-line
  const [modal, setModal] = useState<'when' | 'divide' | null>(null)
  const [part, setPart] = useState<number | null>(null)
  const ear = useEar(`/api${s.base}/media/${q.data?.media_id}/audio`)
  const x = q.data
  if (!x) return <Page title={t('in_installments')}>{q.error ? <ErrorBox error={q.error} retry={() => void q.refetch()} /> : <Loading />}</Page>

  const can = s.can('playlists')
  const save = (o: Partial<Serial>, ok?: string) => run('save', () => api.put<Whole>(url, o).then(got), ok)
  /** The parts change, and the one that comes stays the one that comes. */
  const reshape = (parts: Part[], said?: string) => {
    const from = x.parts[x.next]?.from
    const next = from == null ? parts.length : Math.max(0, parts.findLastIndex((p) => p.from <= from + 0.05))
    return save({ parts, next }, said)
  }
  const merge = (i: number) => {
    const [a, b] = [x.parts[i], x.parts[i + 1]]
    void reshape(x.parts.toSpliced(i, 2, { from: a.from, to: b.to, title: a.title || b.title, recap: [a.recap, b.recap].filter(Boolean).join(' ').slice(0, 500) }), t('the_two_parts_are_one'))
  }
  const split = (i: number) => {
    const p = x.parts[i]
    const at = middle(p, x)
    void reshape(x.parts.toSpliced(i, 1, { ...p, to: at, recap: '' }, { from: at, to: p.to, title: '', recap: p.recap }), t('the_part_is_two'))
  }
  const turn = async () => {
    if (!x.is_on && !x.voice && !x.file_id) return setModal('when') // the first time: the hour first
    await save({ is_on: !x.is_on }, x.is_on ? t('it_does_not_go_on_air_anymore') : undefined)
  }
  const over = x.parts.length > 0 && x.next >= x.parts.length
  return (
    <Page
      title={x.title}
      intro={[x.artist, span(x.length), plural(x.parts.length, 'n_parts')].filter(Boolean).join(' · ')}
      actions={
        <>
          <LinkButton to={s.link('installments')} icon={<ArrowLeft className="size-4" />}>
            {t('all_of_them')}
          </LinkButton>
          {can && (
            <Menu
              label={t('actions_for_name', { name: x.title })}
              icon={<MoreVertical className="size-4" />}
              items={[
                { label: t('divide_it_again'), icon: <Scissors />, disabled: x.is_on || x.state === 'dividing' || x.state === 'making', onClick: () => setModal('divide') },
                {
                  label: t('delete'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if ((await confirm({ title: t('delete_name_question', { name: x.title }), body: t('the_whole_recording_stays_in_the_library'), action: t('delete'), danger: true })) && (await run('d', () => api.del(url)))) {
                      void qc.invalidateQueries({ queryKey: [s.id, 'serials'] })
                      go(s.link('installments'))
                    }
                  },
                },
              ]}
            />
          )}
        </>
      }
    >
      {x.state === 'dividing' ? (
        <Panel>
          <p role="status" className="py-6 text-center text-muted">
            {t('looking_for_the_pauses_help')}
          </p>
        </Panel>
      ) : (
        <>
          {x.state === 'failed' && (
            <Notice
              tone="lamp"
              action={
                can && (
                  <Button small busy={busy === 'save'} onClick={() => void (x.parts.length ? save({}) : run('save', () => api.post<Whole>(url + '/divide', {}).then(got)))}>
                    {t('try_again')}
                  </Button>
                )
              }
            >
              {x.error}
            </Notice>
          )}
          {!!x.parts.length && (
            <Panel
              title={t('when_it_goes_on_air')}
              actions={
                can && (
                  <>
                    <Button icon={<CalendarClock className="size-4" />} onClick={() => setModal('when')}>
                      {t('time_and_voice')}
                    </Button>
                    <Button variant={x.is_on ? 'soft' : 'primary'} busy={busy === 'save'} disabled={over} icon={<Power className="size-4" />} onClick={() => void turn()}>
                      {x.is_on ? t('turn_off') : t('turn_on')}
                    </Button>
                  </>
                )
              }
            >
              <div className="grid gap-1.5 text-sm">
                <p className="flex flex-wrap items-center gap-2 text-base font-semibold">
                  {when(x)} <State x={x} />
                </p>
                {over ? (
                  <p>{t('all_the_parts_were_on_air_help')}</p>
                ) : x.is_on ? (
                  <p>
                    {x.next_at && t('next_part_n_of_total', { n: x.next + 1, total: x.parts.length, when: `${dayShort(x.next_at, tz)} ${hour(x.next_at, tz)}` })}
                    {x.ends_at && x.ends_at !== x.next_at && ' ' + t('the_last_one_is_on', { day: day(x.ends_at, tz) })}
                  </p>
                ) : (
                  <p className="text-muted">{t('it_is_off_help')}</p>
                )}
                {x.at > 0 && !over && <p>{t('it_stopped_at', { time: clock(x.at) })}</p>}
                <p className="text-muted">{x.voice ? t('read_before_by', { voice: voiceName(x.voice, voices?.voices) ?? '' }) : t('no_voice_before_the_parts')}</p>
                {x.state === 'making' && (
                  <p role="status" className="text-muted">
                    {t('the_next_part_is_getting_ready')}
                  </p>
                )}
                {x.voice && voices && !voices.on && <BotsOff text={t('the_voice_lives_in_the_bots_container')} />}
              </div>
            </Panel>
          )}
          {!!x.parts.length && (
            <Panel title={t('the_parts')} flush>
              <ol>
                {x.parts.map((p, i) => (
                  <li key={p.from} className={cx('flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0', i === x.next && 'bg-brand-soft/40')}>
                    <span className={cx('num mt-2 w-7 shrink-0 text-right text-sm font-bold', i < x.next ? 'text-muted' : 'text-ink')}>{i + 1}</span>
                    <IconButton label={ear.at === i ? t('stop') : t('hear_how_title_starts', { title: partName(p, i) })} onClick={() => ear.play(i, p.from)}>
                      {ear.at === i ? <Square className="size-4" /> : <Play className="size-4" />}
                    </IconButton>
                    <div className="min-w-0 flex-1 py-1.5">
                      <p className="flex flex-wrap items-center gap-2 text-sm font-semibold wrap-anywhere">
                        {partName(p, i)}
                        {i < x.next ? (
                          <span className="inline-flex items-center gap-1 text-note font-normal text-muted">
                            <Check className="size-3.5" /> {t('it_was_on_air')}
                          </span>
                        ) : (
                          i === x.next && <Tag tone="brand">{t('next_one')}</Tag>
                        )}
                      </p>
                      <p className="num text-note text-muted">{`${clock(p.from)} – ${clock(p.to)} · ${span(p.to - p.from)}`}</p>
                      {p.recap && <p className="mt-1 max-w-[70ch] text-note leading-relaxed text-muted">{p.recap}</p>}
                    </div>
                    {can && (
                      <>
                        <IconButton label={t('edit_title', { title: partName(p, i) })} onClick={() => setPart(i)}>
                          <Pencil className="size-4" />
                        </IconButton>
                        <Menu
                          label={t('actions_for_name', { name: partName(p, i) })}
                          icon={<MoreVertical className="size-4" />}
                          items={[
                            (i !== x.next || x.at > 0) && { label: t('go_on_from_this_part'), icon: <FastForward />, onClick: () => void save({ next: i, ...(i === x.next ? { at: 0 } : {}) }) },
                            i < x.parts.length - 1 && { label: t('join_with_the_following'), icon: <Combine />, onClick: () => merge(i) },
                            p.to - p.from > 60 && { label: t('split_it_in_two'), icon: <Split />, onClick: () => split(i) },
                          ]}
                        />
                      </>
                    )}
                  </li>
                ))}
              </ol>
            </Panel>
          )}
        </>
      )}
      <audio ref={ear.ref} controls={ear.at !== null} onEnded={ear.stop} className={cx('sticky bottom-4 h-10 w-full max-w-md justify-self-center shadow-lg', ear.at === null && 'hidden')} />
      {modal === 'when' && <WhenForm x={x} onClose={() => setModal(null)} save={(o) => api.put<Whole>(url, o).then(got)} />}
      {modal === 'divide' && <DivideForm x={x} onClose={() => setModal(null)} save={(o) => api.post<Whole>(url + '/divide', o).then(got)} />}
      {part !== null && x.parts[part] && <PartForm x={x} i={part} url={url} got={got} onClose={() => setPart(null)} save={(parts, next) => api.put<Whole>(url, { parts, next }).then(got)} />}
    </Page>
  )
}

/** The best pause near the middle of a part. */
function middle(p: Part, x: Serial) {
  const mid = (p.from + p.to) / 2
  const long = p.to - p.from
  const near = (x.quiet ?? []).filter(([at]) => Math.abs(at - mid) < long / 4)
  const cost = ([at, bad]: [number, number]) => bad + Math.abs(at - mid) / long
  return near.length ? near.reduce((a, b) => (cost(b) < cost(a) ? b : a))[0] : Math.round(mid * 100) / 100
}

/** Listens to the recording from a point of it. */
function useEar(src: string) {
  const ref = useRef<HTMLAudioElement>(null)
  const [at, setAt] = useState<number | null>(null)
  const stop = () => {
    ref.current?.pause()
    setAt(null)
  }
  const play = (i: number, from: number) => {
    const a = ref.current
    if (!a) return
    if (at === i) return stop()
    if (!a.src.endsWith(src)) a.src = src
    a.currentTime = from // also before it is loaded: it starts from there
    void a.play().catch(() => setAt(null))
    setAt(i)
  }
  return { ref, at, play, stop }
}

function WhenForm({ x, onClose, save }: { x: Whole; onClose: () => void; save: (o: Partial<Serial>) => Promise<unknown> }) {
  const voices = useVoices().data
  const fresh = !x.is_on && !x.file_id // it has never been on
  const f = useForm({ title: x.title, time: x.time, days: x.days, begins: x.begins, voice: x.voice, speed: x.speed || 1 })
  const [speaks, setSpeaks] = useState(fresh || !!x.voice)
  useEffect(() => {
    if (!f.v.voice && voices) f.set('voice', firstVoice(voices))
  }, [!!voices]) // eslint-disable-line
  return (
    <FormDialog open size="lg" title={t('when_it_goes_on_air')} action={fresh && x.next < x.parts.length ? t('turn_on') : t('save')} onClose={onClose} onSubmit={() => save({ ...f.v, voice: speaks ? f.v.voice : '', ...(fresh ? { is_on: x.next < x.parts.length } : {}) }).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('time')}>
          <Input type="time" required autoFocus value={hhmm(f.v.time)} onChange={(e) => f.set('time', fromHhmm(e.target.value))} />
        </Field>
        <Field label={t('from_which_day')} help={t('empty_from_the_first_day_that_comes')}>
          <Input type="date" {...f.text('begins')} />
        </Field>
      </div>
      <DayButtons days={f.v.days} onChange={(d) => f.set('days', d)} />
      <Field label={t('title')} help={t('it_is_said_and_written_in_the_schedule')}>
        <Input required maxLength={150} {...f.text('title')} />
      </Field>
      <Switch checked={speaks} onChange={setSpeaks} label={t('a_voice_before_each_part')} help={t('a_voice_before_each_part_help')} />
      {speaks && <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />}
      {fresh && <Notice>{t('check_the_rights_of_the_recording')}</Notice>}
    </FormDialog>
  )
}

function DivideForm({ x, onClose, save }: { x: Whole; onClose: () => void; save: (o: { minutes: number; by_chapters: boolean }) => Promise<unknown> }) {
  const [minutes, setMinutes] = useState<number | null>(x.minutes)
  const [how, setHow] = useState<'time' | 'chapters'>(x.by_chapters ? 'chapters' : 'time')
  return (
    <FormDialog open title={t('divide_it_again')} action={t('divide_it')} onClose={onClose} onSubmit={() => save({ minutes: minutes ?? 30, by_chapters: how === 'chapters' }).then(onClose)}>
      {x.marks.length > 1 && (
        <Choice
          name="how"
          value={how}
          onChange={setHow}
          options={[
            { value: 'time', label: t('parts_of_about_the_same_length'), help: t('parts_of_about_the_same_length_help') },
            { value: 'chapters', label: t('a_chapter_each_time'), help: plural(x.marks.length, 'the_file_has_n_chapters') },
          ]}
        />
      )}
      {how === 'time' && (
        <Field label={t('how_long_a_part_is')} help={t('it_is_cut_in_the_pauses')} className="max-w-60">
          <NumberInput required min={1} max={600} unit={t('minutes')} value={minutes} onValue={setMinutes} />
        </Field>
      )}
      <Notice tone="amber">{t('titles_and_texts_of_the_parts_are_lost')}</Notice>
    </FormDialog>
  )
}

function PartForm({ x, i, url, got, onClose, save }: { x: Whole; i: number; url: string; got: (x: Whole) => void; onClose: () => void; save: (parts: Part[], next: number) => Promise<unknown> }) {
  const p = x.parts[i]
  const s = useStation()
  const { run, busy } = useAction()
  const f = useForm({ title: p.title, recap: p.recap, from: p.from })
  const ref = useRef<HTMLAudioElement>(null)
  const idea = x.ideas.find((o) => o.part === i)
  const low = x.parts[i - 1]?.from ?? 0
  // The pauses around: the cut can go to one of them.
  const around = [...new Set([p.from, ...(x.quiet ?? []).filter(([at]) => i > 0 && Math.abs(at - p.from) < 600 && at > low + 10 && at < p.to - 10).map(([at]) => at), ...x.marks.map((m) => m.at).filter((at) => i > 0 && at > low + 10 && at < p.to - 10)])].sort((a, b) => a - b)
  const hear = () => {
    const a = ref.current!
    a.currentTime = Math.max(0, f.v.from - 4)
    void a.play().catch(() => {})
  }
  return (
    <FormDialog
      open
      size="lg"
      title={t('part_n', { n: i + 1 })}
      onClose={onClose}
      onSubmit={() => {
        const parts = x.parts.with(i, { ...p, ...f.v })
        if (i > 0) parts[i - 1] = { ...parts[i - 1], to: f.v.from }
        return save(parts, x.next).then(onClose)
      }}
    >
      <Field label={t('title')} help={t('a_part_without_a_title_has_its_number')}>
        <Input autoFocus maxLength={120} {...f.text('title')} />
      </Field>
      {around.length > 1 && (
        <div className="grid gap-2">
          <div className="flex items-end gap-2">
            <Field label={t('it_starts_at')} className="max-w-60 flex-1">
              <Select value={f.v.from} onChange={(e) => f.set('from', +e.target.value)}>
                {around.map((at) => (
                  <option key={at} value={at}>
                    {clock(at)}
                    {x.marks.some((m) => m.at === at && m.title) && ` – ${x.marks.find((m) => m.at === at)!.title}`}
                  </option>
                ))}
              </Select>
            </Field>
            <Button icon={<Play className="size-4" />} onClick={hear}>
              {t('hear_the_cut')}
            </Button>
          </div>
          <audio ref={ref} src={`/api${s.base}/media/${x.media_id}/audio`} preload="none" controls className="h-10 w-full max-w-md" />
        </div>
      )}
      {i < x.parts.length - 1 && (
        <div className="grid gap-2">
          <Field label={t('what_happens_in_it')} help={t('what_happens_in_it_help')}>
            <Textarea rows={4} maxLength={500} {...f.text('recap')} />
          </Field>
          {idea?.status === 'error' && <Notice tone="lamp">{idea.error}</Notice>}
          {idea?.status === 'ready' ? (
            idea.text ? (
              <Notice
                action={
                  <Button small onClick={() => f.set('recap', idea.text)}>
                    {t('use_it')}
                  </Button>
                }
              >
                {idea.text}
              </Notice>
            ) : (
              <p className="text-note text-muted">{t('not_enough_words_in_it')}</p>
            )
          ) : (
            x.hears && (
              <div className="flex flex-wrap items-center gap-3">
                <Button small busy={busy === 'idea' || (!!idea && idea.status !== 'error')} icon={<Sparkles className="size-4" />} onClick={() => void run('idea', () => api.post<Whole>(url + '/ideas', { part: i }).then(got))}>
                  {t('propose_it_from_its_words')}
                </Button>
                {idea && idea.status !== 'error' && (
                  <span role="status" className="num text-note text-muted">
                    {idea.status === 'listening' ? t('listening_to_it_percent', { n: Math.round(idea.progress * 100) }) : t('it_waits_its_turn')}
                  </span>
                )}
              </div>
            )
          )}
        </div>
      )}
    </FormDialog>
  )
}
