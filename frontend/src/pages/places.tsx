import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link2, MoreVertical, Pencil, Plus, Store, Trash2, Volume2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, date, fromHhmm, hhmm, hour, listed, showHhmm } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Announcement } from '@/lib/types'
import { Button, Checkbox, CopyText, Dialog, Empty, ErrorBox, Field, Fold, FormDialog, IconButton, Input, Loading, Menu, Notice, NumberInput, Page, Panel, Segmented, Select, Switch, Tag, Textarea, confirm, useAction, useForm } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { MediaField } from '@/ui/media-field'
import { PhoneLink } from '@/ui/qr'
import { DayButtons, slotText } from '@/ui/schedule-editor'
import { Listen, VoiceMarks, VoicePick, firstVoice, useVoices } from '@/ui/voice-pick'
import { PrivateLink } from './month'

interface Hours {
  days: number[] | null
  from: number
  to: number
}
interface Place {
  id: number
  name: string
  hours: Hours[]
  silent: number
  seen_at: string | null
  played_at: string | null
  link: string
  now: { state: 'on' | 'mute' | 'wait' | 'hand' | 'touch' | 'closed' | 'gone' | 'never'; devices: number; volume: number; said: { id: number; at: number } | null; open: boolean; until: string | null }
}
interface Say {
  id: number
  name: string
  is_enabled: boolean
  places: number[]
  what: 'text' | 'track' | 'announcement'
  text: string
  voice: string
  speed: number
  media_id: number | null
  says_id: number | null
  days: number[]
  at: number[]
  every: number
  from: number
  to: number
}
const NEW: Partial<Say> = { name: '', is_enabled: true, places: [], what: 'text', text: '', voice: '', speed: 1, media_id: null, says_id: null, days: [], at: [1200], every: 60, from: 900, to: 1900 }
const slot = (days: number[] | null, from: number, to: number) => slotText({ days: days ?? [], start_time: from, end_time: to, start_date: '', end_date: '', loop_once: false } as never)

