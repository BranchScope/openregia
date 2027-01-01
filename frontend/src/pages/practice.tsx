import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, MessageSquareText, MicOff, Pause, Play, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '@/lib/api'
import { useTrackNotes } from '@/lib/board'
import { useAwake, useStay } from '@/lib/awake'
import { clock, dateTime, dec } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { MOST, Take, liveElsewhere, onLive } from '@/lib/practice'
import type { Heard, Taken } from '@/lib/practice'
import { useNow, useStation } from '@/lib/station'
import type { Media, RunUp } from '@/lib/types'
import { uploadFile } from '@/lib/upload'
import { Button, Empty, ErrorBox, Field, IconButton, Loading, Meter as Progress, Notice, Page, Panel, Table, Tag, Textarea, confirm, toast, useAction } from '@/ui'
import { Console, Meter } from '@/ui/console'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

type Kind = 'sung' | 'low' | 'loud' | 'covered' | 'silence' | 'just'
interface Point {
  kind: Kind
  at: number
  for: number
  db: number
  title: string
}
interface Practice {
  id: number
  user_id: number
  name: string
  state: 'measuring' | 'ready' | 'failed'
  length: number
  tracks: Heard[] | null
  report: { talk: number; voice: number; voices: number[] | null; music: number[] | null; unknown: number; points: Point[] } | null
  note: string
  note_by: string
  created_at: string
}
interface Practices {
  rows: Practice[]
  teaches: boolean
  days: number
}
const usePractices = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'practices'], queryFn: () => api.get<Practices>(s.base + '/practice'), refetchInterval: (q) => (q.state.data?.rows.some((x) => x.state === 'measuring') ? 4000 : false) })
}
/** What is worth hearing again: what went well is not counted. */
const wrong = (p: Practice) => p.report?.points.filter((x) => x.kind !== 'just').length ?? 0

/** The desk of the Studio, where nobody hears you. */
export function PracticePage() {
  const s = useStation()
  const noteOf = useTrackNotes()
  const load = async (m: Media) => {
    const known = await api.get<RunUp>(`${s.base}/media/${m.id}/singing`).catch(() => null)
    return { id: String(m.id), title: mediaTitle(m), artist: m.artist, src: `/api${s.base}/media/${m.id}/audio`, length: m.length, sings: known?.at ?? undefined, note: noteOf(m.id) }
  }
  return (
    <Page wide title={t('practice_studio')} intro={t('practice_studio_intro')}>
      <Console
        url=""
        head={(mixer, m) => <Head mixer={mixer} m={m} />}
        library={(add, close) => <SongPicker title={t('add_to_the_deck')} onClose={close} actions={[{ label: t('add'), run: (m) => load(m).then(add) }]} />}
      />
      <Mine />
    </Page>
  )
}

