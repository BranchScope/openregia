import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, MoreVertical, Pencil, Plus, Trash2, Video } from 'lucide-react'
import { useState } from 'react'
import { rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, dec, int } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { LiveVideo, VideoInfo, VideoPlatform, VideoQuality } from '@/lib/types'
import { Button, Dialog, Empty, Field, FormDialog, Input, Loading, Menu, Notice, Panel, Segmented, Select, Switch, Table, Tag, confirm, cx, toast, useAction } from '@/ui'

const shapes = () => [
  { value: 'horizontal' as const, label: t('horizontal') },
  { value: 'vertical' as const, label: t('vertical') },
]

/** What a platform, or the public page, really gets with this quality: null when it cannot be used there. */
const weight = (q: VideoQuality, p?: VideoPlatform) => {
  if (!p || p.seconds) return q.light ? q.light + q.audio : null
  return Number(q.id) > Number(p.top ?? 1080) ? null : Math.min(q.video, p.max ?? q.video) + Math.min(q.audio, p.sound ?? 160)
}
const options = (list: VideoQuality[], p?: VideoPlatform) =>
  list.flatMap((q) => {
    const w = weight(q, p)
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
  const [shape, setShape] = useState<'horizontal' | 'vertical'>('horizontal')
  if (!info || !list) return <Loading rows={8} />
  const platform = (x: string) => info.platforms.find((p) => p.type === x)
  const song = s.overview?.nowplaying
  const picture = `/api${s.base}/video/preview?shape=${shape}&v=${encodeURIComponent((song?.now?.text ?? '') + JSON.stringify(info.settings))}`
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
                  {platform(l.platform)?.name !== l.name && <p className="text-[13px] text-muted">{platform(l.platform)?.name}</p>}
                </td>
                <td className="text-muted max-md:hidden">
                  {l.quality}p, {l.shape === 'vertical' ? t('vertical').toLowerCase() : t('horizontal').toLowerCase()}
                </td>
                <td>
                  {l.status === 'on_air' ? (
                    <Tag tone="ok">{t('on_air')}</Tag>
                  ) : l.status === 'connecting' ? (
                    <Tag>{t('connecting')}</Tag>
                  ) : l.status === 'error' ? (
                    <Tag tone="lamp">{t('error')}</Tag>
                  ) : (
                    <span className="text-muted">{l.is_enabled ? t('starts_with_the_station') : t('off')}</span>
                  )}
                  {l.status === 'on_air' && l.since && <p className="mt-0.5 text-[13px] text-muted">{ago(l.since)}</p>}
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
      {info.late > 60 && <Notice tone="lamp">{t('the_processor_cannot_keep_up')}</Notice>}

      <Panel title={t('what_people_see')} actions={<Segmented label={t('shape')} value={shape} onChange={setShape} options={shapes()} />}>
        <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
          <img src={picture} alt={t('preview')} className={cx('w-full rounded-ctl border border-line bg-sunken', shape === 'vertical' ? 'mx-auto aspect-[9/16] max-w-64' : 'aspect-video')} />
          <div className="grid gap-4">
            <Switch label={t('bars_that_move_with_the_music')} help={t('without_them_the_video_weighs_less')} checked={!info.settings.still} disabled={!can} onChange={(v) => void set({ still: !v })} />
            <Switch label={t('show_the_video_of_the_tracks')} help={t('upload_a_video_among_your_music')} checked={!info.settings.no_clips} disabled={!can} onChange={(v) => void set({ no_clips: !v })} />
            <Switch label={t('say_which_track_comes_next')} checked={!info.settings.hide_next} disabled={!can} onChange={(v) => void set({ hide_next: !v })} />
            <Switch label={t('scrolling_lyrics')} help={t('the_lyrics_follow_the_music')} checked={info.settings.lyrics} disabled={!can} onChange={(v) => void set({ lyrics: v })} />
            {info.settings.lyrics && (
              <div className="ml-13">
                <Switch label={t('look_for_the_missing_ones_online')} help={rich('lrclib_is_a_free_archive', { a: (x) => <a className="underline" href="https://lrclib.net" target="_blank" rel="noreferrer">{x}</a> })} checked={info.settings.lyrics_online} disabled={!can} onChange={(v) => void set({ lyrics_online: v })} />
              </div>
            )}
            <p className="text-[13px] text-muted">{rich('color_and_background_come_from_the_public_page', { a: (x) => <a className="underline" href={s.link('public-page')}>{x}</a> })}</p>
          </div>
        </div>
      </Panel>

      <Panel title={t('on_your_public_page')}>
        <div className="grid gap-4">
          <Switch label={t('let_people_watch_the_station')} help={t('a_watch_button_appears_next_to_the_player')} checked={info.settings.page} disabled={!can} onChange={(v) => void set({ page: v })} />
          {info.settings.page && (
            <>
              <Field label={t('quality')} className="max-w-72">
                <Select value={info.settings.page_quality || '720'} disabled={!can} onChange={(e) => void set({ page_quality: e.target.value })}>
                  {options(info.qualities)}
                </Select>
              </Field>
              <p className="text-[13px] text-muted">
                {t('with_100_people_watching_the_server_sends', { n: int(Math.round(((q) => (q ? (weight(q) ?? 0) / 10 : 0))(info.qualities.find((q) => q.id === (info.settings.page_quality || '720'))))) })}
              </p>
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
                <span className="text-[13px] leading-snug text-muted">{p.type === 'custom' ? p.help[0] : p.shape === 'vertical' ? t('vertical_video') : t('horizontal_video')}</span>
              </button>
            </li>
          ))}
        </ul>
        <p className="mt-4 text-[13px] text-muted">{t('your_music_licenses_may_not_cover')}</p>
      </Dialog>
      {edit && <LiveForm l={edit} p={platform(edit.platform!)!} qualities={info.qualities} onClose={() => setEdit(null)} again={again} />}
    </>
  )
}

function LiveForm({ l, p, qualities, onClose, again }: { l: Partial<LiveVideo>; p: VideoPlatform; qualities: VideoInfo['qualities']; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const [f, setF] = useState({ name: l.name ?? p.name, address: l.address ?? '', key: l.key ?? '', shape: l.shape ?? p.shape, quality: l.quality ?? p.quality })
  const put = (v: Partial<typeof f>) => setF({ ...f, ...v })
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
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('quality')}>
          <Select value={f.quality} onChange={(e) => put({ quality: e.target.value })}>
            {options(qualities, p)}
          </Select>
        </Field>
        <div className="grid content-start justify-items-start gap-1.5">
          <p className="text-sm font-semibold">{t('shape')}</p>
          <Segmented label={t('shape')} value={f.shape} onChange={(shape) => put({ shape })} options={shapes()} />
        </div>
      </div>
      <Field label={t('name')} help={t('only_you_see_it')}>
        <Input value={f.name} onChange={(e) => put({ name: e.target.value })} />
      </Field>
    </FormDialog>
  )
}
