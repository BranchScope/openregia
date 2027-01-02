import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Clapperboard, Disc3, ListPlus, MessageSquare, MessagesSquare, Mic, MonitorPlay, Pause, Play, Radio, Star, Trash2, Unplug, Users, Video, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { glide } from '@/lib/ease'
import { useTrackNotes } from '@/lib/board'
import { ago, clock } from '@/lib/format'
import { desk } from '@/lib/mixer'
import { preview, usePreview } from '@/lib/player'
import { useMessages, useStation } from '@/lib/station'
import type { Media, RunUp, Station, StudioMessage } from '@/lib/types'
import { Button, Empty, IconButton, LinkButton, Notice, Page, Panel, Tag, cx, useAction } from '@/ui'
import { Handover } from '@/ui/board'
import { Console } from '@/ui/console'
import { FeedDialog } from '@/ui/feed'
import { PanelSafety } from '@/ui/safety'
import { PhoneDialog } from '@/ui/phone'
import { Dedications, RequestsToApprove } from '@/ui/dedications'
import { PlanNote } from '@/ui/plan-b'
import { RundownPanel } from '@/ui/rundown'
import { LastSheet, useSheets } from '@/ui/shift-log'
import { VoiceDialog } from '@/ui/voice'
import { SongPicker, mediaTitle } from '@/ui/song-picker'
import { StudioGoal } from './goals'
import { StudioMatch } from './matches'
import { StudioRoom, useDesk } from '@/ui/room'
import { StudioVenue } from '@/ui/venue'
import { StudioQuizzes } from './quizzes'

export function StudioPage() {
  const s = useStation()
  const o = s.overview
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const [voice, setVoice] = useState(false)
  const [obs, setObs] = useState(false)
  const [phone, setPhone] = useState(false)
  const noteOf = useTrackNotes()
  const load = async (m: Media) => {
    const known = await api.get<RunUp>(`${s.base}/media/${m.id}/singing`).catch(() => null)
    return { id: String(m.id), title: mediaTitle(m), artist: m.artist, src: `/api${s.base}/media/${m.id}/audio`, length: m.length, sings: known?.at ?? undefined, note: noteOf(m.id) }
  }
  return (
    <Page
      wide
      title={t('studio')}
      intro={t('go_live_from_your_browser')}
      actions={
        <>
          <Button icon={<Clapperboard className="size-4" />} onClick={() => setObs(true)}>
            {t('come_in_from_obs')}
          </Button>
          {s.can('media') && (
            <Button icon={<Mic className="size-4" />} onClick={() => setVoice(true)}>
              {t('record_a_voice_clip')}
            </Button>
          )}
        </>
      }
    >
      {o && !o.status.running && <Notice tone="amber">{t('the_station_is_off_turn')}</Notice>}
      <PlanNote />
      <Over />
      <PanelSafety />
      <Places />
      <div className="grid items-start gap-5 2xl:grid-cols-[1fr_22rem]">
        <Console
          phone={s.can('streamers') ? () => setPhone(true) : undefined}
          url={`${location.origin}/api${s.base}/studio/live`}
          short={o?.station.short_name}
          ahead={o?.live?.name}
          after={st?.broadcast.after_live}
          late={st?.broadcast.safety_seconds}
          room={o ? { url: `${location.origin}/api${s.base}/studio/room`, link: `${location.origin}/${o.station.short_name}/guest` } : undefined}
          library={(add, close) => (
            <SongPicker
              title={t('add_to_the_deck')}
              onClose={close}
              actions={[{ label: t('add'), run: (m) => load(m).then(add) }]}
            />
          )}
        />
        <div className="grid content-start gap-5">
          <LastSheet />
          <Handover />
          <RundownPanel />
          <LiveChat />
          <StudioRoom />
          <StudioQuizzes />
          <StudioVenue />
          <StudioMatch />
          <StudioGoal />
          <RequestsToApprove />
          <Dedications />
          <Messages compact />
        </div>
      </div>
      {voice && <VoiceDialog onClose={() => setVoice(false)} />}
      {phone && <PhoneDialog base={s.base} onClose={() => setPhone(false)} />}
      {obs && <FeedDialog id="mine" load={() => api.get(s.base + '/studio/feed')} change={(o) => api.post(s.base + '/studio/feed', o)} onClose={() => setObs(false)} />}
    </Page>
  )
}