/** In place of the red button: large, in another color, and with the same words the whole time. */
function Head({ mixer, m }: { mixer: () => Mixer; m: Mixer | null }) {
  const s = useStation()
  const qc = useQueryClient()
  const go = useNavigate()
  const take = useRef<Take | null>(null)
  const [on, setOn] = useState(false)
  const [kept, setKept] = useState<Taken | null>(null) // recorded, and not handed in yet
  const [sent, setSent] = useState(-1)
  useNow()
  useAwake(on)
  useStay(on || !!kept)
  useEffect(() => () => take.current?.drop(), [])
  const hand = async (x: Taken) => {
    setKept(x)
    setSent(0)
    try {
      const whole = x.sound.size + x.voice.size
      const up = async (b: Blob, name: string, before: number): Promise<string> => (await uploadFile(new File([b], name), s.base + '/practice/upload', {}, (part) => setSent((before + part * b.size) / whole))).file
      const sound = await up(x.sound, 'sound', 0)
      const voice = await up(x.voice, 'voice', x.sound.size)
      const p = await api.post<Practice>(s.base + '/practice', { sound, voice, tracks: x.tracks })
      setKept(null)
      await qc.invalidateQueries({ queryKey: [s.id, 'practices'] })
      void go(s.link('practice/' + p.id))
    } catch (e: any) {
      toast(e.message, 'error')
    } finally {
      setSent(-1)
    }
  }
  const stop = async () => {
    const x = take.current
    take.current = null
    setOn(false)
    if (x) await hand(await x.stop())
  }
  const start = async () => {
    const desk = mixer()
    if (await liveElsewhere()) return toast(t('you_are_on_air_in_another_window'), 'error')
    try {
      take.current = new Take(desk)
      setOn(true)
    } catch (e: any) {
      toast(e.message, 'error')
    }
  }
  const end = useRef(stop)
  end.current = stop
  useEffect(() => {
    if (!on) return
    const off = onLive(() => (toast(t('the_practice_stopped_you_are_on_air'), 'error'), void end.current()))
    const late = setInterval(() => (take.current?.seconds ?? 0) >= MOST && void end.current(), 1000)
    return () => (off(), clearInterval(late))
  }, [on])
  return (
    <section className="grid gap-5 rounded-panel border-4 border-dashed border-white/60 bg-[#1f4e8c] p-5 text-white lg:grid-cols-[1fr_auto] lg:items-center">
      <div className="grid gap-3">
        <h2 className="wide flex items-center gap-3 text-2xl font-extrabold sm:text-3xl">
          <MicOff aria-hidden className="size-8 shrink-0" />
          {t('practice_nobody_hears_you')}
        </h2>
        <p role="status" className="max-w-[60ch] text-sm leading-snug">
          {kept ? (sent < 0 ? t('the_practice_is_still_here') : t('the_practice_is_leaving')) : on ? t('recording_for_you_only') : t('press_start_and_do_your_show')}
        </p>
        {on && <p className="num text-4xl leading-none font-extrabold">{clock(take.current?.seconds)}</p>}
        {sent >= 0 ? <Progress value={sent} max={1} label={t('the_practice_is_leaving')} progress /> : <Meter get={m ? () => m.level('out') : undefined} label={t('output')} />}
      </div>
      {kept && sent < 0 ? (
        <div className="grid gap-2">
          <BigButton onClick={() => void hand(kept)}>{t('try_again')}</BigButton>
          <button type="button" className="min-h-10 rounded-ctl border border-white/40 px-4 text-sm font-semibold hover:bg-white/10" onClick={() => setKept(null)}>
            {t('throw_it_away')}
          </button>
        </div>
      ) : (
        <BigButton disabled={sent >= 0} onClick={() => void (on ? stop() : start())}>
          {on ? t('finish_and_listen') : t('start_the_practice')}
        </BigButton>
      )}
    </section>
  )
}
const BigButton = ({ children, disabled, onClick }: { children: ReactNode; disabled?: boolean; onClick: () => void }) => (
  <button type="button" disabled={disabled} onClick={onClick} className='min-h-20 rounded-panel bg-white px-8 text-xl font-extrabold text-[#1f4e8c] transition [font-variation-settings:"wdth"_118] hover:brightness-95 disabled:opacity-60'>
    {children}
  </button>
)

function Mine() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = usePractices()
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={3} />
  const { rows, teaches, days } = q.data
  const drop = async (p: Practice) => {
    if (await confirm({ title: t('delete_this_practice'), body: t('the_recording_goes_for_good'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/practice/${p.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'practices'] })))
  }
  return (
    <Panel title={teaches ? t('the_practices_of_everybody') : t('your_practices')} flush>
      {!rows.length ? (
        <Empty title={t('no_practices_yet')}>{t('no_practices_yet_help')}</Empty>
      ) : (
        <>
          <Table head={[t('when'), ...(teaches ? [t('dj')] : []), t('length'), t('how_it_went'), { label: '', className: 'w-12' }]}>
            {rows.map((p) => (
              <tr key={p.id}>
                <td>
                  <Link className="font-semibold underline underline-offset-4" to={s.link('practice/' + p.id)}>
                    {dateTime(p.created_at)}
                  </Link>
                </td>
                {teaches && <td>{p.name}</td>}
                <td className="num">{clock(p.length)}</td>
                <td>
                  <span className="flex flex-wrap items-center gap-2">
                    {p.state === 'measuring' ? <Tag>{t('listening_to_it')}</Tag> : p.state === 'failed' ? <Tag tone="amber">{t('not_measured')}</Tag> : wrong(p) ? <Tag tone="amber">{plural(wrong(p), 'n_things_to_hear_again')}</Tag> : <Tag tone="ok">{t('all_good')}</Tag>}
                    {p.note && <MessageSquareText aria-label={t('there_is_a_note')} className="size-4 text-muted" />}
                  </span>
                </td>
                <td>
                  <IconButton label={t('delete_this_practice')} onClick={() => void drop(p)}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </td>
              </tr>
            ))}
          </Table>
          <p className="px-5 py-4 text-note text-muted">{t('practices_are_deleted_after', { days })}</p>
        </>
      )}
    </Panel>
  )
}

