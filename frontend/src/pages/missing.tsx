import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BookSearch, ExternalLink, Pause, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { clock, int, songLabel, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Field, Fold, Input, Loading, Meter, Notice, Page, Pager, Panel, Segmented, Switch, confirm, cx, toast, useAction } from '@/ui'
import { CareLink } from './care'
import { Proposal } from '@/ui/details'
import type { Found } from '@/ui/details'
import { MediaEditor, mediaArt } from '@/ui/media-editor'
import { mediaTitle } from '@/ui/song-picker'

interface Track extends Media {
  details: Found
}
interface Missing {
  search: { mode: '' | 'once' | 'always'; done: number; total: number; left: number; new: number; key: boolean; error: string }
  counts: Partial<Record<Found['state'] | 'sure', number>>
  tracks: Track[]
  total: number
}
type State = 'open' | 'accepted' | 'refused' | 'none'
const LIMIT = 25

/** The details an open encyclopedia knows and the files do not say: they wait here for a yes. */
export function MissingPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const state = (sp.get('show') ?? 'open') as State
  const offset = Number(sp.get('offset') ?? 0)
  const [edit, setEdit] = useState<number | null>(null)
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: [s.id, 'media', 'details', state, offset],
    queryFn: () => api.get<Missing>(`${s.base}/media/details${qs({ state, offset, limit: LIMIT })}`),
    refetchInterval: (x) => (x.state.data && x.state.data.search.done < x.state.data.search.total ? 4000 : false),
  })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={8} />
  const { search, counts, tracks, total } = q.data
  const again = () => {
    for (const k of ['media', 'playlists', 'playlist']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const look = (mode: string) => run('search', () => api.post(s.base + '/media/details/search', { mode }).then(again))
  const running = search.done < search.total
  const accept = async (key: string, n: number, body: object) => {
    if (!(await confirm({ title: plural(n, 'accept_n_tracks'), body: t('accept_all_sure_text'), action: t('accept_the_details') }))) return
    await run(key, async () => {
      const r = await api.post<{ done: number }>(s.base + '/media/details/accept', body)
      toast(plural(r.done, 'n_tracks_completed'))
      again()
    })
  }
  const label = (k: Found['state'], text: string) => (counts[k] ? `${text} (${int(counts[k])})` : text)

  return (
    <Page title={t('missing_details')} intro={t('missing_details_intro')} actions={<CareLink />}>
      <Panel>
        <div className="grid gap-4">
          {running ? (
            <div className="grid gap-2">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="num text-sm">
                  {t('n_tracks_looked_for_of', { done: int(search.done), total: int(search.total) })}
                  {search.left > 0 && !search.error && <span className="text-muted"> {t('about_time_to_go', { time: span(search.left) })}</span>}
                </p>
                <Button small icon={<Square className="size-3.5" />} busy={busy === 'search'} onClick={() => void look('')}>
                  {t('stop')}
                </Button>
              </div>
              <Meter progress value={search.done} max={search.total} label={t('missing_details')} />
              {search.error ? <Notice tone="amber">{t('the_search_stopped_error', { error: search.error })}</Notice> : <p className="text-note text-muted">{t('details_in_the_background')}</p>}
            </div>
          ) : search.new > 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="max-w-[70ch] text-sm">{plural(search.new, 'n_tracks_lack_details')}</p>
              <Button variant="primary" icon={<BookSearch className="size-4" />} busy={busy === 'search'} onClick={() => void look('once')}>
                {t('search_what_is_missing')}
              </Button>
            </div>
          ) : (
            <p className="text-sm">{t('no_track_lacks_anything')}</p>
          )}
          <p className="text-note text-muted">{t('what_is_sent_to_musicbrainz')}</p>
          <Switch checked={search.mode === 'always'} onChange={(v) => void look(v ? 'always' : running ? 'once' : '')} label={t('look_for_new_tracks_too')} help={t('look_for_new_tracks_help')} />
          <SoundKey has={search.key} again={again} />
        </div>
      </Panel>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <Segmented<State>
          label={t('show')}
          value={state}
          onChange={(v) => setSp(v === 'open' ? {} : { show: v })}
          options={[
            { value: 'open', label: label('open', t('to_decide')) },
            { value: 'accepted', label: label('accepted', t('accepted_ones')) },
            { value: 'refused', label: label('refused', t('refused_ones')) },
            { value: 'none', label: label('none', t('not_found_ones')) },
          ]}
        />
        {state === 'open' && !!counts.sure && (
          <Button variant="primary" busy={busy === 'sure'} onClick={() => void accept('sure', counts.sure!, { sure: true })}>
            {plural(counts.sure, 'accept_all_sure')}
          </Button>
        )}
      </div>

      {state === 'none' && tracks.length > 0 && <Notice tone="neutral">{t('not_found_explained')}</Notice>}

      {!tracks.length ? (
        <Panel>
          <Empty title={state === 'open' ? t('no_proposals') : t('nobody_here_yet')} icon={<BookSearch />}>
            {state === 'open' ? t('no_proposals_text') : undefined}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul className="divide-y divide-line/60">
            {tracks.map((m) => (
              <Row key={m.id} m={m} open={() => setEdit(m.id)}>
                <Proposal m={m} found={m.details} onDone={again}>
                  {state === 'none' && (
                    <Button small busy={busy === 'again' + m.id} onClick={() => void run('again' + m.id, () => api.post(s.base + '/media/details/search', { ids: [m.id] }).then(again))}>
                      {t('look_again')}
                    </Button>
                  )}
                </Proposal>
              </Row>
            ))}
          </ul>
          {state === 'open' && tracks.length > 1 && (
            <div className="flex flex-wrap gap-2 border-t border-line/60 px-4 pt-3 pb-1 sm:px-5">
              <Button small busy={busy === 'page'} onClick={() => void accept('page', tracks.length, { tracks: tracks.map((m) => ({ id: m.id })) })}>
                {t('accept_this_page')}
              </Button>
              <Button small busy={busy === 'none'} onClick={() => void run('none', () => api.post(s.base + '/media/details/refuse', { ids: tracks.map((m) => m.id) }).then(again), t('done'))}>
                {t('refuse_this_page')}
              </Button>
            </div>
          )}
          <Pager total={total} limit={LIMIT} offset={offset} onChange={(o) => setSp({ ...(state === 'open' ? {} : { show: state }), ...(o ? { offset: String(o) } : {}) })} />
        </Panel>
      )}
      {edit != null && <MediaEditor id={edit} onClose={() => setEdit(null)} />}
    </Page>
  )
}

