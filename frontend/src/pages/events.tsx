import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, ExternalLink, ImageIcon, MoreVertical, PartyPopper, Pencil, Plus, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { addDays, instant, isoDay, span, wall } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Event, Streamer } from '@/lib/types'
import { eventTime } from '@/public/events'
import { Art, Button, Empty, ErrorBox, Field, FilePick, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Select, Switch, Tag, Textarea, confirm, cx, toast, useAction, useForm } from '@/ui'
import { PosterDialog } from '@/ui/poster'

export function EventsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const now = useNow(60_000)
  const q = useQuery({ queryKey: [s.id, 'events'], refetchInterval: 60_000, queryFn: () => api.get<Event[]>(s.base + '/agenda') })
  const [edit, setEdit] = useState<Partial<Event> | null>(null)
  const [poster, setPoster] = useState('')
  const can = s.can('podcasts')
  const st = s.overview?.station
  const tz = st?.timezone
  const again = () => Promise.all([[s.id, 'events'], [s.id, 'calendar']].map((queryKey) => qc.invalidateQueries({ queryKey })))
  const fresh = (): Partial<Event> => {
    const day = isoDay(addDays(new Date(), 1))
    return { title: '', text: '', starts_at: instant(`${day}T21:00`, tz).toISOString(), ends_at: instant(`${day}T23:00`, tz).toISOString(), place: '', address: '', tickets: '', on_air: false, streamer_id: null, counted: true, remind: 1440, canceled: false, is_enabled: true }
  }
  const over = (x: Event) => Date.parse(x.ends_at) <= now
  const by = (a: Event, b: Event) => Date.parse(a.starts_at) - Date.parse(b.starts_at)
  const coming = (q.data ?? []).filter((x) => !over(x)).sort(by)
  const past = (q.data ?? []).filter(over).sort((a, b) => by(b, a))
  const card = (x: Event) => (
    <li key={x.id} className="flex gap-4 rounded-panel bg-surface p-4">
      <Art src={x.art} name={x.title} className={cx('size-24 rounded-ctl sm:size-28', x.canceled && 'opacity-50')} />
      <div className="grid min-w-0 flex-1 content-start gap-1">
        <div className="flex items-start gap-2">
          <p className="min-w-0 flex-1 text-lg leading-tight font-bold break-words">{x.title}</p>
          <Menu
            label={t('actions_for_name', { name: x.title })}
            icon={<MoreVertical className="size-4" />}
            items={[
              can && { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
              can && { label: t('duplicate'), icon: <Copy />, onClick: () => setEdit({ ...x, id: undefined, canceled: false, ...(over(x) && { starts_at: later(x.starts_at, x, tz), ends_at: later(x.ends_at, x, tz) }) }) },
              { label: t('poster'), icon: <ImageIcon />, onClick: () => setPoster(`event-${x.id}`) },
              !!st?.enable_public_page && x.is_enabled && { label: t('open_its_page'), icon: <ExternalLink />, onClick: () => void window.open(`/${st.short_name}/event/${x.id}`, '_blank', 'noopener') },
              can && {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name_question', { name: x.title }), body: t('its_page_and_its_reminders_go_away'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/agenda/${x.id}`).then(again), t('event_deleted'))
                },
              },
            ]}
          />
        </div>
        <p className="text-sm font-semibold first-letter:uppercase">{eventTime(x, tz)}</p>
        {(x.place || x.address) && <p className="truncate text-sm text-muted">{x.place || x.address}</p>}
        <span className="mt-1 flex flex-wrap gap-1.5">
          {x.canceled && <Tag tone="amber">{t('event_canceled')}</Tag>}
          {!x.is_enabled && <Tag>{t('hidden')}</Tag>}
          {x.on_air && <Tag>{t('event_on_air')}</Tag>}
          {(x.counted || x.going > 0) && <Tag tone={x.going ? 'brand' : 'neutral'}>{over(x) ? plural(x.going, 'n_were_coming') : plural(x.going, 'n_will_be_there')}</Tag>}
          {x.followers > 0 && <Tag tone="brand">{plural(x.followers, 'n_want_the_reminder')}</Tag>}
        </span>
      </div>
    </li>
  )
  return (
    <Page
      title={t('events')}
      intro={t('nights_concerts_and_special_shows')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(fresh())}>
            {t('new_event')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {st && !st.enable_public_page && !!coming.length && <Notice>{t('the_public_page_is_off_events')}</Notice>}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_events_yet')} icon={<PartyPopper />}>
            {t('add_the_first_event')}
          </Empty>
        </Panel>
      ) : (
        <>
          <section className="grid gap-3">
            <h2 className="text-lg font-bold">{t('coming_events')}</h2>
            {coming.length ? <ul className="grid gap-4 lg:grid-cols-2">{coming.map(card)}</ul> : <p className="text-sm text-muted">{t('no_events_coming')}</p>}
          </section>
          {!!past.length && (
            <section className="grid gap-3">
              <h2 className="text-lg font-bold">{t('past_events')}</h2>
              <p className="-mt-2 text-sm text-muted">{t('only_you_see_these')}</p>
              <ul className="grid gap-4 lg:grid-cols-2">{past.map(card)}</ul>
            </section>
          )}
        </>
      )}
      {poster && <PosterDialog k={poster} onClose={() => setPoster('')} />}
      {edit && <EventForm x={edit} onClose={() => setEdit(null)} onSaved={again} />}
    </Page>
  )
}

