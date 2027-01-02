import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download, Heart, ListPlus } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { api, qs } from '@/lib/api'
import { dec } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Art, Button, Empty, ErrorBox, Field, FormDialog, Input, LinkButton, Loading, Notice, NumberInput, Panel, Segmented, Switch, btn, cx } from '@/ui'
import { TrackLink } from '@/ui/track-link'
import type { Period } from '@/ui/period'

interface Loved {
  song_id: string
  title: string
  artist: string
  art: string
  media_id: number
  hearts: number
  fresh: number
  plays: number
  heard: number
  expected: number
}
type By = 'now' | 'period' | 'few'

/** The tracks listeners keep among their own, and those that many hear and hardly anybody keeps. */
export function HeartsView({ p }: { p: Period }) {
  const s = useStation()
  const [by, setBy] = useState<By>('now')
  const [making, setMaking] = useState(false)
  const q = useQuery({ queryKey: [s.id, 'stats', 'hearts', p, by], placeholderData: keepPreviousData, queryFn: () => api.get<{ enabled: boolean; total: { people: number; hearts: number; fresh: number }; rows: Loved[] }>(`${s.base}/reports/hearts${qs({ ...p, by })}`) })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  const r = q.data
  if (!r.total.hearts)
    return (
      <Panel>
        <Empty icon={<Heart />} title={r.enabled ? t('no_hearts_yet') : t('listeners_cannot_leave_hearts')} action={!r.enabled && s.can('profile') && <LinkButton to={s.link('settings')}>{t('open_the_settings')}</LinkButton>}>
          {r.enabled ? t('the_heart_is_next_to_the_player') : t('turn_on_my_tracks_in_the_settings')}
        </Empty>
      </Panel>
    )
  const views: Record<By, { label: string; note: string; empty: string }> = {
    now: { label: t('in_peoples_hearts'), note: t('how_many_lists_each_track_is_in'), empty: '' },
    period: { label: t('left_in_this_period'), note: t('the_hearts_left_in_these_days'), empty: t('no_hearts_in_this_period') },
    few: { label: t('heard_a_lot_few_hearts'), note: t('few_hearts_explained'), empty: t('no_track_does_worse_than_chance') },
  }
  const v = views[by]
  const max = Math.max(...r.rows.map((x) => (by === 'period' ? x.fresh : x.hearts)), 1)
  return (
    <div className={cx('grid gap-5 transition-opacity', q.isPlaceholderData && 'opacity-60')}>
      {!r.enabled && <Notice tone="amber">{t('hearts_are_off_now')}</Notice>}
      <p className="wide max-w-[46ch] text-xl leading-snug font-semibold text-balance">
        {t('hearts_left_by_people', { hearts: plural(r.total.hearts, 'n_hearts'), people: plural(r.total.people, 'n_people') })} {plural(r.total.fresh, 'n_of_them_in_this_period')}
      </p>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label={t('chart')} value={by} onChange={setBy} options={(Object.keys(views) as By[]).map((value) => ({ value, label: views[value].label }))} />
        <span className="flex flex-wrap gap-2 sm:ml-auto">
          {s.can('playlists') && (
            <Button icon={<ListPlus className="size-4" />} onClick={() => setMaking(true)}>
              {t('make_a_playlist_of_them')}
            </Button>
          )}
          <a className={btn('soft')} href={`/api${s.base}/reports/hearts${qs({ ...p, by, format: 'csv' })}`}>
            <Download className="size-4" />
            {t('download_csv')}
          </a>
        </span>
      </div>
      <Panel flush title={v.label}>
        <p className="-mt-1 max-w-[80ch] px-5 pb-3 text-note text-muted">{v.note}</p>
        {!r.rows.length ? (
          <p className="px-5 pt-2 pb-5 text-sm">{v.empty}</p>
        ) : (
          <ol>
            {r.rows.map((x) => {
              const n = by === 'period' ? x.fresh : x.hearts
              return (
                <li key={x.song_id} className="grid grid-cols-[3rem_minmax(0,1fr)_auto] items-center gap-x-4 border-t border-line/60 px-4 py-2.5 sm:px-5 lg:grid-cols-[3rem_minmax(0,1fr)_9rem_9rem_8rem]">
                  <Art src={x.art} className="size-12 rounded-ctl" />
                  <span className="grid min-w-0 gap-1">
                    <span className="truncate leading-snug font-semibold"><TrackLink of={x.song_id}>{x.title || t('untitled')}</TrackLink></span>
                    <span className="truncate text-note leading-snug text-muted">{x.artist || t('unknown_artist')}</span>
                    {by !== 'few' && (
                      <span className="mt-0.5 h-1.5 rounded-r-[4px] bg-sunken">
                        <span className="block h-full rounded-r-[4px] bg-brand" style={{ width: `${Math.max(1, (n / max) * 100)}%` }} />
                      </span>
                    )}
                  </span>
                  <span className="num text-right font-bold lg:order-last">
                    {plural(n, 'n_hearts')}
                    {by === 'few' && <span className="block text-note font-normal text-muted">{t('about_n_expected', { n: dec(x.expected, 0) })}</span>}
                  </span>
                  <span className="num text-right text-note text-muted max-lg:hidden">{plural(x.plays, 'n_plays')}</span>
                  <span className="num text-right text-note text-muted max-lg:hidden">{plural(Math.round(x.heard), 'listened_n_times')}</span>
                </li>
              )
            })}
          </ol>
        )}
      </Panel>
      {making && <MakePlaylist onClose={() => setMaking(false)} />}
    </div>
  )
}

/** A playlist that fills by itself with the tracks that have enough hearts. */
function MakePlaylist({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const nav = useNavigate()
  const [name, setName] = useState(t('in_peoples_hearts'))
  const [least, setLeast] = useState<number | null>(2)
  const [on, setOn] = useState(false)
  const smart = { enabled: true, any: false, rules: [{ field: 'hearts', op: 'at_least', value: String(Math.max(1, least ?? 1)) }], limit: 0, sort: 'loved' }
  const q = useQuery({ queryKey: [s.id, 'smart', smart], placeholderData: keepPreviousData, queryFn: () => api.post<{ count: number }>(s.base + '/playlists/rules', smart) })
  return (
    <FormDialog
      open
      size="sm"
      title={t('make_a_playlist_of_them')}
      action={t('create')}
      onClose={onClose}
      onSubmit={async () => {
        const p = await api.post<{ id: number }>(s.base + '/playlists', { name, is_enabled: on, smart })
        nav(s.link('playlists/' + p.id))
      }}
    >
      <div className="grid gap-4">
        <Field label={t('name')}>
          <Input required value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label={t('hearts_at_least')} help={t('the_playlist_keeps_itself_up_to_date')}>
          <NumberInput min={1} value={least} onValue={setLeast} />
        </Field>
        <p role="status" className="text-sm font-semibold">{q.data ? t('now_they_are', { n: plural(q.data.count, 'n_tracks') }) : q.error ? q.error.message : '…'}</p>
        <Switch checked={on} onChange={setOn} label={t('turn_it_on_right_away')} help={t('otherwise_look_at_it_first')} />
      </div>
    </FormDialog>
  )
}
