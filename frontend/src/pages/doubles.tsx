import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CopyCheck, Ear, Pause, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { bytes, clock, dec, int, songLabel, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Loading, Meter, Notice, Page, Pager, Panel, Segmented, Switch, Tag, confirm, cx, toast, useAction } from '@/ui'
import { CareLink } from './care'
import { mediaArt } from '@/ui/media-editor'
import { mediaTitle } from '@/ui/song-picker'

interface Copy extends Media {
  codec: string
  kbps: number
  rate: number
  bits: number
  lossless: boolean
  top: number // kHz
  was: number // kbit/s it was once saved at
  lacks: number
  odd: number
  names: number // whose title and artist it takes
  words: string[] | null
}
interface Group {
  copies: Copy[] // the best one first
  doubt: boolean
  spare: number
}
interface Doubles {
  search: { mode: '' | 'once' | 'always'; done: number; total: number; left: number }
  groups: Group[]
  total: number
  spare: number
}
type Kind = 'same' | 'similar' | 'apart'
const LIMIT = 20

/** Four ways to look at what is there twice. The titles are in the list of Music, the sounds here. */
export function DuplicatesTabs({ value }: { value: Kind | 'title' }) {
  const s = useStation()
  const nav = useNavigate()
  return (
    <Segmented<Kind | 'title'>
      label={t('duplicates')}
      value={value}
      onChange={(v) => void nav(v === 'title' ? s.link('music?filter=duplicates') : s.link('music/doubles') + (v === 'same' ? '' : `?show=${v}`))}
      options={[
        { value: 'same', label: t('same_recording') },
        { value: 'similar', label: t('similar_not_the_same') },
        { value: 'title', label: t('same_title_and_artist') },
        { value: 'apart', label: t('set_apart') },
      ]}
    />
  )
}

