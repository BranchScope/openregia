import { useQuery } from '@tanstack/react-query'
import { Maximize, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useLocation, useParams } from 'react-router'
import { api, here } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { listen } from '@/lib/events'
import { plural, t } from '@/lib/i18n'
import type { Ballot, NowPlaying, PublicQuiz } from '@/lib/types'
import type { Applause, VenueQuestion, VenueView } from '@/lib/venue'
import { cx } from '@/ui'
import { Answers, ApplauseBar } from '@/ui/venue'

interface Code {
  code: string
  left: number // ms
  image: string
  address: string
  station: string
  logo: string
}

/** The screen of the venue: made for a projector, to be read from the last row. Its key comes from the control panel. */
export function ScreenPage() {
  const short = useParams().station!
  const key = useLocation().hash.slice(1)
  const at = `/public/${short}/venue/screen/${encodeURIComponent(key)}`
  const [v, setV] = useState<VenueView | null | undefined>()
  const [claps, setClaps] = useState<Applause>({ people: 0, level: 0 })
  const [np, setNp] = useState<NowPlaying | null>(null)
  const [ballot, setBallot] = useState<Ballot | null>(null)
  const [quiz, setQuiz] = useState<PublicQuiz | null>(null)
  const code = useQuery({ queryKey: ['screen', short, key], enabled: !!key && v !== null, queryFn: () => api.get<Code>(at), retry: false, gcTime: 0, staleTime: 0, refetchInterval: (q) => (q.state.error ? 5000 : (q.state.data?.left ?? 5000) + 150), refetchIntervalInBackground: true })
  const known = !!code.data
  useAwake(true)
  useEffect(() => void (document.title = t('the_screen_of_the_venue')), [])
  useEffect(() => (known ? listen(at + '/events', { venue: setV, 'venue-claps': setClaps, nowplaying: setNp, 'next-vote': setBallot, quiz: setQuiz }) : undefined), [at, known])
  if (!key || v === null || (code.error && !code.data))
    return (
      <main className="grid min-h-dvh place-content-center gap-3 bg-black p-8 text-center text-white">
        <h1 className="wide text-4xl font-extrabold text-balance">{v === null ? t('the_evening_is_over') : t('this_screen_is_not_open')}</h1>
        {v !== null && <p className="text-lg text-white/75">{t('open_the_screen_again_from_the_panel')}</p>}
      </main>
    )
  if (!code.data) return <main className="min-h-dvh bg-black" aria-busy />
  const c = code.data
  // One thing at a time: what was asked last by who is on the stage, then the quiz, then the vote that comes by itself.
  const ours = v?.question ?? null
  const quizOn = ours?.open ? null : quiz
  const q = quizOn ? null : (ours ?? (ballot ? asQuestion(ballot) : null))
  const lines = [...(v?.lines ?? [])].reverse()
  return (
    <main className="dark grid min-h-dvh grid-rows-[auto_1fr_auto] gap-[2.5vmin] bg-black p-[3vmin] text-white lg:h-dvh lg:overflow-hidden">
      <header className="flex items-center justify-between gap-[3vmin]">
        <h1 className="wide flex min-w-0 items-center gap-[2vmin] text-[clamp(1.25rem,4.5vmin,4.5rem)] leading-tight font-extrabold">
          {c.logo && <img src={here(c.logo)} alt="" className="h-[7vmin] min-h-9 w-auto rounded-ctl" />}
          <span className="min-w-0 break-words">{c.station}</span>
        </h1>
        {np?.now && <p className="min-w-0 truncate text-[clamp(0.9rem,2.6vmin,2.6rem)] text-white/75">{np.live.active ? t('name_is_live_right_now', { name: np.live.streamer }) : np.now.text}</p>}
        <button type="button" aria-label={t('full_screen')} title={t('full_screen')} onClick={() => void (document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen()).catch(() => undefined)} className="grid size-10 shrink-0 place-items-center rounded-ctl text-white/60 hover:bg-white/15 hover:text-white">
          <Maximize className="size-5" />
        </button>
      </header>
      <div className="grid min-h-0 gap-[4vmin] lg:grid-cols-[1fr_auto]">
        <div className="flex min-h-0 flex-col gap-[3vmin] overflow-hidden">
          {quizOn ? <QuizCard q={quizOn} /> : q && <Asked q={q} />}
          {lines.length ? (
            // A message is there whole or not at all: one that does not fit goes to a second column, which is out of sight.
            <ul className="flex min-h-0 flex-1 flex-col flex-wrap gap-[2vmin] overflow-hidden before:-mb-[2vmin] before:w-full before:content-['']">
              {lines.slice(0, q || quizOn ? 2 : 5).map((x, i) => (
                <li key={x.id} className={cx('w-full rounded-panel bg-white/10 px-[2.5vmin] py-[1.8vmin]', i > 0 && 'opacity-75')}>
                  <p className={cx('leading-snug font-semibold break-words', i || q || quizOn ? 'text-[clamp(1rem,3vmin,3rem)]' : 'text-[clamp(1.1rem,4.2vmin,4.2rem)]')}>{x.text}</p>
                  {x.name && <p className="text-[clamp(0.9rem,2.4vmin,2.4rem)] text-white/75">{x.name}</p>}
                </li>
              ))}
            </ul>
          ) : (
            !q && !quizOn && <p className="wide self-center text-[clamp(1.5rem,7vmin,7rem)] leading-tight font-extrabold text-balance">{t('take_part_from_your_phone')}</p>
          )}
        </div>
        <aside className="grid content-start justify-items-center gap-[1.5vmin] text-center">
          <img src={c.image} alt={t('qr_code_of_the_link')} className="w-[clamp(11rem,min(38vmin,24vw),44rem)] rounded-panel bg-white p-[1.2vmin]" style={{ imageRendering: 'pixelated' }} />
          <p className="text-[clamp(0.9rem,2.4vmin,2.4rem)] font-semibold break-all">{c.address}</p>
          <p className="num wide text-[clamp(1.75rem,min(7vmin,4.4vw),7rem)] leading-none font-extrabold tracking-[0.12em]">
            <span aria-hidden>{c.code}</span>
            <span className="sr-only">{t('code_letters', { code: c.code.split('').join(' ') })}</span>
          </p>
          <p className="flex items-center gap-[1vmin] text-[clamp(0.9rem,2.4vmin,2.4rem)] text-white/75">
            <Users className="size-[3vmin] min-h-4 min-w-4" aria-hidden /> {plural(v?.people ?? 0, 'n_phones_in_the_room')}
          </p>
        </aside>
      </div>
      <ApplauseBar a={claps} big />
    </main>
  )
}

