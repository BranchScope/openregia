import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Pause, Play, ScanSearch, Square } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { bytes, clock, int, songLabel, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Loading, Meter, Page, Pager, Panel, Select, Switch, Tag, cx, useAction } from '@/ui'
import { CareLink } from './care'
import { MediaEditor, mediaArt } from '@/ui/media-editor'
import { mediaTitle } from '@/ui/song-picker'
import { FAULTS, Faults, ReplaceFile, saved } from '@/ui/xray'
import type { Kind, Ray, Rayed } from '@/ui/xray'

interface Track extends Media {
  xray: Ray
  play: Rayed['play']
}
interface Rays {
  search: { mode: '' | 'once' | 'always'; done: number; total: number; left: number; waiting: boolean }
  counts: Partial<Record<Kind | 'all' | 'as_is', number>>
  tracks: Track[]
  total: number
}
const LIMIT = 25

/** The files with something wrong inside, and what to do with each. */
export function XrayPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const show = sp.get('show') ?? ''
  const offset = Number(sp.get('offset') ?? 0)
  const [edit, setEdit] = useState<number | null>(null)
  const { run, busy } = useAction()
  const asIs = show === 'as_is'
  const q = useQuery({
    queryKey: [s.id, 'media', 'xray', show, offset],
    queryFn: () => api.get<Rays>(`${s.base}/media/xray${qs({ kind: asIs ? '' : show, as_is: asIs ? 1 : '', offset, limit: LIMIT })}`),
    refetchInterval: (x) => (x.state.data?.search.mode && x.state.data.search.done < x.state.data.search.total ? 4000 : false),
  })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const { search, counts, tracks, total } = q.data
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'media'] })
  const look = (mode: string) => run('search', () => api.post(s.base + '/media/xray/search', { mode }).then(again))
  const leave = (ids: number[], as_is: boolean) => run('leave' + ids[0], () => api.post(s.base + '/media/xray/leave', { ids, as_is }).then(again), t('remembered'))
  const running = !!search.mode && search.done < search.total
  const fresh = search.total - search.done
  const kinds = (Object.keys(FAULTS) as Kind[]).filter((k) => counts[k] || k === show)

  return (
    <Page title={t('xray_of_your_files')} intro={t('xray_intro')} actions={<CareLink />}>
      <Panel>
        <div className="grid gap-4">
          {running ? (
            <div className="grid gap-2">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="num text-sm">
                  {t('n_files_checked_of', { done: int(search.done), total: int(search.total) })}
                  {search.left > 0 && !search.waiting && <span className="text-muted"> {t('about_time_to_go', { time: span(search.left) })}</span>}
                </p>
                <Button small icon={<Square className="size-3.5" />} busy={busy === 'search'} onClick={() => void look('')}>
                  {t('stop')}
                </Button>
              </div>
              <Meter progress value={search.done} max={search.total} label={t('xray_of_your_files')} />
              <p className="text-note text-muted">{search.waiting ? t('xray_is_waiting') : t('xray_in_the_background')}</p>
            </div>
          ) : fresh > 0 || !search.total ? (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="max-w-[70ch] text-sm">{search.done ? plural(fresh, 'n_files_not_checked') : t('xray_how')}</p>
              <Button variant="primary" icon={<ScanSearch className="size-4" />} disabled={!search.total} busy={busy === 'search'} onClick={() => void look('once')}>
                {t('take_the_xrays')}
              </Button>
            </div>
          ) : (
            <p className="num text-sm">{plural(search.total, 'n_files_checked')}</p>
          )}
          <Switch checked={search.mode === 'always'} onChange={(v) => void look(v ? 'always' : running ? 'once' : '')} label={t('check_new_files_too')} help={t('check_new_files_help')} />
        </div>
      </Panel>

      {(!!counts.all || !!counts.as_is || show) && (
        <div className="flex flex-wrap items-center gap-3">
          <Select aria-label={t('show')} className="w-auto! max-w-full min-w-56" value={show} onChange={(e) => setSp(e.target.value ? { show: e.target.value } : {})}>
            <option value="">{`${t('everything_found')} (${int(counts.all ?? 0)})`}</option>
            {kinds.map((k) => (
              <option key={k} value={k}>{`${FAULTS[k]} (${int(counts[k] ?? 0)})`}</option>
            ))}
            {(!!counts.as_is || asIs) && <option value="as_is">{`${t('left_as_they_are')} (${int(counts.as_is ?? 0)})`}</option>}
          </Select>
          {!asIs && show && tracks.length > 1 && (
            <Button small busy={busy === 'leave' + tracks[0].id} onClick={() => void leave(tracks.map((m) => m.id), true)}>
              {t('leave_these_as_they_are')}
            </Button>
          )}
        </div>
      )}

      {!tracks.length ? (
        <Panel>
          <Empty title={asIs ? t('nothing_left_as_it_is') : t('no_faults_found')} icon={<ScanSearch />}>
            {!asIs && !search.done ? t('press_check_the_files') : undefined}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul className="divide-y divide-line/60">
            {tracks.map((m) => (
              <Row key={m.id} m={m} open={() => setEdit(m.id)} again={again}>
                <ReplaceFile m={m} xray={m.xray} onDone={again} />
                <Button small busy={busy === 'leave' + m.id} onClick={() => void leave([m.id], !asIs)}>
                  {asIs ? t('show_it_again') : t('leave_it_as_it_is')}
                </Button>
              </Row>
            ))}
          </ul>
          <Pager total={total} limit={LIMIT} offset={offset} onChange={(o) => setSp({ ...(show ? { show } : {}), ...(o ? { offset: String(o) } : {}) })} />
        </Panel>
      )}
      {edit != null && <MediaEditor id={edit} onClose={() => setEdit(null)} />}
    </Page>
  )
}

function Row({ m, open, again, children }: { m: Track; open: () => void; again: () => void; children: React.ReactNode }) {
  const s = useStation()
  const pv = usePreview()
  const src = `/api${s.base}/media/${m.id}/audio`
  const on = pv.is(src)
  const title = mediaTitle(m)
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-3 px-4 py-4 sm:px-5">
      <button type="button" aria-label={on ? t('pause') : t('listen_to_title', { title })} className="group relative block size-10 overflow-hidden rounded-[4px]" onClick={() => preview.toggle({ src, title: songLabel({ title, artist: m.artist }) })}>
        <Art src={mediaArt(s.overview?.station.short_name ?? '', m)} className="size-10" />
        <span className={cx('absolute inset-0 grid place-items-center bg-black/55 text-white transition', on ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100')}>{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
      </button>
      <div className="grid min-w-0 gap-1">
        <p className="text-sm wrap-anywhere">
          <button type="button" className="-my-1 py-1 text-left font-semibold hover:underline" onClick={open}>
            {title}
          </button>{' '}
          <span className="text-muted">{m.artist || t('unknown_artist')}</span>
        </p>
        <p className="num text-note wrap-anywhere text-muted">{[m.path, m.xray.codec && saved(m.xray), clock(m.length), bytes(m.size)].filter(Boolean).join(' · ')}</p>
        {m.playlists.length > 0 && (
          <p className="flex flex-wrap gap-1">
            {m.playlists.map((p) => (
              <Tag key={p.id} tone="brand" title={t('playlist')}>
                {p.name}
              </Tag>
            ))}
          </p>
        )}
      </div>
      <div className="col-span-2 grid gap-3 sm:col-span-1 sm:col-start-2">
        <Faults m={m} xray={m.xray} play={m.play} onMend={again} />
        <div className="flex flex-wrap gap-2">{children}</div>
      </div>
    </li>
  )
}
