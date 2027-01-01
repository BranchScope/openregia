import { useQuery } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { memo, useEffect, useMemo, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router'
import { api } from '@/lib/api'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Episode, SpokenPhrase, TranscriptState } from '@/lib/types'
import { beingWritten } from '@/lib/words'
import { ErrorBox, LinkButton, Loading, Page, Panel, cx } from '@/ui'
import { Begin } from './clips'

/** What is said in an episode, to hear it from any sentence. */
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
      title={e?.title ?? t('the_words_of_the_episode')}
      intro={t('the_words_of_the_episode_intro')}
      actions={
        <LinkButton to={s.link('podcasts/' + p.id)} icon={<ArrowLeft className="size-4" />}>
          {t('episodes')}
        </LinkButton>
      }
    >
      {(list.error ?? q.error) && !d ? (
        <ErrorBox error={list.error ?? q.error} />
      ) : !d || !list.data ? (
        <Loading />
      ) : (
        <>
          {d.recording.here && <audio ref={sound} controls preload="metadata" aria-label={t('listen_to_title', { title: e?.title ?? '' })} src={`/api${s.base}${at}/audio`} className="sticky top-16 z-10 w-full max-w-3xl" />}
          {d.transcript ? <Words phrases={d.transcript.phrases} sound={sound} /> : <Begin at={at} d={d} again={() => void q.refetch()} intro={t('episode_words_how')} action={t('write_down_what_is_said')} gone={t('this_episode_has_no_sound_yet')} />}
        </>
      )}
    </Page>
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

function Words({ phrases, sound }: { phrases: SpokenPhrase[]; sound: React.RefObject<HTMLAudioElement | null> }) {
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