/** The same weekday and the same time, in the first week to come. */
function later(at: string, x: Event, tz?: string) {
  const weeks = Math.ceil((Date.now() - Date.parse(x.starts_at)) / (7 * 86_400_000))
  const [day, time] = wall(new Date(at), tz).split('T')
  return instant(`${isoDay(addDays(new Date(day + 'T12:00'), weeks * 7))}T${time}`, tz).toISOString()
}

function EventForm({ x, onClose, onSaved }: { x: Partial<Event>; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  const [pic, setPic] = useState<File | null>(null)
  const tz = s.overview?.station.timezone
  const staff = s.can('streamers')
  const djs = useQuery({ queryKey: [s.id, 'streamers'], enabled: !!f.v.on_air, queryFn: () => api.get<Streamer[]>(s.base + '/streamers') }).data ?? []
  const when = (k: 'starts_at' | 'ends_at') => ({
    value: f.v[k] ? wall(new Date(f.v[k]!), tz) : '',
    onChange: (e: { target: { value: string } }) => {
      if (!e.target.value) return
      const at = instant(e.target.value, tz)
      if (k === 'starts_at') f.set('ends_at', new Date(+at + Date.parse(f.v.ends_at!) - Date.parse(f.v.starts_at!)).toISOString()) // it lasts as long as before
      f.set(k, at.toISOString())
    },
  })
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.title! }) : t('new_event')}
      action={x.id ? t('save') : t('create_the_event')}
      onClose={onClose}
      onSubmit={async () => {
        const r = x.id ? await api.put(`${s.base}/agenda/${x.id}`, f.v) : await api.post(s.base + '/agenda', f.v)
        const copied = !x.id && x.art_updated_at ? await fetch(here(x.art!)).then((y) => y.blob()) : null // the picture of the one it was duplicated from
        if (pic || copied) await api.upload(`${s.base}/agenda/${r.id}/art`, pic ?? new File([copied!], 'event.jpg')).catch((e) => toast(e.message, 'error'))
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('title')}>
        <Input autoFocus required maxLength={120} {...f.text('title')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('event_starts')}>
          <Input type="datetime-local" required {...when('starts_at')} />
        </Field>
        <Field label={t('event_ends')}>
          <Input type="datetime-local" required {...when('ends_at')} />
        </Field>
      </div>
      <Field label={t('event_place')} help={t('event_place_help')}>
        <Input maxLength={120} {...f.text('place')} />
      </Field>
      <Field label={t('address')}>
        <Input maxLength={250} {...f.text('address')} />
      </Field>
      <Field label={t('description')}>
        <Textarea rows={5} maxLength={5000} {...f.text('text')} />
      </Field>
      <div className="grid justify-items-start gap-1.5">
        <span className="text-sm font-semibold">{t('picture')}</span>
        <FilePick accept="image/*" onFiles={(l) => setPic(l[0])}>
          <Upload className="size-4" />
          {pic ? pic.name : t('choose_a_picture')}
        </FilePick>
      </div>
      <Field label={t('link_for_the_tickets')} help={t('link_for_the_tickets_help')}>
        <Input type="url" maxLength={1000} placeholder="https://" {...f.text('tickets')} />
      </Field>
      <Switch {...f.flag('on_air')} label={t('it_goes_on_air')} help={t('it_goes_on_air_help')} />
      {f.v.on_air && !!djs.length && (staff || !!f.v.streamer_id) && (
        <Field label={t('who_is_live')} help={t('who_is_live_help')}>
          <Select disabled={!staff} value={f.v.streamer_id ?? ''} onChange={(e) => f.set('streamer_id', Number(e.target.value) || null)}>
            <option value="">{t('nobody_in_particular')}</option>
            {djs.map((d) => (
              <option key={d.id} value={d.id}>
                {d.display_name || d.username}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <Switch {...f.flag('counted')} label={t('people_can_say_they_will_be_there')} help={t('people_can_say_they_will_be_there_help')} />
      <Field label={t('reminder_on_the_phone')} help={t('reminder_on_the_phone_help')}>
        <Select value={f.v.remind ?? 0} onChange={(e) => f.set('remind', Number(e.target.value))}>
          <option value={0}>{t('no_reminder')}</option>
          {[60, 180, 1440, 2880, 10080].map((n) => (
            <option key={n} value={n}>
              {t('time_before', { time: span(n * 60) })}
            </option>
          ))}
        </Select>
      </Field>
      {x.id && <Switch {...f.flag('canceled')} label={t('the_event_is_canceled')} help={t('the_event_is_canceled_help')} />}
      <Switch {...f.flag('is_enabled')} label={t('visible_on_the_public_page')} />
    </FormDialog>
  )
}
