import { useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { showHhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Playlist } from '@/lib/types'
import { Button, Choice, Field, FormDialog, IconButton, Input, NumberInput, Segmented, Select, Switch, Textarea, useForm } from '.'
import { usePlaylists } from './tape'
import { ScheduleEditor, slotText } from './schedule-editor'

export const COLORS = ['#2f6f73', '#c2553a', '#7a5195', '#b8860b', '#3b6fb6', '#8a4f6d', '#4f7a3a', '#a0522d']

/** When it plays, in one sentence. */
export function whenText(p: Playlist): string {
  const when =
    p.type === 'per_songs'
      ? t('One every {count}', { count: plural(p.per_songs, '{n} track', '{n} tracks') })
      : p.type === 'per_minutes'
        ? t('One every {count}', { count: plural(p.per_minutes, '{n} minute', '{n} minutes') })
        : p.type === 'per_hour'
          ? t('Every hour, at minute {minute}', { minute: p.per_hour_minute })
          : p.type === 'advanced'
            ? t('Managed by the audio code')
            : t('In rotation')
  if (!p.schedule.length) return p.type === 'default' ? t('{when} all day', { when: when }) : when
  if (p.schedule.length > 1) return t('{when}, in {n} time slots', { when: when, n: p.schedule.length })
  const s = slotText(p.schedule[0])
  return p.type === 'default' ? s : `${when}, ${s.toLowerCase()}`
}

const blank: Partial<Playlist> = {
  name: '', description: '', color: '', is_enabled: true, type: 'default', source: 'songs', order: 'shuffle', weight: 3, per_songs: 5, per_minutes: 30, per_hour_minute: 0, is_jingle: false, avoid_duplicates: true, interrupt: false,
  include_in_requests: true, include_in_on_demand: true, remote_url: '', remote_type: 'stream', remote_buffer: 10, members: [], schedule: [],
}

export function PlaylistForm({ p, onClose, onSaved, tab: first = 'what' }: { p?: Partial<Playlist>; onClose: () => void; onSaved?: (id: number) => void; tab?: 'what' | 'when' | 'options' }) {
  const s = useStation()
  const qc = useQueryClient()
  const all = usePlaylists().data ?? []
  const f = useForm<Playlist>({ ...blank, color: COLORS[all.length % COLORS.length], ...p } as Playlist)
  const [tab, setTab] = useState(first)
  const v = f.v
  const songs = all.filter((x) => x.source === 'songs' && x.id !== v.id)
  return (
    <FormDialog
      open
      size="lg"
      title={v.id ? t('Settings of {name}', { name: p?.name }) : t('New playlist')}
      action={v.id ? t('Save') : t('Create the playlist')}
      onClose={onClose}
      onSubmit={async () => {
        if (!v.name.trim()) {
          setTab('what')
          throw new Error(t('Give the playlist a name'))
        }
        const r = v.id ? await api.put(`${s.base}/playlists/${v.id}`, v) : await api.post(s.base + '/playlists', v)
        for (const k of ['playlists', 'playlist', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        onClose()
        onSaved?.(r.id)
      }}
    >
      <Segmented
        label={t('Section')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'what', label: t('What it plays') },
          { value: 'when', label: t('When it plays') },
          { value: 'options', label: t('Options') },
        ]}
      />
      {tab === 'what' && (
        <>
          <div className="grid gap-4 sm:grid-cols-[1fr_auto]">
            <Field label={t('Name')}>
              <Input autoFocus {...f.text('name')} />
            </Field>
            <Field label={t('Color')} help={t('On the tape and in the schedule')}>
              <input type="color" className="h-10 w-24 rounded-ctl border border-line bg-surface p-1" value={v.color || '#2f6f73'} onChange={(e) => f.set('color', e.target.value)} />
            </Field>
          </div>
          <Choice
            value={v.source}
            onChange={(x) => f.set('source', x)}
            options={[
              { value: 'songs', label: t('Tracks from your music'), help: t('Add them by hand or link a folder.') },
              { value: 'group', label: t('A lineup of other playlists'), help: t('A repeating sequence: for example 1 jingle, 3 new releases, 1 classic.') },
              { value: 'remote', label: t('A stream or playlist on the internet'), help: t('Rebroadcasts an external address in the time slots you choose.') },
            ]}
          />
          {v.source === 'songs' && (
            <Field label={t('Track order')}>
              <Select value={v.order} onChange={(e) => f.set('order', e.target.value as any)}>
                <option value="shuffle">{t('Shuffled: each one once before repeating')}</option>
                <option value="random">{t('Picked at random every time')}</option>
                <option value="sequential">{t('In the order I decide')}</option>
              </Select>
            </Field>
          )}
          {v.source === 'group' && (
            <div className="grid gap-2">
              <p className="text-sm font-semibold">{t('Lineup')}</p>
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
                    <input aria-label={t('How many tracks')} type="number" min={1} max={50} className="ctl num w-20!" value={m.count} onChange={(e) => set({ count: Number(e.target.value) })} />
                    <span className="text-sm">{t('from')}</span>
                    <Select aria-label={t('Playlist')} className="min-w-40 flex-1" value={m.playlist_id} onChange={(e) => set({ playlist_id: Number(e.target.value) })}>
                      {songs.map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.name}
                        </option>
                      ))}
                    </Select>
                    <IconButton label={t('Move up')} disabled={i === 0} onClick={() => move(-1)}>
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton label={t('Move down')} disabled={i === v.members.length - 1} onClick={() => move(1)}>
                      <ArrowDown className="size-4" />
                    </IconButton>
                    <IconButton label={t('Remove the block')} onClick={() => f.set('members', v.members.filter((_, j) => j !== i))}>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                )
              })}
              {songs.length ? (
                <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => f.set('members', [...(v.members ?? []), { playlist_id: songs[0].id, count: 1 }])}>
                  {t('Add a block')}
                </Button>
              ) : (
                <p className="text-sm text-muted">{t('First create at least one playlist of tracks.')}</p>
              )}
            </div>
          )}
          {v.source === 'remote' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Address')} className="sm:col-span-2">
                <Input type="url" placeholder="https://…" {...f.text('remote_url')} />
              </Field>
              <Field label={t('What it is')}>
                <Select {...f.text('remote_type')}>
                  <option value="stream">{t('A live stream')}</option>
                  <option value="playlist">{t('A list of files (M3U or PLS)')}</option>
                </Select>
              </Field>
              <Field label={t('Safety margin')} help={t('How many seconds to store up before starting.')}>
                <NumberInput unit="s" {...f.num('remote_buffer')} />
              </Field>
            </div>
          )}
        </>
      )}
      {tab === 'when' && (
        <>
          <Choice
            value={v.type}
            onChange={(x) => f.set('type', x)}
            options={[
              { value: 'default', label: t('In rotation'), help: t("It's the normal programming. The higher the weight, the more often it's chosen.") },
              { value: 'per_songs', label: t('One every so many tracks'), help: t('Good for jingles.') },
              { value: 'per_minutes', label: t('One every so many minutes') },
              { value: 'per_hour', label: t('Once an hour'), help: t('At an exact minute: news, time signal.') },
              { value: 'advanced', label: t('I manage it in the audio code'), help: t("Available as a source in the advanced configuration; it doesn't play on its own.") },
            ]}
          />
          {v.type === 'default' && (
            <Field label={t('Weight: {weight}', { weight: v.weight })} help={t('It only matters compared with the other playlists in rotation at the same time.')}>
              <input type="range" min={1} max={25} value={v.weight} onChange={(e) => f.set('weight', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
            </Field>
          )}
          {v.type === 'per_songs' && (
            <Field label={t('Every how many tracks')} className="max-w-48">
              <NumberInput unit={t('tracks')} {...f.num('per_songs')} />
            </Field>
          )}
          {v.type === 'per_minutes' && (
            <Field label={t('Every how many minutes')} className="max-w-48">
              <NumberInput unit="min" {...f.num('per_minutes')} />
            </Field>
          )}
          {v.type === 'per_hour' && (
            <Field label={t('At minute')} help={t('For example at {first}, at {second}…', { first: showHhmm(900 + v.per_hour_minute), second: showHhmm(1000 + v.per_hour_minute) })} className="max-w-56">
              <NumberInput {...f.num('per_hour_minute')} />
            </Field>
          )}
          <div className="grid gap-2">
            <p className="text-sm font-semibold">{t('Time slots')}</p>
            <p className="text-[13px] leading-snug text-muted">{t('Without time slots the playlist is always available. With a time slot it only plays at that time, and comes before the playlists in rotation.')}</p>
            <ScheduleEditor value={v.schedule ?? []} onChange={(x) => f.set('schedule', x)} />
          </div>
        </>
      )}
      {tab === 'options' && (
        <div className="grid gap-3">
          <Switch {...f.flag('is_enabled')} label={t('On')} help={t("When it's off it keeps its tracks but doesn't go on air.")} />
          <Switch {...f.flag('interrupt')} label={t('Interrupts the current track')} help={t('At the set time it starts right away, instead of waiting for the track to end.')} />
          <Switch {...f.flag('avoid_duplicates')} label={t('Avoid close repeats')} help={t("Doesn't play the same title or artist again if they were on recently.")} />
          <Switch {...f.flag('is_jingle')} label={t("They're jingles or announcements")} help={t("They don't appear in the history, on the public page or in apps: the previous track stays visible.")} />
          <Switch {...f.flag('include_in_requests')} label={t('Can be requested')} help={t('If listener requests are turned on.')} />
          <Switch {...f.flag('include_in_on_demand')} label={t('Can be listened to on demand')} help={t('If listening to single tracks is turned on for the public page.')} />
          <Field label={t('Notes')}>
            <Textarea {...f.text('description')} />
          </Field>
        </div>
      )}
    </FormDialog>
  )
}