/** The places where the radio plays by itself: a shop, a bar, a waiting room. */
export function PlacesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const can = s.can('profile')
  const q = useQuery({ queryKey: [s.id, 'shops'], refetchInterval: 15_000, queryFn: () => api.get<Place[]>(s.base + '/shops') })
  const says = useQuery({ queryKey: [s.id, 'shop-announcements'], queryFn: () => api.get<Say[]>(s.base + '/shop-announcements') }).data
  const [edit, setEdit] = useState<Partial<Place> | null>(null)
  const [link, setLink] = useState<number | null>(null)
  const [say, setSay] = useState<Partial<Say> | null>(null)
  const again = () => Promise.all(['shops', 'shop-announcements'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const shown = q.data?.find((p) => p.id === link)
  return (
    <Page
      title={t('shops_and_places')}
      intro={t('shops_and_places_intro')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ name: '', hours: [], silent: 15 })}>
            {t('new_place')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        !q.error && <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty
            title={t('no_places_yet')}
            icon={<Store />}
            action={
              can && (
                <Button variant="primary" onClick={() => setEdit({ name: '', hours: [], silent: 15 })}>
                  {t('new_place')}
                </Button>
              )
            }
          >
            {t('each_place_has_a_link_for_its_tablet')}
          </Empty>
        </Panel>
      ) : (
        <>
          <Panel title={t('places')} flush>
            <ul>
              {q.data.map((p) => (
                <li key={p.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
                  <div className="grid min-w-0 flex-1 gap-1">
                    <p className="flex flex-wrap items-center gap-2 font-bold wrap-anywhere">
                      {p.name} <State p={p} />
                    </p>
                    <p className="text-sm text-muted">{p.hours.length ? listed(p.hours.map((h) => slot(h.days, h.from, h.to))) : t('it_always_plays')}</p>
                    <Doing p={p} says={says} />
                  </div>
                  {can && (
                    <>
                      <Button small icon={<Link2 className="size-4" />} onClick={() => setLink(p.id)}>
                        {t('link')}
                      </Button>
                      <Menu
                        label={t('actions_for_name', { name: p.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(p) },
                          {
                            label: t('delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('delete_name_question', { name: p.name }), body: t('its_tablet_stops_playing'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/shops/${p.id}`).then(again), t('deleted'))
                            },
                          },
                        ]}
                      />
                    </>
                  )}
                </li>
              ))}
            </ul>
          </Panel>
          <Panel
            title={t('said_only_there')}
            flush={!!says?.length}
            actions={
              can && (
                <Button small icon={<Plus className="size-4" />} onClick={() => setSay(NEW)}>
                  {t('new_announcement')}
                </Button>
              )
            }
          >
            {!says?.length ? (
              <p className="max-w-[70ch] text-sm text-muted">{t('said_only_there_intro')}</p>
            ) : (
              <ul>
                {says.map((x) => (
                  <li key={x.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0">
                    <div className="grid min-w-0 flex-1 gap-0.5">
                      <p className="flex flex-wrap items-center gap-2 font-semibold wrap-anywhere">
                        {x.name} {!x.is_enabled && <Tag>{t('off')}</Tag>}
                      </p>
                      <p className="text-sm text-muted">{whenSaid(x)}</p>
                      <p className="text-note text-muted wrap-anywhere">{x.places.length ? listed(q.data.filter((p) => x.places.includes(p.id)).map((p) => p.name)) || t('its_place_is_gone') : t('in_all_the_places')}</p>
                    </div>
                    {can && (
                      <Menu
                        label={t('actions_for_name', { name: x.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setSay(x) },
                          { label: x.is_enabled ? t('turn_off') : t('turn_on'), icon: <Volume2 />, onClick: () => void run('t', () => api.put(`${s.base}/shop-announcements/${x.id}`, { is_enabled: !x.is_enabled }).then(again)) },
                          {
                            label: t('delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('delete_name_question', { name: x.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/shop-announcements/${x.id}`).then(again), t('announcement_deleted'))
                            },
                          },
                        ]}
                      />
                    )}
                  </li>
                ))}
              </ul>
            )}
          </Panel>
        </>
      )}
      <Notice tone="neutral">{t('music_in_a_shop_may_need_a_permit')}</Notice>
      {edit && (
        <PlaceForm
          x={edit}
          onClose={() => setEdit(null)}
          onSaved={async (p) => {
            await again()
            if (!edit.id) setLink(p.id)
          }}
        />
      )}
      {shown && <LinkDialog p={shown} onClose={() => setLink(null)} again={again} />}
      {say && q.data && <SayForm x={say} places={q.data} onClose={() => setSay(null)} onSaved={again} />}
    </Page>
  )
}

const whenSaid = (x: Say) => {
  const days = x.days.length ? x.days : []
  if (x.at.length) return slotText({ days, start_time: x.at[0], end_time: x.at[0], start_date: '', end_date: '', loop_once: false } as never) + (x.at.length > 1 ? ', ' + x.at.slice(1).map(showHhmm).join(', ') : '')
  const often = t('every_n_minutes_said', { n: x.every })
  return x.from === x.to && !days.length ? often : `${often} · ${slot(days, x.from === x.to ? 0 : x.from, x.from === x.to ? 2359 : x.to)}`
}

function State({ p }: { p: Place }) {
  const { state, open } = p.now
  if (state === 'on') return <Tag tone="ok">{t('it_plays_now')}</Tag>
  if (state === 'never') return <Tag>{t('not_opened_yet')}</Tag>
  if (!open || state === 'closed') return <Tag>{t('closed_now')}</Tag>
  if (state === 'gone') return <Tag tone="lamp">{t('silent')}</Tag>
  return <Tag tone="amber">{state === 'mute' ? t('volume_at_zero') : state === 'hand' ? t('stopped_there') : state === 'touch' ? t('waits_for_a_touch') : t('looks_for_the_sound')}</Tag>
}