const kinds: [Kind, () => string, () => string][] = [
  ['sung', () => t('you_talked_over_the_singing'), () => t('you_talked_over_the_singing_help')],
  ['low', () => t('your_voice_was_low'), () => t('your_voice_was_low_help')],
  ['loud', () => t('your_voice_was_too_loud'), () => t('your_voice_was_too_loud_help')],
  ['covered', () => t('the_music_covered_you'), () => t('the_music_covered_you_help')],
  ['silence', () => t('nothing_was_heard'), () => t('nothing_was_heard_help')],
  ['just', () => t('you_stopped_in_time'), () => t('you_stopped_in_time_help')],
]
const detail = (x: Point) => {
  const long = t('n_s', { n: dec(x.for) })
  if (x.kind === 'low') return t('n_db_too_low', { n: dec(x.db, 0) })
  if (x.kind === 'loud') return t('n_db_too_loud', { n: dec(x.db, 0) })
  return x.kind === 'sung' || x.kind === 'just' ? `${long}, ${x.title}` : x.kind === 'silence' ? long : ''
}

export function PracticeReportPage() {
  const s = useStation()
  const { practice } = useParams()
  const teaches = s.can('streamers')
  const q = useQuery({ queryKey: [s.id, 'practices', practice], queryFn: () => api.get<Practice>(`${s.base}/practice/${practice}`), refetchInterval: (q) => (q.state.data?.state === 'measuring' ? 3000 : false) })
  const p = q.data
  const el = useRef<HTMLAudioElement>(null)
  const [at, setAt] = useState(0)
  const [plays, setPlays] = useState(false)
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!p) return <Loading rows={8} />
  const r = p.report
  const seek = (v: number, play = true) => {
    if (!el.current) return
    el.current.currentTime = Math.max(0, v)
    setAt(Math.max(0, v))
    if (play) void el.current.play().catch(() => undefined)
  }
  return (
    <Page
      title={t('practice_of_day', { day: dateTime(p.created_at) })}
      intro={teaches ? p.name : undefined}
      actions={
        <Link className="inline-flex items-center gap-2 text-sm font-semibold underline underline-offset-4" to={s.link('practice')}>
          <ArrowLeft className="size-4" />
          {t('practice_studio')}
        </Link>
      }
    >
      {p.state === 'measuring' && (
        <div role="status">
          <Notice>{t('the_server_is_listening_to_it')}</Notice>
        </div>
      )}
      {p.state === 'failed' && <Notice tone="amber">{t('this_practice_was_not_measured')}</Notice>}
      {p.state === 'ready' && (
        <Panel title={t('hear_it_again')}>
          <audio ref={el} preload="metadata" src={`/api${s.base}/practice/${p.id}/audio`} onTimeUpdate={(e) => setAt(e.currentTarget.currentTime)} onPlay={() => setPlays(true)} onPause={() => setPlays(false)} />
          <div className="grid gap-4">
            <div className="flex items-center gap-3">
              <Button variant="primary" icon={plays ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (plays ? el.current?.pause() : seek(at))}>
                {plays ? t('pause') : t('listen')}
              </Button>
              <span className="num text-sm text-muted">
                {clock(at)} / {clock(p.length)}
              </span>
            </div>
            {r?.voices && r.music && <Levels voices={r.voices} music={r.music} points={r.points} length={p.length} at={at} />}
            <input type="range" aria-label={t('position_in_name', { name: t('practice_of_day', { day: dateTime(p.created_at) }) })} aria-valuetext={clock(at)} min={0} max={p.length} step={0.5} value={at} onChange={(e) => seek(+e.target.value, plays)} className="w-full accent-(--c-brand)" />
            <p className="flex flex-wrap gap-x-5 gap-y-1 text-note text-muted">
              <span className="flex items-center gap-2">
                <i className="size-3 rounded-[3px] bg-brand" /> {t('your_voice')}
              </span>
              <span className="flex items-center gap-2">
                <i className="size-3 rounded-[3px] bg-muted/40" /> {t('music_and_jingles')}
              </span>
              <span className="flex items-center gap-2">
                <i className="size-3 rounded-full bg-lamp" /> {t('to_hear_again')}
              </span>
            </p>
          </div>
        </Panel>
      )}
      {r && (
        <>
          <dl className="grid gap-4 sm:grid-cols-3">
            {[
              [t('length'), clock(p.length)],
              [t('you_talked_for'), clock(r.talk)],
              [t('how_loud_your_voice_was'), r.talk ? t('n_db', { n: dec(r.voice, 0) }) : t('no_voice_was_heard')],
            ].map(([name, v]) => (
              <div key={name} className="rounded-panel bg-surface px-5 py-4">
                <dt className="text-note text-muted">{name}</dt>
                <dd className="num text-xl font-bold">{v}</dd>
              </div>
            ))}
          </dl>
          {r.talk > 0 && <p className="max-w-[75ch] text-note text-muted">{t('a_good_voice_is_between')}</p>}
          {!wrong(p) && <Notice tone="ok">{r.talk ? t('nothing_to_correct') : t('nothing_to_correct_no_voice')}</Notice>}
          {kinds.map(([kind, title, help]) => {
            const l = r.points.filter((x) => x.kind === kind)
            return (
              l.length > 0 && (
                <Panel key={kind} title={title()} actions={<Tag tone={kind === 'just' ? 'ok' : 'amber'}>{plural(l.length, 'n_times')}</Tag>}>
                  <p className="mb-3 max-w-[75ch] text-sm leading-relaxed">{help()}</p>
                  <ul className="flex flex-wrap gap-2">
                    {l.map((x, i) => (
                      <li key={i} className="max-w-full">
                        <Button small icon={<Play className="size-3.5 shrink-0" />} onClick={() => seek(x.at - 2)}>
                          <span className="num">{clock(x.at)}</span>
                          <span className="truncate font-normal text-muted">{detail(x)}</span>
                        </Button>
                      </li>
                    ))}
                  </ul>
                </Panel>
              )
            )
          })}
          {r.unknown > 0 && <p className="max-w-[75ch] text-note text-muted">{plural(r.unknown, 'n_tracks_without_the_singing_point')}</p>}
        </>
      )}
      <Note p={p} teaches={teaches} />
    </Page>
  )
}

