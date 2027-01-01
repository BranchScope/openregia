import { Link } from 'react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Copy, Download, ExternalLink, FileText, Plus, RefreshCw, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { LANGUAGES, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { Activity } from './activity'
import { useLeave } from '@/lib/leave'
import { useMe, useStation, useStatus } from '@/lib/station'
import type { Branding, NowPlaying, Recommend, Recommended, Station, StorageLocation } from '@/lib/types'
import { Art, Button, Checkbox, Field, FilePick, IconButton, Input, LinkButton, Loading, Notice, NumberInput, Page, Panel, Section, Sections, Segmented, Select, Switch, Textarea, btn, copy, toast, useAction, useForm } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { ScheduleEditor } from '@/ui/schedule-editor'
import { SitesSection } from '@/ui/sites'
import { slug } from './stations'
import { ThemePicker } from './themes'

/** Bar that only appears when there are changes to save. */
export function SaveBar({ dirty, onSave, onReset, note }: { dirty: boolean; onSave: () => Promise<unknown>; onReset: () => void; note?: ReactNode }) {
  const { run, busy } = useAction()
  useLeave(dirty)
  if (!dirty) return null
  return (
    <div className="sticky bottom-3 z-10 flex flex-wrap items-center gap-3 rounded-panel bg-rail px-5 py-3 text-rail-ink shadow-2xl">
      <span className="mr-auto text-sm font-semibold">{t('you_have_unsaved_changes')}{note && <span className="font-normal text-rail-muted">. {note}</span>}</span>
      <button type="button" className="min-h-10 rounded-ctl px-4 text-sm font-semibold hover:bg-white/10" onClick={onReset}>
        {t('cancel')}
      </button>
      <Button variant="primary" busy={!!busy} onClick={() => run('save', onSave)}>
        {t('save')}
      </Button>
    </div>
  )
}

type Part = 'broadcast' | 'branding' | 'access' | 'recommend' | 'next_vote' | 'meanwhile' | 'host'
export function useStationForm() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), staleTime: 0, refetchOnWindowFocus: false })
  const f = useForm<Station>({} as Station)
  const saved = useRef('')
  useEffect(() => {
    if (q.data) {
      f.setV(q.data)
      saved.current = JSON.stringify(q.data)
    }
  }, [q.data]) // eslint-disable-line
  const ready = !!f.v.id
  const save = async () => {
    const r = await api.put<Station>(s.base, f.v)
    qc.setQueryData([s.id, 'station'], r)
    toast(t('settings_saved'))
    for (const k of ['overview', 'health', 'mounts']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  /** Saves a part right away, and leaves alone what is still being written elsewhere in the form. */
  const now = async <K extends Part>(k: K, x: Partial<Station[K]>) => {
    await api.put(s.base, { [k]: x })
    const old = JSON.parse(saved.current) as Station
    saved.current = JSON.stringify({ ...old, [k]: { ...old[k], ...x } })
    f.setV((o) => ({ ...o, [k]: { ...o[k], ...x } }))
    void qc.invalidateQueries({ queryKey: ['pub'] })
  }
  const sub = <K extends Part>(k: K) => {
    const o = (f.v[k] ?? {}) as Station[K]
    const set = <F extends keyof Station[K]>(n: F, x: Station[K][F]) => f.set(k, { ...o, [n]: x })
    return {
      v: o,
      set,
      text: (n: keyof Station[K]) => ({ value: (o[n] as any) ?? '', onChange: (e: { target: { value: string } }) => set(n, e.target.value as any) }),
      num: (n: keyof Station[K]) => ({ value: o[n] as any, onValue: (x: number | null) => set(n, (x ?? 0) as any) }),
      flag: (n: keyof Station[K]) => ({ checked: !!o[n], onChange: (x: boolean) => set(n, x as any) }),
    }
  }
  return { ...f, ready, sub, now, saved: () => JSON.parse(saved.current) as Station, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => f.setV(JSON.parse(saved.current))} /> }
}

const zones: string[] = (() => {
  try {
    return (Intl as any).supportedValuesOf('timeZone')
  } catch {
    return ['Europe/Rome', 'UTC']
  }
})()
const lines = (l: string[] | null) => (l ?? []).join('\n')
const unlines = (s: string) => s.split(/[\n,]+/).map((x) => x.trim())

