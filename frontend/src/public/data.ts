import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { useEase } from '@/lib/ease'
import { listen } from '@/lib/events'
import { first } from '@/lib/first'
import { radio, remember, useRadio } from '@/lib/radio'
import { handheld, ownCode } from '@/lib/where'
import type { Source } from '@/lib/radio'
import { addresses } from '@/lib/spare'
import type { PublicMatch } from '@/lib/score'
import type { Ballot, Look, NowPlaying, PublicGoal, PublicQuiz, RoomNews, Thanks, Theme } from '@/lib/types'
import { keepTally } from './tally'
import type { Tried } from './audition'
import type { Gives } from './supporter'

export const say = (e: any): string => (e.status === 429 ? t('too_many_attempts_try_again') : e.message)

export interface Brand {
  accent: string
  logo: string
  background: string
  tagline: string
  contacts: string
  privacy: string
  notice: boolean
  instagram: string
  facebook: string
  whatsapp: string
  offline_message: string
  css: string
  js: string
}
export interface Pub {
  theme: Theme | Look
  nowplaying: NowPlaying
  branding: Brand
  standby: string
  addresses?: string[] | null // the first and the spare one
  votes: boolean
  hearts: boolean
  room: boolean
  together: boolean
  messages: boolean
  voice_messages: boolean
  next_vote: boolean
  venue?: boolean // who is at home can take part in the evening
  auditions: Tried[] | null
  dedications: boolean
  chart: boolean
  days: boolean
  requests: boolean
  on_demand: boolean
  on_demand_download: boolean
  podcasts: number
  shows: number
  events: number
  archive?: boolean
  djs: boolean
  synthetic?: boolean
  recommends: boolean
  gives?: Gives | null
  letter?: boolean
  /** The last year whose story everybody can read. */
  year?: number
  artists?: boolean
  status?: boolean
}
export interface Row {
  id: string
  title: string
  artist: string
  album: string
  length: number
  art: string
}

export function usePub(short: string) {
  const [, radio] = useRadio()
  const q = useQuery({ queryKey: ['pub', short], enabled: !!short, queryFn: () => api.get<Pub>(`/public/${short}`), staleTime: 60_000, ...first<Pub>(`/public/${short}`, true) })
  useEffect(() => {
    if (!q.data) return
    radio.standby = q.data.standby
    addresses(q.data.addresses)
    if (q.data.hearts) keepTally(short, q.data.nowplaying.station.timezone)
  }, [q.data]) // eslint-disable-line
  return q
}

/** The news of the listeners' room arrive on the same line as all the others, and the file of the room is only brought where there is one. */
export const ROOM = 'openregia-room'
const room = (n: RoomNews | null) => void dispatchEvent(new CustomEvent(ROOM, { detail: n }))

/** What is on air, in real time. `skew` corrects listeners' wrong clocks. */
export function useLive(short: string, first?: NowPlaying) {
  const [v, setV] = useState<{ np: NowPlaying; skew: number } | null>(null)
  const [ballot, setBallot] = useState<Ballot | null>(null)
  const [quiz, setQuiz] = useState<PublicQuiz | null>(null)
  const [goal, setGoal] = useState<PublicGoal | null>(null)
  const [match, setMatch] = useState<PublicMatch | null>(null)
  const [thanks, setThanks] = useState<Thanks | null>(null)
  useEffect(() => {
    if (!thanks) return
    const timer = setTimeout(() => setThanks(null), 12_000)
    return () => clearTimeout(timer)
  }, [thanks])
  const qc = useQueryClient()
  const page = () => void setTimeout(() => void qc.invalidateQueries({ queryKey: ['pub', short] }), Math.random() * 15_000) // not all the listeners together
  useEffect(() => (short ? listen(`/public/${short}/events`, { page, nowplaying: (np: NowPlaying) => (np.online && radio().rate(np.sample_rate || 44100), setV({ np, skew: Date.parse(np.time) - Date.now() })), 'next-vote': setBallot, quiz: setQuiz, goal: setGoal, match: setMatch, thanks: setThanks, room }, () => room(null)) : undefined), [short])
  const now = v ?? (first ? { np: first, skew: Date.parse(first.time) - Date.now() } : null)
  const np = now?.np
  const shown = useMemo(() => np && (ballot?.open ? { ...np, next: null } : np), [np, ballot?.open]) // while people choose the next track, nobody knows it
  return now && shown && { ...now, np: shown, ballot, quiz, goal, match, thanks }
}

