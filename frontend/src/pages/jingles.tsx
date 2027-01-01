import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Megaphone, ListMusic, MoreVertical, Pause, Pencil, Play, Plus, RefreshCw, Trash2, Volume2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { clock, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media, Playlist, PlaylistRef, Station } from '@/lib/types'
import { Button, Checkbox, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, Meter, Notice, NumberInput, Page, Panel, Select, Tag, Textarea, confirm, useAction, useForm } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { MediaField } from '@/ui/media-field'
import { whenText } from '@/ui/playlist-form'
import { Listen, VoiceMarks, VoicePick, firstVoice, useVoices, voiceName } from '@/ui/voice-pick'

interface Jingle {
  id: number
  name: string
  text: string
  voice: string
  speed: number
  bed_id: number | null
  bed_from: number
  tone: string
  effect: string
  media_id: number | null
  words: string
  next: string
  old: boolean
  track: { title: string; path: string; length: number; mtime: number; playlists: PlaylistRef[]; pads: number } | null
}
interface State {
  tagline: string
  making: { going: boolean; done: number; total: number; failed: Record<number, string> }
}

const tones = () => [
  ['', t('voice_as_it_is')],
  ['echo', t('voice_with_an_echo')],
  ['hall', t('voice_in_a_big_hall')],
  ['deep', t('voice_deeper')],
  ['phone', t('voice_on_the_phone')],
]
const effects = () => [
  ['', t('no_effect')],
  ['whoosh', t('effect_whoosh')],
  ['bells', t('effect_bells')],
  ['riser', t('effect_riser')],
  ['hit', t('effect_hit')],
]

/** Jingles made from a sentence: when the tagline changes, they are made again in the same place. */
export function JinglesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const voices = useVoices().data
  const q = useQuery({ queryKey: [s.id, 'jingles'], queryFn: () => api.get<Jingle[]>(s.base + '/jingles') })
  const state = useQuery({ queryKey: [s.id, 'jingles', 'state'], queryFn: () => api.get<State>(s.base + '/jingles/state'), refetchInterval: (x) => (x.state.data?.making.going ? 1500 : false) }).data
  const [edit, setEdit] = useState<Partial<Jingle> | null>(null)
  const [place, setPlace] = useState<Jingle | null>(null)
  const [tagline, setTagline] = useState(false)
  const can = s.can('media')
  const again = () => Promise.all(['jingles', 'media', 'playlists', 'playlist', 'pads'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const going = !!state?.making.going
  const was = useRef(false)
  useEffect(() => {
    if (was.current && !going) void again()
    was.current = going
  }, [going]) // eslint-disable-line
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data || !state) return <Loading rows={6} />
  const old = q.data.filter((j) => j.old && j.media_id)
  const failed = state.making.failed
  const remake = () => run('again', () => api.post(s.base + '/jingles/again').then(again))
  const add = can && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
      {t('new_jingle')}
    </Button>
  )
  return (
    <Page title={t('jingle_factory')} intro={t('jingle_factory_intro')} actions={q.data.length > 0 && add}>
      {voices && !voices.on && <BotsOff text={t('the_voice_lives_in_the_bots_container')} />}
      <Panel>
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <div className="min-w-0">
            <p className="text-sm font-semibold">{t('tagline')}</p>
            <p className="text-lg font-bold break-words">{state.tagline || <span className="font-normal text-muted">{t('there_is_no_tagline_yet')}</span>}</p>
            <p className="mt-1 max-w-[65ch] text-note text-muted">{t('the_tagline_and_the_jingles')}</p>
          </div>
          {can && s.can('profile') && (
            <Button icon={<Pencil className="size-4" />} disabled={going} onClick={() => setTagline(true)}>
              {state.tagline ? t('change_the_tagline') : t('write_the_tagline')}
            </Button>
          )}
        </div>
      </Panel>
      {going ? (
        <Panel>
          <div className="grid gap-2" role="status">
            <p className="num text-sm font-semibold">{t('making_the_jingles_again', { done: int(state.making.done), total: int(state.making.total) })}</p>
            <Meter progress value={state.making.done} max={state.making.total} label={t('jingle_factory')} />
            <p className="text-note text-muted">{t('making_goes_on_by_itself')}</p>
          </div>
        </Panel>
      ) : (
        old.length > 0 && (
          <Notice
            tone="amber"
            action={
              can && (
                <Button small busy={busy === 'again'} icon={<RefreshCw className="size-4" />} onClick={() => void remake()}>
                  {t('make_them_again')}
                </Button>
              )
            }
          >
            {plural(old.length, 'n_jingles_say_the_old_words')}
          </Notice>
        )
      )}
      {!q.data.length ? (
        <Panel>
          <Empty title={t('no_jingles_yet')} icon={<Megaphone />} action={add}>
            {t('no_jingles_yet_help')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul className="divide-y divide-line/60">
            {q.data.map((j) => (
              <Row key={j.id} j={j} voice={voiceName(j.voice, voices?.voices)} why={failed[j.id]} edit={can && !going ? () => setEdit(j) : undefined} place={() => setPlace(j)} again={again} />
            ))}
          </ul>
        </Panel>
      )}
      {edit && (
        <JingleForm
          j={edit}
          onClose={() => setEdit(null)}
          onSaved={async (j) => {
            await again()
            if (!edit.id) setPlace(j)
          }}
        />
      )}
      {place && <PlaceDialog j={place} again={again} onClose={() => setPlace(null)} />}
      {tagline && <TaglineForm was={state.tagline} many={q.data.filter((j) => j.text.includes('{tagline}')).length} again={again} onClose={() => setTagline(false)} />}
    </Page>
  )
}