/** Once a show is over: where its recording is. */
function Over() {
  const s = useStation()
  const live = s.overview?.live
  const last = useRef<{ name: string; recording: boolean }>(null)
  const [over, setOver] = useState<{ name: string; recording: boolean } | null>(null)
  useEffect(() => {
    if (!s.overview) return
    if (!live && last.current) setOver(last.current)
    else if (live) setOver(null)
    last.current = live ? { name: live.name, recording: live.recording } : null
  }, [!!live, live?.recording]) // eslint-disable-line
  if (!over || (!over.recording && !s.can('profile'))) return null
  return (
    <div role="status">
      <Notice
        tone={over.recording ? 'ok' : 'neutral'}
        action={
          <span className="flex items-center gap-1">
            {over.recording ? s.can('reports') && <LinkButton small to={s.link('djs#recordings')}>{t('open_the_recordings')}</LinkButton> : <LinkButton small to={s.link('audio/live')}>{t('turn_on_the_recording')}</LinkButton>}
            <IconButton label={t('close')} onClick={() => setOver(null)}>
              <X className="size-4" />
            </IconButton>
          </span>
        }
      >
        {t(over.recording ? 'the_show_of_name_is_over_recorded' : 'the_show_of_name_is_over_not_recorded', { name: over.name })}
      </Notice>
    </div>
  )
}

/** The studio is a long page, above all on a phone: what is in it, always at hand. */
function Places() {
  const rows = useMessages().data?.rows
  const room = useDesk().data
  const top = Math.max(0, ...(rows ?? []).map((m) => m.id))
  const [seen, setSeen] = useState(-1) // the last message that was on the screen
  const panel = (title: string) => [...document.querySelectorAll('main h2')].find((h) => h.textContent === title)?.closest('section')
  useEffect(() => {
    if (!rows) return
    if (seen < 0) return setSeen(top)
    const o = new IntersectionObserver(([x]) => x.isIntersecting && setSeen(top))
    const p = panel(t('messages_from_listeners'))
    if (p) o.observe(p)
    return () => o.disconnect()
  }, [top, !rows]) // eslint-disable-line
  const fresh = seen < 0 ? 0 : (rows ?? []).filter((m) => m.id > seen).length
  const go = (title: string) => {
    const p = panel(title)
    if (p) scrollTo({ top: p.getBoundingClientRect().top + scrollY - 130, behavior: glide() })
  }
  const list = [
    { icon: <Disc3 />, name: t('decks'), to: t('deck_a') },
    { icon: <Mic />, name: t('voice_in_the_studio'), to: t('microphone') },
    { icon: <Bell />, name: t('jingles'), to: t('jingles_on_the_buttons') },
    { icon: <Users />, name: t('guests_in_the_studio'), to: t('the_call_with_your_guests') },
    { icon: <Video />, name: t('cameras_short'), to: t('cameras_in_the_video') },
    { icon: <MessageSquare />, name: t('messages_short'), to: t('messages_from_listeners'), n: fresh },
    ...(room ? [{ icon: <MessagesSquare />, name: t('the_room_short'), to: t('listeners_room_title'), n: room.count }] : []),
  ]
  return (
    <nav aria-label={t('on_this_page')} className="sticky top-14 z-10 -my-2 flex gap-0.5 bg-bg py-1 sm:top-17 sm:gap-1 2xl:hidden">
      {list.map((x) => (
        <button key={x.name} type="button" onClick={() => go(x.to)} className="relative flex min-w-0 flex-auto flex-col items-center gap-0.5 rounded-ctl px-0.5 py-1.5 text-[0.6875rem] font-semibold text-muted transition hover:bg-sunken hover:text-ink sm:flex-none sm:flex-row sm:gap-2 sm:px-3 sm:text-note [&>svg]:size-4.5 sm:[&>svg]:size-4">
          {x.icon}
          <span className="max-w-full truncate">{x.name}</span>
          {!!x.n && <span className="num rounded-full bg-[#d32f25] px-1.5 text-xs leading-4.5 font-bold text-white max-sm:absolute max-sm:top-0 max-sm:right-1">{x.n}</span>}
        </button>
      ))}
    </nav>
  )
}

