import type { CSSProperties, ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { cx } from '@/ui'
import { History } from '../blocks'
import { lch, toLch } from '../color'
import { onAir } from '../data'
import { Extras, Jumps, Masthead, PlayIcon, PlayerState, Progress, Volume, Vote, Watch, artOf, titleOf, usePlay } from '../player'
import type { Hero } from '../player'
import { inside } from '../themes'

/** The cover fills half of the page, and its colors fill the rest. */
export default function Sleeve({ h, video }: { h: Hero; video?: ReactNode }) {
  const now = h.np.now
  const strength = h.cover === null ? 0 : (h.cover?.strong ?? 1)
  const hue = h.cover?.hue ?? toLch(h.x.accent)[2]
  const ground = h.x.fixed ? h.x.page : lch(h.x.dark ? 0.27 : 0.36, 0.02 + 0.05 * strength, hue)
  const play = usePlay(h.src)
  return (
    <div style={inside(ground, h.x.accent) as CSSProperties} className="bg-bg text-ink transition-colors duration-700">
      <div className="grid grid-cols-1 @min-[56rem]:min-h-[min(100svh,56rem)] @min-[56rem]:grid-cols-[minmax(0,54fr)_minmax(0,46fr)]">
        <div className={cx('relative', !!video && 'hidden')}>
          <img src={artOf(h)} alt="" className="aspect-square w-full object-cover @max-[56rem]:max-h-[62svh] @min-[56rem]:absolute @min-[56rem]:inset-0 @min-[56rem]:aspect-auto @min-[56rem]:h-full" />
        </div>
        <div className={cx('flex min-w-0 flex-col gap-6 px-5 pt-5 pb-9 @min-[40rem]:px-8 @min-[56rem]:px-12 @min-[56rem]:pt-10', !!video && 'col-span-full')}>
          <Masthead h={h} title="wide text-xl leading-tight font-extrabold" />
          {video}
          <div className={cx('grid gap-2 @min-[56rem]:mt-auto @min-[56rem]:pt-8', !!video && 'hidden')} aria-live="polite">
            <p className="flex items-center gap-2 font-semibold">
              {h.np.online && <span className="size-2.5 animate-pulse rounded-full bg-brand motion-reduce:animate-none" aria-hidden />}
              {onAir(h.np)}
            </p>
            <p className="wide text-[clamp(2.3rem,5.6cqw,4.9rem)] leading-[0.98] tracking-[-0.025em] text-balance break-words">{titleOf(h)}</p>
            {now?.artist && <p className="text-xl font-semibold text-brand-ink @min-[56rem]:text-2xl">{now.artist}</p>}
          </div>
          {now && !video && <Progress song={now} skew={h.skew} />}
          <div className="flex flex-wrap items-center gap-x-6 gap-y-4 font-semibold">
            <button className="grid size-20 place-items-center rounded-full bg-brand text-on-brand transition hover:scale-105 disabled:opacity-45 motion-reduce:transition-none @min-[56rem]:size-23" {...play.button}>
              <PlayIcon on={play.on} className="size-9" />
            </button>
            {(h.votes || h.hearts) && now?.song_id && <Vote h={h} song={now} button="grid size-11 place-items-center rounded-full border-2 border-current transition aria-pressed:bg-ink aria-pressed:text-bg" />}
            <Jumps h={h} className="border-b-2 border-ink/35 pb-0.5 hover:border-ink" />
            <Watch h={h} />
            <Volume className="@max-[56rem]:hidden" />
            <PlayerState />
          </div>
          <Extras h={h} />
          {!!h.np.history.length && (
            <section className="border-t border-line pt-5 @min-[56rem]:mt-auto">
              <h2 className="mb-3 font-bold">{t('recently_played')}</h2>
              <History np={h.np} again={h.again} download={h.download} hearts={h.hearts} limit={4} />
            </section>
          )}
        </div>
      </div>
    </div>
  )
}