/** The vote for the next track looks the same as a question of the station. */
const asQuestion = (b: Ballot): VenueQuestion => ({ id: 0, text: b.winner >= 0 ? t('you_chose_the_next_track') : t('choose_the_next_track'), choices: b.choices.map((c) => t('track_by_artist', { title: c.title, artist: c.artist })), votes: b.choices.map((c) => c.votes), total: b.total, open: b.open })

const Title = ({ children }: { children: string }) => <h2 className="wide text-[clamp(1.4rem,min(6vmin,3.4vw),6rem)] leading-tight font-extrabold text-balance break-words">{children}</h2>

const Asked = ({ q }: { q: VenueQuestion }) => (
  <section className="grid gap-[2.5vmin]">
    <Title>{q.text}</Title>
    <Answers q={q} big />
  </section>
)

const QuizCard = ({ q }: { q: PublicQuiz }) => (
  <section className="grid gap-[2.5vmin]">
    <Title>{q.question}</Title>
    {q.open ? (
      <>
        {!!q.choices.length && (
          <ol className="grid gap-[1.5vmin] text-[clamp(1.1rem,4vmin,4rem)] font-semibold lg:grid-cols-2">
            {q.choices.map((c, i) => (
              <li key={i} className="rounded-ctl border border-white/30 px-[2.5vmin] py-[1.5vmin] break-words">
                {c}
              </li>
            ))}
          </ol>
        )}
        {q.prize && <p className="text-[clamp(1rem,3vmin,3rem)] text-white/75">{t('the_prize_is', { prize: q.prize })}</p>}
      </>
    ) : (
      <p className="text-[clamp(1.1rem,4.5vmin,4.5rem)] font-semibold">
        {q.answer && <strong className="block">{q.answer}</strong>}
        {q.winner ? t('name_wins', { name: q.winner }) : t('nobody_guessed_it')}
      </p>
    )}
  </section>
)
