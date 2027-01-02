import { BellRing, Check, Headphones, Hourglass } from 'lucide-react'
import { useRef, useState } from 'react'
import { cueText, toneWanted } from '@/lib/booth'
import type { Booth } from '@/lib/booth'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useNow } from '@/lib/station'
import type { Mixer, Table } from '@/lib/mixer'
import { Button, Checkbox, cx } from '.'

// What who directs the show says to the host, in letters that can be read while talking.

/** The cues that wait for an answer: the last one first. Without a way to answer they are only to be read. */
export function CueCards({ booth, answer, big }: { booth: Booth; answer?: (id: number, yes: boolean) => void; big?: boolean }) {
  const now = useNow(500)
  const box = useRef<HTMLDivElement>(null)
  const list = booth.cues.filter((c) => !c.answer).reverse()
  const say = (id: number, yes: boolean) => {
    answer?.(id, yes)
    const next = [...(box.current?.querySelectorAll<HTMLElement>('[data-cue]') ?? [])].find((e) => e.dataset.cue !== String(id))?.querySelector('button')
    ;(next ?? box.current)?.focus({ preventScroll: true }) // the button that was pressed goes away with its cue
  }
  return (
    <div ref={box} tabIndex={-1} role="status" aria-label={t('from_who_directs')} className="grid gap-3 outline-none">
      {list.map((c) => {
        const left = c.seconds - (now - c.at) / 1000
        return (
          <div key={c.id} data-cue={c.id} className={cx('grid gap-3 rounded-panel bg-[#ffd24a] text-[#1b1f22] shadow-lg', big ? 'p-6' : 'p-4 sm:grid-cols-[1fr_auto] sm:items-center')}>
            <div className="flex min-w-0 flex-wrap items-center gap-x-5 gap-y-1">
              <p className={cx('wide min-w-0 leading-tight font-extrabold break-words', big ? 'text-5xl sm:text-7xl' : 'text-3xl')}>{cueText(c)}</p>
              {c.seconds > 0 && (
                <p role="timer" aria-live="off" className={cx('num rounded-ctl px-3 font-extrabold', big ? 'text-6xl sm:text-8xl' : 'text-4xl', left <= 5 ? 'bg-[#8f1d15] text-white' : 'bg-black/10')}>
                  {clock(Math.max(0, Math.ceil(left)))}
                </p>
              )}
              <p className="w-full text-sm">{t('name_says_it', { name: c.from })}</p>
            </div>
            {answer && (
              <div className="flex gap-2">
                <button type="button" onClick={() => say(c.id, true)} className={cx('inline-flex flex-auto items-center justify-center gap-2 rounded-ctl bg-[#1b1f22] px-5 font-bold text-white hover:bg-black focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-[#1b1f22]', big ? 'min-h-20 text-xl' : 'min-h-12')}>
                  <Check className="size-5" />
                  {t('got_it')}
                </button>
                <button type="button" onClick={() => say(c.id, false)} className={cx('inline-flex flex-auto items-center justify-center gap-2 rounded-ctl border-2 border-[#1b1f22] px-4 font-bold hover:bg-black/10 focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-[#1b1f22]', big ? 'min-h-20 text-xl' : 'min-h-12')}>
                  <Hourglass className="size-4.5" />
                  {t('in_a_moment')}
                </button>
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}

/** On the desk. Without anybody who directs there is nothing to see. */
export function DeskCues({ m, near }: { m: Table | null; near: Mixer | null }) {
  const [tone, setTone] = useState(toneWanted)
  const b = m?.booth
  if (!b || (!b.directors.length && !b.cues.some((c) => !c.answer))) return null
  const talks = b.directors.filter((d) => d.talks)
  const names = (talks.length ? talks : b.directors).map((d) => d.name).join(', ')
  return (
    <>
      {b.cues.some((c) => !c.answer) && (
        <div className="sticky top-16 z-20 sm:top-18">
          <CueCards booth={b} answer={(id, yes) => m.answer(id, yes)} />
        </div>
      )}
      {b.directors.length > 0 && (
        <section aria-label={t('who_directs')} className={cx('flex flex-wrap items-center gap-x-5 gap-y-2 rounded-panel px-4 py-3 text-sm', talks.length ? 'bg-brand text-on-brand' : 'bg-surface')}>
          <p className="flex min-w-0 flex-auto items-center gap-2 font-semibold">
            <Headphones className="size-4.5 shrink-0" />
            <span className="min-w-0 break-words">{t(talks.length ? 'name_talks_in_your_headphones' : 'name_directs_the_show', { name: names })}</span>
          </p>
          {near && (
            <Checkbox
              checked={tone}
              onChange={(v) => {
                setTone(v)
                near.ear.setTone(v)
              }}
              label={t('a_short_tone_when_a_cue_comes')}
            />
          )}
          <Button small icon={<BellRing className="size-4" />} onClick={() => m.summon()}>
            {t('call_who_directs')}
          </Button>
        </section>
      )}
    </>
  )
}
