import { useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import type { RefObject } from 'react'
import { locale, plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { showHhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Playlist, Slot } from '@/lib/types'
import { Button, Choice, Field, Fold, FormDialog, IconButton, Input, Notice, NumberInput, Segmented, Select, Switch, Textarea, useForm } from '.'
import { usePlaylists } from './tape'
import { Smart } from './smart'
import { useShared } from './same-page'
import { ScheduleEditor, newSlot, slotText } from './schedule-editor'

const COLORS = ['#2f6f73', '#c2553a', '#7a5195', '#b8860b', '#3b6fb6', '#8a4f6d', '#4f7a3a', '#a0522d']

/** When it plays, in one sentence. */
export function whenText(p: Playlist): string {
  const when =
    p.type === 'per_songs'
      ? t('one_every_count', { count: plural(p.per_songs, 'n_tracks') })
      : p.type === 'per_minutes'
        ? t('one_every_count', { count: plural(p.per_minutes, 'n_minutes') })
        : p.type === 'per_hour'
          ? t('every_hour_at_minute_minute', { minute: p.per_hour_minute })
          : p.type === 'advanced'
            ? t('managed_by_the_audio_code')
            : t('in_rotation')
  if (!p.schedule.length) return p.type === 'default' ? t('plays_all_day') : when
  if (p.schedule.length > 1) return t('when_in_n_time_slots', { when: when, n: p.schedule.length })
  const s = slotText(p.schedule[0])
  return p.type === 'default' ? s : `${when}, ${s.toLowerCase()}`
}

const blank: Partial<Playlist> = {
  name: '', description: '', color: '', is_enabled: true, type: 'default', source: 'songs', order: 'shuffle', weight: 3, per_songs: 5, per_minutes: 30, per_hour_minute: 0, is_jingle: false, avoid_duplicates: true, interrupt: false,
  include_in_requests: true, include_in_on_demand: true, remote_url: '', remote_type: 'stream', remote_buffer: 10, members: [], schedule: [],
  mix: false, smart: { enabled: false, any: false, rules: [], limit: 0, sort: 'newest' },
}

type How = 'all' | 'hours' | 'often' | 'code'
const howOf = (p: Playlist): How => (p.type === 'advanced' ? 'code' : p.type !== 'default' ? 'often' : p.schedule?.length ? 'hours' : 'all')

/** The playlists that play when nothing else is planned. Those in a lineup only play from there. */
export const allDay = (all: Playlist[], but?: number) =>
  all.filter((x) => x.id !== but && x.is_enabled && x.type === 'default' && !x.schedule.length && !all.some((y) => y.is_enabled && y.source === 'group' && y.members?.some((m) => m.playlist_id === x.id)))
/** "A, B and 3 others" */
export const named = (l: Playlist[]) => new Intl.ListFormat(locale).format(l.length > 4 ? [...l.slice(0, 3).map((x) => x.name), plural(l.length - 3, 'n_more_playlists')] : l.map((x) => x.name))

/** What plays outside the hours of a playlist. */
export function Rest({ all, but }: { all: Playlist[]; but?: number }) {
  const l = allDay(all, but)
  return l.length ? <p className="text-sm text-muted">{t('the_rest_of_the_time', { names: named(l) })}</p> : <Notice tone="amber">{t('nothing_the_rest_of_the_time')}</Notice>
}

function When({ f, all, kept }: { f: ReturnType<typeof useForm<Playlist>>; all: Playlist[]; kept: RefObject<Slot[]> }) {
  const v = f.v
  const how = howOf(v)
  const others = allDay(all, v.id)
  const sum = others.reduce((a, x) => a + Math.max(x.weight, 1), 0)
  const choose = (x: How) => {
    if (x === how) return
    if (v.schedule?.length) kept.current = v.schedule
    f.setV((o) => ({
      ...o,
      type: x === 'code' ? 'advanced' : x === 'often' ? 'per_songs' : 'default',
      schedule: x === 'hours' ? (kept.current.length ? kept.current : [newSlot({ start_time: 2000, end_time: 2200 })]) : [],
      ...(!o.id && { is_jingle: x === 'often' }), // what comes now and then is nearly always a jingle
    }))
  }
  return (
    <>
      <Choice
        value={how}
        onChange={choose}
        columns={2}
        options={[
          { value: 'all', label: t('plays_all_day'), help: t('plays_all_day_help') },
          { value: 'hours', label: t('plays_at_certain_times'), help: t('plays_at_certain_times_help') },
          { value: 'often', label: t('plays_now_and_then'), help: t('plays_now_and_then_help') },
          { value: 'code', label: t('i_manage_it_in_the_audio'), help: t('available_as_a_source') },
        ]}
      />
      {how === 'all' && (
        <Field label={t('how_often_weight', { weight: v.weight })} help={others.length ? t('share_of_the_tracks', { percent: Math.round((100 * v.weight) / (v.weight + sum)), names: named(others) }) : t('the_only_one_all_day')}>
          <input type="range" min={1} max={25} value={v.weight} onChange={(e) => f.set('weight', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
        </Field>
      )}
      {how === 'often' && (
        <>
          <div className="grid items-start gap-4 sm:grid-cols-2">
            <Field label={t('how_often')}>
              <Select value={v.type} onChange={(e) => f.set('type', e.target.value as Playlist['type'])}>
                <option value="per_songs">{t('one_every_so_many_tracks')}</option>
                <option value="per_minutes">{t('one_every_so_many_minutes')}</option>
                <option value="per_hour">{t('once_an_hour')}</option>
              </Select>
            </Field>
            {v.type === 'per_songs' ? (
              <Field label={t('every_how_many_tracks')}>
                <NumberInput unit={t('tracks_lowercase')} min={1} {...f.num('per_songs')} />
              </Field>
            ) : v.type === 'per_minutes' ? (
              <Field label={t('every_how_many_minutes')}>
                <NumberInput unit="min" min={1} {...f.num('per_minutes')} />
              </Field>
            ) : (
              <Field label={t('at_minute')} help={t('for_example_at_first_at_second', { first: showHhmm(900 + v.per_hour_minute), second: showHhmm(1000 + v.per_hour_minute) })}>
                <NumberInput min={0} max={59} {...f.num('per_hour_minute')} />
              </Field>
            )}
          </div>
          <Switch {...f.flag('is_jingle')} label={t('theyre_jingles_or_announcements')} help={t('they_dont_appear_in_the_history')} />
        </>
      )}
      {(how === 'often' || how === 'code') && <Switch checked={!!v.schedule?.length} onChange={(x) => f.set('schedule', x ? [newSlot()] : [])} label={t('plays_at_certain_times')} />}
      {!!v.schedule?.length && <ScheduleEditor keep value={v.schedule} onChange={(x) => f.set('schedule', x)} />}
      {how === 'hours' && (
        <>
          <Rest all={all} but={v.id} />
          <Fold title={t('if_two_play_at_the_same_time')} note={t('weight_n', { n: v.weight })}>
            <Field label={t('how_often_weight', { weight: v.weight })} help={t('they_take_turns_by_weight')}>
              <input type="range" min={1} max={25} value={v.weight} onChange={(e) => f.set('weight', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
            </Field>
          </Fold>
        </>
      )}
    </>
  )
}

export function PlaylistForm({ p, onClose, onSaved, tab: first = 'what' }: { p?: Partial<Playlist>; onClose: () => void; onSaved?: (id: number) => void; tab?: 'what' | 'when' | 'options' }) {
  const s = useStation()
  const qc = useQueryClient()
  const all = usePlaylists().data ?? []
  const f = useForm<Playlist>({ ...blank, color: COLORS[all.length % COLORS.length], ...p } as Playlist)
  const [tab, setTab] = useState(first)
  const kept = useRef<Slot[]>([]) // the times, for who changes their mind and comes back
  const v = f.v
  const songs = all.filter((x) => x.source === 'songs' && x.id !== v.id)
  const g = useShared<Playlist>({
    kind: 'playlists',
    row: all.find((x) => x.id === v.id),
    v,
    set: f.setV,
    fields: {
      name: [t('name')],
      color: [t('color')],
      description: [t('notes')],
      source: [t('what_it_plays'), (x) => ({ songs: t('tracks_from_your_music'), group: t('a_lineup_of_other_playlists'), remote: t('a_stream_or_playlist') })[x as Playlist['source']]],
      order: [t('track_order'), (x) => ({ shuffle: t('shuffled_each_one_once_before_repeating'), random: t('picked_at_random_every_time'), sequential: t('in_the_order_i_decide') })[x as Playlist['order']]],
      type: [t('when_it_plays'), (x) => whenText({ ...v, type: x, schedule: [] })],
      weight: [t('how_often')],
      per_songs: [t('every_how_many_tracks')],
      per_minutes: [t('every_how_many_minutes')],
      per_hour_minute: [t('at_minute')],
      schedule: [t('when_it_plays'), (x) => (x?.days ? slotText(x) : String(x))],
      count: [t('how_many_tracks')],
      playlist_id: [t('lineup'), (x) => all.find((y) => y.id === x)?.name ?? '?'],
      members: [t('lineup'), (x) => (x?.playlist_id ? `${plural(x.count, 'n_tracks')}: ${all.find((y) => y.id === x.playlist_id)?.name ?? '?'}` : String(x))],
      remote_url: [t('address')],
      remote_buffer: [t('safety_margin')],
    },
  })
  return (
    <FormDialog
      open
      size="lg"
      title={v.id ? t('settings_of_name', { name: p?.name }) : t('new_playlist')}
      action={v.id ? t('save') : t('create_the_playlist')}
      onClose={onClose}
      onSubmit={async () => {
        if (!v.name.trim()) {
          setTab('what')
          throw new Error(t('give_the_playlist_a_name'))
        }
        const r = v.id ? (await g.save()).row : await api.post(s.base + '/playlists', v)
        for (const k of ['playlists', 'playlist', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        onClose()
        onSaved?.(r.id)
      }}
    >
      {g.line}
      <Segmented
        label={t('section')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'what', label: t('what_it_plays') },
          { value: 'when', label: t('when_it_plays') },
          { value: 'options', label: t('options') },
        ]}
      />
      {tab === 'what' && (
        <>
          <div className="grid gap-4 sm:grid-cols-[1fr_auto]">
            <Field label={t('name')}>
              <Input autoFocus {...f.text('name')} />
            </Field>
            <Field label={t('color')} help={t('on_the_tape')}>
              <input type="color" className="h-10 w-24 rounded-ctl border border-line bg-surface p-1" value={v.color || '#2f6f73'} onChange={(e) => f.set('color', e.target.value)} />
            </Field>
          </div>
          <Choice
            value={v.source}
            onChange={(x) => f.set('source', x)}
            options={[
              { value: 'songs', label: t('tracks_from_your_music'), help: t('add_them_by_hand_or_link') },
              { value: 'group', label: t('a_lineup_of_other_playlists'), help: t('a_repeating_sequence_for_example_1') },
              { value: 'remote', label: t('a_stream_or_playlist'), help: t('rebroadcasts_an_external_address') },
            ]}
          />
          {v.source === 'songs' && (
            <Field label={t('track_order')}>
              <Select value={v.order} onChange={(e) => f.set('order', e.target.value as any)}>
                <option value="shuffle">{t('shuffled_each_one_once_before_repeating')}</option>
                <option value="random">{t('picked_at_random_every_time')}</option>
                <option value="sequential">{t('in_the_order_i_decide')}</option>
              </Select>
            </Field>
          )}
          {v.source === 'songs' && <Smart value={v.smart} onChange={(x) => f.set('smart', x)} />}
          {v.source === 'songs' && !v.is_jingle && <Switch {...f.flag('mix')} label={t('mix_the_tracks_like_a_dj')} help={t('the_beats_go_together_and_the_next')} />}
          {v.source === 'group' && (
            <div className="grid gap-2">
              <p className="text-sm font-semibold">{t('lineup')}</p>
              {(v.members ?? []).map((m, i) => {
                const move = (d: number) => {
                  const l = [...v.members]
                  ;[l[i], l[i + d]] = [l[i + d], l[i]]
                  f.set('members', l)
                }
                const set = (o: object) => f.set('members', v.members.map((x, j) => (j === i ? { ...x, ...o } : x)))
                return (
                  <div key={i} className="flex flex-wrap items-center gap-2">
                    <span className="num w-6 text-center text-sm text-muted">{i + 1}</span>
                    <input aria-label={t('how_many_tracks')} type="number" min={1} max={50} className="ctl num w-20!" value={m.count} onChange={(e) => set({ count: Number(e.target.value) })} />
                    <span className="text-sm">{t('from_lowercase')}</span>
                    <Select aria-label={t('playlist')} className="min-w-40 flex-1" value={m.playlist_id} onChange={(e) => set({ playlist_id: Number(e.target.value) })}>
                      {songs.map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.name}
                        </option>
                      ))}
                    </Select>
                    <IconButton label={t('move_up')} disabled={i === 0} onClick={() => move(-1)}>
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton label={t('move_down')} disabled={i === v.members.length - 1} onClick={() => move(1)}>
                      <ArrowDown className="size-4" />
                    </IconButton>
                    <IconButton label={t('remove_the_block')} onClick={() => f.set('members', v.members.filter((_, j) => j !== i))}>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                )
              })}
              {songs.length ? (
                <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => f.set('members', [...(v.members ?? []), { playlist_id: songs[0].id, count: 1 }])}>
                  {t('add_a_block')}
                </Button>
              ) : (
                <p className="text-sm text-muted">{t('first_create_at_least_one_playlist')}</p>
              )}
            </div>
          )}
          {v.source === 'remote' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('address')} className="sm:col-span-2">
                <Input type="url" placeholder="https://…" {...f.text('remote_url')} />
              </Field>
              <Field label={t('what_it_is')}>
                <Select {...f.text('remote_type')}>
                  <option value="stream">{t('a_live_stream')}</option>
                  <option value="playlist">{t('a_list_of_files_m3u')}</option>
                </Select>
              </Field>
              <Field label={t('safety_margin')} help={t('how_many_seconds_to_store_up')}>
                <NumberInput unit="s" {...f.num('remote_buffer')} />
              </Field>
            </div>
          )}
          <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-ctl bg-sunken px-4 py-2.5 text-sm">
            <span>
              <strong>{t('when_it_plays')}:</strong> {whenText(v)}
            </span>
            <Button
              small
              onClick={(e) => {
                setTab('when')
                e.currentTarget.form?.querySelector<HTMLElement>('[role=group] button:nth-child(2)')?.focus() // this one goes away
              }}
            >
              {t('edit')}
            </Button>
          </div>
        </>
      )}
      {tab === 'when' && <When f={f} all={all} kept={kept} />}
      {tab === 'options' && (
        <div className="grid gap-3">
          <Switch {...f.flag('is_enabled')} label={t('on')} help={t('when_its_off_it_keeps')} />
          <Switch {...f.flag('interrupt')} label={t('interrupts_the_current_track')} help={t('at_the_set_time_it_starts')} />
          <Switch {...f.flag('avoid_duplicates')} label={t('avoid_close_repeats')} help={t('doesnt_play_the_same_title')} />
          <Switch {...f.flag('is_jingle')} label={t('theyre_jingles_or_announcements')} help={t('they_dont_appear_in_the_history')} />
          <Switch {...f.flag('include_in_requests')} label={t('can_be_requested')} help={t('if_listener_requests_are_turned_on')} />
          <Switch {...f.flag('include_in_on_demand')} label={t('can_be_listened_to_on_demand')} help={t('if_listening_to_single_tracks')} />
          <Field label={t('notes')}>
            <Textarea {...f.text('description')} />
          </Field>
        </div>
      )}
    </FormDialog>
  )
}