/** The same recording more than once in the library, whatever the names say. */
export function DoublesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const kind = (sp.get('show') ?? 'same') as Kind
  const offset = Number(sp.get('offset') ?? 0)
  const [picks, setPicks] = useState<Record<number, number>>({}) // by the first copy of the group
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: [s.id, 'media', 'doubles', kind, offset],
    queryFn: () => api.get<Doubles>(`${s.base}/media/doubles${qs({ kind, offset, limit: LIMIT })}`),
    refetchInterval: (x) => (x.state.data?.search.mode && x.state.data.search.done < x.state.data.search.total ? 4000 : false),
  })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const { search, groups, total, spare } = q.data
  const again = () => {
    for (const k of ['media', 'playlists', 'playlist']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const look = (mode: string) => run('search', () => api.post(s.base + '/media/doubles/search', { mode }).then(again))
  const keep = async (list: { keep: number; drop: number[] }[]) => {
    const r = await api.post<{ done: number; failed: string[] }>(s.base + '/media/doubles/keep', { groups: list })
    if (r.failed.length) toast(r.failed.slice(0, 3).join('\n'), 'error')
    else toast(t('done'))
    again()
  }
  const apart = (one: number, others: number[], yes: boolean) => run('apart', () => api.post(s.base + '/media/doubles/apart', { one, others, apart: yes }).then(again), t('remembered'))
  const chosen = (g: Group) => g.copies.find((c) => c.id === picks[g.copies[0].id]) ?? g.copies[0]
  const order = (g: Group) => ({ keep: chosen(g).id, drop: g.copies.filter((c) => c.id !== chosen(g).id).map((c) => c.id) })
  const sure = groups.filter((g) => !g.doubt)
  const keepAll = async () => {
    const files = sure.reduce((n, g) => n + g.copies.length - 1, 0)
    if (await confirm({ title: plural(files, 'delete_n_files'), body: t('keep_all_explained'), action: t('keep_and_delete'), danger: true })) await run('all', () => keep(sure.map(order)))
  }
  const running = !!search.mode && search.done < search.total
  const fresh = search.total - search.done

  return (
    <Page title={t('duplicates')} intro={t('doubles_intro')} actions={<CareLink />}>
      <Panel>
        <div className="grid gap-4">
          {running ? (
            <div className="grid gap-2">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="num text-sm">
                  {t('listening_to_the_library', { done: int(search.done), total: int(search.total) })}
                  {search.left > 0 && <span className="text-muted"> {t('about_time_to_go', { time: span(search.left) })}</span>}
                </p>
                <Button small icon={<Square className="size-3.5" />} busy={busy === 'search'} onClick={() => void look('')}>
                  {t('stop')}
                </Button>
              </div>
              <Meter progress value={search.done} max={search.total} label={t('duplicates')} />
              <p className="text-note text-muted">{t('doubles_in_the_background')}</p>
            </div>
          ) : fresh > 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="max-w-[70ch] text-sm">{search.done ? plural(fresh, 'n_tracks_not_listened_to') : t('doubles_how')}</p>
              <Button variant="primary" icon={<Ear className="size-4" />} busy={busy === 'search'} onClick={() => void look('once')}>
                {t('look_for_doubles')}
              </Button>
            </div>
          ) : (
            <p className="num text-sm">{plural(search.total, 'n_tracks_listened_to')}</p>
          )}
          <Switch checked={search.mode === 'always'} onChange={(v) => void look(v ? 'always' : running ? 'once' : '')} label={t('listen_to_new_tracks_too')} help={t('listen_to_new_tracks_help')} />
        </div>
      </Panel>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <DuplicatesTabs value={kind} />
        {kind === 'same' && total > 0 && <span className="num text-sm text-muted">{plural(total, 'n_recordings_take', { size: bytes(spare) })}</span>}
      </div>
      {kind === 'similar' && total > 0 && <Notice tone="neutral">{t('similar_explained')}</Notice>}

      {!groups.length ? (
        <Panel>
          <Empty title={kind === 'apart' ? t('nothing_set_apart') : t('no_doubles')} icon={<CopyCheck />}>
            {kind === 'same' && !search.done ? t('nobody_has_looked_yet') : undefined}
          </Empty>
        </Panel>
      ) : (
        <>
          {groups.map((g) => {
            const best = chosen(g)
            const named = g.copies.find((c) => c.id === best.names) ?? best
            const first = g.copies[0].id
            return (
              <Panel key={g.copies.map((c) => c.id).join('-')} flush>
                <ul className="divide-y divide-line/60">
                  {g.copies.map((c, i) => (
                    <Row key={c.id} c={c} suggested={kind === 'same' && i === 0} pick={kind === 'same' ? { name: 'keep-' + first, on: c.id === best.id, set: () => setPicks({ ...picks, [first]: c.id }) } : undefined} more={kind === 'same' && g.copies.length > 2 ? () => void apart(c.id, g.copies.filter((x) => x.id !== c.id).map((x) => x.id), true) : undefined} />
                  ))}
                </ul>
                {kind === 'similar' && g.copies[0].odd > 0 && <p className="num border-t border-line/60 px-4 pt-3 pb-1 text-note text-muted sm:px-5">{t('they_differ_from', { time: clock(g.copies[0].odd) })}</p>}
                {kind !== 'similar' && (
                  <div className="grid gap-3 border-t border-line/60 px-4 pt-3 pb-2 sm:px-5">
                    {kind === 'same' && g.doubt && <Notice tone="amber">{t('names_say_versions')}</Notice>}
                    {kind === 'same' && named.id !== best.id && <p className="text-note text-muted">{t('it_will_be_called', { name: songLabel({ title: mediaTitle(named), artist: named.artist }) })}</p>}
                    <div className="flex flex-wrap gap-2">
                      {kind === 'same' ? (
                        <>
                          <Button
                            variant="primary"
                            small
                            busy={busy === 'keep' + first}
                            onClick={async () => {
                              if (await confirm({ title: plural(g.copies.length - 1, 'delete_n_files'), body: t('keep_explained', { file: best.path }), action: t('keep_and_delete'), danger: true })) await run('keep' + first, () => keep([order(g)]))
                            }}
                          >
                            {plural(g.copies.length - 1, 'keep_and_delete_others')}
                          </Button>
                          {g.copies.length === 2 && (
                            <Button small onClick={() => void apart(g.copies[0].id, [g.copies[1].id], true)}>
                              {t('they_are_not_the_same')}
                            </Button>
                          )}
                        </>
                      ) : (
                        <Button small onClick={() => void apart(g.copies[0].id, [g.copies[1].id], false)}>
                          {t('compare_them_again')}
                        </Button>
                      )}
                    </div>
                  </div>
                )}
              </Panel>
            )
          })}
          <Pager total={total} limit={LIMIT} offset={offset} onChange={(o) => setSp({ ...(kind === 'same' ? {} : { show: kind }), ...(o ? { offset: String(o) } : {}) })} />
          {kind === 'same' && sure.length > 1 && (
            <Notice tone="neutral" action={<Button small busy={busy === 'all'} onClick={() => void keepAll()}>{plural(sure.length, 'keep_for_n')}</Button>}>
              {t('keep_all_intro')}
            </Notice>
          )}
        </>
      )}
    </Page>
  )
}

