import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ear, MessageSquareQuote, Pause, Play, Search, Square } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { clock, day, int, listed, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import { Button, Choice, Empty, ErrorBox, Input, Loading, Meter, Notice, Page, Pager, Panel, Switch, Tag, cx, useAction } from '@/ui'
import { Cost } from '@/ui/cost'
import { pastDay } from '@/ui/past-day'

interface Hit {
  kind: 'recording' | 'episode' | 'tape'
  id: number
  title: string
  date: string
  day?: string
  podcast?: number
  here: boolean
  clean: boolean
  episode?: { id: number; podcast: number; title: string; at: number | null }
  from: number
  music: boolean
  text: string[]
  before: string[]
  after: string[]
}
interface Found {
  total: number
  in: number
  common: string[]
  left: string[]
  hits: Hit[]
}
interface Work {
  able: boolean
  prefer_precise: boolean
  work: { mode: '' | 'once' | 'always'; precise: boolean; done: number; left: number; long: number; time: number; failed: number; now: string; state: string; part: number; error: string }
}
const LIMIT = 30

/** Everything that was said in the recordings and in the episodes, to look for a sentence. */
export function SaidPage() {
  const s = useStation()
  const [sp, setSp] = useSearchParams()
  const q = sp.get('q') ?? ''
  const offset = Number(sp.get('offset') ?? 0)
  const [text, setText] = useState(q)
  useEffect(() => setText(q), [q])
  const work = useQuery({
    queryKey: [s.id, 'words'],
    queryFn: () => api.get<Work>(s.base + '/words'),
    refetchInterval: (x) => (x.state.data?.work.mode && x.state.data.work.left > x.state.data.work.failed ? 3000 : false),
  })
  const done = work.data?.work.done
  const r = useQuery({ queryKey: [s.id, 'words', 'search', q, offset, done], queryFn: () => api.get<Found>(`${s.base}/words/search${qs({ q, offset, limit: LIMIT })}`), enabled: !!q && done !== undefined, placeholderData: (x, before) => (before?.queryKey[3] === q ? x : undefined) })
  if (work.error && !work.data) return <ErrorBox error={work.error} retry={work.refetch} />
  if (!work.data) return <Loading rows={8} />
  const w = work.data.work
  return (
    <Page title={t('search_the_words')} intro={t('search_the_words_intro')}>
      {w.done + w.left === 0 ? (
        <Panel>
          <Empty title={t('nothing_was_recorded_yet')} icon={<MessageSquareQuote />}>
            {t('nothing_was_recorded_yet_help')}
          </Empty>
        </Panel>
      ) : (
        <>
          <form
            role="search"
            className="flex max-w-3xl flex-wrap gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              setSp(text.trim() ? { q: text.trim() } : {})
            }}
          >
            <Input type="search" autoFocus={!q} maxLength={200} aria-label={t('what_was_said')} placeholder={t('words_example')} value={text} onChange={(e) => setText(e.target.value)} className="min-w-0 flex-1 basis-64" />
            <Button type="submit" variant="primary" icon={<Search className="size-4" />} busy={r.isFetching}>
              {t('search')}
            </Button>
          </form>
          {!q ? <p className="-mt-3 max-w-[75ch] text-sm text-muted">{t('words_how')}</p> : r.error ? <ErrorBox error={r.error} retry={r.refetch} /> : !r.data ? <Loading /> : <Answers r={r.data} offset={offset} to={(o) => setSp({ q, ...(o ? { offset: String(o) } : {}) })} />}
          <Writing d={work.data} />
        </>
      )}
    </Page>
  )
}

function Answers({ r, offset, to }: { r: Found; offset: number; to: (o: number) => void }) {
  if (!r.total)
    return (
      <Panel>
        <Empty title={t('nobody_said_it')} icon={<MessageSquareQuote />}>
          {t('nobody_said_it_help')}
        </Empty>
      </Panel>
    )
  return (
    <Panel flush title={<span role="status">{plural(r.total, 'n_times_it_was_said', { in: plural(r.in, 'n_recordings_or_episodes') })}</span>}>
      {r.left.length + r.common.length > 0 && (
        <div className="grid gap-1 px-5 pb-3 text-sm text-muted">
          {r.left.length > 0 && <p>{t('without_these_words', { words: listed(r.left) })}</p>}
          {r.common.length > 0 && <p>{t('common_words_left_out', { words: listed(r.common) })}</p>}
        </div>
      )}
      <ul className="divide-y divide-line/60">
        {r.hits.map((h) => (
          <Answer key={`${h.kind}${h.id} ${h.from}`} h={h} />
        ))}
      </ul>
      <Pager total={r.total} limit={LIMIT} offset={offset} onChange={to} />
    </Panel>
  )
}

/** The odd pieces are the words that were asked for. */
const marked = (l: string[]) =>
  l.map((x, i) =>
    i % 2 ? (
      <mark key={i} className="rounded-[3px] bg-brand-soft px-0.5 font-semibold text-ink">
        {x}
      </mark>
    ) : (
      x
    ),
  )

