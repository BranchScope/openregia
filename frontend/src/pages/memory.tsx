import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, ArrowLeft, AudioLines, Camera, CassetteTape, EyeOff, FolderOpen, Globe, Mail, MoreVertical, Pencil, Podcast, Trash2, UserRound, Users } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { date, dateTime, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import { pastDay } from '@/ui/past-day'
import { Art, Button, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Pager, Panel, SearchInput, Select, Tabs, Tag, Textarea, btn, confirm, useAction, useForm } from '@/ui'
import { useOpenPiece } from './archive'

interface Guest {
  id: number
  name: string
  host: boolean
  art_at: number
}
interface Entry {
  id: number
  session: number
  episode: number
  piece: number
  at: string
  length: number
  title: string
  name: string
  subjects: string[]
  summary: string
  music: string[]
  people: Guest[]
  here: boolean
  words: boolean
  podcast: number
  published: number
  tape: number
  start: number
  day: string
  open: number
}
interface Person {
  id: number
  streamer_id: number | null
  name: string
  others: string[]
  notes: string
  bio: string
  link: string
  art_at: number
  public: boolean
  person_yes: string | null
  person_no: string | null
  times: number
  first: string | null
  last: string | null
}
interface Remembered {
  rows: Entry[]
  total: number
  hears: boolean
}
const MANY = 20

/** Who was on the station, what was talked about and what was played, show by show. */
export function MemoryPage() {
  const s = useStation()
  const people = useParams()['*'] === 'people'
  return (
    <Page title={t('memory_of_the_station')} intro={t('memory_of_the_station_intro')}>
      <Tabs
        items={[
          { to: s.link('memory'), label: t('shows_and_episodes'), end: true },
          { to: s.link('memory/people'), label: t('people') },
        ]}
      />
      {people ? <People /> : <Shows />}
    </Page>
  )
}

function Shows({ person }: { person?: number }) {
  const s = useStation()
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'memory', 'shows', person, text, offset], placeholderData: keepPreviousData, queryFn: () => api.get<Remembered>(`${s.base}/memory${qs({ q: text, person, offset, limit: MANY })}`) })
  const x = q.data
  return (
    <Panel title={person ? t('the_times_they_were_here') : undefined} flush>
      {(!person || !!text || (x?.total ?? 0) > MANY) && (
        <div className="px-5 py-4">
          <SearchInput className="max-w-md" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder={t('a_name_a_subject_or_a_track')} />
        </div>
      )}
      {q.error && !x ? (
        <div className="px-5 pb-4">
          <ErrorBox error={q.error} retry={() => void q.refetch()} />
        </div>
      ) : !x ? (
        <Loading />
      ) : !x.rows.length ? (
        <Empty icon={<Archive />} title={t(text ? 'nothing_about_this' : 'nothing_to_remember_yet')}>
          {!text && t('nothing_to_remember_yet_help')}
        </Empty>
      ) : (
        <ul>
          {x.rows.map((m) => (
            <Row key={m.id} m={m} hears={x.hears} />
          ))}
        </ul>
      )}
      {x && <Pager total={x.total} limit={MANY} offset={offset} onChange={setOffset} />}
    </Panel>
  )
}

