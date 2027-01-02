import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Play, Plus, Sparkles, Trash2 } from 'lucide-react'
import { memo, useEffect, useMemo, useRef, useState } from 'react'
import type { RefObject } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { useStay } from '@/lib/awake'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Chapter, Episode, SpokenPhrase, TranscriptState } from '@/lib/types'
import { beingWritten } from '@/lib/words'
import { Button, Empty, ErrorBox, Field, IconButton, Input, LinkButton, Loading, Notice, Page, Panel, Segmented, Textarea, confirm, cx, useAction } from '@/ui'
import { PublishButton } from '@/ui/publish'
import { Begin } from './clips'

/** The chapters of an episode and its words, to hear it from any sentence. */
export function EpisodePage() {
  const s = useStation()
  const p = useParams()
  const at = `/podcasts/${p.id}/episodes/${p.episode}`
  const list = useQuery({ queryKey: [s.id, 'episodes', Number(p.id)], queryFn: () => api.get<Episode[]>(`${s.base}/podcasts/${p.id}/episodes`) })
  const q = useQuery({
    queryKey: [s.id, 'transcript', at],
    queryFn: () => api.get<TranscriptState>(s.base + at + '/transcript'),
    refetchInterval: (x) => (beingWritten(x.state.data) ? 1500 : false),
  })
  const e = list.data?.find((x) => x.id === Number(p.episode))
  const sound = useRef<HTMLAudioElement>(null)
  const d = q.data
  return (
    <Page
      title={e?.title ?? t('chapters_and_words')}
      intro={t('chapters_and_words_intro')}
      actions={
        <>
          <LinkButton to={s.link('podcasts/' + p.id)} icon={<ArrowLeft className="size-4" />}>
            {t('episodes')}
          </LinkButton>
          {e && s.can('podcasts') && <PublishButton about={`episode-${e.id}`} />}
        </>
      }
    >
      {(list.error ?? q.error) && !d ? (
        <ErrorBox error={list.error ?? q.error} />
      ) : !d || !list.data ? (
        <Loading />
      ) : !e ? (
        <Panel>
          <Empty title={t('this_episode_was_not_found')} />
        </Panel>
      ) : (
        <>
          {d.recording.here && <audio ref={sound} controls preload="metadata" aria-label={t('listen_to_title', { title: e.title })} src={`/api${s.base}${at}/audio`} className="sticky top-16 z-10 w-full max-w-3xl" />}
          <Chapters key={e.id} e={e} at={at} words={!!d.transcript?.phrases.length} sound={sound} />
          {d.transcript ? <Words phrases={d.transcript.phrases} sound={sound} /> : <Begin at={at} d={d} again={() => void q.refetch()} intro={t('episode_words_how')} action={t('write_down_what_is_said')} gone={t('this_episode_has_no_sound_yet')} />}
        </>
      )}
    </Page>
  )
}

interface Draft {
  title: string
  description: string
  chapters: Chapter[]
}
type Many = 'fewer' | 'some' | 'more'
interface Line {
  key: number
  at: string
  title: string
}
let key = 0
const lines = (l: Chapter[] | null): Line[] => (l ?? []).map((c) => ({ key: key++, at: clock(c.at), title: c.title }))
/** 1:02:05, or NaN. */
const seconds = (s: string) => (/^\d+(:[0-5]?\d){0,2}$/.test(s.trim()) ? s.trim().split(':').reduce((n, x) => n * 60 + Number(x), 0) : NaN)

