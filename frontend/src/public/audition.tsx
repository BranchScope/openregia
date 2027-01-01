import { Pause, Play, ThumbsDown, ThumbsUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { remember, useRadio } from '@/lib/radio'
import type { Source } from '@/lib/radio'
import { Art, cx } from '@/ui'
import { say } from './data'

export interface Tried {
  id: number
  title: string
  artist: string
  art: string
  clip: string
}

/** Ten seconds of the tracks that may join the music of the station, and what people think of them. */
export function Audition({ short, list, src }: { short: string; list: Tried[]; src?: Source }) {
  const [r, p] = useRadio()
  const key = (id: number) => `openregia-audition-${short}-${id}`
  const [mine, setMine] = useState<Record<number, string>>(() => Object.fromEntries(list.map((x) => [x.id, remember.read(key(x.id), '')])))
  const [order] = useState(() => [...list.filter((x) => !mine[x.id]), ...list.filter((x) => mine[x.id])].map((x) => x.id)) // what is left to hear comes first
  const [heard, setHeard] = useState<number[]>([])
  const [msg, setMsg] = useState<{ id: number; text: string }>()
  const back = useRef<Source | undefined>(undefined) // the radio was on: it goes on afterwards
  const last = useRef(0)
  const now = list.find((x) => r.file?.url === here(x.clip))
  useEffect(() => {
    if (now) {
      last.current = now.id
      if (r.time > 4 && !heard.includes(now.id)) setHeard((l) => [...l, now.id])
      if (r.state === 'retry') {
        setMsg({ id: now.id, text: t('it_cannot_be_heard_now') }) // the test ended while the page was open, or the network is down
        p.stop()
      }
    } else if (last.current) {
      last.current = 0
      if (back.current && !r.file && r.state === 'off') p.play(back.current)
      back.current = undefined
    }
  }, [now?.id, r.time > 4, r.state]) // eslint-disable-line
  if (!list.length) return null
  const hear = (x: Tried) => {
    if (!r.file && r.state !== 'off') back.current = src
    p.playFile({ url: here(x.clip), title: x.title, artist: x.artist, art: here(x.art) })
  }
  const vote = async (id: number, likes: boolean) => {
    const was = mine[id]
    const v = likes ? 'yes' : 'no'
    setMine((o) => ({ ...o, [id]: v }))
    setMsg(undefined)
    try {
      await api.post(`/public/${short}/auditions/${id}/vote`, { likes })
      remember.write(key(id), v)
      setMsg({ id, text: t('thanks_for_your_vote') })
    } catch (e) {
      setMine((o) => ({ ...o, [id]: was }))
      setMsg({ id, text: say(e) })
    }
  }
  const at = (id: number) => (order.includes(id) ? order.indexOf(id) : order.length)
  return (
    <section aria-labelledby="audition" className="mb-12 grid gap-4 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <header className="grid gap-1">
        <h2 id="audition" className="wide text-xl font-extrabold text-balance">
          {t('help_us_choose_the_music')}
        </h2>
        <p className="text-sm text-muted">{t('hear_ten_seconds_then_say')}</p>
      </header>
      <ul className="grid gap-3 @min-[48rem]:grid-cols-2">
        {[...list]
          .sort((a, b) => at(a.id) - at(b.id))
          .map((x) => {
            const on = now?.id === x.id
            const playing = on && r.state !== 'off'
            const open = heard.includes(x.id) || !!mine[x.id]
            return (
              <li key={x.id} className="grid content-start gap-3 rounded-ctl border border-line p-3">
                <div className="flex items-center gap-3">
                  <button type="button" aria-label={playing ? t('pause') : t('hear_ten_seconds_of_title', { title: x.title })} onClick={() => hear(x)} className="group relative size-14 shrink-0 overflow-hidden rounded-ctl">
                    <Art src={here(x.art)} className="size-14" />
                    <span className="absolute inset-0 grid place-items-center bg-black/50 text-white transition group-hover:bg-black/65">{playing ? <Pause className="size-6" /> : <Play className="size-6" />}</span>
                  </button>
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-bold">{x.title}</p>
                    <p className="truncate text-sm">{x.artist}</p>
                    <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-line" aria-hidden>
                      <div className="h-full bg-brand" style={{ width: `${on && r.length ? Math.min(100, (r.time / r.length) * 100) : 0}%` }} />
                    </div>
                  </div>
                </div>
                {open && (
                  <div className="flex flex-wrap gap-2">
                    {([true, false] as const).map((likes) => {
                      const mark = mine[x.id] === (likes ? 'yes' : 'no')
                      return (
                        <button
                          key={String(likes)}
                          type="button"
                          aria-pressed={mark}
                          onClick={() => void vote(x.id, likes)}
                          className={cx('inline-flex min-h-11 flex-1 items-center justify-center gap-2 rounded-ctl border px-3 text-sm font-semibold transition', mark ? 'border-brand bg-brand text-on-brand' : 'border-line hover:border-ink')}
                        >
                          {likes ? <ThumbsUp className="size-4" /> : <ThumbsDown className="size-4" />}
                          {likes ? t('i_like_it') : t('i_dont_like_it')}
                        </button>
                      )
                    })}
                  </div>
                )}
                {msg?.id === x.id && (
                  <p role="status" className="text-sm font-medium">
                    {msg.text}
                  </p>
                )}
              </li>
            )
          })}
      </ul>
    </section>
  )
}
