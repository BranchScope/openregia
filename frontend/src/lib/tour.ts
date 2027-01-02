import { t } from './i18n'
import type { TextId } from './i18n'
import { textId } from './text-id'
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
  { id: 'air', page: '', title: textId('tour_air'), text: textId('tour_air_text'), more: 'control-panel/the-first-page', light: () => document.querySelector('main section') },
  { id: 'music', page: 'music', need: 'media', title: textId('tour_music'), text: textId('tour_music_text'), more: 'control-panel/music', light: named('upload_tracks') },
  { id: 'playlists', page: 'playlists', need: 'playlists', title: textId('tour_playlists'), text: textId('tour_playlists_text'), more: 'playlists/', light: named('new_playlist') },
  { id: 'schedule', page: 'schedule', need: 'playlists', title: textId('tour_schedule'), text: textId('tour_schedule_text'), more: 'clock/', light: named('schedule_a_playlist') },
  { id: 'studio', page: 'studio', need: 'studio', title: textId('tour_studio'), text: textId('tour_studio_text'), more: 'studio/', light: named('go_live') },
  { id: 'where', page: '', title: textId('tour_where'), text: textId('tour_where_text'), more: 'control-panel/the-first-page', light: () => named('where_to_listen', 'h2')()?.closest('section') },
  { id: 'public-page', page: 'public-page', need: 'profile', title: textId('tour_public_page'), text: textId('tour_public_page_text'), more: 'themes/', light: named('open_the_page') },
  { id: 'checkup', page: 'checkup', need: 'broadcast', title: textId('tour_checkup'), text: textId('tour_checkup_text'), more: 'upkeep/check-up', light: named('try_everything_again') },
]
export const stepsFor = (station?: Me['stations'][number]) => (station?.permissions.includes('view') ? STEPS.filter((x) => !x.need || station.permissions.includes(x.need)) : [])
