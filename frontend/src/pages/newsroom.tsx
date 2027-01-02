import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, CalendarClock, Clock, ListPlus, Mic, MoreVertical, Newspaper, Pencil, Play, Plus, Power, Rss, Square, Trash2, Volume2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { lang, plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { addDays, clock, dayShort, fromHhmm, hhmm, hour, instant, isoDay, showHhmm, wall } from '@/lib/format'
import { Recorder, forgetTake, newKey, soundOf, takesOf } from '@/lib/pieces'
import { useNow, useStation } from '@/lib/station'
import { Button, Choice, Dialog, Empty, ErrorBox, Field, Fold, FormDialog, IconButton, Input, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Tag, Textarea, confirm, cx, toast, useAction, useForm } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { Meter as Level } from '@/ui/console'
import { MediaField } from '@/ui/media-field'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { Sorting, useSorted } from '@/ui/sort'
import { VoicePick, firstVoice, useVoices, voiceName } from '@/ui/voice-pick'
import { Feeds } from './announcements'

interface News {
  id: number
  text: string
  expires_at: string | null
  source: string
  origin: string
  by_name: string
  updated_at: string
}
interface Cast {
  id: number
  name: string
  times: number[]
  days: number[]
  most: number
  opening: string
  closing: string
  voice: string
  speed: number
  intro_id: number | null
  bed_id: number | null
  only_people: boolean
  sharp: boolean
  is_enabled: boolean
  take: { for: string; by: string; length: number } | null
  last_at: string | null
  last_note: string
  next: string | null
  news: News[]
  opening_now: string
  closing_now: string
  taken: '' | 'ok' | 'changed'
  missing: number
}
interface Room {
  news: News[]
  casts: Cast[]
  feeds: string[]
}
interface Headline {
  key: string
  title: string
  more: string
  site: string
  at: string
}

/** About how long a voice takes to read a text. */
const aloud = (s: string) => s.length / 14
const over = (x: News) => !!x.expires_at && +new Date(x.expires_at) <= Date.now()

/** The news of the station, and the times when a voice reads them. */
export function NewsroomPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'newsroom'], queryFn: () => api.get<Room>(s.base + '/newsroom'), refetchInterval: 60_000 })
  const again = useCallback(() => qc.invalidateQueries({ queryKey: [s.id, 'newsroom'] }), [s.id]) // eslint-disable-line
  const [edit, setEdit] = useState<Partial<News> | null>(null)
  const d = q.data
  const good = d?.news.filter((x) => !over(x)) ?? []
  const gone = d?.news.filter(over) ?? []
  const move = (from: number, to: number) => {
    const l = [...good]
    l.splice(to, 0, ...l.splice(from, 1))
    qc.setQueryData<Room>([s.id, 'newsroom'], (o) => o && { ...o, news: [...l, ...gone] })
    void run('order', () => api.put(s.base + '/newsroom/order', { ids: l.map((x) => x.id) }).then(again))
  }
  const remove = async (x: News) => {
    if (await confirm({ title: t('delete_this_news'), body: x.text, action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/newsroom/news/${x.id}`).then(again))
  }
  const write = (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ text: '' })}>
      {t('write_a_news_button')}
    </Button>
  )
  return (
    <Page title={t('newsroom')} intro={t('newsroom_intro')} actions={write}>
      {q.error && <ErrorBox error={q.error} retry={() => void q.refetch()} />}
      {!d ? (
        !q.error && <Loading />
      ) : (
        <>
          <Casts room={d} again={again} />
          <Panel title={t('the_news_in_order')} flush>
            {good.length ? (
              <Sorting ids={good.map((x) => x.id)} onMove={move}>
                <ul>
                  {good.map((x) => (
                    <Row key={x.id} x={x} tz={tz} edit={() => setEdit(x)} remove={() => void remove(x)} />
                  ))}
                </ul>
              </Sorting>
            ) : (
              <Empty icon={<Newspaper />} title={t('no_news_yet')} action={write}>
                {t('no_news_yet_help')}
              </Empty>
            )}
          </Panel>
          {!!gone.length && (
            <Fold title={t('expired_news')} note={String(gone.length)}>
              <ul className="grid gap-1">
                {gone.map((x) => (
                  <li key={x.id} className="flex items-center gap-2 border-b border-line/60 py-2 last:border-0">
                    <span className="min-w-0 flex-1 text-sm text-muted">{x.text}</span>
                    <Button small onClick={() => setEdit({ ...x, expires_at: undefined })}>
                      {t('use_it_again')}
                    </Button>
                    <IconButton label={t('delete')} onClick={() => void remove(x)}>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </li>
                ))}
              </ul>
            </Fold>
          )}
          <Outside feeds={d.feeds} again={again} take={(h) => setEdit({ text: [h.title, h.more.startsWith(h.title.replace(/[.…]$/, '')) ? '' : h.more].filter(Boolean).join(' '), source: h.site, origin: h.key })} />
        </>
      )}
      {edit && <NewsForm x={edit} onClose={() => setEdit(null)} onSaved={again} />}
    </Page>
  )
}

function Row({ x, tz, edit, remove }: { x: News; tz?: string; edit: () => void; remove: () => void }) {
  const { ref, style, moving, grip } = useSorted(x.id, t('move_title', { title: x.text.slice(0, 40) }))
  return (
    <li ref={ref} style={style} className={cx('flex items-start gap-3 border-b border-line/60 bg-surface px-5 py-3 last:border-0', moving && 'relative z-10 shadow-lg')}>
      {grip}
      <div className="min-w-0 flex-1 py-1.5">
        <p className="max-w-[70ch] text-sm leading-relaxed wrap-anywhere">{x.text}</p>
        <p className="mt-1 text-note text-muted">{[x.expires_at ? t('until_time', { time: `${dayShort(x.expires_at, tz)} ${hour(x.expires_at, tz)}` }) : t('without_an_end'), clock(aloud(x.text)), x.source, x.by_name].filter(Boolean).join(' · ')}</p>
      </div>
      <IconButton label={t('edit')} onClick={edit}>
        <Pencil className="size-4" />
      </IconButton>
      <IconButton label={t('delete')} onClick={remove}>
        <Trash2 className="size-4" />
      </IconButton>
    </li>
  )
}

type Until = 'today' | 'tomorrow' | 'week' | 'never' | 'then'
/** The last minute of a day, n days from now, on the clock of the station. */
const endOf = (n: number, tz?: string) => instant(isoDay(addDays(new Date(wall(new Date(), tz)), n)) + 'T23:59', tz)

function NewsForm({ x, onClose, onSaved }: { x: Partial<News>; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const [text, setText] = useState(x.text ?? '')
  const [until, setUntil] = useState<Until>(x.expires_at ? 'then' : x.expires_at === null ? 'never' : 'tomorrow')
  const [then, setThen] = useState(wall(x.expires_at ? new Date(x.expires_at) : endOf(2, tz), tz))
  return (
    <FormDialog
      open
      title={x.id ? t('edit_the_news') : t('write_a_news_button')}
      action={x.origin && !x.id ? t('add_to_the_newsroom') : t('save')}
      onClose={onClose}
      onSubmit={async () => {
        const at = { today: () => endOf(0, tz), tomorrow: () => endOf(1, tz), week: () => endOf(7, tz), never: () => null, then: () => instant(then, tz) }[until]()
        const body = { text, expires_at: at?.toISOString() ?? null, source: x.source ?? '', origin: x.origin ?? '' }
        await (x.id ? api.put(`${s.base}/newsroom/news/${x.id}`, body) : api.post(s.base + '/newsroom/news', body))
        await onSaved()
        onClose()
      }}
    >
      {x.origin && !x.id && <Notice>{t('read_it_before_it_goes_on_air', { site: x.source ?? '' })}</Notice>}
      <Field label={t('what_is_read')} help={t('about_time_aloud', { time: clock(aloud(text)) })}>
        <Textarea autoFocus required rows={5} maxLength={600} value={text} onChange={(e) => setText(e.target.value)} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('until_when_it_holds')}>
          <Select value={until} onChange={(e) => setUntil(e.target.value as Until)}>
            <option value="today">{t('all_of_today')}</option>
            <option value="tomorrow">{t('until_tomorrow_night')}</option>
            <option value="week">{t('for_a_week')}</option>
            <option value="never">{t('until_i_take_it_away')}</option>
            <option value="then">{t('until_a_moment_i_choose')}</option>
          </Select>
        </Field>
        {until === 'then' && (
          <Field label={t('day_and_time')}>
            <Input type="datetime-local" required value={then} onChange={(e) => setThen(e.target.value)} />
          </Field>
        )}
      </div>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- when they are read

function Casts({ room, again }: { room: Room; again: () => unknown }) {
  const s = useStation()
  const qc = useQueryClient()
  const voices = useVoices().data
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const [edit, setEdit] = useState<Partial<Cast> | null>(null)
  const [reading, setReading] = useState<Cast | null>(null)
  const can = s.can('playlists')
  const sending = useTakes(room.casts, again)
  const air = (x: Cast, when: string, done: string) => run('air' + x.id, () => api.post(`${s.base}/newscasts/${x.id}/play?when=${when}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'queue'] })), done)
  const add = can && (
    <Button icon={<CalendarClock className="size-4" />} onClick={() => setEdit({ name: '', times: [1230], days: [], most: 5, opening: '', closing: '', voice: '', speed: 1, only_people: false, sharp: false, is_enabled: true })}>
      {t('new_newscast')}
    </Button>
  )
  return (
    <Panel title={t('when_they_are_read')} actions={!!room.casts.length && add} flush>
      {voices && !voices.on && room.casts.some((x) => !x.only_people) && (
        <div className="px-5 pb-4">
          <BotsOff text={t('the_voice_lives_in_the_bots_container')} />
        </div>
      )}
      {!room.casts.length ? (
        <Empty icon={<Clock />} title={t('nobody_reads_them_yet')} action={add}>
          {t('nobody_reads_them_yet_help')}
        </Empty>
      ) : (
        <ul>
          {room.casts.map((x) => (
            <li key={x.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
              <div className="grid min-w-0 flex-1 gap-1">
                <p className="flex flex-wrap items-center gap-2 font-bold">
                  {x.name}
                  {!x.is_enabled && <Tag>{t('off')}</Tag>}
                </p>
                <p className="text-sm text-muted">{[x.times.map(showHhmm).join(', '), x.days.length ? slotText({ days: x.days, start_time: 0, end_time: 2359, start_date: '', end_date: '', loop_once: false } as never).split(',')[0] : t('every_day')].join(' · ')}</p>
                {x.next && (
                  <p className="text-sm">
                    {t('next_newscast', { when: `${dayShort(x.next, tz)} ${hour(x.next, tz)}` })}
                    {' · ' + plural(x.news.length, 'n_news')}
                    {!!x.news.length && ` · ${clock(x.taken === 'ok' && x.take ? x.take.length : aloud([x.opening_now, ...x.news.map((n) => n.text), x.closing_now].join(' ')) + x.news.length * 0.55)}`}
                  </p>
                )}
                <p className="flex items-center gap-1.5 text-note text-muted [&_svg]:size-3.5">
                  {x.taken === 'ok' ? <Mic /> : <Volume2 />}
                  {sending === x.id ? t('the_recording_is_leaving') : x.taken === 'ok' && x.take ? t('read_by_name', { name: x.take.by }) : x.only_people ? t('nobody_has_recorded_it_yet') : voiceName(x.voice, voices?.voices)}
                </p>
                {x.taken === 'changed' && <Notice tone="amber">{x.only_people ? t('the_news_changed_record_again') : t('the_news_changed_the_voice_reads')}</Notice>}
                {x.taken === 'ok' && !!x.missing && <p className="text-note text-amber">{plural(x.missing, 'n_news_came_after_the_recording')}</p>}
                {x.last_note && x.last_at && <p className="text-note text-muted">{`${dayShort(x.last_at, tz)} ${hour(x.last_at, tz)}: ${x.last_note}`}</p>}
                <div className="mt-2 flex flex-wrap gap-2">
                  {x.next && (
                    <Button small variant={x.only_people && x.taken !== 'ok' ? 'primary' : undefined} disabled={!x.news.length || sending === x.id} icon={<Mic className="size-4" />} onClick={() => setReading(x)}>
                      {x.taken === 'ok' ? t('record_again') : t('read_it_yourself')}
                    </Button>
                  )}
                  <Hear x={x} off={!x.news.length || (x.taken !== 'ok' && (x.only_people || !voices?.on))} />
                </div>
              </div>
              <Menu
                label={t('actions_for_name', { name: x.name })}
                icon={<MoreVertical className="size-4" />}
                items={[
                  s.can('broadcast') && { label: t('play_it_now'), icon: <Play />, disabled: busy === 'air' + x.id, onClick: () => void air(x, 'now', t('on_air_in_a_moment')) },
                  s.can('broadcast') && { label: t('after_this_track'), icon: <ListPlus />, disabled: busy === 'air' + x.id, onClick: () => void air(x, 'next', t('itll_be_next')) },
                  x.taken === 'ok' && { label: t('throw_the_recording_away'), icon: <MicOffIcon />, onClick: () => void run('t', () => api.del(`${s.base}/newscasts/${x.id}/take`).then(again)) },
                  can && { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                  can && { label: x.is_enabled ? t('turn_off') : t('turn_on'), icon: <Power />, onClick: () => void run('o', () => api.put(`${s.base}/newscasts/${x.id}`, { is_enabled: !x.is_enabled }).then(again)) },
                  can && {
                    label: t('delete'),
                    icon: <Trash2 />,
                    danger: true,
                    onClick: async () => {
                      if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_news_stay_in_the_newsroom'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/newscasts/${x.id}`).then(again))
                    },
                  },
                ]}
              />
            </li>
          ))}
        </ul>
      )}
      {edit && <CastForm x={edit} onClose={() => setEdit(null)} onSaved={again} />}
      {reading && <Prompter x={reading} onClose={() => setReading(null)} onDone={again} />}
    </Panel>
  )
}
const MicOffIcon = Ban

/** The next newscast, as it will go on air. */
function Hear({ x, off }: { x: Cast; off: boolean }) {
  const s = useStation()
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => () => void (url && URL.revokeObjectURL(url)), [url])
  const hear = async () => {
    setBusy(true)
    try {
      const r = await fetch(`/api${s.base}/newscasts/${x.id}/listen`, { headers: { 'X-Language': lang } })
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || t('something_went_wrong'))
      setUrl(URL.createObjectURL(await r.blob()))
    } catch (e: any) {
      toast(e.message, 'error')
    }
    setBusy(false)
  }
  return (
    <>
      <Button small disabled={off} busy={busy} icon={<Volume2 className="size-4" />} onClick={() => void hear()}>
        {t('hear_how_it_sounds')}
      </Button>
      {url && <audio src={url} controls autoPlay className="h-10 w-full max-w-sm" />}
    </>
  )
}