/** Title, description and chapters: proposed from the words or written by hand, and published with one button. */
function Chapters({ e, at, words, sound }: { e: Episode; at: string; words: boolean; sound: RefObject<HTMLAudioElement | null> }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [title, setTitle] = useState(e.title)
  const [about, setAbout] = useState(e.description)
  const [list, setList] = useState(() => lines(e.chapters))
  const [draft, setDraft] = useState<Draft | null>(null)
  const [many, setMany] = useState<Many>('some')
  const [touched, setTouched] = useState(false) // what was written by hand is not thrown away without asking
  const [now, setNow] = useState(0)
  useEffect(() => {
    const el = sound.current
    if (!el) return
    const look = () => setNow(Math.floor(el.currentTime))
    look()
    for (const k of ['timeupdate', 'seeked'] as const) el.addEventListener(k, look)
    return () => {
      for (const k of ['timeupdate', 'seeked'] as const) el.removeEventListener(k, look)
    }
  }, [sound])
  const same = (l: Line[], c: Chapter[] | null) => l.length === (c?.length ?? 0) && l.every((x, i) => x.at === clock(c![i].at) && x.title === c![i].title)
  const changed = title !== e.title || about !== e.description || !same(list, e.chapters)
  useStay(changed)
  const change = (i: number, x: Partial<Line>) => {
    setTouched(true)
    setList((l) => l.map((y, k) => (k === i ? { ...y, ...x } : y)))
  }
  const sort = () => setList((l) => (l.some((x) => Number.isNaN(seconds(x.at))) ? l : l.toSorted((a, b) => seconds(a.at) - seconds(b.at))))
  const propose = async (how: Many) => {
    if (list.length && (touched || !draft) && !(await confirm({ title: t('propose_the_chapters_again'), body: t('the_chapters_here_are_replaced'), action: t('propose') }))) return
    await run('draft', async () => {
      const d = await api.get<Draft>(`${s.base}${at}/draft${qs({ how_many: how === 'some' ? '' : how })}`)
      setMany(how)
      setDraft(d)
      setList(lines(d.chapters))
      setTouched(false)
    })
  }
  const add = () => {
    setTouched(true)
    setList((l) => {
      const i = l.findIndex((x) => seconds(x.at) > now)
      const x = { key: key++, at: clock(l.length || now > 20 ? now : 0), title: '' }
      return i < 0 ? [...l, x] : l.toSpliced(i, 0, x)
    })
  }
  const save = () =>
    run(
      'save',
      async () => {
        const chapters = list.map((x) => ({ at: kept(x, e.chapters) ?? seconds(x.at), title: x.title }))
        if (chapters.some((x) => Number.isNaN(x.at))) throw new Error(t('write_the_minute_like_this'))
        const r = await api.put<Episode>(s.base + at, { title, description: about, chapters })
        await qc.invalidateQueries({ queryKey: [s.id, 'episodes'] })
        setTitle(r.title)
        setAbout(r.description)
        setList(lines(r.chapters))
        setTouched(false)
      },
      t('episode_saved'),
    )
  const hear = (x: Line) => {
    const el = sound.current
    if (!el || Number.isNaN(seconds(x.at))) return
    el.currentTime = seconds(x.at)
    void el.play().catch(() => {})
  }
  return (
    <Panel
      title={t('chapters')}
      actions={
        <>
          {draft && <Segmented<Many> label={t('how_many_chapters')} value={many} onChange={(v) => void propose(v)} options={[{ value: 'fewer', label: t('fewer') }, { value: 'some', label: t('as_proposed') }, { value: 'more', label: t('more_of_them') }]} />}
          {words && !draft && (
            <Button small icon={<Sparkles className="size-4" />} busy={busy === 'draft'} onClick={() => void propose('some')}>
              {t('propose_them_from_the_words')}
            </Button>
          )}
        </>
      }
    >
      <form
        className="grid gap-5"
        onSubmit={(x) => {
          x.preventDefault()
          void save()
        }}
      >
        {draft ? (
          <Notice>{t(draft.chapters.length ? 'chapters_are_a_proposal' : 'it_is_all_one_subject')}</Notice>
        ) : (
          !list.length && <p className="max-w-[75ch] text-sm text-muted">{t(words ? 'chapters_how' : 'chapters_how_without_words')}</p>
        )}
        {list.length > 0 && (
          <ol className="grid max-w-4xl gap-2">
            {list.map((x, i) => (
              <li key={x.key} className="grid grid-cols-[5.5rem_minmax(0,1fr)_auto] items-center gap-2">
                <Input value={x.at} aria-label={t('minute_of_chapter', { n: i + 1 })} inputMode="numeric" aria-invalid={Number.isNaN(seconds(x.at)) || undefined} onChange={(y) => change(i, { at: y.target.value })} onBlur={sort} className="num" />
                <Input value={x.title} aria-label={t('title_of_chapter', { n: i + 1 })} required maxLength={200} onChange={(y) => change(i, { title: y.target.value })} />
                <span className="flex">
                  <IconButton label={t('play_from_time', { time: x.at, title: x.title || t('chapter') })} onClick={() => hear(x)}>
                    <Play className="size-4" />
                  </IconButton>
                  <IconButton
                    label={t('delete_title', { title: x.title || t('chapter') })}
                    onClick={() => {
                      setTouched(true)
                      setList((l) => l.filter((y) => y !== x))
                    }}
                  >
                    <Trash2 className="size-4" />
                  </IconButton>
                </span>
              </li>
            ))}
          </ol>
        )}
        <div>
          <Button small icon={<Plus className="size-4" />} onClick={add}>
            {t('add_a_chapter_at', { time: clock(now) })}
          </Button>
        </div>
        <div className="grid max-w-4xl gap-4">
          <div className="grid gap-1.5">
            <Field label={t('title_of_the_episode')}>
              <Input required maxLength={300} value={title} onChange={(x) => setTitle(x.target.value)} />
            </Field>
            <Use text={draft?.title} now={title} use={setTitle} label={t('use_this_title')} />
          </div>
          <div className="grid gap-1.5">
            <Field label={t('description')}>
              <Textarea rows={4} value={about} onChange={(x) => setAbout(x.target.value)} />
            </Field>
            <Use text={draft?.description} now={about} use={setAbout} label={t('use_this_description')} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-4">
          <Button type="submit" variant="primary" disabled={!changed} busy={busy === 'save'}>
            {t(e.is_published ? 'save_and_publish' : 'save')}
          </Button>
          <p className="min-w-0 flex-1 basis-64 text-note text-muted">{t(e.is_published ? 'chapters_go_out_at_once' : 'chapters_go_out_with_the_episode')}</p>
        </div>
      </form>
    </Panel>
  )
}