function Row({ c, suggested, pick, more }: { c: Copy; suggested: boolean; pick?: { name: string; on: boolean; set: () => void }; more?: () => void }) {
  const s = useStation()
  const pv = usePreview()
  const src = `/api${s.base}/media/${c.id}/audio`
  const on = pv.is(src)
  const title = mediaTitle(c)
  return (
    <li className={cx('grid grid-cols-[auto_auto_minmax(0,1fr)] items-start gap-x-3 gap-y-1 px-4 py-3 sm:px-5 md:grid-cols-[auto_auto_minmax(0,1fr)_auto]', pick?.on && 'bg-brand-soft/40')}>
      {pick ? <input type="radio" name={pick.name} aria-label={t('keep_this_copy', { file: c.path })} checked={pick.on} onChange={pick.set} className="mt-3 size-4 accent-(--c-brand)" /> : <span />}
      <button type="button" aria-label={on ? t('pause') : t('listen_to_title', { title: c.path })} className="group relative block size-10 overflow-hidden rounded-[4px]" onClick={() => preview.toggle({ src, title: songLabel({ title, artist: c.artist }) })}>
        <Art src={mediaArt(s.overview?.station.short_name ?? '', c)} className="size-10" />
        <span className={cx('absolute inset-0 grid place-items-center bg-black/55 text-white transition', on ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100')}>{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
      </button>
      <div className="grid min-w-0 gap-1">
        <p className="text-sm font-semibold wrap-anywhere">
          {title} <span className="font-normal text-muted">{c.artist || t('unknown_artist')}</span>
        </p>
        <p className="text-note wrap-anywhere text-muted">
          {c.path}
          {c.album && ` · ${c.album}`}
        </p>
        <p className="flex flex-wrap gap-1">
          {suggested && <Tag tone="ok">{t('suggested')}</Tag>}
          {c.was > 0 && (
            <Tag tone="amber" title={t('was_saved_at_help', { khz: dec(c.top) })}>
              {t('was_saved_at', { kbps: c.was })}
            </Tag>
          )}
          {c.lacks > 1 && <Tag tone="amber">{t('lacks_seconds', { n: int(c.lacks) })}</Tag>}
          {c.words?.map((w) => <Tag key={w}>{w}</Tag>)}
          {c.playlists.map((p) => <Tag key={p.id} tone="brand" title={t('playlist')}>{p.name}</Tag>)}
          {!!c.plays && <Tag>{plural(c.plays, 'n_plays')}</Tag>}
        </p>
      </div>
      <div className="num col-start-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-note text-muted md:col-start-4 md:grid md:justify-items-end md:text-right">
        <span className="font-semibold text-ink">{quality(c)}</span>
        <span>
          {clock(c.length)} · {bytes(c.size)}
        </span>
        {more && (
          <button type="button" className="font-semibold text-brand-ink hover:underline" onClick={more}>
            {t('this_one_is_not_the_same')}
          </button>
        )}
      </div>
    </li>
  )
}

const NAMES: Record<string, string> = { mp3: 'MP3', aac: 'AAC', vorbis: 'Vorbis', opus: 'Opus', flac: 'FLAC', alac: 'ALAC', wmav2: 'WMA' }
function quality(c: Copy): string {
  const name = NAMES[c.codec] ?? c.codec.replace(/^pcm_.*/, 'WAV')
  return c.lossless ? [name, c.bits > 0 && `${c.bits} bit`, `${dec(c.rate / 1000)} kHz`].filter(Boolean).join(' · ') : `${name} · ${c.kbps} kbit/s`
}
