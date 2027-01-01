import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, Ear, ExternalLink, ListPlus, MoreVertical, Pause, Play, Plus, Scissors, ThumbsDown, ThumbsUp, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { clock, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Playlist, PlaylistRef, Station } from '@/lib/types'
import { Art, Button, Empty, ErrorBox, Field, FormDialog, Loading, Menu, Notice, Page, Panel, Select, Switch, Tag, btn, confirm, cx, useAction } from '@/ui'
import { SongPicker } from '@/ui/song-picker'

interface Audition {
  id: number
  media_id: number
  start: number
  open: boolean
  choice: '' | 'in' | 'out'
  yes: number
  no: number
  verdict: 'few' | 'yes' | 'no' | 'split'
  created_at: string
  closed_at: string | null
  track: { title: string; artist: string; length: number; unique_id: string; art_updated_at: number; playlists: PlaylistRef[] } | null
}

const verdicts = { few: () => t('too_few_votes_to_say'), yes: () => t('most_people_like_it'), no: () => t('most_people_dont_like_it'), split: () => t('too_close_to_say') }
const tones = { few: 'neutral', yes: 'ok', no: 'lamp', split: 'amber' } as const

/** Tracks that people hear for ten seconds before they join the rotation. */
export function AuditionsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const q = useQuery({ queryKey: [s.id, 'auditions'], queryFn: () => api.get<Audition[]>(s.base + '/auditions'), refetchInterval: 30_000 })
  const [pick, setPick] = useState(false)
  const can = s.can('playlists')
  const again = () => Promise.all(['auditions', 'playlists', 'playlist', 'media'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data || !st) return <Loading rows={6} />
  const on = st.audition.enabled
  const open = q.data.filter((x) => x.open)
  const over = q.data.filter((x) => !x.open).sort((a, b) => (b.closed_at ?? '').localeCompare(a.closed_at ?? ''))
  const choose = can && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
      {t('choose_the_tracks')}
    </Button>
  )
  return (
    <Page title={t('listening_test')} intro={t('listening_test_intro')} actions={q.data.length > 0 && choose}>
      <Panel>
        <div className="grid gap-4">
          <Switch
            checked={on}
            disabled={!s.can('profile')}
            onChange={(v) => void run('on', async () => qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { audition: { enabled: v } })))}
            label={t('show_the_test_on_the_public_page')}
            help={t('show_the_test_help')}
          />
          {on && !st.enable_public_page && <Notice tone="amber">{t('the_public_page_is_off_turn')}</Notice>}
          {!on && open.length > 0 && <Notice tone="amber">{t('the_test_is_ready_but_off')}</Notice>}
          {on && st.enable_public_page && open.length > 0 && (
            <a className={cx(btn('soft'), 'justify-self-start')} href={`/${st.short_name}`} target="_blank" rel="noreferrer">
              <ExternalLink className="size-4" />
              {t('open_the_page')}
            </a>
          )}
        </div>
      </Panel>
      {!q.data.length ? (
        <Panel>
          <Empty title={t('no_tracks_in_the_test')} icon={<Ear />} action={choose}>
            {t('no_tracks_in_the_test_help')}
          </Empty>
        </Panel>
      ) : (
        <>
          {open.length > 0 && (
            <ul className="grid gap-4 lg:grid-cols-2">
              {open.map((x) => (
                <li key={x.id} className="rounded-panel bg-surface p-5">
                  <Card x={x} again={again} />
                </li>
              ))}
            </ul>
          )}
          <p className="max-w-[75ch] text-note text-muted">{t('how_the_votes_are_read')}</p>
          {over.length > 0 && (
            <Panel title={t('tests_that_are_over')} flush>
              <ul className="divide-y divide-line/60">
                {over.map((x) => (
                  <li key={x.id} className="px-5 py-4">
                    <Card x={x} again={again} />
                  </li>
                ))}
              </ul>
            </Panel>
          )}
        </>
      )}
      {pick && (
        <SongPicker
          title={t('choose_the_tracks')}
          hint={t('up_to_ten_tracks_together')}
          onClose={() => setPick(false)}
          actions={[{ label: t('add_to_the_test'), run: (m) => api.post(s.base + '/auditions', { media_id: m.id }).then(again) }]}
        />
      )}
    </Page>
  )
}