/** Who was listening from the page that says OpenRegia is away goes on listening. A browser that does not allow it shows the button. */
export function useCarryOn(src?: Source) {
  useEffect(() => {
    if (!src) return
    try {
      if (sessionStorage.getItem('openregia-listening') === location.pathname) radio().play(src)
      sessionStorage.removeItem('openregia-listening')
    } catch {
      /* private browsing */
    }
  }, [!src]) // eslint-disable-line
}

const opened = location.pathname

/** CSS and code added by the station. */
export function useExtras(b?: Brand, js = true) {
  const { contrast } = useEase()
  useEffect(() => {
    if (!b?.css || contrast) return // its colors are not made for who needs the strongest ones
    const e = document.createElement('style')
    e.textContent = b.css
    document.head.append(e)
    return () => e.remove()
  }, [b?.css, contrast])
  useEffect(() => {
    if (!b?.js || !js) return
    if (!ownCode() && location.pathname !== opened) return location.reload() // this address may run it, the one we came from could not
    const e = document.createElement('script')
    e.textContent = b.js
    document.head.append(e)
    return () => e.remove()
  }, [b?.js]) // eslint-disable-line
}

/** What plays for who never chose: on a phone, what goes on in a tunnel. */
const usual = (list: Source[]): Source | undefined => (handheld() && list.find((x) => x.aside)) || list.find((x) => x.low) || list[0]
/** What plays when no language was chosen. */
export const usualID = (list: Source[]) => (list.find((x) => x.id === remember.read('openregia-quality', '')) ?? usual(list))?.id ?? ''
/** What a language is called among the sources. */
export const languageID = (url: string) => `language-${url}`

export function useSources(np?: NowPlaying): [Source[], Source | undefined, (id: string) => void] {
  const [id, setId] = useState(() => remember.read('openregia-quality', ''))
  const list = useMemo(() => {
    const l: Source[] = (np?.mounts ?? []).map((m) => ({ id: `${m.kind}-${m.id}`, url: m.kind === 'relay' ? m.url : here(m.url), plain: /^(mp3|aac|aacplus)$/.test(m.format) }))
    if (np?.hls_url) l.push({ id: 'hls', url: here(np.hls_url), hls: true, low: np.low_delay })
    if (np?.hls_url && np.aside) l.push({ id: 'aside', url: here(np.hls_url) + '?aside=1', hls: true, aside: np.aside })
    return l
  }, [JSON.stringify(np?.mounts.map((m) => m.url)), np?.hls_url, np?.low_delay, np?.aside]) // eslint-disable-line
  useEffect(() => void (radio().plain = list.find((x) => x.plain)), [list])
  const language = np?.languages?.find((l) => languageID(l.url) === id)
  const spoken = useMemo<Source | undefined>(() => language && { id: languageID(language.url), url: here(language.url), plain: true }, [language?.url]) // eslint-disable-line
  return [
    list,
    spoken ?? list.find((x) => x.id === id) ?? usual(list),
    (v) => {
      if (!v.startsWith('language-')) remember.write('openregia-quality', v) // a language is chosen for one show
      setId(v)
    },
  ]
}

export const onAir = (np: NowPlaying) => (np.live.active ? t('live_with_name', { name: np.live.streamer }) : np.online ? t('on_air_now') : t('off_air'))