function Doing({ p, says }: { p: Place; says?: Say[] }) {
  const { state, open, until, devices, volume, said } = p.now
  const tz = useStation().overview?.station.timezone // the hours of a place are those of the station
  const name = said && says?.find((x) => x.id === said.id)?.name
  const l = [
    state === 'never' ? t('open_its_link_on_the_tablet') : state === 'gone' && open ? t('its_tablet_does_not_answer') : state === 'touch' ? t('its_tablet_waits_for_a_touch') : '',
    state !== 'on' && p.played_at ? t('last_played_when', { when: ago(p.played_at) }) : '',
    state === 'on' && volume > 0 ? t('volume_n', { n: Math.round(volume * 100) }) : '',
    until && state !== 'never' ? (open ? t('until_time_today', { time: hour(until, tz) }) : Date.parse(until) - Date.now() < 20 * 3600_000 ? t('it_opens_at', { time: hour(until, tz) }) : t('closed_it_starts_again_at', { when: date(until, { weekday: 'long', hour: '2-digit', minute: '2-digit', timeZone: tz }) })) : '',
    devices > 1 ? t('open_on_n_devices', { n: devices }) : '',
    name ? t('last_said_name_at', { name, time: hour(said.at) }) : '',
  ].filter(Boolean)
  return l.length ? <p className="text-note text-muted">{l.join(' · ')}</p> : null
}

function PlaceForm({ x, onClose, onSaved }: { x: Partial<Place>; onClose: () => void; onSaved: (p: Place) => unknown }) {
  const s = useStation()
  const f = useForm({ name: x.name ?? '', hours: x.hours ?? [], silent: x.silent ?? 15 })
  const put = (i: number, h: Partial<Hours>) => f.set('hours', f.v.hours.map((o, k) => (k === i ? { ...o, ...h } : o)))
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_place')}
      action={x.id ? t('save') : t('add_the_place')}
      onClose={onClose}
      onSubmit={async () => {
        await onSaved(await (x.id ? api.put<Place>(`${s.base}/shops/${x.id}`, f.v) : api.post<Place>(s.base + '/shops', f.v)))
        onClose()
      }}
    >
      <Field label={t('name')} help={t('the_name_of_the_place_help')}>
        <Input autoFocus required maxLength={80} placeholder={t('for_example_a_place')} {...f.text('name')} />
      </Field>
      <div className="grid gap-3">
        <p className="text-sm font-semibold">{t('opening_hours')}</p>
        <p className="text-note text-muted">{t('opening_hours_help')}</p>
        {f.v.hours.map((h, i) => (
          <fieldset key={i} className="grid gap-3 rounded-ctl border border-line p-3">
            <legend className="sr-only">{t('time_slot_n', { n: i + 1 })}</legend>
            <div className="flex flex-wrap items-end gap-3">
              <Field label={t('from_time')} className="w-32">
                <Input type="time" required value={hhmm(h.from)} onChange={(e) => put(i, { from: fromHhmm(e.target.value) })} />
              </Field>
              <Field label={t('to_time')} className="w-32">
                <Input type="time" required value={hhmm(h.to)} onChange={(e) => put(i, { to: fromHhmm(e.target.value) })} />
              </Field>
              <IconButton type="button" label={t('remove_this_time_slot')} className="ml-auto" onClick={() => f.set('hours', f.v.hours.filter((_, k) => k !== i))}>
                <Trash2 className="size-4" />
              </IconButton>
            </div>
            <DayButtons days={h.days ?? []} onChange={(days) => put(i, { days })} />
          </fieldset>
        ))}
        <Button small className="justify-self-start" icon={<Plus className="size-4" />} disabled={f.v.hours.length >= 20} onClick={() => f.set('hours', [...f.v.hours, { days: [], from: 900, to: 1900 }])}>
          {t('add_hours')}
        </Button>
      </div>
      <Switch checked={f.v.silent > 0} onChange={(v) => f.set('silent', v ? 15 : 0)} label={t('tell_me_when_it_is_silent')} help={t('tell_me_when_it_is_silent_help')} />
      {f.v.silent > 0 && (
        <Field label={t('after')} className="max-w-48">
          <NumberInput required min={2} max={1440} unit={t('minutes')} {...f.num('silent')} />
        </Field>
      )}
    </FormDialog>
  )
}

