import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { hour } from '@/lib/format'

interface Shown {
  at: string
  seconds: number
  title: string
}
interface OnTv {
  on: boolean
  now: (Shown & { kind: string }) | null
  guide: Shown[]
  opens: string | null
}
export const useTv = (short: string) => useQuery({ queryKey: ['pub', short, 'tv'], refetchInterval: 20_000, queryFn: () => api.get<OnTv>(`/public/${short}/tv`) })

/** On the page of the station: what the TV is showing. */
export function TvNow({ short }: { short: string }) {
  const d = useTv(short).data
  const x = d?.guide[0]
  if (!x) return null
  return (
    <Link to={`/${short}/tv`} className="mb-12 grid gap-1 border-l-4 border-brand pl-5">
      <span className="text-sm text-muted">{t('on_the_tv')}</span>
      <span className="text-lg font-bold text-balance break-words">{d.on ? x.title : t('time_title', { time: hour(x.at), title: x.title })}</span>
      <span className="text-sm font-semibold underline underline-offset-4">{t('watch_the_tv')}</span>
    </Link>
  )
}
