import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, SlidersHorizontal, Star, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { locale, plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { hour, int, listed } from '@/lib/format'
import { useMe, useStation } from '@/lib/station'
import type { Broadcast, HlsStream, Meanwhile, Media, Mount, Relay } from '@/lib/types'
import { Button, Choice, CopyText, Field, FilePick, FormDialog, Input, Loading, Menu, NumberInput, Page, Panel, Section, Sections, Select, Switch, Table, Tabs, Tag, Textarea, confirm, cx, useAction, useForm } from '@/ui'
import { Cost } from '@/ui/cost'
import { SafetySettings } from '@/ui/safety'
import { SongPicker, mediaTitle } from '@/ui/song-picker'
import { usePlaylists } from '@/ui/tape'
import { ByEar } from './ear'
import { useStationForm } from './settings'

/** Everything about how the station sounds and is delivered, in one place. */
export function AudioPage() {
  const { view = 'quality' } = useParams()
  const s = useStation()
  const f = useStationForm()
  const admin = !!useMe().data?.user.is_admin // these settings run code on the server
  const profile = s.can('profile')
  const tabs = [
    { id: 'quality', label: t('quality_and_addresses'), show: true },
    { id: 'sound', label: t('sound'), show: profile },
    { id: 'ear', label: t('by_ear'), show: profile || s.can('mounts') },
    { id: 'live', label: t('live_shows_and_delay'), show: profile },
    { id: 'servers', label: t('external_servers'), show: true },
    { id: 'advanced', label: t('advanced'), show: profile && admin },
  ].filter((x) => x.show)
  if (!tabs.some((x) => x.id === view)) return <Navigate to={s.link('audio')} replace />
  return (
    <Page title={t('audio')} intro={t('how_the_station_sounds_in_which')}>
      <Tabs items={tabs.map((x) => ({ to: s.link(x.id === 'quality' ? 'audio' : `audio/${x.id}`), label: x.label, end: true }))} />
      <div className="grid grid-cols-[minmax(0,1fr)] gap-6 [&>section:first-child]:border-0 [&>section:first-child]:pt-0">
      {!f.ready ? (
        <Loading rows={10} />
      ) : view === 'quality' ? (
        <Quality />
      ) : view === 'sound' ? (
        <Sound f={f} admin={admin} />
      ) : view === 'ear' ? (
        <ByEar />
      ) : view === 'live' ? (
        <LiveAndDelay f={f} />
      ) : view === 'servers' ? (
        <Servers />
      ) : (
        <Advanced f={f} />
      )}
      </div>
      {f.bar}
    </Page>
  )
}
type Form = ReturnType<typeof useStationForm>

// ---------------------------------------------------------------- qualities

const FORMATS: [string, string][] = [
  ['mp3', t('mp3_works_everywhere')],
  ['aac', t('aac_sounds_better_at_the_same')],
  ['aacplus', t('aac_plus_for_slow_connections_up')],
  ['opus', t('opus_the_best_at_low_bitrates')],
  ['ogg', 'Ogg Vorbis'],
  ['flac', t('flac_lossless_uses_a_lot')],
]
const fmt = (f: string, b: number) => (f === 'flac' ? 'FLAC' : `${{ mp3: 'MP3', aac: 'AAC', aacplus: 'AAC+', opus: 'Opus', ogg: 'Ogg Vorbis' }[f] ?? f} ${b} kbps`)
const EXT: Record<string, string> = { mp3: 'mp3', aac: 'aac', aacplus: 'aac', opus: 'opus', ogg: 'ogg', flac: 'flac' }

/** The same three sets the server knows (core/quality.go). */
const SETS = [
  { id: 'best', main: 320, steps: [64, 128, 320], label: t('best_sound') },
  { id: 'balanced', main: 192, steps: [48, 96, 192], label: t('balanced') },
  { id: 'light', main: 128, steps: [32, 64, 128], label: t('light_for_servers_with_little_bandwidth') },
]

function useAgain() {
  const s = useStation()
  const qc = useQueryClient()
  return () => {
    for (const k of ['mounts', 'hls', 'relays', 'overview', 'station', 'health']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
}

function useDelete() {
  const s = useStation()
  const { run } = useAction()
  const again = useAgain()
  return async (path: string, name: string, body?: string) => {
    if (await confirm({ title: t('delete_name_question', { name }), body, action: t('delete'), danger: true })) await run('d', () => api.del(s.base + path).then(again), t('deleted'))
  }
}

const Address = ({ title, help, children, action }: { title: string; help: string; children?: ReactNode; action?: ReactNode }) => (
  <div className="grid gap-2 border-t border-line/60 px-5 py-4 first:border-0">
    <div className="flex items-start justify-between gap-4">
      <div>
        <p className="font-semibold">{title}</p>
        <p className="max-w-[60ch] text-note leading-snug text-muted">{help}</p>
      </div>
      {action}
    </div>
    {children}
  </div>
)

function Quality() {
  const s = useStation()
  const { run } = useAction()
  const again = useAgain()
  const del = useDelete()
  const nav = useNavigate()
  const st = s.overview?.station
  const mounts = useQuery({ queryKey: [s.id, 'mounts'], queryFn: () => api.get<Mount[]>(s.base + '/mounts') })
  const hls = useQuery({ queryKey: [s.id, 'hls'], queryFn: () => api.get<HlsStream[]>(s.base + '/hls') })
  const [edit, setEdit] = useState<{ kind: 'own' | 'auto'; id?: number } | null>(null)
  const np = s.overview?.nowplaying
  const can = s.can('mounts')
  if (!mounts.data || !hls.data || !st) return <Loading rows={8} />
  const url = (x: Mount) => x.custom_url || `${location.origin}/listen/${st.short_name}/${x.name}`
  const main = mounts.data.find((x) => x.is_default) ?? mounts.data[0]
  const own = [...mounts.data].sort((a, b) => Number(b === main) - Number(a === main) || b.bitrate - a.bitrate)
  const auto = [...hls.data].sort((a, b) => b.bitrate - a.bitrate)
  const steps = [...auto].reverse().map((x) => x.bitrate).join()
  const current = SETS.find((x) => own.length === 1 && main?.bitrate === x.main && steps === x.steps.join())?.id
  const running = !!s.overview?.status.running && s.can('broadcast')
  const pick = async (x: (typeof SETS)[number]) => {
    const extra = own.length > 1 ? t('the_main_address_stays_the_same') : t('the_addresses_stay_the_same')
    if (await confirm({ title: t('use_the_name_set', { name: x.label }), body: `${extra} ${running ? t('the_station_restarts_people_listening_hear') : ''}`, action: t('use_it') })) await run('set', () => api.post(s.base + '/quality', { set: x.id }).then(() => (running ? api.post(s.base + '/restart') : null)).then(again), t('qualities_updated'))
  }
  return (
    <>
      <Panel title={t('addresses_to_share')} flush>
        <Address title={t('main_address')} help={t('for_apps_smart_speakers_car_radios')}>
          {main ? <CopyText text={url(main)} label={t('copy_the_main_address')} /> : <p className="text-sm">{t('add_a_quality_with_its_own')}</p>}
        </Address>
        <Address
          title={t('automatic_quality_hls')}
          help={t('for_phones_and_unstable_networks')}
          action={can && <Switch checked={st.enable_hls} onChange={(on) => void run('hls', () => api.post(s.base + '/quality', { hls: on }).then(again))} label={<span className="sr-only">{t('automatic_quality_hls')}</span>} />}
        >
          {st.enable_hls && <CopyText text={`${location.origin}/hls/${st.short_name}/live.m3u8`} label={t('copy_the_automatic_address')} />}
          {!st.enable_hls && <Cost of="hls" />}
        </Address>
      </Panel>

      <Panel
        title={t('qualities')}
        flush
        actions={
          can && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setEdit({ kind: 'own' })}>
              {t('add_a_quality')}
            </Button>
          )
        }
      >
        <Table head={[t('quality'), t('how_it_reaches_people'), { label: t('listening'), className: 'text-right max-sm:hidden' }, '']}>
          {own.map((x) => (
            <tr key={'own' + x.id} className="row-hover">
              <td>
                <span className="font-semibold whitespace-nowrap">{fmt(x.format, x.bitrate)}</span>
                {x.display_name && x.display_name !== fmt(x.format, x.bitrate) && <span className="block text-note text-muted">{x.display_name}</span>}
              </td>
              <td>
                <span className="flex flex-wrap items-center gap-1.5">
                  {x === main ? <Tag tone="brand">{t('main_address')}</Tag> : <Tag>{t('its_own_address')}</Tag>}
                  {x.only_supporters ? <Tag>{t('only_for_who_supports_the_station')}</Tag> : !x.is_visible && <Tag>{t('hidden')}</Tag>}
                  {x.relay_url && <Tag>{t('rebroadcast')}</Tag>}
                  {x.sound && <Tag>{x.sound === 'ear' ? t('its_own_sound') : t('untouched_sound')}</Tag>}
                </span>
                {x !== main && <CopyText text={url(x)} label={t('copy_the_address_of_name', { name: x.name })} />}
              </td>
              <td className="num text-right max-sm:hidden">{np?.mounts.find((y) => y.id === x.id && y.kind !== 'relay')?.listeners ?? 0}</td>
              <td className="text-right">
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit({ kind: 'own', id: x.id }) },
                      !x.relay_url && { label: t('change_how_it_sounds'), icon: <SlidersHorizontal />, onClick: () => void nav(s.link(`audio/ear?of=${x.id}`)) },
                      x !== main && { label: t('make_it_the_main_one'), icon: <Star />, onClick: () => void run('p', () => api.put(`${s.base}/mounts/${x.id}`, { ...x, is_default: true }).then(again)) },
                      { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/mounts/${x.id}`, x.name, t('anyone_listening_to_it_is_disconnected')) },
                    ]}
                  />
                )}
              </td>
            </tr>
          ))}
          {auto.map((x) => (
            <tr key={'auto' + x.id} className={cx('row-hover', !st.enable_hls && 'opacity-55')}>
              <td className="font-semibold whitespace-nowrap">{fmt(x.format, x.bitrate)}</td>
              <td>
                <span className="flex flex-wrap gap-1.5">
                  <Tag>{st.enable_hls ? t('in_the_automatic_quality') : t('automatic_quality_is_off')}</Tag>
                  {st.broadcast.hls_sound && <Tag>{st.broadcast.hls_sound === 'ear' ? t('its_own_sound') : t('untouched_sound')}</Tag>}
                </span>
              </td>
              <td className="num text-right text-muted max-sm:hidden">–</td>
              <td className="text-right">
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: fmt(x.format, x.bitrate) })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit({ kind: 'auto', id: x.id }) },
                      st.enable_hls && s.can('profile') && { label: t('change_how_it_sounds'), icon: <SlidersHorizontal />, onClick: () => void nav(s.link('audio/ear?of=auto')) },
                      { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/hls/${x.id}`, fmt(x.format, x.bitrate)) },
                    ]}
                  />
                )}
              </td>
            </tr>
          ))}
        </Table>
      </Panel>

      {can && (
        <Panel title={t('when_the_sound_is_encoded')}>
          <div className="max-w-[72ch]">
            <Switch
              checked={!!st.broadcast.encode_on_demand || st.broadcast.sleep_minutes > 0}
              disabled={st.broadcast.sleep_minutes > 0}
              onChange={(on) => void run('demand', () => api.post(s.base + '/quality', { on_demand: on }).then(again))}
              label={t('only_while_somebody_listens')}
              help={t('each_quality_rests_when_nobody')}
            />
          </div>
        </Panel>
      )}

      {can && <Sleeps minutes={st.broadcast.sleep_minutes ?? 0} again={again} />}

      {can && (
        <Panel title={t('ready_made_sets')}>
          <p className="-mt-1 mb-4 max-w-[68ch] text-sm text-muted">{t('one_click_sets_the_main_address')}</p>
          <ul className="grid gap-3 lg:grid-cols-3">
            {SETS.map((x) => (
              <li key={x.id} className={cx('grid content-between gap-4 rounded-ctl border p-4', current === x.id ? 'border-brand bg-brand-soft/50' : 'border-line')}>
                <div className="grid gap-1">
                  <p className="font-semibold">{x.label}</p>
                  <p className="text-note leading-snug text-muted">{t('main_address_at_main_kbps_automatic', { main: x.main, low: x.steps[0], high: x.steps[2] })}</p>
                  <p className="text-note leading-snug text-muted">{t('with_100_listeners_the_server_sends', { n: int(x.main / 10) })}</p>
                </div>
                {current === x.id ? (
                  <Tag tone="brand">{t('in_use')}</Tag>
                ) : (
                  <Button small className="justify-self-start" onClick={() => void pick(x)}>
                    {t('use_it')}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {edit?.kind === 'own' && <MountForm key={edit.id ?? 'new'} m={mounts.data.find((x) => x.id === edit.id) ?? {}} onClose={() => setEdit(null)} again={again} top={!edit.id && <Kind v="own" set={(kind) => setEdit({ kind })} />} />}
      {edit?.kind === 'auto' && <HlsForm key={edit.id ?? 'new'} h={hls.data.find((x) => x.id === edit.id) ?? {}} onClose={() => setEdit(null)} again={again} top={!edit.id && <Kind v="auto" set={(kind) => setEdit({ kind })} />} />}
    </>
  )
}

/** What the server says does not let it sleep: see core/nap.go. */
const AWAKE: Record<string, string> = {
  listeners: t('awake_for_listeners'),
  live: t('awake_for_live'),
  video: t('awake_for_video'),
  calls: t('awake_for_calls'),
  shared_show: t('awake_for_shared_show'),
  relays: t('awake_for_relays'),
  standby: t('awake_for_standby'),
  sponsors: t('awake_for_sponsors'),
  recording: t('awake_for_recording'),
}

/** The whole station rests, and not only its encoders. */
function Sleeps({ minutes, again }: { minutes: number; again: () => void }) {
  const s = useStation()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'sleep', minutes], queryFn: () => api.get<{ since: string | null; awake: string[] }>(s.base + '/sleep'), refetchInterval: 5000, enabled: minutes > 0 })
  const set = (m: number) => void run('sleep', () => api.post(s.base + '/quality', { sleep: m }).then(again), t('saved'))
  return (
    <Panel title={t('when_nobody_listens')}>
      <div className="grid max-w-[72ch] gap-4">
        <Switch checked={minutes > 0} onChange={(on) => set(on ? 10 : 0)} label={t('the_whole_station_sleeps')} help={t('the_station_turns_off_when_nobody')} />
        {minutes > 0 && (
          <>
            <Field label={t('it_falls_asleep_after')}>
              <Select value={String(minutes)} onChange={(e) => set(Number(e.target.value))} className="max-w-60">
                {[...new Set([5, 10, 20, 30, 60, minutes])].sort((a, b) => a - b).map((m) => (
                  <option key={m} value={m}>
                    {plural(m, 'n_minutes_without_listeners')}
                  </option>
                ))}
              </Select>
            </Field>
            {q.data && (
              <p className="text-sm" role="status">
                {q.data.since ? t('asleep_since_time', { time: hour(q.data.since, s.overview?.nowplaying.station.timezone) }) : q.data.awake.length ? t('awake_because', { why: listed(q.data.awake.map((w) => AWAKE[w])) }) : t('awake_and_about_to_sleep')}
              </p>
            )}
          </>
        )}
      </div>
    </Panel>
  )
}

const Kind = ({ v, set }: { v: 'own' | 'auto'; set: (v: 'own' | 'auto') => void }) => (
  <Choice
    value={v}
    onChange={set}
    columns={2}
    options={[
      { value: 'own', label: t('with_its_own_address'), help: t('people_or_a_site_choose_it') },
      { value: 'auto', label: t('in_the_automatic_quality'), help: t('the_phone_picks') },
    ]}
  />
)

const bitrates = [32, 48, 64, 96, 128, 160, 192, 256, 320]
// Ogg begins at 48 kbps and AAC+ ends at 128: the server does the same.
const near = (format: string, b: number) => (format === 'ogg' ? Math.max(b, 48) : format === 'aacplus' ? Math.min(b, 128) : b)
const Bitrate = ({ value, onChange, format = 'mp3', ...p }: { value: number; onChange: (v: number) => void; format?: string }) => (
  <Select {...p} value={value} onChange={(e) => onChange(Number(e.target.value))}>
    {[...new Set([...bitrates.map((b) => near(format, b)), value])]
      .sort((a, b) => a - b)
      .map((b) => (
        <option key={b} value={b}>
          {b} kbps
        </option>
      ))}
  </Select>
)

function MountForm({ m, onClose, again, top }: { m: Partial<Mount>; onClose: () => void; again: () => void; top: ReactNode }) {
  const s = useStation()
  const f = useForm<Partial<Mount>>({ name: '', display_name: '', format: 'mp3', bitrate: 128, is_visible: true, only_supporters: false, is_default: false, relay_url: '', custom_url: '', max_listener_hours: 0, ...m })
  const [intro, setIntro] = useState<File | null>(null)
  const [drop, setDrop] = useState(false)
  const canIntro = ['mp3', 'aac', 'aacplus'].includes(f.v.format!)
  const kbps = near(f.v.format!, f.v.bitrate!)
  const suggested = `${f.v.format}${f.v.format === 'flac' ? '' : `-${kbps}`}.${EXT[f.v.format!]}`
  return (
    <FormDialog
      open
      size="lg"
      title={m.id ? t('edit_name', { name: m.name }) : t('new_quality')}
      onClose={onClose}
      onSubmit={async () => {
        const v = { ...f.v, bitrate: kbps, name: f.v.name || suggested }
        const r = m.id ? await api.put(`${s.base}/mounts/${m.id}`, v) : await api.post(s.base + '/mounts', v)
        if (intro && canIntro) await api.upload(`${s.base}/mounts/${r.id}/intro`, intro)
        else if (drop) await api.del(`${s.base}/mounts/${r.id}/intro`)
        again()
        onClose()
      }}
    >
      {top}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('format')}>
          <Select {...f.text('format')}>
            {FORMATS.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        {f.v.format !== 'flac' && (
          <Field label={t('bitrate')}>
            <Bitrate format={f.v.format} value={kbps} onChange={(v) => f.set('bitrate', v)} />
          </Field>
        )}
        <Field label={t('name_for_listeners')} help={t('if_empty_name', { name: fmt(f.v.format!, kbps) })}>
          <Input placeholder={t('high_quality')} {...f.text('display_name')} />
        </Field>
        <Field label={t('name_in_the_address')} help={t('it_becomes_host_listen_name', { host: location.host, name: f.v.name || suggested })}>
          <Input required={!!m.id} placeholder={suggested} {...f.text('name')} />
        </Field>
      </div>
      {!f.v.only_supporters && <Switch {...f.flag('is_visible')} label={t('show_it_on_the_public_page')} />}
      {!f.v.only_supporters && <Switch {...f.flag('is_default')} label={t('its_the_main_address')} help={t('the_one_that_starts_when_you')} />}
      {!f.v.is_default && <Switch {...f.flag('only_supporters')} label={t('only_for_who_supports_the_station')} help={t('it_opens_only_with_their_code')} />}
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('intro')}</p>
        <p className="text-note text-muted">{canIntro ? t('a_file_every_listener_hears') : t('only_mp3_and_aac_can_have_an_intro')}</p>
        <div className={cx('flex flex-wrap items-center gap-2', !canIntro && 'hidden')}>
          <FilePick accept="audio/*" onFiles={(x) => setIntro(x[0])}>
            <Upload className="size-4" />
            {intro ? intro.name : m.intro_path && !drop ? t('replace') : t('choose_a_file')}
          </FilePick>
          {m.intro_path && !drop && !intro && (
            <Button variant="danger" onClick={() => setDrop(true)}>
              {t('remove')}
            </Button>
          )}
        </div>
      </div>
      <details className="grid gap-4">
        <summary className="text-sm font-semibold">{t('advanced_options')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <Field label={t('disconnect_after')} help={t('n0_never_useful_for_people')}>
            <NumberInput unit={t('hours')} {...f.num('max_listener_hours')} />
          </Field>
          <Field label={t('different_public_address')} help={t('if_the_stream_goes_through')}>
            <Input type="url" placeholder="https://" {...f.text('custom_url')} />
          </Field>
          <Field label={t('rebroadcast_another_stream')} help={t('in_place_of_your_own_programming')} className="sm:col-span-2">
            <Input type="url" placeholder="https://" {...f.text('relay_url')} />
          </Field>
        </div>
      </details>
    </FormDialog>
  )
}

function HlsForm({ h, onClose, again, top }: { h: Partial<HlsStream>; onClose: () => void; again: () => void; top: ReactNode }) {
  const s = useStation()
  const f = useForm<Partial<HlsStream>>({ name: '', bitrate: 128, ...h })
  const save = () => (h.id ? api.put(`${s.base}/hls/${h.id}`, f.v) : api.post(s.base + '/hls', { ...f.v, name: `aac_${f.v.bitrate}` }))
  return (
    <FormDialog open size={h.id ? 'sm' : 'lg'} title={h.id ? t('edit_name', { name: fmt('aac', h.bitrate!) }) : t('new_quality')} onClose={onClose} onSubmit={() => save().then(again).then(onClose)}>
      {top}
      <Field label={t('bitrate_aac')}>
        <Bitrate value={f.v.bitrate!} onChange={(v) => f.set('bitrate', v)} />
      </Field>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- sound

function Sound({ f, admin }: { f: Form; admin: boolean }) {
  const s = useStation()
  const b = f.sub('broadcast')
  const v = b.v as Broadcast
  return (
    <Sections>
      <Section title={t('between_tracks')}>
        <Choice
          value={v.crossfade_type}
          onChange={(x) => b.set('crossfade_type', x)}
          options={[
            { value: 'normal', label: t('crossfade'), help: t('the_end_of_a_track_overlaps') },
            { value: 'smart', label: t('smart_crossfade'), help: t('looks_at_the_volume') },
            { value: 'none', label: t('one_after_the_other'), help: t('good_for_classical_music_opera') },
          ]}
        />
        {v.crossfade_type !== 'none' && (
          <Field label={t('length_seconds_seconds', { seconds: v.crossfade_seconds.toLocaleString(locale) })}>
            <input type="range" min={0.5} max={12} step={0.5} value={v.crossfade_seconds} onChange={(e) => b.set('crossfade_seconds', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
          </Field>
        )}
        <Switch {...b.flag('auto_cue')} label={t('trim_silence_at_the_beginning')} help={t('tracks_join_at_the_right_point')} />
      </Section>
      <Section title={t('volume')} intro={t('tracks_come_from_different_sources_without')}>
        <Switch {...b.flag('loudness_enabled')} label={t('bring_all_tracks_to_the_same')} help={t('measures_perceived_loudness_ebu_r128')} />
        {v.loudness_enabled && (
          <Field label={t('target')} help={t('from_16_to_14_for_streaming')} className="max-w-64">
            <NumberInput unit="LUFS" {...b.num('loudness_target')} />
          </Field>
        )}
        <Choice
          value={v.processing}
          onChange={(x) => b.set('processing', x)}
          options={[
            { value: 'none', label: t('no_processing'), help: t('the_sound_stays') },
            { value: 'soft', label: t('light_sound_processing'), help: t('a_gentle_compressor_that_lifts') },
            { value: 'radio', label: t('fm_radio'), help: t('a_dense_upfront_sound_like_commercial') },
            { value: 'voice', label: t('speech'), help: t('puts_the_voice_in_front_news') },
            { value: 'ear', label: t('set_by_ear'), help: t('set_by_ear_help') },
            { value: 'stereotool', label: 'Stereo Tool', help: t('thimeos_professional_processor_you_need'), disabled: !admin },
          ]}
        />
        {v.processing === 'ear' && (
          <Link to={s.link('audio/ear')} className="justify-self-start text-sm font-semibold text-brand-ink hover:underline">
            {t('open_by_ear')}
          </Link>
        )}
        {v.processing === 'stereotool' && admin && (
          <div className="grid gap-4 border-l-2 border-line pl-5">
            <Field label={t('library_path')} help={t('the_stereo_tool_so_file_inside')}>
              <Input {...b.text('stereo_tool_library')} placeholder="/var/openregia/stereotool/libStereoTool.so" />
            </Field>
            <Field label={t('preset_path_sts')}>
              <Input {...b.text('stereo_tool_preset')} />
            </Field>
            <Field label={t('license_key')}>
              <Input type="password" autoComplete="off" {...b.text('stereo_tool_key')} />
            </Field>
          </div>
        )}
      </Section>
      <Section title={t('sample_rate_title')} intro={t('sample_rate_intro')}>
        <Choice
          value={v.sample_rate === 48000 ? '48' : '44'}
          onChange={(x) => b.set('sample_rate', x === '48' ? 48000 : 0)}
          options={[
            { value: '44', label: t('rate_441'), help: t('rate_441_help') },
            { value: '48', label: t('rate_48'), help: t('rate_48_help') },
          ]}
        />
        {(v.sample_rate || 0) !== (f.saved().broadcast.sample_rate || 0) && <p role="status" className="text-sm text-muted">{t('rate_changes_note')}</p>}
      </Section>
    </Sections>
  )
}

function LiveAndDelay({ f }: { f: Form }) {
  const b = f.sub('broadcast')
  const v = b.v as Broadcast
  return (
    <Sections>
      <Section title={t('live_shows')}>
        <Switch {...b.flag('record_streams')} label={t('record_all_live_shows')} />
        <Switch {...b.flag('record_voices')} label={t('record_each_voice_on_its_own')} help={t('record_each_voice_help')} />
        {v.record_streams && (
          <Field label={t('clean_up_the_recordings')} help={t(v.record_voices ? 'clean_up_the_recordings_help' : 'clean_up_without_the_voices')} className="max-w-md">
            <Select value={v.clean_recordings ?? ''} onChange={(e) => b.set('clean_recordings', e.target.value as '' | 'copy' | 'use')}>
              <option value="">{t('leave_them_as_they_are')}</option>
              <option value="copy">{t('clean_copy_beside')}</option>
              <option value="use">{t('clean_copy_in_place')}</option>
            </Select>
          </Field>
        )}
        {(v.record_streams || v.record_voices) && (
          <Field label={t('keep_recordings_for')} help={t('n0_forever')} className="max-w-64">
            <NumberInput unit={t('days_lowercase')} {...b.num('recordings_keep_days')} />
          </Field>
        )}
        <Field label={t('if_the_dj_disappears_wait')} help={t('then_the_programming_starts_again')} className="max-w-64">
          <NumberInput unit="s" {...b.num('dj_timeout')} />
        </Field>
        <Field label={t('when_the_live_show_ends')} help={t('after_ten_minutes_of_live_show')} className="max-w-sm">
          <Select value={v.after_live ?? ''} onChange={(e) => b.set('after_live', e.target.value as '' | 'next')}>
            <option value="">{t('the_interrupted_track_goes_on')}</option>
            <option value="next">{t('a_new_track_starts')}</option>
          </Select>
        </Field>
        <SafetySettings seconds={v.safety_seconds} jingle={v.safety_jingle} set={b.set} />
        <Field label={t('who_changes_the_points')} help={t('who_changes_the_points_help')} className="max-w-sm">
          <Select value={v.cue_points ?? ''} onChange={(e) => b.set('cue_points', e.target.value as '' | 'music')}>
            <option value="">{t('whoever_goes_live_in_the_studio')}</option>
            <option value="music">{t('only_who_manages_the_music')}</option>
          </Select>
        </Field>
        <Field label={t('title_when_the_dj_doesnt_send')}>
          <Input {...b.text('live_message')} />
        </Field>
      </Section>
      <Section title={t('delay')} intro={t('a_little_audio_in_reserve_covers')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('reserve_for_listeners')} help={t('applies_to_anyone_who_connects')}>
            <NumberInput unit="s" min={0.5} max={10} step={0.5} {...b.num('listen_buffer')} />
          </Field>
          <Field label={t('reserve_for_djs')} help={t('only_matters_during_live_shows')}>
            <NumberInput unit="s" min={0.5} max={30} step={0.5} {...b.num('dj_buffer')} />
          </Field>
        </div>
      </Section>
      {f.v.enable_hls && (
        <Section title="HLS" intro={t('short_segments_reduce_the_delay_long')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('segment_length')}>
              <NumberInput unit="s" {...b.num('hls_segment')} />
            </Field>
            <Field label={t('segments_in_the_list')}>
              <NumberInput {...b.num('hls_segments')} />
            </Field>
          </div>
          <Switch {...b.flag('low_delay')} label={t('about_three_seconds_behind')} help={t('about_three_seconds_behind_help')} />
          <Switch {...b.flag('aside')} label={t('a_minute_aside')} help={t('a_minute_aside_help')} />
        </Section>
      )}
      <Section title={t('silence_and_emergencies')}>
        <Field label={t('alert_me_after_a_silence_of')} help={t('n0_never_the_alert_appears')} className="max-w-64">
          <NumberInput unit="s" {...b.num('silence_seconds')} />
        </Field>
        <Switch {...b.flag('silence_skip')} label={t('also_skip_to_the_next_track')} />
        <Fallback path={f.v.fallback_path} done={() => void f.refresh()} />
      </Section>
      <Waiting f={f} />
    </Sections>
  )
}

/** What people hear and read while OpenRegia is away. */
function Waiting({ f }: { f: Form }) {
  const s = useStation()
  const m = f.sub('meanwhile')
  const [pick, setPick] = useState(false)
  const lists = usePlaylists().data?.filter((x) => x.source !== 'remote')
  const song = useQuery({ queryKey: [s.id, 'media', 'one', m.v.media_id], enabled: !!m.v.media_id, queryFn: () => api.get<Media>(`${s.base}/media/${m.v.media_id}`) })
  return (
    <Section title={t('waiting_music')} intro={t('waiting_music_help')}>
      <Field label={t('waiting_music')} className="max-w-sm">
        <Select value={m.v.play} onChange={(e) => (m.set('play', e.target.value as Meanwhile['play']), e.target.value === 'track' && !m.v.media_id && setPick(true))}>
          <option value="">{t('waiting_music_ours')}</option>
          <option value="track">{t('track')}</option>
          <option value="playlist">{t('playlist')}</option>
          <option value="emergency">{t('emergency_track')}</option>
          <option value="off">{t('waiting_music_nothing')}</option>
        </Select>
      </Field>
      {m.v.play === 'track' && (
        <div className="flex flex-wrap items-center gap-3">
          {song.data && <p className="min-w-0 text-sm font-semibold break-words">{[song.data.artist, mediaTitle(song.data)].filter(Boolean).join(' - ')}</p>}
          <Button onClick={() => setPick(true)}>{t('choose_a_track')}</Button>
        </div>
      )}
      {m.v.play === 'playlist' && (
        <Field label={t('playlist')} className="max-w-sm">
          <Select value={m.v.playlist_id || ''} onChange={(e) => m.set('playlist_id', Number(e.target.value))}>
            <option value="" disabled>
              {t('choose_a_playlist')}
            </option>
            {lists?.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <Field label={t('words_of_the_waiting_page')} help={t('words_of_the_waiting_page_help')}>
        <Textarea rows={2} maxLength={300} placeholder={t('we_are_updating_the_radio')} {...m.text('words')} />
      </Field>
      {pick && <SongPicker title={t('choose_a_track')} closeAfter onClose={() => setPick(false)} actions={[{ label: t('choose_a_track'), run: (x) => m.set('media_id', x.id) }]} />}
    </Section>
  )
}

function Fallback({ path, done }: { path: string; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{t('emergency_track')}</p>
      <p className="text-note leading-snug text-muted">{t('it_plays_when_theres_nothing_else')} {path ? t('you_uploaded_your_own') : t('a_short_signal_generated_by_openregia')}</p>
      <div className="flex flex-wrap gap-2">
        <FilePick accept="audio/*" onFiles={(x) => void run('up', () => api.upload(s.base + '/fallback', x[0]).then(done), t('emergency_track_uploaded'))}>
          <Upload className="size-4" />
          {busy === 'up' ? t('uploading') : path ? t('replace') : t('upload_a_file')}
        </FilePick>
        {path && (
          <Button variant="danger" icon={<Trash2 className="size-4" />} onClick={() => void run('delete', () => api.del(s.base + '/fallback').then(done))}>
            {t('remove')}
          </Button>
        )}
      </div>
    </div>
  )
}

/** For people who know Liquidsoap. */
function Advanced({ f }: { f: Form }) {
  const s = useStation()
  const { run, busy } = useAction()
  const b = f.sub('broadcast')
  const v = b.v as Broadcast
  return (
    <Section
      title={t('liquidsoap_code')}
      intro={
        <>
          {rich('for_those_who_know_liquidsoap_blocks', {
            a: (x) => (
              <a className="underline" href="https://www.liquidsoap.info/doc-2.4.0/" target="_blank" rel="noreferrer">
                {x}
              </a>
            ),
          })}
        </>
      }
    >
      {(
        [
          ['custom_top', t('at_the_beginning')],
          ['custom_before_fade', t('before_the_crossfades')],
          ['custom_before_live', t('before_live_shows')],
          ['custom_before_output', t('before_the_output')],
          ['custom_bottom', t('at_the_end_code_position')],
        ] as const
      ).map(([k, l]) => (
        <Field key={k} label={l}>
          <Textarea rows={v[k] ? 5 : 2} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-note" {...b.text(k)} />
        </Field>
      ))}
      <Button className="justify-self-start" busy={busy === 'check'} onClick={() => run('check', () => api.post(s.base + '/check'), t('the_saved_configuration_is_valid'))}>
        {t('check_the_saved_configuration')}
      </Button>
    </Section>
  )
}

// ---------------------------------------------------------------- external servers

function Servers() {
  const s = useStation()
  const again = useAgain()
  const del = useDelete()
  const relays = useQuery({ queryKey: [s.id, 'relays'], queryFn: () => api.get<Relay[]>(s.base + '/relays'), refetchInterval: 30_000 })
  const [r, setR] = useState<Partial<Relay> | null>(null)
  return (
    <>
      <Panel
        title={t('external_servers')}
        flush
        actions={
          s.can('relays') && (
            <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
              {t('add_a_server')}
            </Button>
          )
        }
      >
        <p className="px-5 pb-2 text-sm text-muted">{t('if_you_have_icecast_or_shoutcast')}</p>
        {relays.data?.length ? (
          <Table head={[t('server'), t('type'), { label: t('listening'), className: 'text-right' }, t('status'), '']}>
            {relays.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td>
                  <p className="font-semibold">{x.display_name || x.url}</p>
                  <p className="text-note text-muted">{x.url}</p>
                </td>
                <td>{{ icecast: 'Icecast', shoutcast1: 'Shoutcast 1', shoutcast2: 'Shoutcast 2' }[x.type]}</td>
                <td className="num text-right">{x.listeners_total}</td>
                <td>{x.last_error ? <Tag tone="lamp" title={x.last_error}>{t('not_responding')}</Tag> : <Tag tone="ok">{t('connected')}</Tag>}</td>
                <td className="text-right">
                  {s.can('relays') && (
                    <Menu
                      label={t('actions_for_url', { url: x.display_name || x.url })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('edit'), icon: <Pencil />, onClick: () => setR(x) },
                        { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void del(`/relays/${x.id}`, x.display_name || x.url) },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        ) : (
          <p className="px-5 pb-4 text-sm">{t('no_external_servers')}</p>
        )}
      </Panel>
      {r && <RelayForm r={r} onClose={() => setR(null)} again={again} />}
    </>
  )
}

function RelayForm({ r, onClose, again }: { r: Partial<Relay>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Relay>>({ display_name: '', type: 'icecast', url: '', mount: '', admin_user: 'admin', admin_password: '', is_visible: true, enable_autodj: false, source_host: '', source_port: 8000, source_mount: '', source_user: 'source', source_password: '', format: 'mp3', bitrate: 128, is_public: false, ...r })
  return (
    <FormDialog open size="lg" title={r.id ? t('edit_url', { url: r.display_name || r.url }) : t('new_external_server')} onClose={onClose} onSubmit={() => (r.id ? api.put(`${s.base}/relays/${r.id}`, f.v) : api.post(s.base + '/relays', f.v)).then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('name')}>
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label={t('type')}>
          <Select {...f.text('type')}>
            <option value="icecast">Icecast</option>
            <option value="shoutcast2">Shoutcast 2</option>
            <option value="shoutcast1">Shoutcast 1</option>
          </Select>
        </Field>
        <Field label={t('server_address')}>
          <Input type="url" required placeholder="https://radio.example.com:8000" {...f.text('url')} />
        </Field>
        <Field label={f.v.type === 'icecast' ? t('mount') : t('stream_number_sid')}>
          <Input placeholder={f.v.type === 'icecast' ? '/stream' : '1'} {...f.text('mount')} />
        </Field>
        <Field label={t('admin_user')} help={t('to_read_unique_listeners_optional')}>
          <Input autoComplete="off" {...f.text('admin_user')} />
        </Field>
        <Field label={t('admin_password')}>
          <Input type="password" autoComplete="new-password" {...f.text('admin_password')} />
        </Field>
      </div>
      <Switch {...f.flag('is_visible')} label={t('show_it_on_the_public_page')} />
      <Switch {...f.flag('enable_autodj')} label={t('broadcast_on_this_server')} help={t('openregia_sends_it_the_same_audio')} />
      {f.v.enable_autodj && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('source_address')}>
            <Input placeholder="radio.example.com" {...f.text('source_host')} />
          </Field>
          <Field label={t('source_port')}>
            <NumberInput {...f.num('source_port')} />
          </Field>
          <Field label={t('source_mount')}>
            <Input placeholder="/stream" {...f.text('source_mount')} />
          </Field>
          <Field label={t('source_user')}>
            <Input autoComplete="off" {...f.text('source_user')} />
          </Field>
          <Field label={t('source_password')}>
            <Input type="password" autoComplete="new-password" {...f.text('source_password')} />
          </Field>
          <Field label={t('format')}>
            <Select {...f.text('format')}>
              {FORMATS.map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('bitrate')}>
            <Bitrate format={f.v.format} value={near(f.v.format!, f.v.bitrate!)} onChange={(v) => f.set('bitrate', v)} />
          </Field>
          <Switch {...f.flag('is_public')} label={t('list_it_in_the_servers_directory')} />
        </div>
      )}
    </FormDialog>
  )
}