function LinkDialog({ p, onClose, again }: { p: Place; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const { run } = useAction()
  const url = p.link && new URL(p.link, location.origin).href // without the address of the site in the settings, the one of this page
  const change = (on: boolean) => run('link', () => (on ? api.post(`${s.base}/shops/${p.id}/link`) : api.del(`${s.base}/shops/${p.id}/link`)).then(again))
  return (
    <Dialog open size="lg" title={t('the_link_of_name', { name: p.name })} onClose={onClose}>
      <div className="grid gap-5">
        {url && <PhoneLink url={url} label={t('open_it_on_the_tablet')} />}
        <PrivateLink help={t('the_link_of_a_place_help')} url={url} onMake={() => change(true)} onClose={() => change(false)} />
        {url && <Setup link={url} />}
      </div>
    </Dialog>
  )
}

/** How to make each kind of tablet start by itself. */
function Setup({ link }: { link: string }) {
  const edge = `msedge --kiosk ${link} --edge-kiosk-type=fullscreen --no-first-run --autoplay-policy=no-user-gesture-required`
  const list = (l: string[]) => (
    <ol className="grid list-decimal gap-1.5 pl-5 text-sm">
      {l.map((x) => (
        <li key={x}>{x}</li>
      ))}
    </ol>
  )
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{t('how_to_start_without_a_touch')}</p>
      <p className="text-sm text-muted">{t('browsers_want_one_touch')}</p>
      <Fold title="Android">{list([t('android_step_1'), t('android_step_2'), t('android_step_3')])}</Fold>
      <Fold title="iPad">{list([t('ipad_step_1'), t('ipad_step_2'), t('ipad_step_3'), t('ipad_step_4')])}</Fold>
      <Fold title="Windows">
        {list([t('windows_step_1'), t('windows_step_2')])}
        <CopyText text={edge} />
      </Fold>
    </div>
  )
}

const WORDS = () => [['{place}', t('the_name_of_the_place')], ['{time}', t('the_time')], ['{day}', t('the_day_of_the_week')], ['{station}', t('the_name_of_the_station')]] as const