function CastForm({ x, onClose, onSaved }: { x: Partial<Cast>; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const voices = useVoices().data
  const f = useForm(x)
  useEffect(() => {
    if (f.v.voice || !voices) return
    f.setV((o) => ({ ...o, voice: firstVoice(voices), opening: o.id ? o.opening : t('newscast_opening'), closing: o.id ? o.closing : t('newscast_closing') }))
  }, [!!voices]) // eslint-disable-line
  const times = f.v.times ?? []
  const say = (k: 'opening' | 'closing', label: string) => (
    <Field label={label} help={k === 'opening' ? t('station_time_and_day_are_filled_in') : undefined}>
      <Textarea rows={2} maxLength={300} {...f.text(k)} />
    </Field>
  )
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_newscast')}
      action={x.id ? t('save') : t('add')}
      onClose={onClose}
      onSubmit={async () => {
        await (x.id ? api.put(`${s.base}/newscasts/${x.id}`, f.v) : api.post(s.base + '/newscasts', f.v))
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required maxLength={80} placeholder={t('the_news_at_noon')} {...f.text('name')} />
      </Field>
      <div className="grid gap-3">
        <span className="text-sm font-semibold">{t('when')}</span>
        <ul className="flex flex-wrap items-center gap-2">
          {times.map((x, i) => (
            <li key={i} className="flex items-center">
              <Input type="time" required aria-label={t('time')} className="w-32" value={hhmm(x)} onChange={(e) => f.set('times', times.with(i, fromHhmm(e.target.value)))} />
              {times.length > 1 && (
                <IconButton label={`${t('remove')}: ${showHhmm(x)}`} onClick={() => f.set('times', times.toSpliced(i, 1))}>
                  <Trash2 className="size-4" />
                </IconButton>
              )}
            </li>
          ))}
          <li>
            <Button small icon={<Plus className="size-4" />} onClick={() => f.set('times', [...times, ((times.at(-1) ?? 700) + 100) % 2400])}>
              {t('another_time')}
            </Button>
          </li>
        </ul>
        <DayButtons days={f.v.days ?? []} onChange={(d) => f.set('days', d)} />
        <Switch {...f.flag('sharp')} label={t('on_the_dot')} help={t('on_the_dot_help')} />
      </div>
      <Choice
        name="reader"
        value={f.v.only_people ? 'people' : 'voice'}
        onChange={(v) => f.set('only_people', v === 'people')}
        options={[
          { value: 'voice', label: t('the_voice_unless_somebody_records'), help: t('the_voice_unless_somebody_records_help') },
          { value: 'people', label: t('only_a_person_reads_them'), help: t('only_a_person_reads_them_help') },
        ]}
      />
      {!f.v.only_people && <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />}
      <Field label={t('how_many_news_at_most')} className="max-w-60">
        <NumberInput required min={1} max={20} {...f.num('most')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        {say('opening', t('before_the_news'))}
        {say('closing', t('after_the_news'))}
      </div>
      <Fold title={t('jingle_and_music')} open={!!(x.intro_id || x.bed_id)}>
        <div className="grid gap-4 sm:grid-cols-2">
          <MediaField label={t('a_jingle_before')} help={t('without_it_the_voice_starts_by_itself')} value={f.v.intro_id} onChange={(id) => f.set('intro_id', id)} />
          <MediaField label={t('music_under_the_voice')} help={t('it_is_lowered_and_ends_with_it')} value={f.v.bed_id} onChange={(id) => f.set('bed_id', id)} />
        </div>
      </Fold>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- with your own voice

/** What was recorded on this device leaves as soon as it can, also after the page was closed. In the store of the voices a newscast has its number below zero. */
function useTakes(casts: Cast[], again: () => unknown) {
  const s = useStation()
  const [sending, setSending] = useState(0)
  const busy = useRef(false)
  const ids = casts.map((x) => x.id).join()
  const now = useNow(5000)
  useEffect(() => {
    if (busy.current) return
    busy.current = true
    void (async () => {
      for (const id of ids.split(',').map(Number).filter(Boolean))
        for (const x of await takesOf(-id)) {
          setSending(id)
          try {
            const sound = await soundOf(x)
            if (sound.size) await api.upload(`${s.base}/newscasts/${id}/take${x.after}`, sound)
            await forgetTake(x.key)
            await again()
            toast(t('your_voice_is_ready_to_go_on_air'))
          } catch (e: any) {
            if (!(e.status >= 400 && e.status < 500) || e.status === 401 || e.status === 429) return // the line is down: it is still here
            toast(e.message, 'error')
            await forgetTake(x.key)
          }
        }
    })().finally(() => {
      busy.current = false
      setSending(0)
    })
  }, [ids, now]) // eslint-disable-line
  return sending
}

/** The news in big letters, and the button to record while reading them. */
function Prompter({ x, onClose, onDone }: { x: Cast; onClose: () => void; onDone: () => unknown }) {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const [rec, setRec] = useState<Recorder | null>(null)
  const live = useRef<Recorder | null>(null)
  const key = useRef(newKey())
  const now = useNow(200)
  const fixed = useRef(x).current // what is on the screen does not change under the eyes of who reads
  useAwake(true)
  useEffect(() => () => void live.current?.stop(), [])
  const start = async () => {
    try {
      const r = await Recorder.start({ key: key.current, show: -fixed.id, after: qs({ for: fixed.next, news: fixed.news.map((n) => `${n.id}@${n.updated_at}`).join() }) })
      live.current = r
      setRec(r)
    } catch {
      toast(t('the_microphone_isnt_available_or_permission'), 'error')
    }
  }
  const stop = async (keep: boolean) => {
    live.current = null
    await rec!.stop()
    if (!keep) {
      await forgetTake(key.current)
      key.current = newKey()
      return setRec(null)
    }
    onClose()
    await onDone()
  }
  return (
    <Dialog
      open
      size="xl"
      title={`${fixed.name}, ${dayShort(fixed.next!, tz)} ${hour(fixed.next!, tz)}`}
      onClose={() => void (rec ? stop(false).then(onClose) : onClose())}
      footer={
        <div className={cx('grid w-full gap-3 rounded-panel', rec && 'bg-[#8f1d15] p-3 text-white')}>
          {rec && <Level get={rec.level} label={t('microphone_level')} />}
          <div className="flex gap-2">
            <button type="button" data-then onClick={() => void (rec ? stop(true) : start())} className={cx('flex min-h-14 flex-1 items-center justify-center gap-3 rounded-panel font-extrabold', rec ? 'bg-white text-[#8f1d15]' : 'bg-[#d32f25] text-white hover:brightness-110')}>
              {rec ? <Square className="size-5" /> : <Mic className="size-5" />}
              {rec ? t('stop_time', { time: clock((now - rec.since) / 1000) }) : t('start_recording')}
            </button>
            {rec && (
              <button type="button" className="min-h-14 rounded-panel px-4 font-semibold underline" onClick={() => void stop(false)}>
                {t('start_over')}
              </button>
            )}
          </div>
        </div>
      }
    >
      <div tabIndex={0} className="mx-auto grid max-w-[36ch] gap-7 py-2 text-[clamp(1.35rem,5.5vw,2rem)] leading-snug font-semibold">
        {fixed.opening_now && <p className="text-muted">{fixed.opening_now}</p>}
        {fixed.news.map((n) => (
          <p key={n.id}>{n.text}</p>
        ))}
        {fixed.closing_now && <p className="text-muted">{fixed.closing_now}</p>}
      </div>
    </Dialog>
  )
}

// ---------------------------------------------------------------- what other sites say

function Outside({ feeds, again, take }: { feeds: string[]; again: () => unknown; take: (h: Headline) => void }) {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const qc = useQueryClient()
  const { run } = useAction()
  const [sites, setSites] = useState(false)
  const [all, setAll] = useState(false)
  const q = useQuery({ queryKey: [s.id, 'newsroom', 'outside', feeds.join()], enabled: !!feeds.length, staleTime: 60_000, queryFn: () => api.get<Headline[]>(s.base + '/newsroom/outside') })
  const list = q.data ?? []
  const change = s.can('playlists') && (
    <Button small={!!feeds.length} icon={<Rss className="size-4" />} onClick={() => setSites(true)}>
      {t('choose_the_sites')}
    </Button>
  )
  return (
    <Panel title={t('from_other_sites')} actions={!!feeds.length && change} flush>
      {!feeds.length ? (
        <Empty icon={<Rss />} title={t('no_sites_yet')} action={change}>
          {t('no_sites_yet_help')}
        </Empty>
      ) : !q.data ? (
        <div className="px-5 pb-4">{q.error ? <ErrorBox error={q.error} retry={() => void q.refetch()} /> : <Loading rows={2} />}</div>
      ) : !list.length ? (
        <p className="px-5 pb-5 text-sm text-muted">{t('nothing_new_from_the_sites')}</p>
      ) : (
        <>
          <ul>
            {list.slice(0, all ? undefined : 8).map((h) => (
              <li key={h.key} className="flex items-start gap-2 border-b border-line/60 px-5 py-3 last:border-0">
                <div className="min-w-0 flex-1 py-1.5">
                  <p className="text-sm font-semibold wrap-anywhere">{h.title}</p>
                  <p className="mt-0.5 text-note text-muted">{[h.site, +new Date(h.at) > 0 && hour(h.at, tz)].filter(Boolean).join(' · ')}</p>
                </div>
                <Button small icon={<Plus className="size-4" />} onClick={() => take(h)}>
                  {t('add')}
                </Button>
                <IconButton label={`${t('no_thanks')}: ${h.title}`} onClick={() => void run('no', () => api.post(`${s.base}/newsroom/outside/${h.key}/refuse`).then(() => qc.setQueryData<Headline[]>([s.id, 'newsroom', 'outside', feeds.join()], (l) => l?.filter((x) => x.key !== h.key))))}>
                  <Ban className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
          {!all && list.length > 8 && (
            <div className="px-5 py-3">
              <Button small onClick={() => setAll(true)}>
                {t('show_all_n', { n: list.length })}
              </Button>
            </div>
          )}
        </>
      )}
      {sites && <Sites feeds={feeds} onClose={() => setSites(false)} onSaved={again} />}
    </Panel>
  )
}

function Sites({ feeds, onClose, onSaved }: { feeds: string[]; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const [l, setL] = useState(feeds)
  return (
    <FormDialog
      open
      title={t('choose_the_sites')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(s.base + '/newsroom/feeds', { feeds: l })
        await onSaved()
        onClose()
      }}
    >
      <p className="text-sm">{t('the_headlines_are_only_offered')}</p>
      <Feeds value={l} onChange={setL} />
    </FormDialog>
  )
}
