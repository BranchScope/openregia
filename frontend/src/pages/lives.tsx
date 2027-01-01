import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, LayoutGrid, MoreVertical, Pencil, Plus, Trash2, Video } from 'lucide-react'
import { useState } from 'react'
import { inside, plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, dec, int, listed } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { LiveVideo, VideoInfo, VideoPlatform, VideoQuality } from '@/lib/types'
import { Button, Choice, Dialog, Empty, Field, FormDialog, Input, LinkButton, Loading, Menu, Notice, Panel, Segmented, Select, Switch, Table, Tag, confirm, cx, toast, useAction } from '@/ui'
import { Computers, codecs, useComputers } from '@/ui/computers'
import { Frames } from '@/ui/frames'

const shapes = () => [
  { value: 'horizontal' as const, label: t('horizontal') },
  { value: 'vertical' as const, label: t('vertical') },
]

/** What a platform, or the public page, really gets with this quality: null when it cannot be used there. The newer codecs weigh half. */
const weight = (q: VideoQuality, frames?: string, p?: VideoPlatform, codec?: string) => {
  const x = p?.qualities.find((y) => y.id === q.id)
  return p ? (x ? ((frames && x.quick) || x.video) / (codec ? 2 : 1) + x.audio : null) : Number(q.id) > 1080 ? null : q.light * (frames ? 1.25 : 1) + q.audio
}
const options = (list: VideoQuality[], frames?: string, p?: VideoPlatform, codec?: string) =>
  list.flatMap((q) => {
    const w = weight(q, frames, p, codec)
    return w ? <option key={q.id} value={q.id}>{`${q.id}p, ${dec(w / 1000)} Mbit/s`}</option> : []
  })

