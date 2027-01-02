import { useQuery } from '@tanstack/react-query'
import { Mic } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api, qs } from '@/lib/api'
import { useBoard } from '@/lib/board'
import { addDays, ago, dayShort, hour, hourRange, isoDay } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useMessages, useNow, useStation } from '@/lib/station'
import type { CalItem } from '@/lib/types'
import { Loading, Panel } from '.'

// The blocks of the first page that are there only for who wants them: see lib/panel.ts.

const Block = ({ title, to, open, children }: { title: string; to: string; open: string; children: ReactNode }) => (
  <Panel
    title={title}
    flush
    actions={
      <Link to={to} className="py-1 text-sm font-semibold text-brand-ink hover:underline">
        {open}
      </Link>
    }
  >
    {children}
  </Panel>
)
const Nothing = ({ children }: { children: ReactNode }) => <p className="px-5 pb-4 text-sm text-muted">{children}</p>

/** Who and what has its own time in the next day. */
export function NextBlock() {
  const s = useStation()
  const tz = s.overview!.station.timezone
  const now = useNow(60_000)
  const today = new Date(now)
  const q = useQuery({
    queryKey: [s.id, 'calendar', 'next', isoDay(today)],
    queryFn: () => api.get<CalItem[]>(`${s.base}/calendar${qs({ from: isoDay(today), to: isoDay(addDays(today, 1)) })}`),
  })
  const rows = (q.data ?? [])
    .filter((x) => x.enabled && !x.point && +new Date(x.end) > now && +new Date(x.start) < now + 86400_000)
    .sort((a, b) => +new Date(a.start) - +new Date(b.start))
    .slice(0, 6)
  return (
    <Block title={t('next_on_the_schedule')} to={s.link('schedule')} open={t('open_the_schedule')}>
      {q.isLoading ? (
        <Loading />
      ) : !rows.length ? (
        <Nothing>{t('nothing_has_its_own_time_today')}</Nothing>
      ) : (
        <ul className="px-5">
          {rows.map((x) => (
            <li key={`${x.kind}${x.id}${x.start}`} className="flex items-baseline gap-3 border-b border-line/60 py-2.5 text-sm last:border-0">
              <span className="num w-28 shrink-0 text-muted">{+new Date(x.start) <= now ? t('until_time', { time: hour(x.end, tz) }) : hourRange(x.start, x.end, tz)}</span>
              <span className="min-w-0 flex-1 truncate font-medium">{x.title}</span>
              {+new Date(x.start) <= now ? <span className="shrink-0 text-note font-semibold text-ok">{t('now')}</span> : dayShort(x.start, tz) !== dayShort(now, tz) && <span className="shrink-0 text-note text-muted">{t('tomorrow')}</span>}
            </li>
          ))}
        </ul>
      )}
    </Block>
  )
}

export function MessagesBlock() {
  const s = useStation()
  const rows = useMessages().data?.rows.slice(0, 5)
  return (
    <Block title={t('messages_from_listeners')} to={s.link('inbox')} open={t('read_them_all')}>
      {!rows ? (
        <Loading />
      ) : !rows.length ? (
        <Nothing>{s.overview!.station.enable_messages ? t('when_someone_writes_from_the_public') : t('messages_are_turned_off')}</Nothing>
      ) : (
        <ul className="px-5">
          {rows.map((m) => (
            <li key={m.id} className="border-b border-line/60 py-2.5 text-sm last:border-0">
              <p>
                <strong>{m.name || t('anonymous')}</strong> <span className="text-note text-muted">{ago(m.created_at)}</span>
              </p>
              <p className="line-clamp-2 wrap-anywhere">
                {m.length > 0 && <Mic role="img" aria-label={t('voice')} className="mr-1.5 inline size-4 text-muted" />}
                {m.text}
              </p>
            </li>
          ))}
        </ul>
      )}
    </Block>
  )
}

export function BoardBlock() {
  const s = useStation()
  const b = useBoard()
  const rows = b && [...b.open].sort((x, y) => Number(y.user_id === b.me) - Number(x.user_id === b.me)).slice(0, 5)
  return (
    <Block title={t('the_teams_board')} to={s.link('board')} open={t('open_the_board')}>
      {!rows ? (
        <Loading />
      ) : !rows.length ? (
        <Nothing>{t('the_board_is_empty')}</Nothing>
      ) : (
        <ul className="px-5">
          {rows.map((x) => (
            <li key={x.id} className="border-b border-line/60 py-2.5 text-sm last:border-0">
              <p className="line-clamp-2 whitespace-pre-line wrap-anywhere">{x.text}</p>
              <p className="text-note text-muted">{[x.who && t('for_name', { name: x.who }), t('name_when', { name: x.by_name, when: ago(x.created_at) })].filter(Boolean).join(' · ')}</p>
            </li>
          ))}
        </ul>
      )}
    </Block>
  )
}