export function SettingsPage() {
  const s = useStation()
  const f = useStationForm()
  const admin = useMe().data?.global.includes('stations')
  const a = f.sub('access')
  const b = f.sub('broadcast')
  const n = f.sub('next_vote')
  const lists = usePlaylists().data?.filter((x) => x.source === 'songs' && !x.is_jingle)
  const store = useQuery({ queryKey: ['storage'], enabled: !!admin, queryFn: () => api.get<StorageLocation[]>('/storage').catch(() => [] as StorageLocation[]) })
  if (!f.ready) return <Loading rows={10} />
  const list = (k: 'banned_ips' | 'allowed_ips' | 'banned_countries' | 'banned_agents') => ({ value: lines(a.v[k]), onChange: (e: { target: { value: string } }) => a.set(k, unlines(e.target.value)) })
  return (
    <Page
      title={t('settings')}
      intro={f.v.name}
      actions={
        <LinkButton to={s.link('settings/file')} icon={<FileText className="size-4" />}>
          {t('in_a_file')}
        </LinkButton>
      }
    >
      <Sections>
        <Section title={t('the_station')} intro={t('the_name_and_description_appear')}>
          <Field label={t('name')}>
            <Input required {...f.text('name')} />
          </Field>
          <Field label={t('description')}>
            <Textarea {...f.text('description')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('genre')}>
              <Input {...f.text('genre')} />
            </Field>
            <Field label={t('website')}>
              <Input type="url" placeholder="https://" {...f.text('url')} />
            </Field>
            <Field label={t('time_zone')} help={t('used_for_the_schedule_reports')}>
              <Select {...f.text('timezone')}>
                {[...new Set([f.v.timezone, ...zones])].map((z) => (
                  <option key={z}>{z}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('recent_tracks_to_show')} help={t('on_the_public_page')}>
              <NumberInput {...f.num('history_items')} />
            </Field>
          </div>
        </Section>
        <Section title={t('what_listeners_can_do')}>
          <Switch {...f.flag('enable_public_page')} label={t('public_page')} help={t('the_player_the_schedule_and_everything')} />
          <Switch {...f.flag('enable_requests')} label={t('request_a_track')} help={t('requests_need_your_yes')} />
          {f.v.enable_requests && (
            <div className="grid gap-4 border-l-2 border-line pl-5 sm:grid-cols-2">
              <Field label={t('minimum_wait')} help={t('time_between_the_request')}>
                <NumberInput unit="min" {...f.num('request_delay')} />
              </Field>
              <Field label={t('dont_repeat_within')} help={t('rejects_a_track_that_played_recently')}>
                <NumberInput unit="min" {...f.num('request_threshold')} />
              </Field>
              <div className="sm:col-span-2">
                <Switch {...f.flag('dedications')} label={t('dedications_for_everybody')} help={t('the_words_of_whoever_asks_for')} />
              </div>
            </div>
          )}
          <Switch {...f.flag('enable_votes')} label={t('vote_for_the_track_on_air')} help={t('like_or_dislike_once_per_track')} />
          <Switch {...f.flag('enable_hearts')} label={t('my_tracks')} help={t('a_heart_keeps_a_track_to_find_it')} />
          <Switch {...n.flag('enabled')} label={t('choose_the_next_track')} help={t('every_so_often_listeners_vote')} />
          {n.v.enabled && (
            <div className="grid gap-4 border-l-2 border-line pl-5">
              <div className="grid gap-4 sm:grid-cols-3">
                <Field label={t('a_vote_every')}>
                  <NumberInput unit={t('tracks_lowercase')} min={1} max={50} {...n.num('every')} />
                </Field>
                <Field label={t('tracks_to_choose_from')}>
                  <Select value={n.v.choices} onChange={(e) => n.set('choices', Number(e.target.value))}>
                    {[2, 3, 4].map((x) => (
                      <option key={x}>{x}</option>
                    ))}
                  </Select>
                </Field>
                <Field label={t('they_come_from')}>
                  <Select value={n.v.playlist_id ?? 0} onChange={(e) => n.set('playlist_id', Number(e.target.value))}>
                    <option value={0}>{t('all_the_tracks_people_can_request')}</option>
                    {lists?.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                  </Select>
                </Field>
              </div>
              <Switch {...n.flag('chat')} label={t('votes_from_the_comments_too')} help={t('who_watches_a_live_video_writes')} />
              <Switch {...n.flag('video')} label={t('show_the_vote_in_the_video')} />
            </div>
          )}
          <Switch {...f.flag('enable_messages')} label={t('write_to_the_studio')} help={t('messages_appear_in_the_studio')} />
          {f.v.enable_messages && (
            <div className="grid gap-3 border-l-2 border-line pl-5">
              <Switch {...f.flag('enable_voice_messages')} label={t('voice_messages_too')} help={t('up_to_a_minute_recorded_on')} />
              {f.v.enable_voice_messages && <Switch {...f.flag('transcribe_messages')} label={t('write_down_what_they_say')} help={t('the_server_listens_to_them_by_itself')} />}
            </div>
          )}
          <Switch {...f.flag('enable_together')} label={t('listen_together')} help={t('several_devices_play_the_same_instant')} />
          {f.v.enable_together && !f.v.enable_hls && (
            <p className="text-sm font-medium text-lamp">
              {t('listening_together_needs_the_automatic_quality')}{' '}
              <Link to={s.link('audio')} className="underline">
                {t('audio')}
              </Link>
            </p>
          )}
        </Section>
        <Section title={t('listening_again_and_downloads')} intro={t('off_to_begin_with_playing_a')}>
          <Switch {...f.flag('enable_on_demand')} label={t('play_button_next_to_the_tracks')} help={t('on_the_recent_tracks_and_in')} />
          {f.v.enable_on_demand && (
            <div className="border-l-2 border-line pl-5">
              <Switch {...f.flag('enable_on_demand_download')} label={t('download_button_too')} />
            </div>
          )}
          <Switch checked={!f.v.hide_days} onChange={(v) => f.set('hide_days', !v)} label={t('what_song_was_that')} help={t('a_page_for_each_day_with')} />
          <Field label={t('go_back_while_listening')} help={t('whoever_listens_can_move_back')} className="max-w-2xl">
            <Select className="max-w-64" value={f.v.back_minutes} onChange={(e) => f.set('back_minutes', Number(e.target.value))}>
              <option value={0}>{t('no')}</option>
              {[10, 20, 30].map((m) => (
                <option key={m} value={m}>
                  {t('up_to_n_minutes', { n: m })}
                </option>
              ))}
            </Select>
          </Field>
        </Section>
        <Section title={t('station_features')}>
          <Switch {...f.flag('enable_streamers')} label={t('dj_live_shows')} />
          <Field label={t('after_disconnecting_a_dj_block_them')} className="max-w-64">
            <NumberInput unit="s" {...f.num('disconnect_ban')} />
          </Field>
        </Section>
        <Section title={t('programming')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('tracks_prepared_in_advance')} help={t('how_many_you_see')}>
              <NumberInput {...b.num('queue_length')} />
            </Field>
            <Field label={t('avoid_repeats_within')} help={t('same_title_or_artist')}>
              <NumberInput unit="min" {...b.num('duplicate_window')} />
            </Field>
          </div>
          {f.v.enable_votes && (
            <Field label={t('how_much_the_votes_count')} help={t('tracks_people_like_come_back_sooner')} className="max-w-md">
              <Select value={b.v.votes_weight ?? 0} onChange={(e) => b.set('votes_weight', Number(e.target.value))}>
                {[...new Set([0, 25, 50, 100, b.v.votes_weight ?? 0])]
                  .sort((x, y) => x - y)
                  .map((n) => (
                    <option key={n} value={n}>
                      {{ 0: t('not_at_all'), 25: t('a_little'), 50: t('quite_a_bit'), 100: t('a_lot') }[n] ?? `${n}%`}
                    </option>
                  ))}
              </Select>
            </Field>
          )}
          <Field label={t('time_between_sponsors_of_the_same_sector')} help={t('two_competitors_never_play_close')} className="max-w-md">
            <NumberInput unit="min" {...b.num('ads_gap')} />
          </Field>
          <Switch {...b.flag('write_tags')} label={t('also_write_changes_into_the_files')} help={t('titles_artists_and_covers_you_fix')} />
        </Section>
        <Section title={t('who_can_listen')} intro={t('leave_empty_for_no_limits_one')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('blocked_ip_addresses')} help={t('ranges_work_too_203_0_113')}>
              <Textarea {...list('banned_ips')} />
            </Field>
            <Field label={t('only_these_ip_addresses')} help={t('if_filled_in_everyone_else')}>
              <Textarea {...list('allowed_ips')} />
            </Field>
            <Field label={t('blocked_countries')} help={t('two_letter_codes_for_example_us')}>
              <Textarea {...list('banned_countries')} />
            </Field>
            <Field label={t('blocked_programs')} help={t('part_of_the_name_user_agent')}>
              <Textarea {...list('banned_agents')} />
            </Field>
          </div>
        </Section>
        <SitesSection v={a.v} set={(x) => f.set('access', { ...a.v, ...x })} saved={f.saved().access} />
        {admin && (
          <Section title={t('administration')} intro={t('only_visible_to_people_who_manage')}>
            <Switch {...f.flag('is_enabled')} label={t('station_enabled')} help={t('when_disabled_it_doesnt_broadcast')} />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('short_address')} help={t('if_you_change_it_links_already')}>
                <Input value={f.v.short_name} onChange={(e) => f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : ''))} />
              </Field>
              <Field label={t('maximum_listeners')} help={t('n0_no_limit')}>
                <NumberInput {...f.num('max_listeners')} />
              </Field>
              {(['media', 'recordings', 'podcasts'] as const).map((kind) => (
                <Field key={kind} label={{ media: t('music_storage'), recordings: t('recordings_storage'), podcasts: t('podcast_storage') }[kind]}>
                  <Select value={f.v[`${kind}_storage_id`]} onChange={(e) => f.set(`${kind}_storage_id`, Number(e.target.value))}>
                    {store.data
                      ?.filter((x) => x.type === kind && !store.data!.some((o) => o.mirror_id === x.id || o.move_to === x.id))
                      .map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.name}
                        </option>
                      ))}
                  </Select>
                </Field>
              ))}
            </div>
          </Section>
        )}
      </Sections>
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- branding

