import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ListPlus, MapPin, MessageSquareQuote, MoreVertical, Pencil, Play, Plus, Rss, Trash2, Volume2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { lang, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { fromHhmm, hhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Announcement, Place } from '@/lib/types'
import { Button, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, NumberInput, Page, Panel, Switch, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { HostPanel } from '@/ui/host'
import { MediaField } from '@/ui/media-field'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { VoicePick, firstVoice, useVoices } from '@/ui/voice-pick'

const EMPTY: Partial<Announcement> = { name: '', minute: 0, days: [], start_time: 0, end_time: 0, voice: '', speed: 1, text: '', city: '', lat: 0, lon: 0, cities: [], feeds: [], news_count: 3, news_more: false, is_enabled: true }
const WEATHER = /\{(degrees|sky)\}/

/** The pieces of a text that change every time, with the name people know them by. */
const pieces = () =>
  [
    ['{time}', t('the_time')],
    ['{day}', t('the_day_of_the_week')],
    ['{station}', t('the_name_of_the_station')],
    ['{degrees}', t('the_temperature')],
    ['{sky}', t('the_sky')],
    ['{city}', t('the_city')],
    ['{news}', t('the_news')],
  ] as const

const NEWS = (x: { text?: string }) => (x.text ?? '').includes('{news}')
const site = (u: string) => {
  try {
    return new URL(u).hostname.replace(/^www\./, '')
  } catch {
    return u
  }
}
const cities = (x: Announcement) => (x.cities ?? []).map((p) => p.name).join(', ')

/** What a synthetic voice says at its minute of the hour. */
export function AnnouncementsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'announcements'], queryFn: () => api.get<Announcement[]>(s.base + '/announcements') })
  const voices = useVoices().data
  const said = useQuery({ queryKey: [s.id, 'announcements', 'now'], refetchInterval: 60_000, queryFn: () => api.get<Record<number, string>>(s.base + '/announcements/now') }).data
  const [edit, setEdit] = useState<Partial<Announcement> | null>(null)
  const can = s.can('playlists')
  const again = () => Promise.all(['announcements', 'queue'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const air = (x: Announcement, when: string, done: string) => run('air' + x.id, () => api.post(`${s.base}/announcements/${x.id}/play?when=${when}`).then(again), done)
  return (
    <Page
      title={t('announcements')}
      intro={t('announcements_intro')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
            {t('new_announcement')}
          </Button>
        )
      }
    >
      {voices && !voices.on && (
        <BotsOff text={t('the_voice_lives_in_the_bots_container')} />
      )}
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_announcements_yet')} icon={<MessageSquareQuote />}>
            {t('for_example_the_time_and_the_weather')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul>
            {q.data.map((x) => (
              <li key={x.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
                <div className="grid min-w-0 flex-1 gap-1">
                  <p className="flex flex-wrap items-center gap-2 font-bold">
                    {x.name}
                    {!x.is_enabled && <Tag>{t('off')}</Tag>}
                  </p>
                  <p className="text-sm text-muted">{when(x)}</p>
                  <p className="mt-1 text-note text-muted">{t('right_now_it_would_say')}</p>
                  {said ? <p className="max-w-[70ch] text-sm leading-relaxed">{said[x.id] || (NEWS(x) ? t('there_is_no_news_right_now') : t('nothing_without_the_weather'))}</p> : <p className="text-sm">…</p>}
                  <p className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-note text-muted [&_svg]:size-3.5">
                    <span className="flex items-center gap-1.5">
                      <Volume2 /> {voices?.voices.find((v) => v.key === x.voice)?.name}
                    </span>
                    {WEATHER.test(x.text) && (
                      <span className="flex items-center gap-1.5">
                        <MapPin /> {cities(x)}
                      </span>
                    )}
                    {NEWS(x) && (
                      <span className="flex items-center gap-1.5">
                        <Rss /> {(x.feeds ?? []).map(site).join(', ')}
                      </span>
                    )}
                  </p>
                  {s.can('broadcast') && (
                    <Button small className="mt-2 justify-self-start" busy={busy === 'air' + x.id} icon={<Play className="size-4" />} onClick={() => void air(x, 'now', t('on_air_in_a_moment'))}>
                      {t('play_it_now')}
                    </Button>
                  )}
                </div>
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                      s.can('broadcast') && { label: t('after_this_track'), icon: <ListPlus />, onClick: () => void air(x, 'next', t('itll_be_next')) },
                      { label: x.is_enabled ? t('turn_off') : t('turn_on'), icon: <Volume2 />, onClick: () => void run('t', () => api.put(`${s.base}/announcements/${x.id}`, { is_enabled: !x.is_enabled }).then(again)) },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_voice_will_not_say_it_anymore'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/announcements/${x.id}`).then(again), t('announcement_deleted'))
                        },
                      },
                    ]}
                  />
                )}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      <HostPanel />
      <p className="text-note text-muted">
        {t('voices_and_weather_come_from')}{' '}
        <a className="underline" href="https://github.com/rhasspy/piper" target="_blank" rel="noreferrer">
          Piper
        </a>
        ,{' '}
        <a className="underline" href="https://www.met.no/en" target="_blank" rel="noreferrer">
          MET Norway
        </a>
        ,{' '}
        <a className="underline" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">
          OpenStreetMap
        </a>
      </p>
      {edit && <AnnouncementForm x={edit} onClose={() => setEdit(null)} onSaved={again} />}
    </Page>
  )
}