/** The key of who wants the tracks recognized by their sound too. */
function SoundKey({ has, again }: { has: boolean; again: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const [key, setKey] = useState('')
  const save = (v: string) => run('key', () => api.put(s.base + '/media/details/key', { key: v }).then(() => (setKey(''), again())), t('done'))
  return (
    <Fold title={t('recognize_by_sound')} note={t('recognize_by_sound_note')}>
      <p className="max-w-[75ch] text-sm leading-relaxed">{t('recognize_by_sound_text')}</p>
      {has ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm font-semibold">{t('the_key_is_saved')}</p>
          <Button small variant="danger" busy={busy === 'key'} onClick={() => void save('')}>
            {t('remove_the_key')}
          </Button>
        </div>
      ) : (
        <form
          className="grid justify-items-start gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (key.trim()) void save(key.trim())
          }}
        >
          <a className="inline-flex items-center gap-1.5 text-sm font-semibold text-brand-ink underline" href="https://acoustid.org/new-application" target="_blank" rel="noreferrer">
            {t('get_a_free_key')}
            <ExternalLink className="size-3.5" />
          </a>
          <Field label={t('acoustid_key')} help={t('acoustid_key_help')} className="w-full max-w-sm">
            <Input required autoComplete="off" spellCheck={false} maxLength={100} value={key} onChange={(e) => setKey(e.target.value)} />
          </Field>
          <Button type="submit" busy={busy === 'key'}>
            {t('save')}
          </Button>
        </form>
      )}
    </Fold>
  )
}

function Row({ m, open, children }: { m: Track; open: () => void; children: React.ReactNode }) {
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
        <p className="num text-note wrap-anywhere text-muted">
          {m.path} · {clock(m.length)}
        </p>
      </div>
      <div className="col-span-2 sm:col-span-1 sm:col-start-2">{children}</div>
    </li>
  )
}