function Answer({ h }: { h: Hit }) {
  const s = useStation()
  const pv = usePreview()
  const own = h.kind === 'recording'
  const tape = h.kind === 'tape'
  const file = tape ? `/api${s.base}/tapes/${h.id}/audio` : own ? `/api${s.base}/broadcasts/${h.id}/audio${h.clean ? '?clean=1' : ''}` : `/api${s.base}/podcasts/${h.podcast}/episodes/${h.id}/audio`
  const from = Math.max(0, h.from - 0.3)
  const src = `${file}#t=${from}` // each sentence is a sound of its own for the player
  const on = pv.is(src)
  const hear = h.here && (!own || s.can('streamers'))
  const e = h.episode
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 px-5 py-4">
      <button
        type="button"
        disabled={!hear}
        aria-label={on ? t('pause_title', { title: h.title }) : t('play_from_time', { time: clock(h.from), title: h.title })}
        onClick={() => preview.toggle({ src, title: h.title, from })}
        className={cx('grid size-11 place-items-center rounded-full transition', on ? 'bg-brand text-on-brand' : 'bg-sunken hover:bg-brand-soft', !hear && 'invisible')}
      >
        {on ? <Pause className="size-5" /> : <Play className="size-5 translate-x-px" />}
      </button>
      <div className="grid min-w-0 gap-1.5">
        <p className="max-w-[80ch] leading-relaxed wrap-anywhere">
          <span className="text-muted">{marked(h.before)}</span> {marked(h.text)} <span className="text-muted">{marked(h.after)}</span>
        </p>
        <p className="num flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted">
          <span className="wrap-anywhere">{[h.title, h.day ? pastDay(h.day) : day(h.date, s.overview?.station.timezone), clock(h.from)].join(' · ')}</span>
          {h.music && <Tag>{t('with_music_under')}</Tag>}
        </p>
        <p className="flex flex-wrap gap-x-5 gap-y-1 text-sm font-semibold">
          <Link to={s.link(tape ? `tapes/${h.id}?at=${h.from}` : own ? `shows/recordings/${h.id}/words?at=${h.from}` : `podcasts/${h.podcast}/episodes/${h.id}?at=${h.from}`)} className="underline underline-offset-4">
            {t('open_it_there')}
          </Link>
          {e && e.at !== null && (
            <Link to={s.link(`podcasts/${e.podcast}/episodes/${e.id}?at=${e.at}`)} className="underline underline-offset-4">
              {t('in_the_episode', { title: e.title, time: clock(e.at) })}
            </Link>
          )}
        </p>
      </div>
    </li>
  )
}

/** The words that are not written yet, and how to have them all. */
function Writing({ d }: { d: Work }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const w = d.work
  const [way, setWay] = useState<'precise' | 'fast'>((w.mode ? w.precise : d.prefer_precise) ? 'precise' : 'fast')
  const go = (mode: string) => run('words', () => api.post(s.base + '/words', { mode, precise: way === 'precise' }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'words'] })))
  const left = w.left - w.failed
  const running = !!w.mode && left > 0
  const long = span(Math.max(w.long, 60))
  return (
    <Panel title={t('words_to_search')}>
      <div className="grid max-w-3xl gap-4">
        {running ? (
          <div className="grid gap-2">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="num text-sm">
                {t('written_of_total', { done: int(w.done), total: int(w.done + w.left) })} {w.time > 60 && t('about_time_to_go', { time: span(w.time) })}
              </p>
              <Button small icon={<Square className="size-3.5" />} busy={busy === 'words'} onClick={() => void go('')}>
                {t('stop')}
              </Button>
            </div>
            <Meter progress value={w.done + w.part} max={w.done + w.left} label={t('words_to_search')} />
            {w.error && <Notice tone="amber">{t('words_will_try_again', { error: w.error })}</Notice>}
            <p className="text-sm">{w.error ? '' : w.state === 'paused' ? t('words_wait_for_a_quiet_moment') : w.state === 'downloading' ? t('downloading_what_is_needed') : w.now && t('now_listening_to', { title: w.now })}</p>
            <p className="text-note text-muted">{t('words_in_the_background')}</p>
          </div>
        ) : (
          <>
            <p className="num text-sm">
              {w.done > 0 && plural(w.done, 'n_have_their_words')} {left > 0 && plural(left, 'n_have_no_words', { long })}
            </p>
            {!d.able ? (
              <Notice tone="amber">{t('this_installation_cannot_recognize_speech')}</Notice>
            ) : (
              left > 0 && (
                <>
                  <Choice
                    value={way}
                    onChange={setWay}
                    columns={2}
                    options={[
                      { value: 'precise', label: t('more_accurate'), help: t('more_accurate_help') },
                      { value: 'fast', label: t('faster'), help: t('faster_help') },
                    ]}
                  />
                  <div className="flex flex-wrap items-center gap-4">
                    <Button variant="primary" icon={<Ear className="size-4" />} busy={busy === 'words'} onClick={() => void go('once')}>
                      {t('write_all_the_words')}
                    </Button>
                    <p className="min-w-0 flex-1 basis-64 text-note text-muted">
                      {t('words_in_the_background')} {t('speech_stays_here')}
                    </p>
                  </div>
                </>
              )
            )}
          </>
        )}
        {w.failed > 0 && <Notice tone="amber">{plural(w.failed, 'n_could_not_be_heard')}</Notice>}
        {d.able && <Switch checked={w.mode === 'always'} onChange={(v) => void go(v ? 'always' : running ? 'once' : '')} label={t('words_of_the_new_ones')} help={t('words_of_the_new_ones_help')} />}
        {d.able && <Cost of="words" />}
      </div>
    </Panel>
  )
}