interface Chat {
  messages: { id: string; platform: string; place: string; author: string; text: string; at: string }[]
  sources: { platform: string; name: string; error: string }[]
  shown: { author: string; text: string } | null
}
/** The comments of every platform where the station is live. The chosen one appears in the video. */
function LiveChat() {
  const s = useStation()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'chat'], queryFn: () => api.get<Chat>(s.base + '/chat'), refetchInterval: 15_000 })
  const c = q.data
  if (!c || (!c.sources.length && !c.messages.length)) return null
  const silent = c.sources.filter((x) => x.error)
  const show = (id: string) => run('c' + id, () => api.post(s.base + '/chat/show', { id }).then(() => q.refetch()))
  return (
    <Panel title={t('comments_of_the_lives')} flush>
      {c.sources.some((x) => !x.error) && (
        <ul className="flex flex-wrap gap-1.5 px-5 pb-3">
          {c.sources
            .filter((x) => !x.error)
            .map((x) => (
              <li key={x.platform + x.name} className="max-w-full">
                <Tag tone="ok">
                  <span className="truncate">{x.name}</span>
                </Tag>
              </li>
            ))}
        </ul>
      )}
      {c.shown && (
        <div className="flex items-center gap-3 border-y border-line/60 bg-brand-soft px-5 py-2.5 text-sm">
          <p className="min-w-0 flex-1 truncate">
            {t('in_the_video_now')} <strong>{c.shown.author}</strong>: {c.shown.text}
          </p>
          <Button small onClick={() => void show('')}>
            {t('remove')}
          </Button>
        </div>
      )}
      {!c.messages.length ? (
        c.sources.some((x) => !x.error) && <p className="px-5 pb-4 text-sm text-muted">{t('nobody_has_written_yet')}</p>
      ) : (
        <ul className="max-h-[36rem] overflow-y-auto">
          {[...c.messages].reverse().map((m) => (
            <li key={m.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0">
              <div className="min-w-0 flex-1">
                <p className="text-sm">
                  <strong>{m.author}</strong>{' '}
                  <span className="text-note text-muted">
                    {m.place}, {ago(m.at)}
                  </span>
                </p>
                <p className="text-sm leading-relaxed break-words">{m.text}</p>
              </div>
              <Button small busy={busy === 'c' + m.id} icon={<MonitorPlay className="size-4" />} onClick={() => void show(m.id)}>
                {t('show_it')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {silent.length > 0 && (
        <div className="grid gap-2 border-t border-line/60 bg-sunken px-5 py-4 text-sm">
          <p className="flex items-center gap-2 font-semibold">
            <Unplug className="size-4 shrink-0 text-muted" /> {t('comments_do_not_arrive_from')}
          </p>
          <ul className="grid gap-2">
            {silent.map((x) => (
              <li key={x.platform + x.name} className="leading-relaxed break-words">
                <strong>{x.name}</strong> <span className="text-muted">{x.error}</span>
              </li>
            ))}
          </ul>
          {s.can('webhooks') && (
            <Link className="w-fit font-semibold underline" to={s.link('integrations/live')}>
              {t('live_video')}
            </Link>
          )}
        </div>
      )}
    </Panel>
  )
}

/** A message with a voice: heard here first, then on air. */
function Spoken({ m }: { m: StudioMessage }) {
  const s = useStation()
  const pv = usePreview()
  const { run, busy } = useAction()
  const src = `/api${s.base}/messages/${m.id}/audio`
  const air = (when: 'now' | 'next') =>
    run('air' + when, async () => {
      const x = desk.mixer
      if (x?.state === 'live') {
        if (pv.is(src)) preview.stop()
        await x.press({ id: -m.id, media_id: 0, label: '', title: m.name, artist: '', length: m.length, color: '', mode: 'once', volume: 1, duck: true, midi: 0, audio: src })
        await api.post(`${s.base}/messages/${m.id}/air?when=live`)
      } else await api.post(`${s.base}/messages/${m.id}/air?when=${when}`)
    }, desk.mixer?.state === 'live' ? undefined : when === 'now' ? t('on_air_in_a_moment') : t('itll_be_next'))
  return (
    <div className="my-1.5 grid gap-1.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <Button small icon={pv.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => preview.toggle({ src, title: m.name || t('anonymous') })}>
          {pv.is(src) ? t('pause') : t('listen')} <span className="num font-normal text-muted">{clock(m.length)}</span>
        </Button>
        {s.can('broadcast') && (
          <>
            <Button small busy={busy === 'airnow'} icon={<Radio className="size-4" />} onClick={() => void air('now')}>
              {t('play_it_now')}
            </Button>
            {desk.mixer?.state !== 'live' && (
              <IconButton label={t('after_this_track')} onClick={() => void air('next')}>
                <ListPlus className="size-4" />
              </IconButton>
            )}
          </>
        )}
      </div>
      {m.aired_at && <p className="text-note text-muted">{t('on_air_when', { when: ago(m.aired_at) })}</p>}
      {m.writing && <p className="text-note text-muted">{t('writing_down_what_it_says')}</p>}
    </div>
  )
}

export function Messages({ compact }: { compact?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const q = useMessages()
  const rows = q.data?.rows ?? []
  // Opening the page marks messages as read; they stay highlighted until you leave.
  const fresh = useRef(new Set<number>())
  for (const m of rows) if (!m.is_read) fresh.current.add(m.id)
  useEffect(() => {
    if (q.data?.unread) void api.post(s.base + '/messages/read').then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))
  }, [q.data?.unread]) // eslint-disable-line
  const log = !!useSheets().data?.days
  const on = s.overview?.station.enable_messages
  return (
    <Panel title={t('messages_from_listeners')} flush>
      {!rows.length ? (
        <Empty title={on ? t('no_messages') : t('messages_are_turned_off')}>{on ? t('when_someone_writes_from_the_public') : t('turn_them_on_in_the_station')}</Empty>
      ) : (
        <ul className={cx('overflow-y-auto', compact && 'max-h-[36rem]')}>
          {rows.map((m) => (
            <li key={m.id} className={cx('flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0', fresh.current.has(m.id) && 'bg-brand-soft/60')}>
              <div className="min-w-0 flex-1">
                <p className="text-sm">
                  <strong>{m.name || t('anonymous')}</strong> <span className="text-note text-muted">{ago(m.created_at)}</span>
                </p>
                {m.length > 0 && <Spoken m={m} />}
                {m.text && <p className="text-sm leading-relaxed break-words">{m.length > 0 ? t('quoted_text', { text: m.text }) : m.text}</p>}
              </div>
              {log && (
                <IconButton label={t(m.marked ? 'do_not_mark_it_any_more' : 'mark_it_for_who_comes_next')} aria-pressed={m.marked} onClick={() => void api.put(`${s.base}/messages/${m.id}/mark`, { marked: !m.marked }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))}>
                <Star className={cx('size-4', m.marked && 'fill-current text-amber')} />
              </IconButton>
              )}
              <IconButton label={t('delete_the_message')} onClick={() => void api.del(`${s.base}/messages/${m.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
