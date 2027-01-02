import { t } from './i18n'
import type { TextId } from './i18n'
import type { Me } from './types'

/** The tour for whoever begins: each step opens a page and lights up one thing. It presses nothing. */
export interface Step {
  id: string
  page: string // of the station
  need?: string
  title: TextId
  text: TextId
  /** Where the guide says more. */
  more: string
  light: () => Element | null | undefined
}
const named = (id: TextId, what = 'button, a, label') => () => [...document.querySelectorAll(`main :is(${what})`)].find((e) => e.textContent?.trim() === t(id) && e.getClientRects().length)

export const STEPS: Step[] = [
  { id: 'air', page: '', title: 'tour_air', text: 'tour_air_text', more: 'control-panel/the-first-page', light: () => document.querySelector('main section') },
  { id: 'music', page: 'music', need: 'media', title: 'tour_music', text: 'tour_music_text', more: 'control-panel/music', light: named('upload_tracks') },
  { id: 'playlists', page: 'playlists', need: 'playlists', title: 'tour_playlists', text: 'tour_playlists_text', more: 'playlists/', light: named('new_playlist') },
  { id: 'schedule', page: 'schedule', need: 'playlists', title: 'tour_schedule', text: 'tour_schedule_text', more: 'clock/', light: named('schedule_a_playlist') },
  { id: 'studio', page: 'studio', need: 'studio', title: 'tour_studio', text: 'tour_studio_text', more: 'studio/', light: named('go_live') },
  { id: 'where', page: '', title: 'tour_where', text: 'tour_where_text', more: 'control-panel/the-first-page', light: () => named('where_to_listen', 'h2')()?.closest('section') },
  { id: 'public-page', page: 'public-page', need: 'profile', title: 'tour_public_page', text: 'tour_public_page_text', more: 'themes/', light: named('open_the_page') },
  { id: 'checkup', page: 'checkup', need: 'broadcast', title: 'tour_checkup', text: 'tour_checkup_text', more: 'upkeep/check-up', light: named('try_everything_again') },
]
export const stepsFor = (station?: Me['stations'][number]) => (station?.permissions.includes('view') ? STEPS.filter((x) => !x.need || station.permissions.includes(x.need)) : [])