/** The station as a live video: on YouTube, Twitch, Instagram and the like, and on its own public page. */
export function Lives() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const can = s.can('webhooks')
  const info = useQuery({ queryKey: [s.id, 'video'], queryFn: () => api.get<VideoInfo>(s.base + '/video'), refetchInterval: 4000 }).data
  const list = useQuery({ queryKey: [s.id, 'lives'], queryFn: () => api.get<LiveVideo[]>(s.base + '/lives'), refetchInterval: 4000 }).data
  const again = () => Promise.all([qc.invalidateQueries({ queryKey: [s.id, 'lives'] }), qc.invalidateQueries({ queryKey: [s.id, 'video'] })])
  const [pick, setPick] = useState(false)
  const [edit, setEdit] = useState<Partial<LiveVideo> | null>(null)
  const [picked, setShape] = useState<'horizontal' | 'vertical'>()
  const shape = picked ?? (list?.length && list.every((x) => x.shape === 'vertical') ? 'vertical' : 'horizontal')
  if (!info || !list) return <Loading rows={8} />
  const platform = (x: string) => info.platforms.find((p) => p.type === x)
  const song = s.overview?.nowplaying
  const picture = `/api${s.base}/video/preview?shape=${shape}&v=${encodeURIComponent((song?.now?.text ?? '') + JSON.stringify(info.settings))}`
  const sharing = (l: LiveVideo) => (info.settings.one_video ? info.shared?.find((x) => x.lives.includes(l.id)) : undefined)
  const needed = (l: LiveVideo) => sharing(l)?.video ?? weight(info.qualities.find((q) => q.id === l.quality)!, l.frames, platform(l.platform), l.codec) ?? 0
  const needs = [...new Map(list.filter((l) => l.is_enabled && !l.source).map((l) => [sharing(l)?.lives[0] ?? l.id, needed(l)])).values()].reduce((a, b) => a + b, 0)
  const oneVideo = async (on: boolean) => {
    if (list.some((l) => l.status === 'on_air') && !(await confirm({ title: on ? t('send_one_video_to_every_platform') : t('a_video_for_each_platform'), body: t('the_lives_on_air_stop_for_a_moment'), action: t('go_on') }))) return
    void set({ one_video: on })
  }
  const set = (v: Partial<VideoInfo['settings']>) => run('set', () => api.put(s.base + '/video', v).then(again))
  return (
    <>
      <Panel
        flush
        title={t('where_you_go_live')}
        actions={
          can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
              {t('add_a_platform')}
            </Button>
          )
        }
      >
        {!list.length ? (
          <Empty title={t('no_platforms_yet')} icon={<Video />}>
            {t('openregia_draws_the_video_by_itself')}
          </Empty>
        ) : (
          <Table head={[t('platform'), { label: t('quality'), className: 'max-md:hidden' }, t('status'), t('on'), '']}>
            {list.map((l) => (
              <tr key={l.id} className="row-hover">
                <td>
                  <p className="font-semibold">{l.name}</p>
                  {platform(l.platform)?.name !== l.name && <p className="text-note text-muted">{platform(l.platform)?.name}</p>}
                </td>
                <td className="text-muted max-md:hidden">
                  {sharing(l)?.quality ?? l.quality}p, {inside(l.shape === 'vertical' ? t('vertical') : t('horizontal'))}
                  {l.codec && `, ${codecs[l.codec]}`}
                  {sharing(l) && <p className="text-note">{t('shared_video')}</p>}
                  {l.source && <p className="text-note">{t('the_tv')}</p>}
                </td>
                <td>
                  {l.status === 'on_air' ? (
                    <Tag tone="ok">{t('on_air')}</Tag>
                  ) : l.status === 'connecting' ? (
                    <Tag>{t('connecting')}</Tag>
                  ) : l.status === 'error' ? (
                    <Tag tone="lamp">{t('error')}</Tag>
                  ) : (
                    <span className="text-muted">{l.is_enabled ? t(l.source ? 'starts_with_the_tv' : 'starts_with_the_station') : t('off')}</span>
                  )}
                  {l.status === 'on_air' && l.since && (
                    <p className="mt-0.5 text-note text-muted">
                      {ago(l.since)}
                      {l.viewers != null && <>, {plural(l.viewers, 'n_people_now')}</>}
                    </p>
                  )}
                  {l.codec && l.instead && <p className="mt-0.5 max-w-[34ch] text-note text-muted">{t(l.instead === 'platform' ? 'h264_because_of_the_platform' : 'h264_until_a_computer_comes', { codec: codecs[l.codec] })}</p>}
                  {l.status === 'on_air' && l.uncounted && platform(l.platform)?.counts && <p className="mt-0.5 max-w-[34ch] text-note text-muted max-md:hidden">{l.uncounted}</p>}
                </td>
                <td>
                  <Switch label={<span className="sr-only">{t('name_active', { name: l.name })}</span>} checked={l.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/lives/${l.id}`, { ...l, is_enabled: v }).then(again))} />
                </td>
                <td className="text-right">
                  {can && (
                    <Menu
                      label={t('actions_for_name', { name: l.name })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(l) },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('delete_name_question', { name: l.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/lives/${l.id}`).then(again), t('deleted'))
                          },
                        },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {list.some((l) => l.status === 'error') && (
        <Notice tone="lamp">
          {list
            .filter((l) => l.status === 'error')
            .map((l) => (
              <p key={l.id}>
                <strong>{l.name}:</strong> {l.error}
              </p>
            ))}
          <p>{t('openregia_keeps_trying_by_itself')}</p>
        </Notice>
      )}
      {list.length > 1 && (
        <Panel title={t('one_video_for_several_platforms')}>
          <div className="grid max-w-[72ch] gap-3">
            <Switch label={t('send_one_video_to_every_platform')} help={t('the_server_encodes_it_once')} checked={info.settings.one_video} disabled={!can} onChange={(v) => void oneVideo(v)} />
            {info.settings.one_video &&
              (info.shared?.length ? (
                info.shared.map((x) => (
                  <p key={x.shape + x.codec} className="text-sm">
                    {t('names_get_the_same_video', {
                      names: listed(x.lives.map((id) => list.find((l) => l.id === id)?.name ?? '')),
                      quality: `${x.quality}p, ${inside(x.shape === 'vertical' ? t('vertical') : t('horizontal'))}, ${x.codec ? codecs[x.codec] + ', ' : ''}${dec((x.video + x.audio) / 1000)} Mbit/s`,
                    })}
                  </p>
                ))
              ) : (
                <p className="text-sm text-muted">{t('at_least_two_platforms_with_the_same_shape')}</p>
              ))}
          </div>
        </Panel>
      )}
      <Computers needs={needs} />
      {info.late > 60 && <Notice tone="lamp">{t('the_processor_cannot_keep_up')}</Notice>}

      <Panel title={t('what_people_see')} actions={<Segmented label={t('shape')} value={shape} onChange={setShape} options={shapes()} />}>
        <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
          <img src={picture} alt={t('preview')} className={cx('w-full rounded-ctl border border-line bg-sunken', shape === 'vertical' ? 'mx-auto aspect-[9/16] max-w-64' : 'aspect-video')} />
          <div className="grid gap-4">
            <Switch label={t('bars_that_move_with_the_music')} help={t('without_them_the_video_weighs_less')} checked={!info.settings.still} disabled={!can} onChange={(v) => void set({ still: !v })} />
            <Switch label={t('show_the_video_of_the_tracks')} help={t('upload_a_video_among_your_music')} checked={!info.settings.no_clips} disabled={!can} onChange={(v) => void set({ no_clips: !v })} />
            <Switch label={t('say_which_track_comes_next')} checked={!info.settings.hide_next} disabled={!can} onChange={(v) => void set({ hide_next: !v })} />
            <Switch label={t('show_the_address_at_the_top')} checked={!info.settings.hide_address} disabled={!can} onChange={(v) => void set({ hide_address: !v })} />
            <Switch label={t('scrolling_lyrics')} help={t('the_lyrics_follow_the_music')} checked={info.settings.lyrics} disabled={!can} onChange={(v) => void set({ lyrics: v })} />
            {info.settings.lyrics && (
              <div className="ml-13">
                <Switch label={t('look_for_the_missing_ones_online')} help={rich('lrclib_is_a_free_archive', { a: (x) => <a className="underline" href="https://lrclib.net" target="_blank" rel="noreferrer">{x}</a> })} checked={info.settings.lyrics_online} disabled={!can} onChange={(v) => void set({ lyrics_online: v })} />
              </div>
            )}
            {can && (
              <LinkButton to={`${s.link('live-video')}?shape=${shape}`} icon={<LayoutGrid className="size-4" />}>
                {t('move_the_pieces_of_the_video')}
              </LinkButton>
            )}
            <p className="text-note text-muted">{rich('color_and_background_come_from_the_public_page', { a: (x) => <a className="underline" href={s.link('public-page')}>{x}</a> })}</p>
          </div>
        </div>
      </Panel>

      <Panel title={t('on_your_public_page')}>
        <div className="grid gap-4">
          <Switch label={t('let_people_watch_the_station')} help={t('a_watch_button_appears_next_to_the_player')} checked={info.settings.page} disabled={!can} onChange={(v) => void set({ page: v })} />
          {info.settings.page && (
            <div className="grid gap-1.5">
              <p className="text-sm font-semibold">{t('who_makes_the_video')}</p>
              <Choice
                columns={2}
                value={info.settings.page_server ? 'server' : 'device'}
                onChange={(v) => void set({ page_server: v === 'server' })}
                options={[
                  { value: 'device', label: t('the_device_of_whoever_watches'), help: t('always_sharp_and_in_time_with_the_radio'), disabled: !can },
                  { value: 'server', label: t('your_server'), help: t('it_shows_the_video_of_the_tracks_too'), disabled: !can },
                ]}
              />
            </div>
          )}
          {info.settings.page && info.settings.page_server && (
            <>
              <Field label={t('quality')} className="max-w-72">
                <Select value={info.settings.page_quality || '720'} disabled={!can} onChange={(e) => void set({ page_quality: e.target.value })}>
                  {options(info.qualities, info.settings.page_frames)}
                </Select>
              </Field>
              <Frames value={info.settings.page_frames} disabled={!can} onChange={(page_frames) => void set({ page_frames })} />
              <p className="text-note text-muted">
                {t('with_100_people_watching_the_server_sends', { n: int(Math.round(((q) => (q ? (weight(q, info.settings.page_frames) ?? 0) / 10 : 0))(info.qualities.find((q) => q.id === (info.settings.page_quality || '720'))))) })}
              </p>
            </>
          )}
        </div>
      </Panel>

      <Panel title={t('the_video_of_the_live_shows')}>
        <div className="grid gap-4">
          <Switch label={t('keep_the_video_of_each_live_show')} help={t('you_find_it_next_to_the_recording')} checked={info.settings.keep_shows} disabled={!can} onChange={(v) => void set({ keep_shows: v })} />
          {info.settings.keep_shows && (
            <>
              <Field label={t('quality')} className="max-w-72">
                <Select value={info.settings.show_quality || '720'} disabled={!can} onChange={(e) => void set({ show_quality: e.target.value })}>
                  {options(info.qualities, info.settings.show_frames)}
                </Select>
              </Field>
              <Frames value={info.settings.show_frames} disabled={!can} onChange={(show_frames) => void set({ show_frames })} />
              <p className="text-note text-muted">{t('an_hour_weighs_gb_if_the_show', { gb: dec(((q) => (q ? ((weight(q, info.settings.show_frames) ?? 0) * 3600) / 8e6 : 0))(info.qualities.find((q) => q.id === (info.settings.show_quality || '720')))) })}</p>
            </>
          )}
        </div>
      </Panel>

      <Dialog open={pick} onClose={() => setPick(false)} title={t('where_do_you_want_to_go_live')} size="lg">
        <ul className="grid gap-2 sm:grid-cols-2">
          {info.platforms.map((p) => (
            <li key={p.type}>
              <button
                className="grid size-full content-start gap-0.5 rounded-ctl border border-line p-3 text-left transition hover:border-brand hover:bg-brand-soft/50"
                onClick={() => {
                  setPick(false)
                  setEdit({ platform: p.type, name: p.type === 'custom' ? '' : p.name, shape: p.shape, quality: p.quality })
                }}
              >
                <span className="text-sm font-semibold">{p.type === 'custom' ? t('another_service') : p.name}</span>
                <span className="text-note leading-snug text-muted">{p.type === 'custom' ? p.help[0] : p.shape === 'vertical' ? t('vertical_video') : t('horizontal_video')}</span>
              </button>
            </li>
          ))}
        </ul>
        <p className="mt-4 text-note text-muted">{t('your_music_licenses_may_not_cover')}</p>
      </Dialog>
      {edit && <LiveForm l={edit} p={platform(edit.platform!)!} qualities={info.qualities} onClose={() => setEdit(null)} again={again} shared={info.settings.one_video} tv={!!info.tv} />}
    </>
  )
}