function Row({ m, hears }: { m: Entry; hears: boolean }) {
  const s = useStation()
  const toArchive = useOpenPiece()
  const qc = useQueryClient()
  const { run } = useAction()
  const [edit, setEdit] = useState(false)
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'memory'] })
  return (
    <li className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
      <div className="grid min-w-0 flex-1 gap-1.5">
        <p className="num text-note text-muted">
          {m.day ? pastDay(m.day) : m.piece ? date(m.at, { timeZone: s.overview?.station.timezone }) : dateTime(m.at, s.overview?.station.timezone)} · {span(m.length)}
        </p>
        <h2 className="font-bold wrap-anywhere">{m.name || t(m.piece ? 'tape' : m.session ? 'a_live_show' : 'an_episode')}</h2>
        {!!m.people.length && (
          <p className="flex flex-wrap gap-1.5">
            {m.people.map((p) => (
              <Link key={p.id} to={s.link(`memory/people/${p.id}`)} className="inline-flex min-h-8 items-center gap-1.5 rounded-ctl bg-sunken px-2.5 text-sm font-semibold hover:underline hover:underline-offset-4">
                <UserRound className="size-3.5 text-muted" />
                {p.name}
              </Link>
            ))}
          </p>
        )}
        {!!m.subjects.length && (
          <ul className="list-disc pl-5 text-sm">
            {m.subjects.map((x) => (
              <li key={x} className="wrap-anywhere">
                {x}
              </li>
            ))}
          </ul>
        )}
        {m.summary && <p className="max-w-[72ch] text-sm leading-relaxed whitespace-pre-line wrap-anywhere">{m.summary}</p>}
        {!m.subjects.length && !m.summary && m.here && !m.words && hears && <p className="text-note text-muted">{t('subjects_come_from_the_words')}</p>}
        {!!m.music.length && (
          <details className="text-sm">
            <summary className="w-fit cursor-pointer py-1 font-semibold">{plural(m.music.length, 'n_tracks_played')}</summary>
            <ul className="columns-1 gap-6 pt-1 text-muted sm:columns-2">
              {m.music.map((x) => (
                <li key={x} className="py-0.5 wrap-anywhere">
                  {x}
                </li>
              ))}
            </ul>
          </details>
        )}
        <div className="mt-1 flex flex-wrap gap-2 empty:hidden">
          {m.tape > 0 && (
            <LinkButton small to={s.link(`tapes/${m.tape}${m.here ? '?at=' + Math.round(m.start) : ''}`)} icon={<CassetteTape className="size-4" />}>
              {t('the_recording')}
            </LinkButton>
          )}
          {m.here && !m.tape && (
            <LinkButton small to={s.link(`shows/recordings/${m.session}/words`)} icon={<AudioLines className="size-4" />}>
              {t(m.words ? 'recording_and_words' : 'the_recording')}
            </LinkButton>
          )}
          {m.published > 0 && (
            <LinkButton small to={s.link(`podcasts/${m.podcast}`)} icon={<Podcast className="size-4" />}>
              {t('the_episode')}
            </LinkButton>
          )}
        </div>
      </div>
      <Menu
        label={t('actions_for_name', { name: m.name || t('a_live_show') })}
        icon={<MoreVertical className="size-4" />}
        items={[
          { label: t('correct'), icon: <Pencil />, onClick: () => setEdit(true) },
          (m.open > 0 || (m.here && (m.piece > 0 || (m.session > 0 && s.can('streamers'))))) && { label: t(m.open ? 'open_it_in_the_open_archive' : 'put_it_in_the_open_archive'), icon: <FolderOpen />, onClick: () => void run('archive', () => toArchive(m.id, m.open)) },
          {
            label: t('take_it_out_of_the_memory'),
            icon: <EyeOff />,
            danger: true,
            onClick: async () => {
              if (await confirm({ title: t('take_it_out_of_the_memory') + '?', body: t('take_it_out_of_the_memory_explained'), action: t('take_it_out'), danger: true })) await run('out', () => api.del(`${s.base}/memory/${m.id}`).then(again))
            },
          },
        ]}
      />
      {edit && <EntryForm m={m} onClose={() => setEdit(false)} onSaved={again} />}
    </li>
  )
}