function SayForm({ x, places, onClose, onSaved }: { x: Partial<Say>; places: Place[]; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const voices = useVoices().data
  const f = useForm({ ...(x as Say) })
  const [some, setSome] = useState(!!x.places?.length)
  const [often, setOften] = useState(!!x.id && !x.at?.length)
  const [area, setArea] = useState<HTMLTextAreaElement | null>(null)
  const own = useQuery({ queryKey: [s.id, 'announcements'], enabled: f.v.what === 'announcement', queryFn: () => api.get<Announcement[]>(s.base + '/announcements') }).data
  const voice = f.v.voice || (voices ? firstVoice(voices) : '')
  const body = { ...f.v, voice, at: often ? [] : f.v.at, every: often ? f.v.every : 0, places: some ? f.v.places : [] }
  const ready = f.v.what === 'text' ? !!f.v.text.trim() && !!voice : f.v.what === 'track' ? !!f.v.media_id : !!f.v.says_id
  const needs = f.v.what !== 'track'
  const add = (w: string) => {
    const v = f.v.text
    const [a, b] = area ? [area.selectionStart, area.selectionEnd] : [v.length, v.length]
    f.set('text', v.slice(0, a) + w + v.slice(b))
    requestAnimationFrame(() => (area?.focus(), area?.setSelectionRange(a + w.length, a + w.length)))
  }
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_announcement')}
      action={x.id ? t('save') : t('add_the_announcement')}
      onClose={onClose}
      onSubmit={async () => {
        await (x.id ? api.put(`${s.base}/shop-announcements/${x.id}`, body) : api.post(s.base + '/shop-announcements', body))
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required maxLength={80} placeholder={t('for_example_lunch')} {...f.text('name')} />
      </Field>
      <Segmented
        label={t('what_is_heard')}
        value={f.v.what}
        onChange={(v) => f.set('what', v)}
        options={[
          { value: 'text', label: t('a_text_read_aloud') },
          { value: 'track', label: t('a_recording') },
          { value: 'announcement', label: t('one_of_the_announcements') },
        ]}
      />
      {f.v.what === 'text' && (
        <>
          <div className="grid gap-2">
            <Field label={t('what_it_says')}>
              <Textarea ref={setArea} rows={3} required maxLength={600} {...f.text('text')} />
            </Field>
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-note text-muted">{t('add')}</span>
              {WORDS().map(([w, l]) => (
                <button key={w} type="button" className="min-h-8 rounded-full bg-sunken px-3 text-note font-semibold hover:bg-line" onClick={() => add(w)}>
                  {l}
                </button>
              ))}
            </div>
            <VoiceMarks voice={voice} area={{ current: area }} value={f.v.text} onChange={(v) => f.set('text', v)} />
          </div>
          <VoicePick value={voice} onChange={(k) => f.set('voice', k)} hear={f.v.text ? { ...f.v, voice } : undefined} />
        </>
      )}
      {f.v.what === 'track' && <MediaField label={t('the_recording')} help={t('at_most_n_minutes_long', { n: 3 })} value={f.v.media_id} onChange={(id) => f.set('media_id', id)} />}
      {f.v.what === 'announcement' &&
        (own && !own.length ? (
          <p className="text-sm text-muted">{t('there_are_no_announcements_to_choose')}</p>
        ) : (
          <Field label={t('announcement')} help={t('with_its_weather_and_its_news')}>
            <Select required value={f.v.says_id ?? ''} onChange={(e) => f.set('says_id', Number(e.target.value) || null)}>
              <option value="">{t('choose')}</option>
              {own?.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </Select>
          </Field>
        ))}
      {ready && needs && voices && !voices.on ? <BotsOff text={t('you_cannot_hear_it_yet')} /> : <Listen body={body} off={false} to="/shop-announcements/listen" key={f.v.what} />}
      <div className="grid gap-3">
        <span className="text-sm font-semibold">{t('when')}</span>
        <Segmented
          label={t('when')}
          value={often ? 'often' : 'at'}
          onChange={(v) => (setOften(v === 'often'), v === 'at' && !f.v.at.length && f.set('at', [1200]), v === 'often' && !f.v.every && f.set('every', 60))}
          options={[
            { value: 'at', label: t('at_these_hours') },
            { value: 'often', label: t('every_so_many_minutes') },
          ]}
        />
        {often ? (
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            <Field label={t('every')}>
              <NumberInput required min={5} max={1440} unit={t('minutes')} {...f.num('every')} />
            </Field>
            <Field label={t('from_time')}>
              <Input type="time" required value={hhmm(f.v.from)} onChange={(e) => f.set('from', fromHhmm(e.target.value))} />
            </Field>
            <Field label={t('to_time')}>
              <Input type="time" required value={hhmm(f.v.to)} onChange={(e) => f.set('to', fromHhmm(e.target.value))} />
            </Field>
          </div>
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            {f.v.at.map((h, i) => (
              <span key={i} className="flex items-center">
                <Input type="time" required aria-label={t('hour_n', { n: i + 1 })} className="w-32" value={hhmm(h)} onChange={(e) => f.set('at', f.v.at.map((o, k) => (k === i ? fromHhmm(e.target.value) : o)))} />
                {f.v.at.length > 1 && (
                  <IconButton type="button" label={t('remove') + ': ' + showHhmm(h)} onClick={() => f.set('at', f.v.at.filter((_, k) => k !== i))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                )}
              </span>
            ))}
            <Button small icon={<Plus className="size-4" />} disabled={f.v.at.length >= 60} onClick={() => f.set('at', [...f.v.at, Math.min(2300, (f.v.at.at(-1) ?? 1100) + 100)])}>
              {t('add_an_hour')}
            </Button>
          </div>
        )}
        <DayButtons days={f.v.days} onChange={(d) => f.set('days', d)} />
        <p className="text-note text-muted">{t('the_radio_goes_down_and_comes_back')}</p>
      </div>
      {places.length > 1 && (
        <div className="grid gap-2">
          <Switch checked={!some} onChange={(v) => setSome(!v)} label={t('in_all_the_places')} />
          {some && (
            <div className="grid gap-1 pl-1 sm:grid-cols-2">
              {places.map((p) => (
                <Checkbox key={p.id} label={p.name} checked={f.v.places.includes(p.id)} onChange={(on) => f.set('places', on ? [...f.v.places, p.id] : f.v.places.filter((i) => i !== p.id))} />
              ))}
            </div>
          )}
        </div>
      )}
      <p className="sr-only" aria-live="polite">
        {plural(f.v.places.length, 'n_places')}
      </p>
    </FormDialog>
  )
}