function LiveForm({ l, p, qualities, onClose, again, shared, tv }: { l: Partial<LiveVideo>; p: VideoPlatform; qualities: VideoInfo['qualities']; onClose: () => void; again: () => unknown; shared: boolean; tv: boolean }) {
  const s = useStation()
  const [f, setF] = useState({ name: l.name ?? p.name, source: l.source ?? '', address: l.address ?? '', key: l.key ?? '', shape: l.shape ?? p.shape, quality: l.quality ?? p.quality, frames: l.frames ?? '', codec: l.codec ?? '', together: l.together ?? '', channel: l.channel ?? '', app_id: l.app_id ?? '', app_secret: l.app_secret ?? '' })
  const put = (v: Partial<typeof f>) => setF({ ...f, ...v })
  const makes = useComputers()?.flatMap((c) => (c.online && c.newer) || []) ?? []
  return (
    <FormDialog
      open
      size="lg"
      title={l.id ? t('edit_name', { name: l.name }) : p.type === 'custom' ? t('another_service') : p.name}
      action={l.id ? undefined : t('go_live')}
      onClose={onClose}
      onSubmit={async () => {
        const b = { ...f, platform: p.type, is_enabled: l.is_enabled ?? true }
        if (l.id) await api.put(`${s.base}/lives/${l.id}`, b)
        else await api.post(s.base + '/lives', b)
        toast(t('integration_saved'))
        await again()
        onClose()
      }}
    >
      <div className="rounded-ctl bg-sunken p-3 text-sm">
        <ol className={cx('grid gap-1', p.help.length > 1 && 'list-decimal pl-5')}>
          {p.help.map((h) => (
            <li key={h}>{h}</li>
          ))}
        </ol>
        {p.new_key && <p className="mt-2 font-semibold">{t('the_key_changes_every_time')}</p>}
        {p.link && (
          <a href={p.link} target="_blank" rel="noreferrer" className="mt-2 inline-flex items-center gap-1.5 font-semibold underline">
            {t('open_name', { name: p.name })} <ExternalLink className="size-3.5" />
          </a>
        )}
      </div>
      {!p.address && (
        <Field label={t('address')}>
          <Input required autoComplete="off" placeholder="rtmps://" value={f.address} onChange={(e) => put({ address: e.target.value })} />
        </Field>
      )}
      <Field label={t('stream_key')} help={t('whoever_has_it_can_go_live')}>
        <Input type="password" autoComplete="off" required={p.type !== 'custom'} value={f.key} onChange={(e) => put({ key: e.target.value })} />
      </Field>
      {(tv || f.source) && (
        <fieldset>
          <legend className="mb-1.5 text-sm font-semibold">{t('what_goes_there')}</legend>
          <Choice
            name="source"
            columns={2}
            value={f.source}
            onChange={(source) => put({ source })}
            options={[
              { value: '', label: t('the_radio'), help: t('with_the_video_openregia_draws') },
              { value: 'tv', label: t('the_tv'), help: t('your_videos_as_they_are') },
            ]}
          />
        </fieldset>
      )}
      {!f.source && (
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('quality')}>
          <Select value={f.quality} onChange={(e) => put({ quality: e.target.value })}>
            {options(qualities, f.frames, p, f.codec)}
          </Select>
        </Field>
        {p.qualities.some((q) => q.id === f.quality && q.quick) && <Frames value={f.frames} onChange={(frames) => put({ frames })} />}
        {!p.wide && (
          <div className="grid content-start justify-items-start gap-1.5">
            <p className="text-sm font-semibold">{t('shape')}</p>
            <Segmented label={t('shape')} value={f.shape} onChange={(shape) => put({ shape })} options={shapes()} />
          </div>
        )}
      </div>
      )}
      {p.codecs && !f.source && (
        <Field label={t('compression')} help={f.codec && makes.includes(f.codec) ? t('the_computer_makes_codec', { codec: codecs[f.codec] }) : makes.length && !f.codec ? t('hevc_and_av1_weigh_half') : t('hevc_and_av1_want_a_computer')}>
          <Select value={f.codec} onChange={(e) => put({ codec: e.target.value as typeof f.codec })}>
            <option value="">{t('automatic')} (H.264)</option>
            {p.codecs.map((c) => (
              <option key={c} value={c} disabled={!makes.includes(c)}>
                {makes.includes(c) ? codecs[c] : t('codec_no_computer_makes_it', { codec: codecs[c] })}
              </option>
            ))}
          </Select>
        </Field>
      )}
      {f.codec && p.type === 'custom' && <Notice>{t('not_every_service_takes_codec', { codec: codecs[f.codec] })}</Notice>}
      {shared && !f.source && (
        <Switch
          label={t('the_same_video_as_the_other_platforms')}
          help={p.type === 'telegram' ? t('telegram_takes_little_and_lowers_the_others') : t('the_quality_is_the_one_everybody_accepts')}
          checked={f.together ? f.together === 'yes' : !p.seconds}
          onChange={(v) => put({ together: v ? 'yes' : 'no' })}
        />
      )}
      {p.type === 'telegram' && !f.source && <p className="text-note text-muted">{t('telegram_shows_every_live_at_720p')}</p>}
      {Number(f.quality) > 1080 && !f.source && <p className="text-note text-muted">{t('this_quality_wants_a_strong_processor')}</p>}
      <fieldset className="grid gap-3 rounded-ctl border border-line p-3">
        <legend className="px-1 text-sm font-semibold">{t('count_who_is_watching')}</legend>
        <p className="text-note text-muted">
          {p.counts === 'account'
            ? rich('telegram_tells_it_to_an_account', { a: (x) => <a className="underline" href={s.link('integrations/calls')}>{x}</a> })
            : p.counts
              ? rich(p.counts === 'key' ? 'youtube_tells_it_with_a_free_key' : 'create_an_app_and_paste_its_keys', { name: p.name, a: (x) => <a className="underline" href={p.keys} target="_blank" rel="noreferrer">{x}</a> })
              : t('name_does_not_tell_how_many', { name: p.type === 'custom' ? 'RTMP' : p.name })}
        </p>
        {(p.counts === 'app' || p.counts === 'key') && (
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('channel')} help={p.counts === 'key' ? t('the_name_of_the_channel_or_the_link') : undefined} className="sm:col-span-2">
              <Input autoComplete="off" placeholder={p.counts === 'key' ? '@radio' : 'radio'} value={f.channel} onChange={(e) => put({ channel: e.target.value })} />
            </Field>
            {p.counts === 'app' && (
              <Field label="Client ID">
                <Input autoComplete="off" value={f.app_id} onChange={(e) => put({ app_id: e.target.value })} />
              </Field>
            )}
            <Field label={p.counts === 'app' ? 'Client secret' : t('api_key')} className={p.counts === 'key' ? 'sm:col-span-2' : ''}>
              <Input type="password" autoComplete="off" value={f.app_secret} onChange={(e) => put({ app_secret: e.target.value })} />
            </Field>
          </div>
        )}
      </fieldset>
      <Field label={t('name')} help={t('only_you_see_it')}>
        <Input value={f.name} onChange={(e) => put({ name: e.target.value })} />
      </Field>
    </FormDialog>
  )
}