function Card({ x, again }: { x: Audition; again: () => Promise<unknown> }) {
  const s = useStation()
  const pv = usePreview()
  const { run, busy } = useAction()
  const [ask, setAsk] = useState<'' | 'in' | 'passage'>('')
  const can = s.can('playlists')
  const n = x.yes + x.no
  const title = x.track?.title ?? ''
  const src = `/api${s.base}/auditions/${x.id}/clip?v=${x.start}`
  const on = pv.is(src)
  const address = `${s.base}/auditions/${x.id}`
  return (
    <div className="grid content-start gap-3">
      <div className="flex items-start gap-3">
        <button type="button" aria-label={on ? t('pause') : t('hear_ten_seconds_of_title', { title })} className="group relative size-12 shrink-0 overflow-hidden rounded-[4px]" onClick={() => preview.toggle({ src, title })}>
          <Art src={x.track ? `/api/public/${s.overview?.station.short_name}/art/${x.track.unique_id}?v=${x.track.art_updated_at}` : undefined} className="size-12" />
          <span className="absolute inset-0 grid place-items-center bg-black/45 text-white transition group-hover:bg-black/65">{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
        </button>
        <div className="min-w-0 flex-1">
          <p className="font-bold wrap-anywhere">{title}</p>
          <p className="text-sm text-muted">{x.track?.artist || t('unknown_artist')}</p>
        </div>
        {can && (
          <Menu
            label={t('actions_for_name', { name: title })}
            icon={<MoreVertical className="size-4" />}
            items={[
              x.open && { label: t('change_the_passage'), icon: <Scissors />, onClick: () => setAsk('passage') },
              x.open ? { label: t('stop_the_test'), icon: <X />, onClick: () => void run('stop', () => api.put(address, { open: false }).then(again)) } : { label: t('ask_again'), icon: <Ear />, onClick: () => void run('open', () => api.put(address, { open: true }).then(again)) },
              {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name_question', { name: title }), body: t('delete_the_test_help'), action: t('delete'), danger: true })) await run('d', () => api.del(address).then(again))
                },
              },
            ]}
          />
        )}
      </div>
      <div className="grid gap-1.5">
        <p className="num flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
          <strong>{n ? plural(n, 'n_votes') : t('no_votes_yet')}</strong>
          {n > 0 && (
            <>
              <span className="inline-flex items-center gap-1.5">
                <ThumbsUp className="size-4" aria-hidden /> {t('n_like_it', { n: int(x.yes) })}
                {x.verdict !== 'few' && ` (${Math.round((100 * x.yes) / n)}%)`}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <ThumbsDown className="size-4" aria-hidden /> {t('n_dont_like_it', { n: int(x.no) })}
              </span>
            </>
          )}
        </p>
        {x.verdict !== 'few' && (
          <div className="flex h-2 overflow-hidden rounded-full bg-sunken" aria-hidden>
            <span className="bg-ok" style={{ width: `${(100 * x.yes) / n}%` }} />
            <span className="bg-lamp" style={{ width: `${(100 * x.no) / n}%` }} />
          </div>
        )}
        <p className="flex flex-wrap gap-1.5">
          {n > 0 && <Tag tone={tones[x.verdict]}>{verdicts[x.verdict]()}</Tag>}
          {x.choice === 'in' && <Tag tone="ok">{t('you_put_it_in_the_rotation')}</Tag>}
          {x.choice === 'out' && <Tag>{t('you_left_it_out')}</Tag>}
          {x.track?.playlists.map((p) => <Tag key={p.id} tone="brand" title={t('playlist')}>{p.name}</Tag>)}
        </p>
      </div>
      {can && x.choice === '' && (
        <div className="flex flex-wrap gap-2">
          <Button small icon={<ListPlus className="size-4" />} onClick={() => setAsk('in')}>
            {t('put_it_in_a_playlist')}
          </Button>
          <Button small variant="plain" busy={busy === 'out'} onClick={() => void run('out', () => api.post(address + '/decide', { in: false }).then(again))}>
            {t('leave_it_out')}
          </Button>
        </div>
      )}
      {ask === 'in' && <PutIn x={x} address={address} again={again} onClose={() => setAsk('')} />}
      {ask === 'passage' && <Passage x={x} address={address} again={again} onClose={() => setAsk('')} />}
    </div>
  )
}

function PutIn({ x, address, again, onClose }: { x: Audition; address: string; again: () => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const all = useQuery({ queryKey: [s.id, 'playlists'], queryFn: () => api.get<Playlist[]>(s.base + '/playlists') }).data
  const list = all?.filter((p) => p.source === 'songs' && !p.is_jingle && !p.smart?.enabled)
  const [id, setId] = useState(0)
  const to = id || list?.[0]?.id || 0
  return (
    <FormDialog open size="sm" title={t('put_it_in_a_playlist')} action={t('put_it_in')} onClose={onClose} onSubmit={() => api.post(address + '/decide', { in: true, playlist_id: to }).then(again).then(onClose)}>
      {list && !list.length ? (
        <p className="text-sm">{t('there_is_no_playlist_for_it')}</p>
      ) : (
        <Field label={t('playlist')} help={t('the_test_of_title_ends', { title: x.track?.title ?? '' })}>
          <Select value={to} onChange={(e) => setId(Number(e.target.value))}>
            {list?.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
    </FormDialog>
  )
}

/** Which ten seconds people hear. */
function Passage({ x, address, again, onClose }: { x: Audition; address: string; again: () => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const pv = usePreview()
  const [at, setAt] = useState(x.start)
  const src = `/api${s.base}/media/${x.media_id}/audio`
  const on = pv.is(src)
  const { run, busy } = useAction()
  useEffect(() => () => preview.stop(), [])
  const hear = () => {
    preview.stop()
    if (!on) preview.toggle({ src, title: x.track?.title ?? '', from: at, until: at + 10 })
  }
  return (
    <FormDialog open size="sm" title={t('change_the_passage')} onClose={onClose} onSubmit={() => api.put(address, { start: at }).then(again).then(onClose)}>
      <p className="text-sm">{t('people_hear_ten_seconds_from_here')}</p>
      <Field label={t('the_passage_starts_at_time', { time: clock(at) })}>
        <input type="range" min={0} max={Math.max(0, Math.floor((x.track?.length ?? 10) - 10))} step={1} value={at} aria-valuetext={clock(at)} onChange={(e) => (preview.stop(), setAt(Number(e.target.value)))} className="w-full accent-(--c-brand)" />
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button icon={on ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={hear}>
          {on ? t('stop') : t('hear_the_ten_seconds')}
        </Button>
        <Button icon={<AudioLines className="size-4" />} busy={!!busy} onClick={() => (preview.stop(), void run('find', () => api.put<Audition>(address, { start: -1 }).then((r) => (setAt(r.start), again()))))}>
          {t('find_the_refrain')}
        </Button>
      </div>
      <p className="text-note text-muted">{t('the_votes_stay_when_it_changes')}</p>
    </FormDialog>
  )
}