/** The voice over the rest, and where there is something to hear again. */
function Levels({ voices, music, points, length, at }: { voices: number[]; music: number[]; points: Point[]; length: number; at: number }) {
  const area = (l: number[]) => `M0 100${l.map((v, i) => `L${((i + 0.5) / l.length) * 600} ${100 - v}`).join('')}L600 100Z`
  return (
    <div className="relative" role="img" aria-label={t('how_the_levels_went')}>
      <svg viewBox="0 0 600 100" preserveAspectRatio="none" className="block h-32 w-full rounded-ctl bg-sunken" aria-hidden>
        <path d={area(music)} className="fill-muted/40" />
        <path d={area(voices)} className="fill-brand" />
      </svg>
      {points.map((x, i) => x.kind !== 'just' && <i key={i} className="absolute -top-1 size-2 -translate-x-1/2 rounded-full bg-lamp" style={{ left: `${(x.at / length) * 100}%` }} />)}
      <i className="absolute inset-y-0 w-0.5 bg-ink" style={{ left: `${Math.min(100, (at / length) * 100)}%` }} />
    </div>
  )
}

/** Who teaches writes it, who practiced reads it. */
function Note({ p, teaches }: { p: Practice; teaches: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [text, setText] = useState(p.note)
  if (!teaches)
    return p.note ? (
      <Panel title={t('note_of_name', { name: p.note_by || t('who_teaches') })}>
        <p className="max-w-[75ch] leading-relaxed whitespace-pre-line">{p.note}</p>
      </Panel>
    ) : null
  return (
    <Panel title={t('a_note_for_who_practiced')}>
      <div className="grid max-w-2xl justify-items-start gap-3">
        <Field label={t('they_read_it_under_their_practice')} className="w-full">
          <Textarea value={text} maxLength={2000} onChange={(e) => setText(e.target.value)} />
        </Field>
        <Button busy={busy === 'note'} disabled={text.trim() === p.note} onClick={() => void run('note', () => api.put(`${s.base}/practice/${p.id}`, { note: text }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'practices'] })), t('saved'))}>
          {t('save')}
        </Button>
      </div>
    </Panel>
  )
}