const allDay = (x: { start_time: number; end_time: number }) => x.start_time === x.end_time
const when = (x: Announcement) => {
  const at = t('every_hour_at_minute', { minute: String(x.minute).padStart(2, '0') })
  if (allDay(x) && !x.days?.length) return at
  return `${at}, ${slotText({ ...x, ...(allDay(x) && { start_time: 0, end_time: 2359 }), start_date: '', end_date: '', loop_once: false } as never)}`
}

function AnnouncementForm({ x, onClose, onSaved }: { x: Partial<Announcement>; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const voices = useVoices().data
  const f = useForm(x)
  const area = useRef<HTMLTextAreaElement>(null)
  const list = voices?.voices ?? []
  useEffect(() => {
    if (f.v.voice || !list.length) return
    f.setV((o) => ({ ...o, voice: firstVoice(list).key, text: o.text || t('announcement_starting_text') }))
  }, [list.length]) // eslint-disable-line
  const put = (word: string) => {
    const e = area.current
    const v = f.v.text ?? ''
    const [a, b] = e ? [e.selectionStart, e.selectionEnd] : [v.length, v.length]
    f.set('text', v.slice(0, a) + word + v.slice(b))
    requestAnimationFrame(() => {
      e?.focus()
      e?.setSelectionRange(a + word.length, a + word.length)
    })
  }
  const weather = WEATHER.test(f.v.text ?? '') || (f.v.text ?? '').includes('{city}')
  const all = allDay(f.v as Announcement)
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_announcement')}
      action={x.id ? t('save') : t('add_the_announcement')}
      onClose={onClose}
      onSubmit={async () => {
        await (x.id ? api.put(`${s.base}/announcements/${x.id}`, f.v) : api.post(s.base + '/announcements', f.v))
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required placeholder={t('time_and_weather')} {...f.text('name')} />
      </Field>
      <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />
      <div className="grid gap-2">
        <Field label={t('what_it_says')}>
          <Textarea ref={area} rows={4} required maxLength={600} {...f.text('text')} />
        </Field>
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-note text-muted">{t('add')}</span>
          {pieces().map(([w, l]) => (
            <button key={w} type="button" className="min-h-8 rounded-full bg-sunken px-3 text-note font-semibold hover:bg-line" onClick={() => put(w)}>
              {l}
            </button>
          ))}
        </div>
      </div>
      {weather && <Cities value={f.v.cities ?? []} onChange={(l) => f.setV((o) => ({ ...o, cities: l, city: l[0]?.name ?? '', lat: l[0]?.lat ?? 0, lon: l[0]?.lon ?? 0 }))} />}
      {NEWS(f.v) && (
        <>
          <Feeds value={f.v.feeds ?? []} onChange={(l) => f.set('feeds', l)} />
          <div className="grid items-start gap-4 sm:grid-cols-2">
            <Field label={t('how_many_stories')}>
              <NumberInput required min={1} max={10} {...f.num('news_count')} />
            </Field>
            <Switch {...f.flag('news_more')} label={t('the_first_lines_too')} help={t('not_only_the_headlines')} />
          </div>
        </>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <MediaField label={t('a_jingle_before')} help={t('without_it_the_voice_starts_by_itself')} value={f.v.intro_id} onChange={(id) => f.set('intro_id', id)} />
        <MediaField label={t('music_under_the_voice')} help={t('it_is_lowered_and_ends_with_it')} value={f.v.bed_id} onChange={(id) => f.set('bed_id', id)} />
      </div>
      <Listen body={f.v} off={!voices?.on || !f.v.text || !f.v.voice} />
      <div className="grid gap-3">
        <span className="text-sm font-semibold">{t('when')}</span>
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <Field label={t('minute_of_the_hour')}>
            <NumberInput required min={0} max={59} {...f.num('minute')} />
          </Field>
          {!all && (
            <>
              <Field label={t('from_time')}>
                <Input type="time" required value={hhmm(f.v.start_time ?? 0)} onChange={(e) => f.set('start_time', fromHhmm(e.target.value))} />
              </Field>
              <Field label={t('to_time')}>
                <Input type="time" required value={hhmm(f.v.end_time ?? 0)} onChange={(e) => f.set('end_time', fromHhmm(e.target.value))} />
              </Field>
            </>
          )}
        </div>
        <Switch checked={all} onChange={(v) => f.setV((o) => ({ ...o, start_time: v ? 0 : 700, end_time: v ? 0 : 2300 }))} label={t('at_any_time_of_the_day')} />
        <DayButtons days={f.v.days ?? []} onChange={(d) => f.set('days', d)} />
        <p className="text-note text-muted">{t('it_waits_for_the_end_of_the_track')}</p>
      </div>
      <Switch {...f.flag('is_enabled')} label={t('active')} />
    </FormDialog>
  )
}

/** The sites the news comes from: each is tried as soon as it is written. */
function Feeds({ value, onChange }: { value: string[]; onChange: (l: string[]) => void }) {
  const s = useStation()
  const [url, setUrl] = useState('')
  const { run, busy } = useAction()
  const [last, setLast] = useState<string[]>([])
  const add = () =>
    run('feed', async () => {
      const u = /^https?:/.test(url.trim()) ? url.trim() : 'https://' + url.trim()
      const l = await api.get<{ title: string }[]>(`${s.base}/feed${qs({ url: u })}`)
      setLast(l.slice(0, 3).map((x) => x.title))
      if (!value.includes(u)) onChange([...value, u])
      setUrl('')
    })
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{t('where_the_news_comes_from')}</p>
      {!!value.length && (
        <ul className="rounded-ctl border border-line">
          {value.map((u) => (
            <li key={u} className="flex min-h-12 items-center gap-2 border-b border-line/60 py-1 pr-1.5 pl-3 last:border-0">
              <Rss className="size-4 shrink-0 text-muted" />
              <span className="min-w-0 flex-1 truncate text-sm font-semibold" title={u}>
                {site(u)}
              </span>
              <IconButton label={t('remove') + ': ' + site(u)} onClick={() => onChange(value.filter((x) => x !== u))}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      {!!last.length && (
        <ul className="grid gap-0.5 text-note text-muted">
          {last.map((x) => (
            <li key={x} className="truncate">
              {x}
            </li>
          ))}
        </ul>
      )}
      {value.length < 5 && (
        <div className="flex items-start gap-2">
          <Input inputMode="url" aria-label={t('address_of_the_feed')} placeholder="https://example.com/rss" value={url} onChange={(e) => setUrl(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), url.trim() && void add())} />
          <Button busy={busy === 'feed'} disabled={!url.trim()} onClick={() => void add()}>
            {t('add')}
          </Button>
        </div>
      )}
      <p className="text-note leading-snug text-muted">{t('almost_every_news_site_has_one')}</p>
    </div>
  )
}

/** Hears it as it would be now, before it goes on air. */
function Listen({ body, off }: { body: Partial<Announcement>; off: boolean }) {
  const s = useStation()
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => () => void (url && URL.revokeObjectURL(url)), [url])
  return (
    <div className="flex flex-wrap items-center gap-3">
      <button
        type="button"
        className={btn('soft')}
        disabled={off || busy}
        onClick={async () => {
          setBusy(true)
          try {
            const r = await fetch(`/api${s.base}/announcements/listen`, { method: 'POST', headers: { 'X-OpenRegia': '1', 'X-Language': lang, 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
            if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || t('something_went_wrong'))
            setUrl(URL.createObjectURL(await r.blob()))
          } catch (e: any) {
            toast(e.message, 'error')
          }
          setBusy(false)
        }}
      >
        <Volume2 className="size-4" />
        {busy ? t('the_voice_is_reading') : t('hear_how_it_sounds')}
      </button>
      {url && <audio src={url} controls autoPlay className="h-10 max-w-full" />}
      {off && (
        <div className="w-full">
          <BotsOff text={t('you_cannot_hear_it_yet')} />
        </div>
      )}
    </div>
  )
}

/** The cities of the weather: each can be changed or taken away, and others added. */
function Cities({ value, onChange }: { value: Place[]; onChange: (l: Place[]) => void }) {
  const [at, setAt] = useState<number | null>(null) // the one being changed. After the last: a new one
  const open = at ?? (value.length ? null : 0)
  const find = (i: number) => (
    <FindCity
      label={value[i] ? t('in_place_of_city', { city: value[i].name }) : t('type_the_name_of_the_city')}
      onPick={(p) => {
        onChange(value[i] ? value.map((o, k) => (k === i ? p : o)) : [...value, p])
        setAt(null)
      }}
      onClose={value.length ? () => setAt(null) : undefined}
    />
  )
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{t('cities_for_the_weather')}</p>
      {!!value.length && (
        <ul className="rounded-ctl border border-line">
          {value.map((p, i) => (
            <li key={`${p.lat},${p.lon}`} className="border-b border-line/60 last:border-0">
              {open === i ? (
                <div className="p-2">{find(i)}</div>
              ) : (
                <div className="flex min-h-12 items-center gap-2 py-1 pr-1.5 pl-3">
                  <MapPin className="size-4 shrink-0 text-muted" />
                  <span className="min-w-0 flex-1 truncate text-sm font-semibold" title={p.full || undefined}>
                    {p.name}
                  </span>
                  <IconButton label={t('edit') + ': ' + p.name} onClick={() => setAt(i)}>
                    <Pencil className="size-4" />
                  </IconButton>
                  <IconButton label={t('remove') + ': ' + p.name} onClick={() => (onChange(value.filter((_, k) => k !== i)), setAt(null))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {open === value.length ? (
        find(value.length)
      ) : (
        value.length < 5 && (
          <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setAt(value.length)}>
            {t('add_a_city')}
          </Button>
        )
      )}
      {value.length > 1 && <p className="text-note text-muted">{t('the_weather_is_said_for_each_city')}</p>}
    </div>
  )
}

function FindCity({ label, onPick, onClose }: { label: string; onPick: (p: Place) => void; onClose?: () => void }) {
  const s = useStation()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const id = setTimeout(() => setQ(text.trim()), 500)
    return () => clearTimeout(id)
  }, [text])
  const r = useQuery({ queryKey: ['places', q], enabled: q.length > 1, staleTime: Infinity, retry: false, queryFn: () => api.get<Place[]>(`${s.base}/places${qs({ q })}`) })
  return (
    <div className="grid gap-2">
      <div className="flex items-start gap-2">
        <div className="grid min-w-0 flex-1 gap-1.5">
          <Input type="search" autoFocus={!!onClose} aria-label={label} placeholder={label} value={text} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()} />
          {r.error && <p className="text-note text-bad">{r.error.message}</p>}
        </div>
        {onClose && <Button onClick={onClose}>{t('cancel')}</Button>}
      </div>
      {q.length > 1 && r.data && (
        <ul className="rounded-ctl border border-line">
          {r.data.map((p) => (
            <li key={`${p.lat},${p.lon}`} className="border-b border-line/60 last:border-0">
              <button
                type="button"
                className="flex w-full items-center gap-2 px-3 py-2.5 text-left text-sm hover:bg-sunken"
                onClick={() => {
                  onPick(p)
                  setText('')
                }}
              >
                <MapPin className="size-4 shrink-0 text-muted" />
                {p.full}
              </button>
            </li>
          ))}
          {!r.data.length && <li className="px-3 py-2.5 text-sm text-muted">{t('no_city_with_this_name')}</li>}
        </ul>
      )}
    </div>
  )
}
