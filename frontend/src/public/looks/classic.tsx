import { here } from '@/lib/api'
import { Art, cx } from '@/ui'
import { Alarm } from '../alarm'
import { onAir } from '../data'
import { Jumps, Masthead, Next, PlayButton, PlayerState, Progress, Quality, SendTo, Sleep, Volume, Vote, Watch, artOf, titleOf, WithOthers } from '../player'
import { GoBack } from '../past'
import type { Hero } from '../player'

/** The cover next to the title, on the color of the station. */
export default function Classic({ h, video }: { h: Hero; video?: React.ReactNode }) {
  const { np } = h
  const now = np.now
  return (
    <div className="relative isolate bg-brand text-on-brand">
      {h.b.background && (
        <div className="absolute inset-0 -z-10 bg-cover bg-center" style={{ backgroundImage: `url(${here(h.b.background)})` }}>
          <div className="size-full bg-brand/85" />
        </div>
      )}
      <div className="mx-auto grid max-w-6xl gap-8 px-5 pt-5 pb-10 @min-[40rem]:px-8 @min-[40rem]:pb-14">
        <Masthead h={h} />
        {video}
        <div className={cx('grid items-end gap-x-10 gap-y-6 @min-[48rem]:grid-cols-[minmax(0,20rem)_1fr]', !!video && 'hidden')}>
          <Art src={artOf(h)} className="aspect-square w-52 rounded-panel shadow-2xl ring-1 ring-on-brand/25 @min-[48rem]:w-full" />
          <div className="grid min-w-0 gap-5">
            <div className="grid gap-2" aria-live="polite">
              <p className="flex items-center gap-2 font-semibold">
                {np.online && <span className="size-2.5 animate-pulse rounded-full bg-current motion-reduce:animate-none" aria-hidden />}
                {onAir(np)}
              </p>
              <p className="wide text-[clamp(1.9rem,5.2cqw,3.6rem)] leading-[1.02] font-extrabold text-balance break-words">{titleOf(h)}</p>
              {now?.artist && <p className="text-xl font-medium @min-[40rem]:text-2xl">{now.artist}</p>}
            </div>
            {now && <Progress song={now} skew={h.skew} />}
            <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
              <PlayButton big src={np.online ? h.src : undefined} className="bg-(--c-on-brand) text-brand shadow-lg" />
              {(h.votes || h.hearts) && now?.song_id && <Vote h={h} song={now} />}
              <Volume className="@max-[40rem]:hidden" />
              <Watch h={h} />
              <PlayerState />
            </div>
            <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
              <Jumps h={h} className="inline-flex min-h-9 items-center font-semibold underline underline-offset-4" />
              <Quality h={h} />
              <SendTo />
              <Sleep />
              <Alarm short={h.short} name={h.name} />
              <WithOthers h={h} />
              <GoBack h={h} />
              <Next h={h} />
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
