import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Ear, MicVocal, Pause, Pencil, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { clock, int, songLabel } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media, RunUp } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Loading, Meter, Page, Pager, Panel, Segmented, Switch, cx, useAction } from '@/ui'
import { CareLink } from './care'
import { MediaEditor, mediaArt } from '@/ui/media-editor'
import { mediaTitle } from '@/ui/song-picker'

interface Sung extends Media {
  singing: RunUp
}
interface Singing {
  search: { mode: '' | 'once' | 'always'; done: number; total: number; checked: number; right: number }
  rows: Sung[]
  total: number
}
type Kind = 'heard' | 'lyrics' | 'nobody' | 'hand'
const LIMIT = 30

/** Where somebody starts to sing in each track: found, heard, and put right. */
export function SingingPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const kind = (sp.get('show') ?? 'heard') as Kind
  const offset = Number(sp.get('offset') ?? 0)
  const [edit, setEdit] = useState(0)
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: [s.id, 'media', 'singing', kind, offset],
    queryFn: () => api.get<Singing>(`${s.base}/media/singing${qs({ kind, offset, limit: LIMIT })}`),
    refetchInterval: (x) => (x.state.data?.search.mode && x.state.data.search.done < x.state.data.search.total ? 4000 : false),
  })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const { search, rows, total } = q.data
  const can = s.can('media')
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'media'] })
  const look = (mode: string) => run('search', () => api.post(s.base + '/media/singing/search', { mode }).then(again))
  const right = (m: Sung) => run('right' + m.id, () => api.put(`${s.base}/media/${m.id}/singing`, { vocals: m.singing.at ?? -1 }).then(again), t('point_confirmed'))
  const running = !!search.mode && search.done < search.total
  const fresh = search.total - search.done
  return (
    <Page title={t('where_the_singing_starts')} intro={t('singing_intro')} actions={<CareLink />}>
      <Panel>
        <div className="grid gap-4">
          {running ? (
            <div className="grid gap-2">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="num text-sm">{t('listening_to_the_library', { done: int(search.done), total: int(search.total) })}</p>
                {can && (
                  <Button small icon={<Square className="size-3.5" />} busy={busy === 'search'} onClick={() => void look('')}>
                    {t('stop')}
                  </Button>
                )}
              </div>
              <Meter progress value={search.done} max={search.total} label={t('where_the_singing_starts')} />
              <p className="text-note text-muted">{t('doubles_in_the_background')}</p>
            </div>
          ) : fresh > 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="max-w-[70ch] text-sm">{search.done ? plural(fresh, 'n_tracks_not_listened_to') : t('singing_how')}</p>
              {can && (
                <Button variant="primary" icon={<Ear className="size-4" />} busy={busy === 'search'} onClick={() => void look('once')}>
                  {t('listen_to_the_library')}
                </Button>
              )}
            </div>
          ) : (
            search.total > 0 && <p className="num text-sm">{plural(search.total, 'n_tracks_listened_to')}</p>
          )}
          {search.checked > 0 && <p className="num max-w-[75ch] text-sm text-muted">{plural(search.checked, 'the_sound_was_right', { right: int(search.right) })}</p>}
          {can && <Switch checked={search.mode === 'always'} onChange={(v) => void look(v ? 'always' : running ? 'once' : '')} label={t('listen_to_new_tracks_too')} help={t('singing_new_tracks_help')} />}
        </div>
      </Panel>

      <Segmented<Kind>
        label={t('where_the_singing_starts')}
        value={kind}
        onChange={(v) => setSp(v === 'heard' ? {} : { show: v })}
        options={[
          { value: 'heard', label: t('singing_to_check') },
          { value: 'nobody', label: t('nobody_was_heard') },
          { value: 'lyrics', label: t('singing_from_the_lyrics') },
          { value: 'hand', label: t('confirmed_by_you') },
        ]}
      />

      {!rows.length ? (
        <Panel>
          <Empty title={t('nothing_in_this_list')} icon={<MicVocal />}>
            {!search.done && (kind === 'heard' || kind === 'nobody') ? t('press_listen_to_the_library') : undefined}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul className="divide-y divide-line/60">
            {rows.map((m) => (
              <Row key={m.id} m={m} busy={busy === 'right' + m.id} right={can && kind !== 'hand' ? () => void right(m) : undefined} correct={can ? () => setEdit(m.id) : undefined} />
            ))}
          </ul>
        </Panel>
      )}
      <Pager total={total} limit={LIMIT} offset={offset} onChange={(o) => setSp({ ...(kind === 'heard' ? {} : { show: kind }), ...(o ? { offset: String(o) } : {}) })} />
      {can && rows.length > 0 && <p className="max-w-[75ch] text-note text-muted">{t('singing_list_is_cut_by_hand')}</p>}
      {edit > 0 && <MediaEditor id={edit} tab="audio" onClose={() => setEdit(0)} />}
    </Page>
  )
}

function Row({ m, right, correct, busy }: { m: Sung; right?: () => void; correct?: () => void; busy: boolean }) {
  const s = useStation()
  const pv = usePreview()
  const src = `/api${s.base}/media/${m.id}/audio`
  const on = pv.is(src)
  const title = mediaTitle(m)
  const at = m.singing.at
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-2 px-4 py-3 sm:px-5 md:grid-cols-[auto_minmax(0,1fr)_auto]">
      <button
        type="button"
        aria-label={on ? t('pause') : at == null ? t('hear_the_beginning_of_title', { title }) : t('hear_the_singing_of_title', { title })}
        className="group relative block size-11 overflow-hidden rounded-[4px]"
        onClick={() => preview.toggle({ src, title: songLabel({ title, artist: m.artist }), from: Math.max(0, (at ?? 0) - 4) })}
      >
        <Art src={mediaArt(s.overview?.station.short_name ?? '', m)} className="size-11" />
        <span className={cx('absolute inset-0 grid place-items-center text-white transition', on ? 'bg-black/65' : 'bg-black/45 group-hover:bg-black/65')}>{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
      </button>
      <div className="min-w-0">
        <p className="text-sm font-semibold wrap-anywhere">
          {title} <span className="font-normal text-muted">{m.artist || t('unknown_artist')}</span>
        </p>
        <p className="num text-sm">{at == null ? t('nobody_sings') : t('the_singing_starts_at_time', { time: clock(at) })}</p>
      </div>
      <div className="col-start-2 flex flex-wrap gap-2 md:col-start-3">
        {right && (
          <Button small busy={busy} icon={<Check className="size-4" />} onClick={right}>
            {t('it_is_right')}
          </Button>
        )}
        {correct && (
          <Button small variant="plain" icon={<Pencil className="size-4" />} onClick={correct}>
            {t('correct_it')}
          </Button>
        )}
      </div>
    </li>
  )
}
