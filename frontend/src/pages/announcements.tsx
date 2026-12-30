import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ListPlus, MapPin, MessageSquareQuote, MoreVertical, Pencil, Play, Plus, Trash2, Volume2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { lang, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, fromHhmm, hhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Announcement, Place, Voice } from '@/lib/types'
import { Button, CopyText, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, Notice, NumberInput, Page, Panel, Select, Switch, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { DayButtons, slotText } from '@/ui/schedule-editor'

const EMPTY: Partial<Announcement> = { name: '', minute: 0, days: [], start_time: 0, end_time: 0, voice: '', speed: 1, text: '', city: '', lat: 0, lon: 0, cities: [], is_enabled: true }
const WEATHER = /\{(degrees|sky)\}/
const language = (code: string) => {
  const name = new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  return name[0].toUpperCase() + name.slice(1)
}
const useVoices = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'voices'], refetchInterval: 15_000, queryFn: () => api.get<{ on: boolean; voices: Voice[] }>(s.base + '/voices') })
}

/** The pieces of a text that change every time, with the name people know them by. */
const pieces = () =>
  [
    ['{time}', t('the_time')],
    ['{day}', t('the_day_of_the_week')],
    ['{station}', t('the_name_of_the_station')],
    ['{degrees}', t('the_temperature')],
    ['{sky}', t('the_sky')],
    ['{city}', t('the_city')],
  ] as const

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
        <Notice>
          <p>{t('the_voice_lives_in_the_bots_container')}</p>
          <div className="my-2 w-fit max-w-full">
            <CopyText text="./openregia.sh bots on" />
          </div>
          <p>{t('the_first_time_it_downloads_300_mb')}</p>
        </Notice>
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
                  {said ? <p className="max-w-[70ch] text-sm leading-relaxed">{said[x.id] || t('nothing_without_the_weather')}</p> : <p className="text-sm">…</p>}
                  <p className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-note text-muted [&_svg]:size-3.5">
                    <span className="flex items-center gap-1.5">
                      <Volume2 /> {voices?.voices.find((v) => v.key === x.voice)?.name}
                    </span>
                    {WEATHER.test(x.text) && (
                      <span className="flex items-center gap-1.5">
                        <MapPin /> {cities(x)}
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
  const langs = useMemo(() => [...new Set(list.map((v) => v.lang))].map((c) => [c, language(c)] as const).sort((a, b) => a[1].localeCompare(b[1])), [list.length]) // eslint-disable-line
  const cur = list.find((v) => v.key === f.v.voice)
  useEffect(() => {
    if (f.v.voice || !list.length) return
    const mine = list.find((v) => v.lang.startsWith(lang.slice(0, 2))) ?? list.find((v) => v.lang.startsWith('en')) ?? list[0]
    f.setV((o) => ({ ...o, voice: mine.key, text: o.text || t('announcement_starting_text') }))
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
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('language')}>
          <Select value={cur?.lang ?? ''} onChange={(e) => f.set('voice', list.find((v) => v.lang === e.target.value)!.key)}>
            {langs.map(([c, n]) => (
              <option key={c} value={c}>
                {n}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('voice')} help={cur && !cur.ready ? t('the_first_time_it_downloads_size', { size: bytes(cur.size) }) : undefined}>
          <Select value={f.v.voice} onChange={(e) => f.set('voice', e.target.value)}>
            {list
              .filter((v) => v.lang === cur?.lang)
              .map((v) => (
                <option key={v.key} value={v.key}>
                  {v.name}
                </option>
              ))}
          </Select>
        </Field>
      </div>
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
