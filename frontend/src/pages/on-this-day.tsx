import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BellRing, CalendarDays, Ear, EyeOff, Heart, ListEnd, ListPlus, MessageSquareQuote, Music, Play, Podcast, Scissors, Sparkles, Volume2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { lang, plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, date, dateTime, fromHhmm, hhmm, hour, listed, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Panel, Switch, toast, useAction, useForm } from '@/ui'
import { VoicePick, firstVoice, useVoices } from '@/ui/voice-pick'

interface Moment {
  key: string
  kind: 'clip' | 'talk' | 'episode' | 'loved' | 'first'
  at: string
  title: string
  who: string
  guests: string[]
  text: string
  from: number
  to: number
  session?: number
  podcast?: number
  media_id: number | null
  hearts?: number
  aired_at: string | null
}
interface PastDay {
  date: string
  years: number
  months: number
  near: boolean
  moments: Moment[]
  shows: { id: number; who: string; at: string; length: number; status: string; progress: number; error: string }[]
  kept: number
  listeners: number
  peak_at: string | null
  peak: string
}
interface Morning {
  is_on: boolean
  time: number
  voice: string
  speed: number
}
interface Past {
  date: string
  days: PastDay[]
  morning: Morning
  hears: boolean
}
type When = 'now' | 'next' | 'queue' | ''

const icons = { clip: Scissors, talk: MessageSquareQuote, episode: Podcast, loved: Heart, first: Music }
const isSong = (m: Moment) => m.kind === 'loved' || m.kind === 'first'
/** A day as it is written, wherever who reads is. */
const long = (d: string) => date(d + 'T12:00:00Z', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' })

/** What was on air on the same day of the years before, ready to be played again. */
export function OnThisDayPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [day, setDay] = useState('')
  const [modal, setModal] = useState(false)
  const key = [s.id, 'on-this-day', day]
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Past>(`${s.base}/on-this-day${qs({ date: day })}`), refetchInterval: (q) => (q.state.data?.days.some((d) => d.shows.some((x) => !['none', 'error'].includes(x.status))) ? 4000 : false) })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'on-this-day'] })
  const x = q.data
  return (
    <Page
      title={t('on_this_day')}
      intro={t('on_this_day_intro')}
      actions={
        <>
          <Input type="date" aria-label={t('another_day')} className="w-auto" value={day || x?.date || ''} onChange={(e) => setDay(e.target.value)} />
          <Button icon={<BellRing className="size-4" />} disabled={!x} onClick={() => setModal(true)}>
            {t('message_and_voice')}
          </Button>
        </>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={() => void q.refetch()} />}
      {!x ? (
        !q.error && <Loading />
      ) : !x.days.length ? (
        <Panel>
          <Empty icon={<CalendarDays />} title={t('nothing_on_this_day')}>
            {t('nothing_on_this_day_help')}
          </Empty>
        </Panel>
      ) : (
        x.days.map((d) => (
          <Panel key={d.date} title={`${d.years ? plural(d.years, 'n_years_ago') : plural(d.months, 'n_months_ago')} · ${long(d.date)}`} flush>
            <div className="grid gap-1 px-5 pb-2 text-note text-muted empty:hidden">
              {d.near && <p>{t('nothing_on_that_very_day')}</p>}
              {d.listeners > 1 && d.peak_at && <p>{t('most_listeners_of_the_day', { n: d.listeners, time: hour(d.peak_at, s.overview?.station.timezone), title: d.peak })}</p>}
              {!!d.kept && <p>{plural(d.kept, 'n_shows_are_not_offered')}</p>}
            </div>
            <ul tabIndex={-1} className="outline-none">
              {d.moments.map((m) => (
                <Row key={m.key} m={m} d={d} again={again} />
              ))}
              {d.shows.map((r) => (
                <Blank key={r.id} r={r} hears={x.hears} again={again} />
              ))}
            </ul>
          </Panel>
        ))
      )}
      {modal && x && <MorningForm x={x.morning} onClose={() => setModal(false)} onSaved={again} />}
    </Page>
  )
}

