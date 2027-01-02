import { Pin, Plus } from 'lucide-react'
import { useState } from 'react'
import { useBoard } from '@/lib/board'
import type { BoardItem } from '@/lib/board'
import { t } from '@/lib/i18n'
import { Button, Empty, Fold, Loading, Page, Panel } from '@/ui'
import { BoardForm, BoardRow } from '@/ui/board'
import { ShiftLog } from '@/ui/shift-log'

/** The board of the team: what there is to do, what goes from a shift to the next, and what to remember. */
export function BoardPage() {
  const b = useBoard()
  const [form, setForm] = useState<{ item?: BoardItem } | null>(null)
  const write = (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setForm({})}>
      {t('write_on_the_board')}
    </Button>
  )
  const list = (title: string, l: BoardItem[]) =>
    !!l.length && (
      <Panel title={title} flush>
        <ul>
          {l.map((x) => (
            <BoardRow key={x.id} x={x} onEdit={() => setForm({ item: x })} />
          ))}
        </ul>
      </Panel>
    )
  const mine = b?.open.filter((x) => x.user_id === b.me) ?? []
  const rest = b?.open.filter((x) => x.user_id !== b.me) ?? []
  return (
    <Page title={t('the_teams_board')} intro={t('what_to_do_and_what_to_hand_over')} actions={write}>
      {!b ? (
        <Loading />
      ) : (
        <div className="grid gap-5">
          {!b.open.length && (
            <Panel>
              <Empty icon={<Pin />} title={b.done.length ? t('everything_is_done') : t('the_board_is_empty')} action={write}>
                {t('write_a_thing_to_do_or_a_note')}
              </Empty>
            </Panel>
          )}
          {list(t('for_you'), mine)}
          {list(
            t('for_the_next_shift'),
            rest.filter((x) => x.kind === 'shift'),
          )}
          {list(
            t('to_do'),
            rest.filter((x) => x.kind === 'todo'),
          )}
          {list(
            t('notes'),
            rest.filter((x) => x.kind === 'note'),
          )}
          {!!b.done.length && (
            <Fold title={t('done')} note={t('the_last_n', { n: 50 })}>
              <ul className="-mx-4">
                {b.done.map((x) => (
                  <BoardRow key={x.id} x={x} onEdit={() => undefined} />
                ))}
              </ul>
            </Fold>
          )}
          <ShiftLog />
        </div>
      )}
      {form && <BoardForm item={form.item} onClose={() => setForm(null)} />}
    </Page>
  )
}