function Row({ j, voice, why, edit, place, again }: { j: Jingle; voice?: string; why?: string; edit?: () => void; place: () => void; again: () => Promise<unknown> }) {
  const s = useStation()
  const pv = usePreview()
  const { run } = useAction()
  const src = `/api${s.base}/media/${j.media_id}/audio?v=${j.track?.mtime}`
  const on = pv.is(src)
  const used = j.track && (j.track.playlists.length > 0 || j.track.pads > 0)
  const canPlace = s.can('playlists') || s.can('studio')
  return (
    <li className="flex items-start gap-3 px-5 py-4">
      <IconButton label={on ? t('pause') : t('listen_to_title', { title: j.name })} disabled={!j.track} onClick={() => preview.toggle({ src, title: j.name })}>
        {on ? <Pause className="size-5" /> : <Play className="size-5" />}
      </IconButton>
      <div className="grid min-w-0 flex-1 gap-1">
        <p className="flex flex-wrap items-center gap-2 font-bold wrap-anywhere">
          {j.name}
          {j.old && <Tag tone="amber">{t('it_says_the_old_words')}</Tag>}
        </p>
        <p className="max-w-[70ch] text-sm leading-relaxed break-words">{t('quoted_text', { text: j.words })}</p>
        {j.next && <p className="max-w-[70ch] text-sm leading-relaxed break-words">{t('it_will_say', { text: j.next })}</p>}
        <p className="num flex flex-wrap gap-x-4 gap-y-1 text-note text-muted">
          {voice && (
            <span className="inline-flex items-center gap-1.5">
              <Volume2 className="size-3.5" aria-hidden /> {voice}
            </span>
          )}
          {j.track && <span>{clock(j.track.length)}</span>}
        </p>
        {!j.track ? (
          <p className="text-sm text-lamp">{t('the_track_of_the_jingle_is_gone')}</p>
        ) : used ? (
          <p className="flex flex-wrap gap-1.5">
            {j.track.playlists.map((p) => (
              <Tag key={p.id} tone="brand" title={t('playlist')}>
                {p.name}
              </Tag>
            ))}
            {j.track.pads > 0 && <Tag tone="brand">{t('on_a_button_of_the_studio')}</Tag>}
          </p>
        ) : (
          <p className="text-note text-muted">{t('it_does_not_play_anywhere_yet')}</p>
        )}
        {why && <p className="text-sm text-lamp">{t('it_could_not_be_made_again', { why })}</p>}
        {j.track && !used && canPlace && (
          <Button small className="mt-1 justify-self-start" icon={<ListMusic className="size-4" />} onClick={place}>
            {t('choose_where_it_plays')}
          </Button>
        )}
      </div>
      {(edit || canPlace) && (
        <Menu
          label={t('actions_for_name', { name: j.name })}
          icon={<MoreVertical className="size-4" />}
          items={[
            edit && { label: t('edit'), icon: <Pencil />, onClick: edit },
            j.track && canPlace && { label: t('choose_where_it_plays'), icon: <ListMusic />, onClick: place },
            edit && {
              label: t('delete'),
              icon: <Trash2 />,
              danger: true,
              onClick: async () => {
                if (await confirm({ title: t('delete_name_question', { name: j.name }), body: t('delete_the_jingle_help'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/jingles/${j.id}`).then(again), t('jingle_deleted'))
              },
            },
          ]}
        />
      )}
    </li>
  )
}

function JingleForm({ j, onClose, onSaved }: { j: Partial<Jingle>; onClose: () => void; onSaved: (j: Jingle) => unknown }) {
  const s = useStation()
  const voices = useVoices().data
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const tagline = !!st?.branding.tagline?.trim()
  const f = useForm<Partial<Jingle>>({ name: '', text: '', voice: '', speed: 1, bed_id: null, bed_from: 0, tone: '', effect: '', ...j })
  const area = useRef<HTMLTextAreaElement>(null)
  useEffect(() => {
    if (!voices || !st || f.v.voice) return
    f.setV((o) => ({ ...o, voice: firstVoice(voices), text: o.text || (tagline ? '{station}. {tagline}' : t('jingle_starting_text')) }))
  }, [!!voices, !!st]) // eslint-disable-line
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
  const { name, text, voice, speed, bed_id, bed_from, tone, effect } = f.v
  const body = { name, text, voice, speed, bed_id, bed_from, tone, effect }
  const lacks = !tagline && !!text?.includes('{tagline}')
  return (
    <FormDialog
      open
      size="lg"
      title={j.id ? t('edit_title', { title: j.name! }) : t('new_jingle')}
      action={j.id ? t('save') : t('make_the_jingle')}
      onClose={onClose}
      onSubmit={async () => {
        const r = await (j.id ? api.put<Jingle>(`${s.base}/jingles/${j.id}`, body) : api.post<Jingle>(s.base + '/jingles', body))
        await onSaved(r)
        onClose()
      }}
    >
      <Field label={t('name')} help={t('you_find_it_in_music_with_this_name')}>
        <Input autoFocus required maxLength={80} placeholder={t('jingle_name_example')} {...f.text('name')} />
      </Field>
      <div className="grid gap-2">
        <Field label={t('what_it_says')}>
          <Textarea ref={area} rows={3} required maxLength={300} {...f.text('text')} />
        </Field>
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-note text-muted">{t('add')}</span>
          {[
            ['{tagline}', t('tagline')],
            ['{station}', t('the_name_of_the_station')],
          ].map(([w, l]) => (
            <button key={w} type="button" className="min-h-8 rounded-full bg-sunken px-3 text-note font-semibold hover:bg-line" onClick={() => put(w)}>
              {l}
            </button>
          ))}
        </div>
        {lacks && <Notice tone="amber">{t('write_the_tagline_first')}</Notice>}
        <VoiceMarks voice={voice} area={area} value={text ?? ''} onChange={(v) => f.set('text', v)} />
      </div>
      <VoicePick value={voice} onChange={(k) => f.set('voice', k)} />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('how_the_voice_sounds')}>
          <Select value={tone} onChange={(e) => f.set('tone', e.target.value)}>
            {tones().map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('sound_effect')}>
          <Select value={effect} onChange={(e) => f.set('effect', e.target.value)}>
            {effects().map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <MediaField label={t('music_under_the_voice')} help={t('it_goes_down_when_the_voice_talks')} value={bed_id} onChange={(id) => f.setV((o) => ({ ...o, bed_id: id, bed_from: 0 }))} />
        {!!bed_id && (
          <Field label={t('the_music_starts_from')} help={t('from_the_second_of_the_track')}>
            <NumberInput unit="s" min={0} max={3600} {...f.num('bed_from')} />
          </Field>
        )}
      </div>
      <Listen to="/jingles/listen" body={body} off={!voices?.on || !text || !voice || lacks} />
    </FormDialog>
  )
}

/** Where a jingle plays: in a playlist, on a button of the Studio. */
function PlaceDialog({ j, again, onClose }: { j: Jingle; again: () => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const all = useQuery({ queryKey: [s.id, 'playlists'], queryFn: () => api.get<Playlist[]>(s.base + '/playlists') }).data
  const m = useQuery({ queryKey: [s.id, 'media', 'one', j.media_id], queryFn: () => api.get<Media>(`${s.base}/media/${j.media_id}`), staleTime: 0 }).data
  const [want, setWant] = useState<Record<number, boolean>>({})
  const [every, setEvery] = useState<number | null>(4)
  const [make, setMake] = useState(false)
  const [pad, setPad] = useState(false)
  if (!all || !m) return null
  const lists = all.filter((p) => p.source === 'songs' && !p.smart?.enabled).sort((a, b) => Number(b.is_jingle) - Number(a.is_jingle))
  const has = (id: number) => m.playlists.some((p) => p.id === id)
  const jingles = lists.some((p) => p.is_jingle)
  return (
    <FormDialog
      open
      title={t('where_should_name_play', { name: j.name })}
      onClose={onClose}
      onSubmit={async () => {
        for (const [id, on] of Object.entries(want)) {
          if (on && !has(Number(id))) await api.post(`${s.base}/playlists/${id}/songs`, { ids: [j.media_id] })
        }
        if (make) {
          const p = await api.post<Playlist>(s.base + '/playlists', { name: t('jingles'), type: 'per_songs', per_songs: every || 4, is_jingle: true, include_in_requests: false, include_in_on_demand: false })
          await api.post(`${s.base}/playlists/${p.id}/songs`, { ids: [j.media_id] })
        }
        if (pad) await api.post(s.base + '/pads', { media_id: j.media_id, label: j.name.slice(0, 40) })
        await again()
        onClose()
      }}
    >
      {s.can('playlists') && (
        <fieldset className="grid gap-2.5">
          <legend className="mb-2 text-sm font-semibold">{t('by_itself_in_a_playlist')}</legend>
          {!jingles && (
            <div className="grid gap-2">
              <Checkbox checked={make} onChange={setMake} label={t('a_new_playlist_of_jingles')} />
              {make && (
                <Field label={t('one_every')} className="max-w-48 pl-7">
                  <NumberInput unit={t('tracks_lowercase')} min={1} max={100} value={every} onValue={setEvery} />
                </Field>
              )}
            </div>
          )}
          {lists.map((p) => (
            <Checkbox
              key={p.id}
              checked={want[p.id] ?? has(p.id)}
              disabled={has(p.id)}
              onChange={(v) => setWant({ ...want, [p.id]: v })}
              label={
                <span>
                  {p.name} <span className="text-note text-muted">{p.is_jingle ? whenText(p) : t('it_plays_like_a_song_there')}</span>
                </span>
              }
            />
          ))}
        </fieldset>
      )}
      {s.can('studio') && (
        <fieldset className="grid gap-2.5">
          <legend className="mb-2 text-sm font-semibold">{t('when_you_press_it_by_hand')}</legend>
          <Checkbox
            checked={pad || !!j.track?.pads}
            disabled={!!j.track?.pads}
            onChange={setPad}
            label={
              <span className="inline-flex items-center gap-2">
                <Bell className="size-4" aria-hidden /> {t('on_a_button_of_the_studio')}
              </span>
            }
          />
        </fieldset>
      )}
    </FormDialog>
  )
}

/** The new tagline, and everything that says it. */
function TaglineForm({ was, many, again, onClose }: { was: string; many: number; again: () => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [text, setText] = useState(was)
  return (
    <FormDialog
      open
      size="sm"
      title={t('tagline')}
      action={many ? t('save_and_make_them_again') : t('save')}
      onClose={onClose}
      onSubmit={async () => {
        qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { branding: { tagline: text.trim() } }))
        if (many && text.trim()) await api.post(s.base + '/jingles/again')
        await again()
        onClose()
      }}
    >
      <Field label={t('tagline')} help={t('the_tagline_is_on_the_page_too')}>
        <Input autoFocus maxLength={200} value={text} onChange={(e) => setText(e.target.value)} />
      </Field>
      {many > 0 && <p className="text-sm">{plural(many, 'n_jingles_are_made_again')}</p>}
    </FormDialog>
  )
}
