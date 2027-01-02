import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, BellRing, Coffee, Copy, ListOrdered, MessageSquareText, MoreVertical, Music, Pencil, Play, Plus, Save, Smartphone, Trash2, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { api } from '@/lib/api'
import { newId } from '@/lib/tab'
import { clock, dayShort, hour, instant, wall } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Rundown, RundownItem, ShowPage } from '@/lib/types'
import { Button, Dialog, Empty, ErrorBox, Field, IconButton, Input, LinkButton, Loading, Menu, Page, Panel, Select, Tag, Textarea, confirm, cx, useAction } from '@/ui'
import { PhoneLink } from '@/ui/qr'
import { WritingHere, useShared } from '@/ui/same-page'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

export const itemIcons: Record<RundownItem['kind'], ReactNode> = { talk: <MessageSquareText />, track: <Music />, guest: <Users />, jingle: <BellRing />, break: <Coffee /> }
const kinds = () => ({ talk: t('talk'), track: t('track'), guest: t('guest'), jingle: t('jingle'), break: t('a_break') })
const total = (l: RundownItem[]) => l.reduce((n, x) => n + x.seconds, 0)
/** How long a text takes to be read aloud: about 150 words a minute. */
const reading = (text: string) => Math.round((text.trim() ? text.trim().split(/\s+/).length : 0) / 2.5)