function Row({ m, d, again }: { m: Moment; d: PastDay; again: () => unknown }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [ask, setAsk] = useState<{ when: When } | null>(null)
  const tz = s.overview?.station.timezone
  const Icon = icons[m.kind]
  const send = async (when: When, title: string) => {
    await api.post(`${s.base}/on-this-day/play`, { date: d.date, key: m.key, title, when })
    toast({ now: t('on_air_in_a_moment'), next: t('itll_be_next'), queue: t('added_to_the_queue_sentence'), '': t('it_is_in_the_folder_on_this_day') }[when])
    void qc.invalidateQueries({ queryKey: [s.id, 'queue'] })
    await again()
  }
  // What was said needs a name for who reads the schedule: it is asked once, before it is cut.
  const play = (when: When) => (m.title || m.media_id ? run('play', () => send(when, m.title)) : setAsk({ when }))
  const what = { clip: t('a_short_video_of_that_day'), talk: '', episode: t('it_came_out_that_day'), loved: plural(m.hearts ?? 0, 'n_hearts_that_day'), first: t('on_air_for_the_first_time') }[m.kind]
  return (
    <li className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
      <Icon className="mt-1 size-4 shrink-0 text-muted" />
      <div className="grid min-w-0 flex-1 gap-1">
        {m.title && <p className="font-bold wrap-anywhere">{isSong(m) && m.who ? `${m.who} – ${m.title}` : m.title}</p>}
        {m.text && <blockquote className="max-w-[72ch] text-sm leading-relaxed wrap-anywhere">“{m.text}”</blockquote>}
        <p className="text-note text-muted">
          {[what, isSong(m) ? '' : m.who, m.guests.length && t('together_with_names', { names: listed(m.guests) }), m.kind !== 'episode' && hour(m.at, tz), !isSong(m) && clock(m.to - m.from)].filter(Boolean).join(' · ')}
        </p>
        {m.aired_at && <p className="text-note text-muted">{t('played_again_on', { when: dateTime(m.aired_at, tz) })}</p>}
        <div className="mt-1 flex flex-wrap items-center gap-2">
          {s.can('broadcast') && (
            <Menu
              label={t('play_it_again')}
              button={
                <>
                  <Play className="size-4" /> {busy === 'play' ? t('it_is_getting_ready') : t('play_it_again')}
                </>
              }
              items={[
                { label: t('after_this_track'), icon: <ListPlus />, disabled: !!busy, onClick: () => void play('next') },
                { label: t('at_the_end_of_the_queue'), icon: <ListEnd />, disabled: !!busy, onClick: () => void play('queue') },
                { label: t('play_it_now'), icon: <Play />, disabled: !!busy, onClick: () => void play('now') },
                !isSong(m) && s.can('media') && { label: t('only_keep_it_in_the_music'), icon: <Music />, disabled: !!busy, onClick: () => void play('') },
              ]}
            />
          )}
          <Hear m={m} d={d} />
          {m.session && (
            <LinkButton small to={s.link(`shows/recordings/${m.session}/words`)} icon={<Scissors className="size-4" />}>
              {t('hear_the_whole_show')}
            </LinkButton>
          )}
        </div>
      </div>
      <IconButton label={t('do_not_offer_it_again')} disabled={!!busy} onClick={(e) => {
        const list = e.currentTarget.closest('ul') // the row goes away: who uses the keyboard goes on from the others
        void run('hide', () => api.post(`${s.base}/on-this-day/hide`, { date: d.date, key: m.key }).then(again)).then(() => list?.focus({ preventScroll: true }))
      }}>
        <EyeOff className="size-4" />
      </IconButton>
      {ask && <NameForm m={m} when={ask.when} onClose={() => setAsk(null)} send={send} />}
    </li>
  )
}

