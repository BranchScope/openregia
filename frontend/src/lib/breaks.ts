import { date, hour } from './format'
import { t } from './i18n'
import type { CalItem, ShowBreak } from './types'

/** "On a break: it starts again Wednesday, September 15, at 9:00 PM". */
export function breakText(b: ShowBreak, tz?: string) {
  if (!b.back) return t('on_a_break_the_return_is_to_be_decided')
  const o = { day: date(b.back, { weekday: 'long', day: 'numeric', month: 'long', timeZone: tz }), time: hour(b.back, tz) }
  if (!b.from) return b.timed ? t('it_starts_day_at_time', o) : t('it_starts_day', o)
  return b.timed ? t('on_a_break_it_starts_again_day_at_time', o) : t('on_a_break_it_starts_again_day', o)
}

/** In a schedule, the time of a show that is on a break says so. */
export const resting = (it: CalItem, tz?: string): CalItem =>
  it.kind !== 'break' ? it : { ...it, title: it.back ? t('name_starts_again_day', { name: it.title, day: date(it.back, { day: 'numeric', month: 'long', timeZone: tz }) }) : t('name_on_a_break', { name: it.title }) }