export function BrandingPage() {
  const f = useStationForm()
  const b = f.sub('branding')
  const admin = useMe().data?.user.is_admin
  if (!f.ready) return <Loading rows={10} />
  const v = b.v as Branding
  const short = f.v.short_name
  return (
    <Page
      title={t('public_page')}
      intro={t('the_look_of_what_listeners_see')}
      actions={
        f.v.enable_public_page && (
          <a className={btn('soft')} href={`/${short}`} target="_blank" rel="noreferrer">
            <ExternalLink className="size-4" />
          {t('open_the_page')}
        </a>
        )
      }
    >
      {!f.v.enable_public_page && <Notice tone="amber">{t('the_public_page_is_off_turn')}</Notice>}
      <ThemePicker short={short} v={v} apply={(x) => f.now('branding', x)} />
      <Sections>
        <Section title={t('images')} intro={t('they_are_applied_as_soon')}>
          <BrandImage kind="logo" title={t('logo')} help={t('square_ideally_with_a_transparent_background')} short={short} v={v} done={() => void f.refresh()} />
          <BrandImage kind="default_art" title={t('default_cover')} help={t('for_tracks_without_a_cover')} short={short} v={v} done={() => void f.refresh()} />
          <BrandImage kind="background" title={t('background')} help={t('a_landscape_photo_of_the_studio')} short={short} v={v} done={() => void f.refresh()} />
        </Section>
        <Section title={t('color_and_text')}>
          <Field label={t('main_color')}>
            <input type="color" className="h-11 w-28 rounded-ctl border border-line bg-surface p-1" value={v.accent || '#e4572e'} onChange={(e) => b.set('accent', e.target.value)} />
          </Field>
          <Field label={t('tagline')} help={t('jingles_that_say_the_tagline')}>
            <Input {...b.text('tagline')} />
          </Field>
          <Field label={t('message_when_the_station_is_off')}>
            <Input placeholder={t('back_on_air_at_8')} {...b.text('offline_message')} />
          </Field>
          <Field label={t('contacts')} help={t('email_phone_address_shown')}>
            <Textarea {...b.text('contacts')} />
          </Field>
          <Field
            label={t('privacy_notice')}
            help={
              <>
                {t('some_text_or_an_https_address')}{' '}
                <Link className="font-semibold underline underline-offset-2" to="../privacy" relative="path">
                  {t('privacy_writes_itself')}
                </Link>
              </>
            }
          >
            <Textarea {...b.text('privacy')} />
          </Field>
        </Section>
        <Section title={t('social_media')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Instagram">
              <Input type="url" placeholder="https://instagram.com/…" {...b.text('instagram')} />
            </Field>
            <Field label="Facebook">
              <Input type="url" placeholder="https://facebook.com/…" {...b.text('facebook')} />
            </Field>
            <Field label="WhatsApp" help={t('the_number_with_its_country_code')}>
              <Input {...b.text('whatsapp')} />
            </Field>
          </div>
        </Section>
        <Recommendations id={f.v.id} {...f.sub('recommend')} />
        <Embed short={short} />
        <Section title={t('advanced_customization')}>
          <Field label={t('extra_css')}>
            <Textarea rows={5} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-note" {...b.text('public_css')} />
          </Field>
          {admin && (
            <Field label={t('extra_javascript')} help={t('it_runs_in_every_listeners_browser')}>
              <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-note" {...b.text('public_js')} />
            </Field>
          )}
        </Section>
      </Sections>
      {f.bar}
    </Page>
  )
}

/** Which other stations to suggest on the page, when, how and with which words. */
function Recommendations({ id, v, set, text, flag }: { id: number } & ReturnType<ReturnType<typeof useStationForm>['sub']>) {
  const r = v as Recommend
  const put = set as (k: keyof Recommend, x: unknown) => void
  const pub = useQuery({ queryKey: ['pub-stations'], queryFn: () => api.get<{ nowplaying: NowPlaying }[]>('/public/stations'), staleTime: 30_000 })
  const main = useStatus().data?.main_station
  const all = (pub.data ?? []).map((x) => x.nowplaying.station)
  const list = r.stations ?? []
  const free = all.filter((x) => x.id !== id && !list.some((y) => y.station_id === x.id))
  const change = (i: number, o: Partial<Recommended>) => put('stations', list.map((x, j) => (j === i ? { ...x, ...o } : x)))
  const add = (ids: number[]) => put('stations', [...list, ...ids.map((station_id) => ({ station_id, text: '', when: 'always', slots: [] }))])
  const move = (i: number, by: number) => {
    const l = [...list]
    l.splice(i + by, 0, ...l.splice(i, 1))
    put('stations', l)
  }
  return (
    <Section title={t('other_stations')} intro={t('suggest_your_other_stations_to_people')}>
      {main && main !== id ? <Switch {...flag('main_link' as never)} label={t('link_to_the_main_station')} /> : null}
      <Switch {...flag('enabled' as never)} label={t('recommend_other_stations')} />
      {r.enabled && (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('title')} className="sm:col-span-2">
              <Input placeholder={t('you_might_also_like')} {...text('title' as never)} />
            </Field>
            <Field label={t('where')}>
              <Select value={r.place || 'bottom'} onChange={(e) => put('place', e.target.value)}>
                <option value="top">{t('right_below_the_player')}</option>
                <option value="bottom">{t('at_the_bottom_of_the_page')}</option>
              </Select>
            </Field>
            <Field label={t('appearance')}>
              <Select value={r.style || 'cards'} onChange={(e) => put('style', e.target.value)}>
                <option value="cards">{t('cards_with_the_cover')}</option>
                <option value="list">{t('compact_list')}</option>
                <option value="banner">{t('one_large_banner_that_rotates')}</option>
              </Select>
            </Field>
          </div>
          <Checkbox {...flag('show_song' as never)} label={t('also_show_whats_on_air_there')} />
          {list.map((x, i) => {
            const name = all.find((y) => y.id === x.station_id)?.name
            return (
              <fieldset key={x.station_id} className="grid gap-4 rounded-ctl border border-line p-4">
                <legend className="sr-only">{name}</legend>
                <div className="flex items-center gap-1">
                  <p className="min-w-0 flex-1 truncate font-semibold">{name ?? t('station_not_visible')}</p>
                  <IconButton label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                    <ArrowUp className="size-4" />
                  </IconButton>
                  <IconButton label={t('move_down')} disabled={i === list.length - 1} onClick={() => move(i, 1)}>
                    <ArrowDown className="size-4" />
                  </IconButton>
                  <IconButton label={t('remove')} onClick={() => put('stations', list.filter((_, j) => j !== i))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </div>
                {!name && pub.data && <p className="text-note text-muted">{t('its_public_page_is_off')}</p>}
                <Field label={t('text')} help={t('why_to_listen')}>
                  <Input maxLength={200} value={x.text} onChange={(e) => change(i, { text: e.target.value })} />
                </Field>
                <Field label={t('when')}>
                  <Select value={x.when || 'always'} onChange={(e) => change(i, { when: e.target.value as Recommended['when'] })}>
                    <option value="always">{t('always')}</option>
                    <option value="on_air">{t('only_when_its_on_air')}</option>
                    <option value="live">{t('only_during_its_live_shows')}</option>
                  </Select>
                </Field>
                <div className="grid gap-2">
                  <p className="text-sm font-semibold">{t('days_and_times')}</p>
                  {!x.slots?.length && <p className="text-note text-muted">{t('without_time_slots_it_can_appear')}</p>}
                  <ScheduleEditor value={x.slots ?? []} onChange={(slots) => change(i, { slots })} />
                </div>
              </fieldset>
            )
          })}
          {free.length > 0 ? (
            <div className="flex flex-wrap items-center gap-2">
              <Select className="w-auto" value="" aria-label={t('add_a_station')} onChange={(e) => add([Number(e.target.value)])}>
                <option value="">{t('add_a_station_ellipsis')}</option>
                {free.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
              {free.length > 1 && (
                <Button small onClick={() => add(free.map((x) => x.id))}>
                  <Plus className="size-4" />
                  {t('add_them_all')}
                </Button>
              )}
            </div>
          ) : (
            pub.data && !list.length && <Notice tone="neutral">{t('there_are_no_other_stations')}</Notice>
          )}
        </>
      )}
    </Section>
  )
}

function BrandImage({ kind, title, help, short, v, done }: { kind: 'logo' | 'default_art' | 'background'; title: string; help: string; short: string; v: Branding; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const has = v[kind]
  const src = kind === 'default_art' ? `/api/public/${short}/art/default?v=${has || v.accent}` : has ? `/api/public/${short}/branding/${kind}?v=${has}` : undefined
  return (
    <div className="flex flex-wrap items-center gap-5">
      <Art src={src} className={kind === 'background' ? 'h-20 w-36 rounded-ctl' : 'size-20 rounded-ctl'} />
      <div className="grid flex-1 basis-56 gap-1.5">
        <p className="text-sm font-semibold">{title}</p>
        <p className="text-note leading-snug text-muted">{help}</p>
        <div className="flex flex-wrap gap-2">
          <FilePick className={btn('soft', true)} accept="image/*" onFiles={(x) => void run('up', () => api.upload(`${s.base}/branding/${kind}`, x[0]).then(done), t('image_updated'))}>
            <Upload className="size-4" />
            {busy === 'up' ? t('uploading') : has ? t('change_replace_the_image') : t('upload')}
          </FilePick>
          {has && (
            <Button small variant="danger" onClick={() => void run('delete', () => api.del(`${s.base}/branding/${kind}`).then(done))}>
              {t('remove')}
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}

function Embed({ short }: { short: string }) {
  const [kind, setKind] = useState<'player' | 'bar' | 'requests' | 'schedule' | 'history' | 'podcasts' | 'chart' | 'events'>('player')
  const [theme, setTheme] = useState('')
  const [auto, setAuto] = useState(false)
  const [lang, setLang] = useState('')
  const h = { player: 170, bar: 84, requests: 560, schedule: 560, history: 420, podcasts: 560, chart: 620, events: 420 }[kind]
  const url = `${location.origin}/${short}/embed?type=${kind}${theme ? `&theme=${theme}` : ''}${lang ? `&lang=${lang}` : ''}${auto ? '&autoplay=1' : ''}`
  const code = `<iframe src="${url}" title="Radio" width="100%" height="${h}" style="border:0" allow="autoplay"></iframe>`
  return (
    <Section title={t('on_your_site')} intro={t('copy_the_code_into_the_page')}>
      <Segmented
        label={t('what_to_embed')}
        value={kind}
        onChange={setKind}
        options={[
          { value: 'player', label: t('player') },
          { value: 'bar', label: t('bar') },
          { value: 'requests', label: t('requests') },
          { value: 'schedule', label: t('schedule') },
          { value: 'history', label: t('latest_tracks') },
          { value: 'podcasts', label: t('podcasts') },
          { value: 'chart', label: t('weekly_chart') },
          { value: 'events', label: t('events') },
        ]}
      />
      <div className="flex flex-wrap items-center gap-5">
        <Select aria-label={t('theme')} className="w-auto!" value={theme} onChange={(e) => setTheme(e.target.value)}>
          <option value="">{t('automatic_theme')}</option>
          <option value="light">{t('light_theme')}</option>
          <option value="dark">{t('dark')}</option>
        </Select>
        <Select aria-label={t('language')} className="w-auto!" value={lang} onChange={(e) => setLang(e.target.value)}>
          <option value="">{t('listeners_language')}</option>
          {LANGUAGES.map((l) => (
            <option key={l.code} value={l.code}>
              {l.name}
            </option>
          ))}
        </Select>
        {(kind === 'player' || kind === 'bar') && <Checkbox checked={auto} onChange={setAuto} label={t('try_to_start_automatically_many_browsers')} />}
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <code className="min-w-0 basis-full rounded-ctl bg-sunken px-3 py-2 font-sans text-note break-all select-all">{code}</code>
        <Button icon={<Copy className="size-4" />} onClick={() => void copy(code).then(() => toast(t('copied')))}>
          {t('copy_the_code')}
        </Button>
      </div>
      <iframe key={url} src={url} title={t('preview')} className="w-full rounded-ctl border border-line" style={{ height: h }} />
      <details>
        <summary className="min-h-9 cursor-pointer py-1.5 font-semibold">{t('is_your_site_made_with_wordpress')}</summary>
        <div className="grid justify-items-start gap-3 pt-2">
          <p className="max-w-[65ch] text-sm text-muted">{t('wordpress_in_a_sentence')}</p>
          <a className={btn('soft')} href="https://github.com/BranchScope/openregia/releases/latest/download/openregia-wordpress.zip">
            <Download className="size-4" />
            {t('download_the_plugin')}
          </a>
          <p className="max-w-[65ch] text-sm text-muted">{t('the_plugin_asks_for_this_address')}</p>
          <code className="max-w-full rounded-ctl bg-sunken px-3 py-2 font-sans text-note break-all select-all">{`${location.origin}/${short}`}</code>
        </div>
      </details>
    </Section>
  )
}

// ---------------------------------------------------------------- log

export function LogPage() {
  const s = useStation()
  const admin = useMe().data?.global.includes('stations')
  const [tab, setTab] = useState<'activity' | 'log' | 'config'>('activity')
  const q = useQuery({ queryKey: [s.id, 'log', tab], enabled: tab !== 'activity', queryFn: () => api.get<{ text: string }>(`${s.base}/${tab === 'log' ? 'logs' : 'config'}`), refetchInterval: tab === 'log' ? 10_000 : false })
  return (
    <Page
      wide
      title={t('log')}
      intro={tab === 'activity' ? t('who_changed_what_and_when') : t('what_the_audio_engine_has_done')}
      actions={
        tab !== 'activity' && (
          <Button icon={<RefreshCw className="size-4" />} onClick={() => q.refetch()}>
            {t('refresh')}
          </Button>
        )
      }
    >
      <Segmented
        label={t('what_to_show')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'activity', label: t('activity_log') },
          { value: 'log', label: t('log_of_the_audio_engine') },
          ...(admin ? [{ value: 'config' as const, label: t('generated_configuration') }] : []),
        ]}
      />
      {tab === 'activity' ? <Activity base={`${s.base}/activity`} tz={s.overview?.station.timezone} /> : <Panel flush>{q.data ? <LogText text={q.data.text} follow={tab === 'log'} /> : <Loading />}</Panel>}
    </Page>
  )
}
export function LogText({ text, follow }: { text: string; follow?: boolean }) {
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const e = ref.current
    if (follow && e && e.scrollHeight - e.scrollTop - e.clientHeight < 400) e.scrollTop = e.scrollHeight
  }, [text, follow])
  useEffect(() => {
    if (follow && ref.current) ref.current.scrollTop = ref.current.scrollHeight
  }, [follow])
  return (
    <pre ref={ref} tabIndex={0} aria-label={t('log')} className="max-h-[70dvh] overflow-auto px-5 py-4 font-[ui-monospace,Consolas,monospace] text-[0.78125rem] leading-relaxed whitespace-pre-wrap">
      {text || t('nothing_yet')}
    </pre>
  )
}
