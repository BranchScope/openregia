import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, MoreVertical, Music, Pencil, Pin, Plus, Podcast, StickyNote, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { ago, dayShort } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Checkbox, Field, FormDialog, IconButton, Input, Menu, Panel, Segmented, Select, Tag, Textarea, confirm, useAction, useForm } from '.'
import { SongPicker, mediaTitle } from './song-picker'

export type BoardKind = 'todo' | 'shift' | 'note'
export interface BoardItem {
  id: number
  kind: BoardKind
  text: string
  day: string
  user_id: number | null
  dj_id: number | null
  media_id: number | null
  episode_id: number | null
  by_id: number
  by_name: string
  done_at: string | null
  done_by: string
  created_at: string
  who: string
  track: { id: number; title: string; artist: string } | null
  episode: { id: number; title: string; podcast_id: number } | null
  mine: boolean
}
export interface About {
  media_id?: number
  episode_id?: number
}
interface Board {
  open: BoardItem[]
  done: BoardItem[]
  me: number
}
interface Person {
  dj: boolean
  id: number
  name: string
  by: '' | 'telegram' | 'email'
}

/** What is on the board of the team. It is asked once, and again when somebody changes it. */
export function useBoard() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'board'], queryFn: () => api.get<Board>(s.base + '/board'), staleTime: 60_000 }).data
}
/** What is waiting for whoever is looking. */
export function useForMe() {
  const b = useBoard()
  return b?.open.filter((x) => x.user_id === b.me) ?? []
}
const isAbout = (x: BoardItem, a: About) => (a.media_id ? x.media_id === a.media_id : x.episode_id === a.episode_id)

/** What the team wrote about a track, in a few lines. */
export function useTrackNotes() {
  const b = useBoard()
  return (id: number) =>
    b?.open
      .filter((x) => x.media_id === id)
      .map((x) => x.text)
      .join('\n') || undefined
}

/** A pin beside the name of a track or an episode somebody wrote about. */
export function NoteMark({ about }: { about: About }) {
  const l = useBoard()?.open.filter((x) => isAbout(x, about))
  if (!l?.length) return null
  return (
    <span role="img" aria-label={t('a_note_says', { text: l[0].text })} title={l.map((x) => x.text).join('\n')} className="inline-flex shrink-0 align-middle text-amber">
      <StickyNote className="size-4" />
    </span>
  )
}