function EntryForm({ m, onClose, onSaved }: { m: Entry; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm({ title: m.title, subjects: m.subjects.join('\n'), summary: m.summary })
  const [who, setWho] = useState<Pick<Guest, 'id' | 'name' | 'host'>[]>(m.people)
  const [name, setName] = useState('')
  const all = useQuery({ queryKey: [s.id, 'memory', 'people', ''], queryFn: () => api.get<Person[]>(s.base + '/memory/people') }).data ?? []
  const add = () => {
    const n = name.trim()
    if (n && !who.some((x) => x.name.toLowerCase() === n.toLowerCase())) setWho([...who, { id: all.find((x) => x.name.toLowerCase() === n.toLowerCase())?.id ?? 0, name: n, host: false }])
    setName('')
  }
  const rest = name.trim() ? [...who, { id: 0, name: name.trim(), host: false }] : who // written and not added yet
  return (
    <FormDialog
      open
      size="lg"
      title={t('correct')}
      onClose={onClose}
      onSubmit={() =>
        api
          .put(`${s.base}/memory/${m.id}`, { title: f.v.title, summary: f.v.summary, subjects: f.v.subjects.split('\n'), people: rest })
          .then(onSaved)
          .then(onClose)
      }
    >
      <Field label={t('title')}>
        <Input maxLength={200} placeholder={m.name} {...f.text('title')} />
      </Field>
      <div className="grid gap-2">
        <Field label={t('who_was_there')} help={t('press_enter_to_add')}>
          <Input
            list="memory-people"
            maxLength={80}
            value={name}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && name.trim()) {
                e.preventDefault()
                add()
              }
            }}
          />
        </Field>
        <datalist id="memory-people">
          {all.map((p) => (
            <option key={p.id} value={p.name} />
          ))}
        </datalist>
        {!!who.length && (
          <ul className="flex flex-wrap gap-2">
            {who.map((p, i) => (
              <li key={`${p.id} ${p.name}`} className="flex items-center rounded-ctl bg-sunken pl-3 text-sm font-semibold">
                {p.name}
                <IconButton label={t('remove_name', { name: p.name })} className="size-9" onClick={() => setWho(who.filter((_, j) => j !== i))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
      </div>
      <Field label={t('what_was_talked_about')} help={t('one_subject_per_line')}>
        <Textarea rows={5} {...f.text('subjects')} />
      </Field>
      <Field label={t('in_a_few_words')}>
        <Textarea rows={4} maxLength={3000} {...f.text('summary')} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- people

const photo = (base: string, p: { id: number; art_at: number }) => (p.art_at ? `/api${base}/memory/people/${p.id}/photo?v=${p.art_at}` : undefined)

function PageTag({ p }: { p: Person }) {
  if (!p.public) return null
  return p.person_yes ? <Tag tone="ok">{t('page_is_public')}</Tag> : p.person_no ? <Tag tone="amber">{t('they_said_no_to_the_page')}</Tag> : <Tag>{t('waiting_for_their_yes')}</Tag>
}
const when = (p: Person, tz?: string) => (!p.times ? t('never_yet') : plural(p.times, 'n_times') + ' · ' + (p.times > 1 ? t('from_date_to_date', { from: date(p.first!, { timeZone: tz }), to: date(p.last!, { timeZone: tz }) }) : date(p.last!, { timeZone: tz })))

function People() {
  const s = useStation()
  const [text, setText] = useState('')
  const q = useQuery({ queryKey: [s.id, 'memory', 'people', text], placeholderData: keepPreviousData, queryFn: () => api.get<Person[]>(`${s.base}/memory/people${qs({ q: text })}`) })
  return (
    <Panel flush>
      <div className="px-5 py-4">
        <SearchInput className="max-w-md" value={text} onChange={setText} placeholder={t('look_for_a_name')} />
      </div>
      {q.error && !q.data ? (
        <div className="px-5 pb-4">
          <ErrorBox error={q.error} retry={() => void q.refetch()} />
        </div>
      ) : !q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty icon={<Users />} title={t(text ? 'nobody_with_this_name' : 'nobody_came_yet')}>
          {!text && t('nobody_came_yet_help')}
        </Empty>
      ) : (
        <ul className="grid sm:grid-cols-2">
          {q.data.map((p) => (
            <li key={p.id} className="border-t border-line/60">
              <Link to={s.link(`memory/people/${p.id}`)} className="flex min-h-16 items-center gap-3 px-5 py-3 hover:bg-sunken">
                <Art src={photo(s.base, p)} name={p.name} className="size-11 rounded-full" />
                <span className="grid min-w-0 flex-1">
                  <span className="truncate font-semibold">{p.name}</span>
                  <span className="text-note text-muted">{when(p, s.overview?.station.timezone)}</span>
                </span>
                {p.streamer_id ? <Tag>{t('dj')}</Tag> : null}
                <PageTag p={p} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

/** Somebody who came to the microphone: the times, the notes of the station, and the page that everybody can see if they both want it. */
export function PersonPage() {
  const s = useStation()
  const id = useParams().id!
  const qc = useQueryClient()
  const go = useNavigate()
  const { run, busy } = useAction()
  const [modal, setModal] = useState<'edit' | 'join' | null>(null)
  const [link, setLink] = useState('')
  const q = useQuery({ queryKey: [s.id, 'memory', 'person', id], queryFn: () => api.get<Person>(`${s.base}/memory/people/${id}`) })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'memory'] })
  const p = q.data
  const back = (
    <Link to={s.link('memory/people')} className="flex min-h-9 w-fit items-center gap-1.5 text-sm font-semibold underline-offset-4 hover:underline">
      <ArrowLeft className="size-4" /> {t('people')}
    </Link>
  )
  if (!p)
    return (
      <Page title={t('memory_of_the_station')}>
        {back}
        {q.error ? <ErrorBox error={q.error} retry={() => void q.refetch()} /> : <Loading />}
      </Page>
    )
  const base = `${s.base}/memory/people/${p.id}`
  const st = s.overview?.station
  // What they said yes to is the page as it was.
  const sure = async () => !p.person_yes || (await confirm({ title: t('their_yes_will_be_asked_again'), body: t('their_yes_will_be_asked_again_explained'), action: t('go_on') }))
  return (
    <Page
      title={p.name}
      intro={when(p, st?.timezone)}
      actions={
        <>
          <Button icon={<Pencil className="size-4" />} onClick={() => setModal('edit')}>
            {t('edit')}
          </Button>
          <Menu
            label={t('actions_for_name', { name: p.name })}
            icon={<MoreVertical className="size-4" />}
            items={[
              { label: t('it_is_the_same_person_as'), icon: <Users />, onClick: () => setModal('join') },
              !p.streamer_id && {
                label: t('forget_them'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('forget_name', { name: p.name }), body: t('forget_them_explained'), action: t('forget_them'), danger: true })) await run('del', () => api.del(base).then(again).then(() => go(s.link('memory/people'))))
                },
              },
            ]}
          />
        </>
      }
    >
      {back}
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_26rem]">
        <Shows person={p.id} />
        <div className="grid gap-6">
          <Panel title={t('about_them')}>
            <div className="flex items-center gap-4">
              <Art src={photo(s.base, p)} name={p.name} className="size-20 rounded-full" />
              <div className="flex flex-wrap gap-2">
                <FilePick className={btn('soft', true)} accept="image/*" onFiles={(x) => void sure().then((ok) => ok && run('photo', () => api.upload(base + '/photo', x[0]).then(again)))}>
                  <Camera className="size-4" /> {t(p.art_at ? 'change_the_photo' : 'add_a_photo')}
                </FilePick>
                {p.art_at > 0 && (
                  <Button small variant="plain" busy={busy === 'nophoto'} onClick={() => void sure().then((ok) => ok && run('nophoto', () => api.del(base + '/photo').then(again)))}>
                    {t('remove')}
                  </Button>
                )}
              </div>
            </div>
            {!!p.others.length && <Fact label={t('other_names')}>{p.others.join(', ')}</Fact>}
            <Fact label={t('private_notes')}>{p.notes || <span className="text-muted">{t('nothing_written')}</span>}</Fact>
          </Panel>
          <Panel title={t('their_page_on_the_site')} actions={<PageTag p={p} />}>
            <p className="text-sm text-muted">{t('their_page_on_the_site_intro')}</p>
            {p.bio && <Fact label={t('who_they_are')}>{p.bio}</Fact>}
            {p.link && (
              <Fact label={t('their_address')}>
                <a href={p.link} target="_blank" rel="noopener noreferrer" className="underline underline-offset-4">
                  {p.link}
                </a>
              </Fact>
            )}
            {p.person_no && p.public && <Notice tone="amber">{t('they_said_no_explained')}</Notice>}
            <div className="flex flex-wrap gap-2">
              <Button
                variant={p.public ? undefined : 'primary'}
                icon={<Mail className="size-4" />}
                busy={busy === 'ask'}
                onClick={() => void run('ask', async () => (setLink((await api.post<{ url: string }>(base + '/ask')).url), await again()))}
              >
                {t(p.public ? 'a_new_private_address' : 'ask_them')}
              </Button>
              {p.public && p.person_yes && st && (
                <a className={btn('soft')} href={`/${st.short_name}/person/${p.id}`} target="_blank" rel="noreferrer">
                  <Globe className="size-4" /> {t('open_the_page')}
                </a>
              )}
              {p.public && (
                <Button variant="plain" busy={busy === 'off'} onClick={() => void run('off', () => api.del(base + '/ask').then(again))}>
                  {t('no_page')}
                </Button>
              )}
            </div>
          </Panel>
        </div>
      </div>
      {modal === 'edit' && <PersonForm p={p} sure={sure} onClose={() => setModal(null)} onSaved={again} />}
      {modal === 'join' && <JoinForm p={p} onClose={() => setModal(null)} onSaved={again} />}
      <Dialog open={!!link} onClose={() => setLink('')} title={t('send_it_to_name', { name: p.name })} footer={<Button onClick={() => setLink('')}>{t('close')}</Button>}>
        <p>{t('send_it_to_them_explained')}</p>
        <CopyText text={link} />
        <p className="text-note text-muted">{t('this_address_is_shown_once')}</p>
      </Dialog>
    </Page>
  )
}

const Fact = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="grid gap-0.5">
    <h3 className="text-note font-semibold text-muted">{label}</h3>
    <div className="text-sm leading-relaxed whitespace-pre-line wrap-anywhere">{children}</div>
  </div>
)

function PersonForm({ p, sure, onClose, onSaved }: { p: Person; sure: () => Promise<boolean>; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm({ name: p.name, others: p.others.join('\n'), notes: p.notes, bio: p.bio, link: p.link })
  return (
    <FormDialog
      open
      size="lg"
      title={p.name}
      onClose={onClose}
      onSubmit={async () => {
        if ((f.v.name.trim() !== p.name || f.v.bio.trim() !== p.bio || f.v.link.trim() !== p.link) && !(await sure())) return
        await api.put(`${s.base}/memory/people/${p.id}`, { ...f.v, others: f.v.others.split('\n') })
        await onSaved()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input required maxLength={80} {...f.text('name')} />
      </Field>
      <Field label={t('other_names')} help={t('other_names_help')}>
        <Textarea rows={2} {...f.text('others')} />
      </Field>
      <Field label={t('private_notes')} help={t('private_notes_help')}>
        <Textarea rows={3} maxLength={4000} {...f.text('notes')} />
      </Field>
      <Field label={t('who_they_are')} help={t('who_they_are_help')}>
        <Textarea rows={4} maxLength={1500} {...f.text('bio')} />
      </Field>
      <Field label={t('their_address')} help={t('their_address_help')}>
        <Input type="url" maxLength={500} placeholder="https://" {...f.text('link')} />
      </Field>
    </FormDialog>
  )
}

function JoinForm({ p, onClose, onSaved }: { p: Person; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const [other, setOther] = useState('')
  const l = useQuery({ queryKey: [s.id, 'memory', 'people', ''], queryFn: () => api.get<Person[]>(s.base + '/memory/people') }).data
  return (
    <FormDialog open title={t('it_is_the_same_person_as')} action={t('put_them_together')} onClose={onClose} onSubmit={() => api.post(`${s.base}/memory/people/${p.id}/join`, { with: +other }).then(onSaved).then(onClose)}>
      <Field label={t('the_other_name')} help={t('the_other_name_help', { name: p.name })}>
        <Select required value={other} onChange={(e) => setOther(e.target.value)}>
          <option value="">{t('choose')}</option>
          {l
            ?.filter((x) => x.id !== p.id && !(x.streamer_id && p.streamer_id))
            .map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
        </Select>
      </Field>
    </FormDialog>
  )
}