function NameForm({ m, when, onClose, send }: { m: Moment; when: When; onClose: () => void; send: (when: When, title: string) => Promise<unknown> }) {
  const [title, setTitle] = useState('')
  return (
    <FormDialog open title={t('name_this_moment')} action={when ? t('play_it_again') : t('save')} onClose={onClose} onSubmit={() => send(when, title).then(onClose)}>
      <blockquote className="text-sm leading-relaxed text-muted">“{m.text}”</blockquote>
      <Field label={t('title')} help={t('listeners_read_it_while_it_is_on_air')}>
        <Input autoFocus required maxLength={150} value={title} onChange={(e) => setTitle(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

/** It takes the place of the button that was pressed. */
const focus = (e: HTMLElement | null) => e?.focus({ preventScroll: true })

/** As it will go on air, with the voice before it. */
function Hear({ m, d }: { m: Moment; d: PastDay }) {
  const s = useStation()
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => () => void (url.startsWith('blob:') && URL.revokeObjectURL(url)), [url])
  const hear = async () => {
    if (isSong(m)) return setUrl(`/api${s.base}/media/${m.media_id}/audio`)
    setBusy(true)
    try {
      const r = await fetch(`/api${s.base}/on-this-day/listen${qs({ date: d.date, key: m.key })}`, { headers: { 'X-Language': lang } })
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || t('something_went_wrong'))
      setUrl(URL.createObjectURL(await r.blob()))
    } catch (e: any) {
      toast(e.message, 'error')
    }
    setBusy(false)
  }
  return url ? (
    <audio ref={focus} src={url} controls autoPlay className="h-10 w-full max-w-sm" />
  ) : (
    <Button small busy={busy} icon={<Volume2 className="size-4" />} onClick={() => void hear()}>
      {t('listen')}
    </Button>
  )
}

/** A show of that day whose words nobody has written down yet. */
function Blank({ r, hears, again }: { r: PastDay['shows'][number]; hears: boolean; again: () => unknown }) {
  const s = useStation()
  const { run, busy } = useAction()
  const at = !['none', 'error'].includes(r.status)
  return (
    <li className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
      <Ear className="mt-1 size-4 shrink-0 text-muted" />
      <div className="grid min-w-0 flex-1 gap-1">
        <p className="font-bold wrap-anywhere">{r.who || t('a_live_show')}</p>
        <p className="num text-note text-muted">{`${hour(r.at, s.overview?.station.timezone)} · ${span(r.length)}`}</p>
        {r.error && <Notice tone="lamp">{r.error}</Notice>}
        <div className="mt-1 flex flex-wrap items-center gap-2">
          {hears && (
            <Button small busy={at || busy === 'w'} icon={<Sparkles className="size-4" />} onClick={() => void run('w', () => api.post(`${s.base}/broadcasts/${r.id}/transcript`, {}).then(again))}>
              {at ? (r.status === 'listening' ? t('listening_to_it_percent', { n: Math.round(r.progress * 100) }) : t('it_waits_its_turn')) : t('find_its_best_moments')}
            </Button>
          )}
          <LinkButton small to={s.link(`shows/recordings/${r.id}/words`)} icon={<Scissors className="size-4" />}>
            {t('hear_the_whole_show')}
          </LinkButton>
        </div>
      </div>
    </li>
  )
}

function MorningForm({ x, onClose, onSaved }: { x: Morning; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const voices = useVoices().data
  const f = useForm(x)
  const [speaks, setSpeaks] = useState(!!x.voice)
  useEffect(() => {
    if (!f.v.voice && voices) f.set('voice', firstVoice(voices))
  }, [!!voices]) // eslint-disable-line
  return (
    <FormDialog open size="lg" title={t('message_and_voice')} onClose={onClose} onSubmit={() => api.put(`${s.base}/on-this-day/morning`, { ...f.v, voice: speaks ? f.v.voice : '' }).then(onSaved).then(onClose)}>
      <Switch {...f.flag('is_on')} label={t('a_message_in_the_morning')} help={t('a_message_in_the_morning_help')} />
      {f.v.is_on && (
        <Field label={t('time')} className="max-w-40">
          <Input type="time" required value={hhmm(f.v.time)} onChange={(e) => f.set('time', fromHhmm(e.target.value))} />
        </Field>
      )}
      <Switch checked={speaks} onChange={setSpeaks} label={t('a_voice_says_when_it_was')} help={t('a_voice_says_when_it_was_help')} />
      {speaks && <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />}
    </FormDialog>
  )
}