export function RundownsPage() {
  const s = useStation()
  const nav = useNavigate()
  const { run } = useAction()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'rundowns'], queryFn: () => api.get<Rundown[]>(s.base + '/rundowns') })
  const add = (from?: Rundown) =>
    run('new', async () => {
      const r = await api.post<Rundown>(s.base + '/rundowns', from ? { name: t('copy_of_name', { name: from.name }), show_id: from.show_id, items: from.items.map((x) => ({ ...x, took: 0 })) } : { name: t('my_show') })
      void nav(s.link('rundowns/' + r.id))
    })
  const make = (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => void add()}>
      {t('new_rundown')}
    </Button>
  )
  return (
    <Page title={t('rundowns')} intro={t('write_what_happens_in_the_show')} actions={make}>
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty icon={<ListOrdered />} title={t('no_rundowns_yet')} action={make}>
            {t('texts_times_and_tracks_in_order')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul>
            {q.data.map((x) => (
              <li key={x.id} className="flex items-center gap-3 border-b border-line/60 px-5 py-3 last:border-0">
                <Link to={s.link('rundowns/' + x.id)} className="min-w-0 flex-1">
                  <span className="block truncate font-semibold">{x.name}</span>
                  <span className="block truncate text-note text-muted">
                    {plural(x.items.length, 'n_items')}, {clock(total(x.items))}
                    {x.starts_at && `, ${dayShort(x.starts_at, tz)} ${hour(x.starts_at, tz)}`}
                  </span>
                </Link>
                {x.started_at && <Tag tone="lamp">{t('in_progress')}</Tag>}
                <Menu
                  label={t('actions_for_name', { name: x.name })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('edit'), icon: <Pencil />, onClick: () => void nav(s.link('rundowns/' + x.id)) },
                    { label: t('duplicate'), icon: <Copy />, onClick: () => void add(x) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/rundowns/${x.id}`).then(() => q.refetch()))
                      },
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        </Panel>
      )}
    </Page>
  )
}

/** Minutes and seconds in one field: 3:30, 3.30 or just 3. */
function Time({ value, onChange, disabled }: { value: number; onChange: (n: number) => void; disabled?: boolean }) {
  const [text, setText] = useState(clock(value))
  useEffect(() => setText(clock(value)), [value])
  return (
    <Input
      disabled={disabled}
      inputMode="numeric"
      className="num text-right"
      value={text}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => {
        const p = text.split(/[:.,']/).map((x) => Number(x) || 0)
        const n = p.length === 1 ? p[0] * 60 : p.reduce((a, b) => a * 60 + b, 0)
        onChange(n)
        setText(clock(n))
      }}
    />
  )
}

export function RundownPage() {
  const s = useStation()
  const qc = useQueryClient()
  const id = useParams().id
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'rundowns', id], queryFn: () => api.get<Rundown>(`${s.base}/rundowns/${id}`) })
  const shows = useQuery({ queryKey: [s.id, 'shows'], queryFn: () => api.get<ShowPage[]>(s.base + '/shows') }).data ?? []
  const [v, setV] = useState<Rundown | null>(null)
  const [dirty, setDirty] = useState(false)
  const [open, setOpen] = useState('') // by name: the others may put something above it
  const [phone, setPhone] = useState(false)
  const [songs, setSongs] = useState(false)
  useEffect(() => {
    if (q.data) setV((o) => (o?.id === q.data!.id ? o : q.data!))
  }, [q.data])
  const g = useShared<Rundown>({
    kind: 'rundowns',
    row: q.data,
    v,
    set: setV,
    on: open,
    fields: { name: [t('name')], show_id: [t('show_of_the_radio'), (n) => shows.find((x) => x.id === n)?.name ?? '?'], starts_at: [t('starts_at'), (x) => `${dayShort(x, tz)} ${hour(x, tz)}`], kind: [t('kind'), (k: RundownItem['kind']) => kinds()[k]], title: [t('title')], seconds: [t('lasts'), clock], text: [t('text_to_read')] },
  })
  useLeave(dirty)
  if (!v)
    return q.error ? (
      <Page title={t('rundown')} actions={<LinkButton to={s.link('rundowns')}>{t('all_the_rundowns')}</LinkButton>}>
        <ErrorBox error={q.error} retry={q.refetch} />
      </Page>
    ) : (
      <Loading />
    )
  const set = (o: Partial<Rundown>) => {
    setV({ ...v, ...o })
    setDirty(true)
  }
  const put = (i: number, o: Partial<RundownItem>) => set({ items: v.items.map((x, k) => (k === i ? { ...x, ...o } : x)) })
  const add = (x: Partial<RundownItem>) => {
    const id = newId()
    set({ items: [...v.items, { id, kind: 'talk', title: '', text: '', seconds: 60, media_id: 0, took: 0, ...x }] })
    setOpen(id)
  }
  const move = (i: number, d: number) => {
    const l = [...v.items]
    ;[l[i], l[i + d]] = [l[i + d], l[i]]
    set({ items: l })
  }
  const save = () =>
    run('save', async () => {
      setDirty((await g.save()).late)
      void qc.invalidateQueries({ queryKey: [s.id, 'rundowns'] })
    }, t('saved'))
  const short = s.overview?.station.short_name
  const link = `${location.origin}/${short}/prompter#${v.key}`
  let at = v.starts_at ? +new Date(v.starts_at) : 0
  return (
    <Page
      title={v.name || t('rundown')}
      intro={
        <Link to={s.link('rundowns')} className="inline-block py-1 underline underline-offset-4">
          {t('all_the_rundowns')}
        </Link>
      }
      actions={
        <>
          <Button icon={<Smartphone className="size-4" />} onClick={() => setPhone(true)}>
            {t('prompter')}
          </Button>
          <Button variant="primary" icon={<Save className="size-4" />} disabled={!dirty || busy === 'save'} onClick={() => void save()}>
            {t('save')}
          </Button>
        </>
      }
    >
      {g.line}
      <Panel>
        <div className="grid gap-4 md:grid-cols-3">
          <Field label={t('name')}>
            <Input maxLength={120} value={v.name} onChange={(e) => set({ name: e.target.value })} />
          </Field>
          <Field label={t('show_of_the_radio')}>
            <Select value={v.show_id ?? 0} onChange={(e) => set({ show_id: Number(e.target.value) || null })}>
              <option value={0}>{t('no_show_chosen')}</option>
              {shows.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('starts_at')} help={t('it_only_shows_the_times')}>
            <Input type="datetime-local" value={v.starts_at ? wall(new Date(v.starts_at), tz) : ''} onChange={(e) => set({ starts_at: e.target.value ? instant(e.target.value, tz).toISOString() : null })} />
          </Field>
        </div>
      </Panel>
      <Panel title={`${plural(v.items.length, 'n_items')}, ${clock(total(v.items))}`} flush>
        <ol>
          {v.items.map((x, i) => {
            const from = at
            at += x.seconds * 1000
            return (
              <li key={x.id} className={cx('border-b border-line/60 last:border-0', v.started_at && v.index === i && 'bg-brand-soft/50')}>
                <div className="flex items-center gap-2 px-3 py-2 sm:px-5">
                  <button type="button" aria-expanded={open === x.id} onClick={() => setOpen(open === x.id ? '' : x.id)} className="flex min-w-0 flex-1 items-center gap-3 text-left">
                    <span className="num w-12 shrink-0 text-note text-muted">{v.starts_at ? hour(from, tz) : clock((from - 0) / 1000)}</span>
                    <span className="shrink-0 text-muted [&>svg]:size-4.5">{itemIcons[x.kind]}</span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-semibold">{x.title || kinds()[x.kind]}</span>
                      {x.text && <span className="block truncate text-note text-muted">{x.text}</span>}
                    </span>
                    <WritingHere people={g.people} id={x.id} />
                    <span className="num shrink-0 text-sm">{clock(x.seconds)}</span>
                  </button>
                  <IconButton label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                    <ArrowUp className="size-4" />
                  </IconButton>
                  <IconButton label={t('move_down')} disabled={i === v.items.length - 1} onClick={() => move(i, 1)}>
                    <ArrowDown className="size-4" />
                  </IconButton>
                </div>
                {open === x.id && (
                  <div className="grid gap-3 px-3 pb-4 sm:px-5">
                    <div className="grid gap-3 sm:grid-cols-[10rem_minmax(0,1fr)_7rem]">
                      <Field label={t('kind')}>
                        <Select value={x.kind} onChange={(e) => put(i, { kind: e.target.value as RundownItem['kind'] })}>
                          {Object.entries(kinds()).map(([k, name]) => (
                            <option key={k} value={k}>
                              {name}
                            </option>
                          ))}
                        </Select>
                      </Field>
                      <Field label={t('title')}>
                        <Input maxLength={200} value={x.title} onChange={(e) => put(i, { title: e.target.value })} />
                      </Field>
                      <Field label={t('lasts')}>
                        <Time value={x.seconds} onChange={(n) => put(i, { seconds: n })} />
                      </Field>
                    </div>
                    <Field label={t('text_to_read')} help={x.text ? t('reading_it_takes_about_time', { time: clock(reading(x.text)) }) : t('it_scrolls_on_the_phone')}>
                      <Textarea rows={6} maxLength={20000} value={x.text} onChange={(e) => put(i, { text: e.target.value })} />
                    </Field>
                    <div className="flex flex-wrap gap-2">
                      {!!x.text && reading(x.text) !== x.seconds && (
                        <Button small onClick={() => put(i, { seconds: reading(x.text) })}>
                          {t('use_the_reading_time')}
                        </Button>
                      )}
                      <Button small className="ml-auto" icon={<Trash2 className="size-4" />} onClick={() => (set({ items: v.items.filter((_, k) => k !== i) }), setOpen(''))}>
                        {t('remove')}
                      </Button>
                    </div>
                  </div>
                )}
              </li>
            )
          })}
        </ol>
        {!v.items.length && <p className="px-5 py-8 text-center text-sm text-muted">{t('add_the_first_thing_you_will_do')}</p>}
        <div className="flex flex-wrap gap-2 px-5 py-4">
          <Button icon={<MessageSquareText className="size-4" />} onClick={() => add({ kind: 'talk' })}>
            {t('talk')}
          </Button>
          {s.can('media') && (
            <Button icon={<Music className="size-4" />} onClick={() => setSongs(true)}>
              {t('track')}
            </Button>
          )}
          <Button icon={<Users className="size-4" />} onClick={() => add({ kind: 'guest', seconds: 600 })}>
            {t('guest')}
          </Button>
          <Button icon={<Coffee className="size-4" />} onClick={() => add({ kind: 'break', seconds: 120 })}>
            {t('a_break')}
          </Button>
        </div>
      </Panel>
      {songs && (
        <SongPicker
          title={t('choose_a_track')}
          onClose={() => setSongs(false)}
          actions={[
            {
              label: t('add'),
              run: (m) => {
                setV((o) => o && { ...o, items: [...o.items, { id: newId(), kind: 'track', title: [m.artist, mediaTitle(m)].filter(Boolean).join(' – '), text: '', seconds: Math.round(m.length), media_id: m.id, took: 0 }] })
                setDirty(true)
              },
            },
          ]}
        />
      )}
      {phone && (
        <Dialog open size="sm" onClose={() => setPhone(false)} title={t('the_prompter_on_the_phone')}>
          <PhoneLink url={link} label={t('point_the_camera_of_the_phone')} />
          {dirty && <p className="mt-3 text-center text-note text-lamp">{t('save_first_to_see_the_changes')}</p>}
          <div className="mt-4 flex flex-wrap justify-center gap-2">
            <Button icon={<Play className="size-4" />} onClick={() => void window.open(link, '_blank', 'noopener')}>
              {t('open_it_here')}
            </Button>
            <Button
              onClick={async () => {
                if (await confirm({ title: t('change_the_link'), body: t('the_old_link_stops_working'), action: t('change') })) await run('key', async () => setV({ ...v, key: (await api.post<Rundown>(`${s.base}/rundowns/${v.id}/key`)).key }))
              }}
            >
              {t('change_the_link')}
            </Button>
          </div>
        </Dialog>
      )}
    </Page>
  )
}
