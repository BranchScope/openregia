import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ChevronLeft, ChevronRight, Clapperboard, Download, Music, Play, Scissors, Share, Sparkles, Square, Trash2 } from 'lucide-react'
import { Fragment, useEffect, useMemo, useRef, useState } from 'react'
import { useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { glide } from '@/lib/ease'
import { bytes, clock, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Clip, SpokenPhrase, Transcript, TranscriptState } from '@/lib/types'
import { beingWritten } from '@/lib/words'
import { Button, Choice, Empty, ErrorBox, Field, IconButton, Input, LinkButton, Loading, Meter, Page, Panel, Segmented, Switch, Tag, btn, confirm, cx, toast, useAction } from '@/ui'
import { Cost } from '@/ui/cost'
import { PublishButton } from '@/ui/publish'
import { SaidNotice } from '@/ui/said'

/** Short videos made from the recording of a show: what was said becomes text, a piece is chosen, the server draws it. */
export function ClipsPage() {
  const s = useStation()
  const rec = Number(useParams().recording)
  const q = useQuery({
    queryKey: [s.id, 'transcript', rec],
    queryFn: () => api.get<TranscriptState>(`${s.base}/broadcasts/${rec}/transcript`),
    refetchInterval: (x) => (beingWritten(x.state.data) ? 1500 : false),
  })
  const d = q.data
  return (
    <Page
      title={t('short_videos')}
      intro={d ? t('short_videos_of', { host: d.recording.host, when: dateTime(d.recording.start, s.overview?.station.timezone) }) : t('short_videos_intro')}
      actions={
        <>
          <LinkButton to={s.link('djs#recordings')} icon={<ArrowLeft className="size-4" />}>
            {t('recordings')}
          </LinkButton>
          <LinkButton to={s.link(`shows/recordings/${rec}/words`)} icon={<Scissors className="size-4" />}>
            {t('edit_from_the_words')}
          </LinkButton>
        </>
      }
    >
      <SaidNotice show={rec} use="clips" />
      {q.error && !d ? <ErrorBox error={q.error} /> : !d ? <Loading /> : d.transcript ? <Chooser rec={rec} x={d.transcript} clean={d.recording.clean} /> : <Begin at={'/broadcasts/' + rec} d={d} again={() => void q.refetch()} />}
      <Made rec={rec} />
    </Page>
  )
}

/** Before anything else the server has to listen to the recording. */
export function Begin({ at: of, d, again, intro = t('short_videos_intro'), action = t('find_the_best_moments'), gone = t('the_recording_is_no_longer_there') }: { at: string; d: TranscriptState; again: () => void; intro?: string; action?: string; gone?: string }) {
  const s = useStation()
  const { busy, run } = useAction()
  const [way, setWay] = useState<'precise' | 'fast'>(d.prefer_precise ? 'precise' : 'fast')
  const at = d.state.status
  if (!d.able || !d.recording.here)
    return (
      <Panel>
        <Empty title={d.able ? gone : t('this_installation_cannot_recognize_speech')} icon={<Clapperboard />} />
      </Panel>
    )
  if (beingWritten(d)) {
    const what = t(at === 'waiting' ? 'waiting_for_its_turn' : at === 'downloading' ? 'downloading_what_is_needed' : at === 'paused' ? 'paused_for_now' : 'listening_to_the_recording')
    return (
      <Panel>
        <div className="mx-auto grid w-full max-w-xl gap-3 py-8 text-center">
          <p className="text-lg font-bold">{what}</p>
          <Meter value={d.state.progress} max={1} label={what} progress />
          <p className="text-muted">
            {Math.round(d.state.progress * 100)}%. {t('it_goes_on_if_you_leave')}
          </p>
        </div>
      </Panel>
    )
  }
  const size = way === 'precise' ? d.precise : d.fast
  return (
    <Panel>
      <div className="grid max-w-2xl gap-5">
        <p className="text-lg">{intro}</p>
        {d.state.error && <ErrorBox error={new Error(d.state.error)} />}
        <Choice
          value={way}
          onChange={setWay}
          columns={2}
          options={[
            { value: 'precise', label: t('more_accurate'), help: t('more_accurate_help') },
            { value: 'fast', label: t('faster'), help: t('faster_help') },
          ]}
        />
        <p className="text-muted">
          {t('speech_stays_here')} {size > 0 && t('downloaded_the_first_time', { size: bytes(size) })}
        </p>
        {way === 'fast' && <Cost of="words" />}
        <div>
          <Button
            variant="primary"
            icon={<Sparkles className="size-4" />}
            busy={!!busy}
            onClick={() =>
              run('go', async () => {
                await api.post(`${s.base}${of}/transcript`, { precise: way === 'precise' })
                again()
              })
            }
          >
            {action}
          </Button>
        </div>
      </div>
    </Panel>
  )
}

function Chooser({ rec, x, clean }: { rec: number; x: Transcript; clean: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const list = x.phrases
  const [sel, setSel] = useState<{ from: number; to: number; open?: boolean } | null>(x.best.length ? { ...x.best[0] } : null)
  const [title, setTitle] = useState('')
  const [shape, setShape] = useState<'tall' | 'wide'>('tall')
  const [songs, setSongs] = useState(false)
  const [at, setAt] = useState(-1)
  const sound = useRef<HTMLAudioElement>(null)
  const until = useRef(0)
  const box = useRef<HTMLDivElement>(null)
  const talk = useMemo(() => list.map((p, i) => ({ p, i })).filter((o) => songs || !o.p.music), [list, songs])
  const from = sel ? list[sel.from] : null
  const to = sel ? list[sel.to] : null
  const long = from && to ? to.to - from.from : 0
  const music = !!sel && list.slice(sel.from, sel.to + 1).some((p) => p.music)
  const playing = at >= 0

  const stop = () => (sound.current?.pause(), setAt(-1))
  const play = (a: number, b: number) => {
    const el = sound.current
    if (!el) return
    until.current = b + 0.3
    el.currentTime = Math.max(0, a - 0.1)
    setAt(a)
    void el.play().catch(() => setAt(-1))
  }
  useEffect(() => () => sound.current?.pause(), [])

  // On a phone the piece is above or below what was pressed: it comes on the screen.
  const reveal = () => !matchMedia('(min-width: 64rem)').matches && setTimeout(() => box.current?.scrollIntoView({ behavior: glide(), block: 'start' }), 50)
  const pick = (i: number) => {
    stop()
    setTitle('')
    const last = !!sel?.open && i >= sel.from
    setSel(last ? { from: sel.from, to: i } : { from: i, to: i, open: true })
    if (last) reveal()
  }
  const move = (side: 'from' | 'to', by: number) => {
    stop()
    setSel((o) => {
      if (!o) return o
      const n = { ...o, open: false, [side]: o[side] + by }
      return n.from < 0 || n.to >= list.length || n.from > n.to ? o : n
    })
  }
  const quote = from?.text ?? ''
  const name = title || quote.split(' ').slice(0, 8).join(' ')

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(20rem,26rem)]">
      <audio
        ref={sound}
        preload="metadata"
        src={here(`/api${s.base}/broadcasts/${rec}/audio${clean ? '?clean=1' : ''}`)}
        onTimeUpdate={(e) => {
          const now = e.currentTarget.currentTime
          if (now >= until.current) stop()
          else if (!e.currentTarget.paused) setAt(now)
        }}
        className="hidden"
      />
      <div className="grid gap-6 max-lg:contents">
        <Panel title={t('suggested_moments')}>
          {!x.best.length ? (
            <p className="text-muted">{t('no_suggested_moments')}</p>
          ) : (
            <ul className="grid gap-2">
              {x.best.map((m) => {
                const a = list[m.from]
                const b = list[m.to]
                const on = sel?.from === m.from && sel.to === m.to
                return (
                  <li key={m.from}>
                    <button
                      type="button"
                      aria-pressed={on}
                      onClick={() => (stop(), setTitle(''), setSel({ ...m }), reveal())}
                      className={cx('grid w-full gap-1 rounded-ctl border-2 px-4 py-3 text-left transition', on ? 'border-brand bg-brand-soft' : 'border-line hover:bg-sunken')}
                    >
                      <span className="line-clamp-2 font-semibold">{list.slice(m.from, m.to + 1).map((p) => p.text).join(' ')}</span>
                      <span className="text-sm text-muted tabular-nums">
                        {t('at_time_lasts', { time: clock(a.from), long: clock(b.to - a.from) })}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
        </Panel>
        <Panel title={t('everything_that_was_said')} className="max-lg:order-1">
          <p className="mb-3 text-muted">{t('choose_the_first_and_the_last_sentence')}</p>
          {list.some((p) => p.music) && (
            <div className="mb-4">
              <Switch checked={songs} onChange={setSongs} label={t('show_the_parts_with_music')} help={t('platforms_block_music')} />
            </div>
          )}
          {!talk.length ? (
            <p className="text-muted">{t('no_words_in_this_recording')}</p>
          ) : (
            <Said rows={talk} sel={sel} at={at} pick={pick} />
          )}
        </Panel>
      </div>
      <div ref={box} className="scroll-mt-20 lg:sticky lg:top-20">
        <Panel title={t('the_piece_you_chose')}>
          {!sel || !from || !to ? (
            <p className="text-muted">{t('nothing_chosen_yet')}</p>
          ) : (
            <div className="grid gap-4">
              <blockquote className="max-h-48 overflow-y-auto rounded-ctl bg-sunken px-4 py-3 leading-relaxed">{list.slice(sel.from, sel.to + 1).map((p) => p.text).join(' ')}</blockquote>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <button type="button" className={btn('soft')} onClick={() => (playing ? stop() : play(from.from, to.to))}>
                  {playing ? <Square className="size-4 fill-current" /> : <Play className="size-4 fill-current" />}
                  {t(playing ? 'stop' : 'listen')}
                </button>
                <span className="text-lg font-bold tabular-nums">{clock(long)}</span>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <Edge name={t('start')} time={from.from} back={() => move('from', -1)} next={() => move('from', 1)} />
                <Edge name={t('end')} time={to.to} back={() => move('to', -1)} next={() => move('to', 1)} />
              </div>
              <Field label={t('title')} help={t('title_of_the_file')}>
                <Input value={title} maxLength={120} placeholder={name} onChange={(e) => setTitle(e.target.value)} />
              </Field>
              <Segmented
                label={t('shape')}
                value={shape}
                onChange={setShape}
                options={[
                  { value: 'tall', label: t('vertical') },
                  { value: 'wide', label: t('horizontal') },
                ]}
              />
              {music && (
                <p className="flex gap-2 text-sm">
                  <Music className="size-4 shrink-0 text-amber" /> {t('platforms_block_music')}
                </p>
              )}
              {long > 180 && <p className="text-sm text-lamp">{t('a_clip_lasts_between_2_seconds_and_3_minutes')}</p>}
              <Button
                variant="primary"
                icon={<Clapperboard className="size-4" />}
                busy={!!busy}
                disabled={long > 180 || long < 2}
                onClick={() =>
                  run('make', async () => {
                    await api.post(`${s.base}/broadcasts/${rec}/clips`, { title: name, from: from.from, to: to.to, shape })
                    await qc.invalidateQueries({ queryKey: [s.id, 'clips', rec] })
                    setTimeout(() => document.getElementById('your-videos')?.scrollIntoView({ behavior: glide(), block: 'start' }), 100)
                  })
                }
              >
                {t('make_the_video')}
              </Button>
            </div>
          )}
        </Panel>
      </div>
    </div>
  )
}

function Edge({ name, time, back, next }: { name: string; time: number; back: () => void; next: () => void }) {
  return (
    <div className="grid gap-1 rounded-ctl border border-line px-2 py-2 text-center" role="group" aria-label={name}>
      <span className="text-sm font-semibold">{name}</span>
      <div className="flex items-center justify-between">
        <IconButton label={t('one_sentence_earlier')} onClick={back}>
          <ChevronLeft className="size-5" />
        </IconButton>
        <span className="tabular-nums">{clock(time)}</span>
        <IconButton label={t('one_sentence_later')} onClick={next}>
          <ChevronRight className="size-5" />
        </IconButton>
      </div>
    </div>
  )
}

/** The text of the recording, in paragraphs. */
function Said({ rows, sel, at, pick }: { rows: { p: SpokenPhrase; i: number }[]; sel: { from: number; to: number } | null; at: number; pick: (i: number) => void }) {
  const parts: (typeof rows)[] = []
  for (const r of rows) {
    const now = parts.at(-1)
    if (now && r.i === now.at(-1)!.i + 1 && r.p.from - now.at(-1)!.p.to < 2.5 && now.length < 8) now.push(r)
    else parts.push([r])
  }
  return (
    <div className="grid max-h-[70vh] gap-4 overflow-y-auto pr-1">
      {parts.map((l) => (
        <div key={l[0].i} className="grid grid-cols-[3.5rem_minmax(0,1fr)] gap-3">
          <span className="pt-1 text-sm text-muted tabular-nums">{clock(l[0].p.from)}</span>
          <p className="leading-loose">
            {l.map(({ p, i }) => {
              const on = !!sel && i >= sel.from && i <= sel.to
              return (
                <Fragment key={i}>
                  {/* a real button would start a new line */}
                  <span
                    role="button"
                    tabIndex={0}
                    aria-pressed={on}
                    onClick={() => pick(i)}
                    onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), pick(i))}
                    className={cx('cursor-pointer rounded box-decoration-clone px-1 py-0.5 transition', on ? 'bg-brand-soft font-semibold' : 'hover:bg-sunken', p.music && !on && 'text-muted italic', at >= p.from && at <= p.to && 'underline underline-offset-4')}
                  >
                    {p.text}
                  </span>{' '}
                </Fragment>
              )
            })}
          </p>
        </div>
      ))}
    </div>
  )
}

/** The videos already made from this recording. */
function Made({ rec }: { rec: number }) {
  const s = useStation()
  const { busy, run } = useAction()
  const q = useQuery({
    queryKey: [s.id, 'clips', rec],
    queryFn: () => api.get<Clip[]>(`${s.base}/clips?recording=${rec}`),
    refetchInterval: (x) => (x.state.data?.some((c) => c.status === 'waiting' || c.status === 'working') ? 2000 : false),
  })
  if (!q.data?.length) return null
  const file = (c: Clip) => here(`/api${s.base}/clips/${c.id}/video`)
  const share = (c: Clip) =>
    run('s' + c.id, async () => {
      const f = new File([await (await fetch(file(c))).blob()], (c.title || 'clip') + '.mp4', { type: 'video/mp4' })
      if (!navigator.canShare?.({ files: [f] })) return toast(t('download_it_then_share_it'))
      await navigator.share({ files: [f] }).catch(() => undefined)
    })
  return (
    <div id="your-videos" className="scroll-mt-24">
    <Panel title={t('your_videos')}>
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,17rem),1fr))] gap-5">
        {q.data.map((c) => (
          <li key={c.id} className="grid content-start gap-3 rounded-ctl border border-line p-3">
            {c.status === 'ready' ? (
              <video controls playsInline preload="metadata" src={file(c) + '#t=0.8'} className="h-80 w-full rounded-ctl bg-black object-contain" />
            ) : (
              <div className="grid h-80 content-center gap-3 rounded-ctl bg-sunken px-6 text-center">
                {c.status === 'error' ? (
                  <>
                    <Tag tone="lamp">{t('error')}</Tag>
                    <p className="text-sm">{c.error}</p>
                  </>
                ) : (
                  <>
                    <p className="font-semibold">{t(c.status === 'waiting' ? 'waiting_for_its_turn' : 'the_video_is_being_made')}</p>
                    <Meter value={c.progress} max={1} label={t('the_video_is_being_made')} progress />
                  </>
                )}
              </div>
            )}
            <div>
              <p className="line-clamp-2 font-semibold">{c.title}</p>
              <p className="text-sm text-muted">
                {clock(c.to - c.from)}
                {c.size > 0 && `, ${bytes(c.size)}`}
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              {c.status === 'ready' && (
                <>
                  <PublishButton about={`clip-${c.id}`} small />
                  <a href={file(c) + '?download=1'} download className={btn('soft', true)}>
                    <Download className="size-4" /> {t('download')}
                  </a>
                </>
              )}
              {c.status === 'ready' && !!navigator.share && (
                <Button small icon={<Share className="size-4" />} busy={busy === 's' + c.id} onClick={() => void share(c)}>
                  {t('share')}
                </Button>
              )}
              {(c.status === 'ready' || c.status === 'error') && (
                <IconButton
                  label={t('delete_name', { name: c.title })}
                  className="ml-auto"
                  onClick={async () => {
                    if (await confirm({ title: t('delete_this_video'), body: t('the_recording_stays'), action: t('delete') }))
                      await run('d' + c.id, async () => {
                        await api.del(`${s.base}/clips/${c.id}`)
                        await q.refetch()
                      }, t('video_deleted'))
                  }}
                >
                  <Trash2 className="size-4" />
                </IconButton>
              )}
            </div>
          </li>
        ))}
      </ul>
    </Panel>
    </div>
  )
}