export function BoardRow({ x, onEdit, plain }: { x: BoardItem; onEdit: () => void; plain?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const today = new Date().toLocaleDateString('sv', { timeZone: s.overview?.station.timezone })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'board'] })
  const tick = (done: boolean) => run('t' + x.id, () => api.put(`${s.base}/board/${x.id}/done`, { done }).then(again))
  const text = <span className={x.done_at ? 'whitespace-pre-line text-muted line-through wrap-anywhere' : 'whitespace-pre-line wrap-anywhere'}>{x.text}</span>
  return (
    <li className="flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0">
      <div className="grid min-w-0 flex-1 gap-1 text-sm">
        {x.kind === 'note' && !x.done_at ? text : <Checkbox checked={!!x.done_at} onChange={(v) => void tick(v)} label={text} />}
        <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-note text-muted">
          {x.who && <Tag>{t('for_name', { name: x.who })}</Tag>}
          {x.day && !x.done_at && <Tag tone={x.day < today ? 'lamp' : x.day === today ? 'amber' : 'neutral'}>{x.day < today ? t('it_was_for_day', { day: dayShort(x.day + 'T12:00:00') }) : x.day === today ? t('for_today') : t('by_day', { day: dayShort(x.day + 'T12:00:00') })}</Tag>}
          {!plain && x.track && (
            <Link className="inline-flex min-w-0 items-center gap-1 underline underline-offset-4" to={s.link('music?q=' + encodeURIComponent(x.track.title))}>
              <Music className="size-3.5 shrink-0" />
              <span className="truncate">{[x.track.artist, x.track.title].filter(Boolean).join(' – ')}</span>
            </Link>
          )}
          {!plain && x.episode && (
            <Link className="inline-flex min-w-0 items-center gap-1 underline underline-offset-4" to={s.link('podcasts/' + x.episode.podcast_id)}>
              <Podcast className="size-3.5 shrink-0" />
              <span className="truncate">{x.episode.title}</span>
            </Link>
          )}
          <span>{x.done_at ? t('done_by_name_when', { name: x.done_by, when: ago(x.done_at) }) : t('name_when', { name: x.by_name, when: ago(x.created_at) })}</span>
        </p>
      </div>
      {x.mine && (
        <Menu
          label={t('actions_for_name', { name: x.text.slice(0, 40) })}
          icon={<MoreVertical className="size-4" />}
          items={[
            !x.done_at && { label: t('edit'), icon: <Pencil />, onClick: onEdit },
            {
              label: t('delete'),
              icon: <Trash2 />,
              danger: true,
              onClick: async () => {
                if (await confirm({ title: t('take_it_off_the_board_question'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/board/${x.id}`).then(again))
              },
            },
          ]}
        />
      )}
    </li>
  )
}

/** Writes something on the board. With `about` it is a note on that track or episode. */
export function BoardForm({ item, kind = 'todo', about, onClose }: { item?: BoardItem; kind?: BoardKind; about?: About; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [pick, setPick] = useState(false)
  const people = useQuery({ queryKey: [s.id, 'board', 'people'], queryFn: () => api.get<Person[]>(s.base + '/board/people') }).data ?? []
  const f = useForm({
    kind: item?.kind ?? kind,
    text: item?.text ?? '',
    day: item?.day ?? '',
    who: item?.user_id ? 'u' + item.user_id : item?.dj_id ? 'd' + item.dj_id : '',
    track: item?.track ? { id: item.track.id, name: item.track.title } : null,
  })
  const who = people.find((p) => (p.dj ? 'd' : 'u') + p.id === f.v.who)
  const id = Number(f.v.who.slice(1))
  const save = async () => {
    const body = {
      kind: f.v.kind,
      text: f.v.text,
      day: f.v.day,
      user_id: f.v.who[0] === 'u' ? id : null,
      dj_id: f.v.who[0] === 'd' ? id : null,
      media_id: about?.media_id ?? f.v.track?.id ?? null,
      episode_id: about?.episode_id ?? item?.episode_id ?? null,
    }
    await (item ? api.put(`${s.base}/board/${item.id}`, body) : api.post(s.base + '/board', body))
    await qc.invalidateQueries({ queryKey: [s.id, 'board'] })
    onClose()
  }
  const reach = !who ? (f.v.kind === 'shift' ? t('whoever_goes_on_air_next_is_told') : undefined) : who.by === 'telegram' ? t('they_get_a_message_on_telegram') : who.by === 'email' ? t('they_get_an_email') : t('they_find_it_here_no_message')
  return (
    <>
      <FormDialog open onClose={onClose} title={item ? t('edit') : about ? t('write_a_note') : t('write_on_the_board')} onSubmit={save}>
        {!about && (
          <Segmented<BoardKind>
            label={t('what_is_it')}
            value={f.v.kind}
            onChange={(v) => f.set('kind', v)}
            options={[
              { value: 'todo', label: t('something_to_do') },
              { value: 'shift', label: t('for_the_next_shift') },
              { value: 'note', label: t('a_note') },
            ]}
          />
        )}
        <Field label={t('text')}>
          <Textarea required rows={4} maxLength={2000} data-first {...f.text('text')} />
        </Field>
        {f.v.kind !== 'note' && (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('who_has_to_act')} help={reach}>
              <Select {...f.text('who')}>
                <option value="">{f.v.kind === 'shift' ? t('whoever_comes_next') : t('nobody_in_particular')}</option>
                {people.map((p) => (
                  <option key={(p.dj ? 'd' : 'u') + p.id} value={(p.dj ? 'd' : 'u') + p.id}>
                    {p.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('by_when')} help={f.v.day && f.v.who ? t('that_morning_they_are_reminded') : undefined}>
              <Input type="date" {...f.text('day')} />
            </Field>
          </div>
        )}
        {!about && !item?.episode_id && (
          <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
            {f.v.track && (
              <span className="inline-flex min-w-0 items-center gap-2">
                <Music className="size-4 shrink-0 text-muted" />
                <span className="truncate font-semibold">{f.v.track.name}</span>
                <IconButton label={t('remove')} onClick={() => f.set('track', null)}>
                  <X className="size-4" />
                </IconButton>
              </span>
            )}
            {!f.v.track && (
              <Button small icon={<AudioLines className="size-4" />} onClick={() => setPick(true)}>
                {t('it_is_about_a_track')}
              </Button>
            )}
          </div>
        )}
      </FormDialog>
      {pick && <SongPicker closeAfter title={t('it_is_about_a_track')} onClose={() => setPick(false)} actions={[{ label: t('add'), run: (m) => f.set('track', { id: m.id, name: mediaTitle(m) }) }]} />}
    </>
  )
}

/** The notes of a track or an episode, where its details are. */
export function BoardNotes({ about }: { about: About }) {
  const l = useBoard()?.open.filter((x) => isAbout(x, about)) ?? []
  const [form, setForm] = useState<{ item?: BoardItem } | null>(null)
  return (
    <section className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('notes_of_the_team')}</h3>
        <Button small icon={<Plus className="size-4" />} onClick={() => setForm({})}>
          {t('write_a_note')}
        </Button>
      </div>
      {!!l.length && (
        <ul className="rounded-ctl border border-line">
          {l.map((x) => (
            <BoardRow key={x.id} x={x} plain onEdit={() => setForm({ item: x })} />
          ))}
        </ul>
      )}
      {form && <BoardForm item={form.item} kind="note" about={about} onClose={() => setForm(null)} />}
    </section>
  )
}

/** In the Studio: what the shift before left, and what to leave to the next one. */
export function Handover() {
  const s = useStation()
  const b = useBoard()
  const [form, setForm] = useState<{ item?: BoardItem } | null>(null)
  const l = b?.open.filter((x) => (x.kind === 'shift' && !x.who) || x.user_id === b.me) ?? []
  return (
    <Panel
      title={t('for_this_shift')}
      flush
      actions={
        <>
          <Link className="text-sm font-semibold underline underline-offset-4" to={s.link('board')}>
            {t('the_teams_board')}
          </Link>
          <Button small icon={<Pin className="size-4" />} onClick={() => setForm({})}>
            {t('leave_word')}
          </Button>
        </>
      }
    >
      {l.length ? (
        <ul>
          {l.map((x) => (
            <BoardRow key={x.id} x={x} onEdit={() => setForm({ item: x })} />
          ))}
        </ul>
      ) : (
        <p className="px-5 pb-3 text-sm text-muted">{t('nobody_left_anything_for_you')}</p>
      )}
      {form && <BoardForm item={form.item} kind="shift" onClose={() => setForm(null)} />}
    </Panel>
  )
}