/** The exact second of a chapter that was not touched: what is on screen has no decimals. */
const kept = (x: Line, l: Chapter[] | null) => l?.find((c) => clock(c.at) === x.at && c.title === x.title)?.at

/** What the words propose, next to what there is. */
function Use({ text, now, use, label }: { text?: string; now: string; use: (v: string) => void; label: string }) {
  if (!text || text === now) return null
  return (
    <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm text-muted">
      <span className="max-w-[80ch] min-w-0 wrap-anywhere">{text}</span>
      <button type="button" className="font-semibold text-ink underline underline-offset-4" onClick={() => use(text)}>
        {label}
      </button>
    </p>
  )
}

/** The sentence that is being said at a moment, or -1. */
function saidAt(l: SpokenPhrase[], at: number) {
  let a = 0
  let b = l.length
  while (a < b) {
    const m = (a + b) >> 1
    if (l[m].from <= at + 0.05) a = m + 1
    else b = m
  }
  return a - 1
}

function Words({ phrases, sound }: { phrases: SpokenPhrase[]; sound: RefObject<HTMLAudioElement | null> }) {
  const [sp] = useSearchParams()
  const box = useRef<HTMLDivElement>(null)
  const start = sp.has('at') ? saidAt(phrases, Number(sp.get('at'))) : -1
  const [now, setNow] = useState(start)
  const groups = useMemo(() => {
    const out: [number, number][] = []
    for (let i = 0, a = 0; i < phrases.length; i++)
      if (i - a >= 5 || i === phrases.length - 1 || phrases[i + 1].from - phrases[i].to > 4) {
        out.push([a, i + 1])
        a = i + 1
      }
    return out
  }, [phrases])
  useEffect(() => {
    const el = sound.current
    if (!el) return
    const look = () => setNow(saidAt(phrases, el.currentTime))
    el.addEventListener('timeupdate', look)
    return () => el.removeEventListener('timeupdate', look)
  }, [phrases, sound])
  // From a search: that sentence, ready to be heard.
  useEffect(() => {
    if (start < 0) return
    if (sound.current) sound.current.currentTime = phrases[start].from
    box.current?.querySelector(`[data-i="${start}"]`)?.scrollIntoView({ block: 'center' })
  }, [start]) // eslint-disable-line
  const play = (i: number) => {
    const el = sound.current
    if (!el) return
    el.currentTime = phrases[i].from
    void el.play().catch(() => {})
  }
  if (!phrases.length)
    return (
      <Panel>
        <p className="text-muted">{t('no_words_in_this_recording')}</p>
      </Panel>
    )
  return (
    <Panel title={t('everything_that_was_said')}>
      <div ref={box} className="grid gap-3">
        {groups.map(([a, b]) => (
          <Group key={a} list={phrases} a={a} b={b} now={now >= a && now < b ? now : -1} play={play} />
        ))}
      </div>
    </Panel>
  )
}

const Group = memo(
  function Group({ list, a, b, now, play }: { list: SpokenPhrase[]; a: number; b: number; now: number; play: (i: number) => void }) {
    return (
      <div className="grid max-w-[90ch] grid-cols-[3.5rem_minmax(0,1fr)] gap-3 [contain-intrinsic-size:auto_5rem] [content-visibility:auto]">
        <span className="num pt-1 text-sm text-muted">{clock(list[a].from)}</span>
        <p className="leading-loose">
          {list.slice(a, b).map((x, k) => (
            <button key={k} type="button" data-i={a + k} aria-current={a + k === now || undefined} onClick={() => play(a + k)} className={cx('mr-1 inline rounded-[3px] px-0.5 text-left wrap-anywhere', x.music && 'text-muted italic', a + k === now ? 'bg-brand-soft' : 'hover:bg-sunken')}>
              {x.text}
            </button>
          ))}
        </p>
      </div>
    )
  },
  (x, y) => x.list === y.list && x.a === y.a && x.now === y.now,
)
