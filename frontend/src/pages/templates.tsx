import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarHeart, Clock3, CopyPlus, ListMusic, Mic2, MoreVertical, Palette, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '@/lib/api'
import { dayShort } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, confirm, useAction } from '@/ui'
import { KEEPER, UseHere, piece } from '@/ui/templates'
import type { Piece, TemplateKind } from '@/ui/templates'

interface Template {
  id: number
  kind: TemplateKind
  name: string
  from: string
  by: string
  with: Piece[]
  created_at: string
  mine: boolean
}
const KIND: Record<TemplateKind, { icon: ReactNode; name: () => string }> = {
  playlist: { icon: <ListMusic />, name: () => t('playlist') },
  clock: { icon: <Clock3 />, name: () => t('one_clock') },
  show: { icon: <Mic2 />, name: () => t('one_show') },
  period: { icon: <CalendarHeart />, name: () => t('special_period') },
  theme: { icon: <Palette />, name: () => t('theme') },
}

/** What works, kept ready for the next station. It is the same list in every station. */
export function TemplatesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['templates'], queryFn: () => api.get<Template[]>('/templates') })
  const [use, setUse] = useState<Template | null>(null)
  const [name, setName] = useState<Template | null>(null)
  const again = () => qc.invalidateQueries({ queryKey: ['templates'] })
  return (
    <Page title={t('templates')} intro={t('templates_intro')}>
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : !q.data && <Loading rows={6} />}
      {q.data && !q.data.length && (
        <Panel>
          <Empty icon={<CopyPlus />} title={t('nothing_is_kept_ready')}>
            {t('nothing_is_kept_ready_why')}
          </Empty>
        </Panel>
      )}
      {!!q.data?.length && (
        <ul className="grid gap-3">
          {q.data.map((x) => (
            <li key={x.id} className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-panel bg-surface p-4">
              <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-ctl bg-sunken text-muted [&>svg]:size-5">
                {KIND[x.kind].icon}
              </span>
              <div className="grid min-w-48 flex-1 gap-0.5">
                <p className="font-bold break-words">{x.name}</p>
                <p className="text-sm text-muted">{[KIND[x.kind].name(), t('from_name', { name: x.from }), x.by, dayShort(x.created_at)].filter(Boolean).join(' · ')}</p>
                {x.with.length > 0 && <p className="text-sm break-words">{t('with_these_things', { things: x.with.slice(0, 6).map(piece).join(', ') + (x.with.length > 6 ? '…' : '') })}</p>}
              </div>
              {s.can(KEEPER[x.kind]) && (
                <Button icon={<CopyPlus className="size-4" />} onClick={() => setUse(x)}>
                  {t('use_it_here')}
                </Button>
              )}
              {x.mine && (
                <Menu
                  label={t('more_actions_for_name', { name: x.name })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('rename'), icon: <Pencil />, onClick: () => setName(x) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_stations_that_have_it_keep_it'), action: t('delete'), danger: true })) await run('d', () => api.del(`/templates/${x.id}`).then(again), t('deleted'))
                      },
                    },
                  ]}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {use && <UseHere x={use} onClose={() => setUse(null)} />}
      {name && <Rename x={name} onClose={() => setName(null)} done={again} />}
    </Page>
  )
}

function Rename({ x, onClose, done }: { x: Template; onClose: () => void; done: () => Promise<unknown> }) {
  const [v, setV] = useState(x.name)
  return (
    <FormDialog
      open
      size="sm"
      title={t('rename')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`/templates/${x.id}`, { name: v })
        await done()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required maxLength={120} value={v} onChange={(e) => setV(e.target.value)} />
      </Field>
    </FormDialog>
  )
}
