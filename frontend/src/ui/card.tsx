import { useState } from 'react'
import { rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { dateTime, listed } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { ServerCard } from '@/lib/types'
import { Notice, Panel, Switch, Tag, useAction } from '@/ui'
import { codecs } from '@/ui/computers'

/** The graphics card of the server itself. Who cannot see one reads how to hand it over. */
export function GraphicsCard({ card, again }: { card: ServerCard; again: () => unknown }) {
  const may = useMe().data?.global.includes('settings')
  const { run } = useAction()
  const [trying, setTrying] = useState(false)
  if (!card.seen && !may) return null
  const turn = async (on: boolean) => {
    setTrying(on)
    await run('card', () => api.put('/system/card', { on }).then(again), on ? t('the_card_works_and_makes_the_videos') : undefined)
    setTrying(false)
  }
  return (
    <Panel title={t('the_graphics_card_of_the_server')}>
      {card.seen ? (
        <div className="grid max-w-[80ch] gap-3">
          <Switch label={t('make_the_videos_with_the_card')} help={t('openregia_tries_it_with_a_second_of_video')} checked={card.on || trying} disabled={!may || trying} onChange={(v) => void turn(v)} />
          {trying && <p role="status" className="text-sm text-muted">{t('trying_the_card')}</p>}
          {card.on && card.works && (
            <p className="flex flex-wrap items-center gap-2 text-sm">
              <strong>{card.card}</strong>
              <Tag tone={card.makes.length ? 'ok' : undefined}>{card.makes.length ? t('it_is_making_list', { list: listed(card.makes) }) : t('nothing_to_do_now')}</Tag>
              {!!card.newer.length && <span className="text-muted">{t('it_can_also_make_codecs', { list: listed(card.newer.map((x) => codecs[x])) })}</span>}
            </p>
          )}
          {card.on && card.failed_at && (
            <Notice tone="amber">
              <p>{t('the_card_stopped_at_time', { time: dateTime(card.failed_at) })}</p>
              {card.why && <p className="text-note break-words">{card.why}</p>}
            </Notice>
          )}
        </div>
      ) : (
        <p className="max-w-[80ch] text-sm text-muted">{rich('hand_the_card_over_with_a_command', { c: (x) => <code>{x}</code> })}</p>
      )}
    </Panel>
  )
}
