import { useQuery } from '@tanstack/react-query'
import { Copy, MoreVertical, Plus, Scissors, SquarePen, Trash2 } from 'lucide-react'
import { Link, useNavigate } from 'react-router'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, clock } from '@/lib/format'
import { newTrack } from '@/lib/reel'
import type { Reel } from '@/lib/reel'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, Tag, confirm, useAction } from '@/ui'

type Row = Omit<Reel, 'tracks'> & { tracks: number; clips: number; long: number }

export function ReelsPage() {
  const s = useStation()
  const nav = useNavigate()
  const { run, busy } = useAction()
  const [naming, setNaming] = useState<Row>()
  const q = useQuery({ queryKey: [s.id, 'reels'], queryFn: () => api.get<Row[]>(s.base + '/reels') })
  const begin = () =>
    run('new', async () => {
      const r = await api.post<Reel>(s.base + '/reels', { title: t('my_piece'), tracks: [newTrack('voice', t('voice')), newTrack('music', t('music')), newTrack('effects', t('effects'))] })
      nav(s.link('reels/' + r.id))
    })
  const add = (
    <Button variant="primary" busy={busy === 'new'} icon={<Plus className="size-4" />} onClick={() => void begin()}>
      {t('new_piece')}
    </Button>
  )
  return (
    <Page title={t('editing_desk')} intro={t('editing_desk_intro')} actions={add}>
      {q.error ? (
        <ErrorBox error={q.error} retry={() => void q.refetch()} />
      ) : !q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty icon={<Scissors />} title={t('no_pieces_yet')} action={add}>
            {t('no_pieces_yet_body')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul>
            {q.data.map((x) => (
              <li key={x.id} className="flex items-center gap-3 border-b border-line/60 px-5 py-3 last:border-0">
                <Link to={s.link('reels/' + x.id)} className="min-w-0 flex-1">
                  <span className="block truncate font-semibold">{x.title}</span>
                  <span className="block truncate text-note text-muted">{[plural(x.clips, 'n_sounds'), clock(x.long), ago(x.updated_at), x.by].filter(Boolean).join(', ')}</span>
                </Link>
                {x.state === 'ready' ? <Tag tone={x.changed ? 'amber' : 'ok'}>{t(x.changed ? 'changed_since' : 'finished')}</Tag> : x.state === 'failed' ? <Tag tone="lamp">{t('not_ready')}</Tag> : x.state ? <Tag>{t('being_made')}</Tag> : null}
                <Menu
                  label={t('actions_for_name', { name: x.title })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('rename'), icon: <SquarePen />, onClick: () => setNaming(x) },
                    { label: t('duplicate'), icon: <Copy />, onClick: () => void run('c', () => api.post(`${s.base}/reels/${x.id}/copy`, { title: t('copy_of_name', { name: x.title }) }).then(() => q.refetch())) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.title }), body: t('delete_the_piece_body'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/reels/${x.id}`).then(() => q.refetch()))
                      },
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {naming && <Rename key={naming.id} x={naming} onClose={() => setNaming(undefined)} save={(title) => api.put(`${s.base}/reels/${naming.id}`, { title }).then(() => q.refetch())} />}
    </Page>
  )
}

function Rename({ x, onClose, save }: { x: Row; onClose: () => void; save: (title: string) => Promise<unknown> }) {
  const [title, setTitle] = useState(x.title)
  return (
    <FormDialog open onClose={onClose} title={t('rename')} size="sm" onSubmit={() => save(title)}>
      <Field label={t('title')}>
        <Input autoFocus required maxLength={120} value={title} onChange={(e) => setTitle(e.target.value)} />
      </Field>
    </FormDialog>
  )
}
