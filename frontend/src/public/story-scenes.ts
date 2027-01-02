import { date, dayShort, hour, hourMark, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { Kept } from './hearts'
import type { Tally } from './tally'

/** One thing that a story tells: a number or a name as large as the page, and what it means. */
export interface Scene {
  id: string
  kicker: string
  big: string
  text?: string
  rows?: { title: string; sub?: string; art?: string; value?: string }[]
  bars?: { values: number[]; label: (i: number) => string }
}
/** What goes in the picture. */
export interface Poster {
  name: string
  title: string
  numbers: { big: string; small: string }[]
  list?: { title: string; rows: string[] }
}

export interface Year {
  year: number
  zone: string
  over: boolean
  seconds: number
  months?: number[]
  hours?: number[]
  day?: { date: string; seconds: number }
  nights: number
  night?: { date: string; seconds: number }
  peak: number
  peak_at?: string
  plays: number
  songs: number
  artists: number
  lives: number
  on_mic: number
  shows?: { kind: string; id: number; name: string; seconds: number }[]
  tracks?: { title: string; artist: string; plays: number; seconds: number; art: string }[]
  hearts: number
  loved?: { title: string; artist: string; hearts: number }[]
  first?: { title: string; artist: string; at: string }
}

const monthName = (i: number) => date(Date.UTC(2024, i, 1), { month: 'long', timeZone: 'UTC' })
const written = (d: string) => date(d + 'T12:00:00Z', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' })
const hours = (seconds: number) => plural(Math.max(1, Math.round(seconds / 3600)), 'n_hours')
const top = (l: number[] | undefined) => (l?.some((x) => x > 0) ? l.indexOf(Math.max(...l)) : -1)
const song = (x: { title: string; artist: string }) => (x.artist ? `${x.title}, ${x.artist}` : x.title)
const initial = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** The year of a station. A part that it keeps for itself is not there, and there is no scene for it. */
export function stationScenes(y: Year): Scene[] {
  const out: Scene[] = []
  const days = Math.floor(y.seconds / 86400)
  if (y.seconds >= 1800) out.push({ id: 'hours', kicker: y.over ? t('we_listened_together_for') : t('so_far_we_listened_together_for'), big: hours(y.seconds), text: days >= 2 ? plural(days, 'as_long_as_n_days_in_a_row') : undefined })
  const m = top(y.months)
  if (m >= 0) out.push({ id: 'months', kicker: t('the_month_with_the_most_of_you'), big: initial(monthName(m)), bars: { values: y.months!, label: monthName } })
  if (y.day) out.push({ id: 'day', kicker: t('the_day_with_the_most_of_you'), big: initial(written(y.day.date)), text: y.day.seconds ? t('time_listened_that_day', { time: hours(y.day.seconds) }) : undefined })
  const h = top(y.hours)
  if (h >= 0) out.push({ id: 'clock', kicker: t('the_hour_of_the_day_you_like_most'), big: hourMark(h), bars: { values: y.hours!, label: hourMark } })
  if (y.night) out.push({ id: 'nights', kicker: t('the_sleepless_night'), big: initial(written(y.night.date)), text: y.nights >= 3600 ? t('time_listened_at_night_in_the_year', { time: hours(y.nights) }) : undefined })
  if (y.peak >= 3) out.push({ id: 'peak', kicker: t('all_together_at_the_same_moment'), big: plural(y.peak, 'n_people'), text: y.peak_at && `${initial(date(y.peak_at, { weekday: 'long', day: 'numeric', month: 'long', timeZone: y.zone }))}, ${hour(y.peak_at, y.zone)}` })
  if (y.plays) {
    const more = [y.songs && plural(y.songs, 'n_different_songs'), y.artists && plural(y.artists, 'n_artists'), y.lives && plural(y.lives, 'n_live_shows')].filter(Boolean)
    out.push({ id: 'air', kicker: t('on_air_this_year'), big: plural(y.plays, 'n_tracks'), text: more.join(' · ') })
  }
  if (y.first) out.push({ id: 'first', kicker: t('the_first_song_of_the_year'), big: y.first.title, text: [y.first.artist, `${dayShort(y.first.at, y.zone)}, ${hour(y.first.at, y.zone)}`].filter(Boolean).join(' · ') })
  if (y.shows?.length) out.push({ id: 'shows', kicker: t('the_show_you_listened_to_most'), big: y.shows[0].name, rows: y.shows.map((x) => ({ title: x.name, value: x.seconds >= 3600 ? hours(x.seconds) : undefined })) })
  if (y.tracks?.length) out.push({ id: 'tracks', kicker: t('the_song_you_listened_to_most'), big: y.tracks[0].title, text: y.tracks[0].artist, rows: y.tracks.map((x) => ({ title: x.title, sub: x.artist, art: x.art, value: plural(x.plays, 'n_times') })) })
  if (y.hearts) out.push({ id: 'hearts', kicker: t('the_hearts_you_left'), big: int(y.hearts), rows: y.loved?.map((x) => ({ title: x.title, sub: x.artist, value: plural(x.hearts, 'n_hearts') })) })
  return out
}

export function stationPoster(y: Year, name: string): Poster {
  const numbers: Poster['numbers'] = []
  if (y.seconds >= 3600) numbers.push({ big: int(y.seconds / 3600), small: t('hours_all_together') })
  if (y.plays) numbers.push({ big: int(y.plays), small: t('tracks_on_air') })
  if (y.lives) numbers.push({ big: int(y.lives), small: t('live_shows_made') })
  if (numbers.length < 3 && y.hearts) numbers.push({ big: int(y.hearts), small: t('hearts') })
  const list = y.tracks?.length ? { title: t('the_most_listened_songs'), rows: y.tracks.map(song) } : y.shows?.length ? { title: t('the_most_listened_shows'), rows: y.shows.map((x) => x.name) } : undefined
  return { name, title: String(y.year), numbers, list }
}

/** The year whose story is told now: the one that is about to end, or that has just ended. */
export function storyYear(now: string): number {
  const [year, month] = now.split('-').map(Number)
  return month === 12 ? year : month === 1 ? year - 1 : 0
}

/** What the hearts of somebody and the clock of their browser say of a year. `wall` writes a moment as the station reads it. */
export function mineOf(rows: Kept[], all: Tally[], year: number, wall: (at: string) => string) {
  const mine = rows.map((r) => ({ ...r, w: wall(r.at) })).filter((r) => r.w.startsWith(String(year)))
  mine.sort((a, b) => a.at.localeCompare(b.at))
  const months = Array<number>(12).fill(0)
  const artists = new Map<string, number>()
  let nights = 0
  for (const r of mine) {
    months[Number(r.w.slice(5, 7)) - 1]++
    if (r.artist) artists.set(r.artist, (artists.get(r.artist) ?? 0) + 1)
    if (Number(r.w.slice(11, 13)) < 5) nights++
  }
  const artist = [...artists].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))[0]
  return { mine, months, nights, artist: artist?.[1] > 1 ? { name: artist[0], n: artist[1] } : undefined, tally: all.find((x) => x.year === year && x.seconds >= 600) }
}
export type Mine = ReturnType<typeof mineOf>

export function mineScenes({ mine, months, nights, artist, tally }: Mine, name: string, tz?: string): Scene[] {
  const out: Scene[] = []
  if (tally) {
    out.push({ id: 'time', kicker: t('with_this_browser_you_listened_for'), big: tally.seconds < 5400 ? plural(Math.round(tally.seconds / 60), 'n_minutes') : hours(tally.seconds), text: plural(tally.days, 'on_n_days') })
    const h = top(tally.hours)
    if (h >= 0) out.push({ id: 'hour', kicker: t('your_hour'), big: hourMark(h), bars: { values: tally.hours, label: hourMark } })
    if (tally.nights) out.push({ id: 'nights', kicker: t('sleepless_with_station', { station: name }), big: plural(tally.nights, 'n_nights'), text: t('between_midnight_and_five') })
  }
  if (mine.length) out.push({ id: 'hearts', kicker: t('the_songs_you_kept'), big: plural(mine.length, 'n_hearts'), rows: mine.slice(-5).reverse().map((r) => ({ title: r.title || t('untitled'), sub: r.artist, art: r.art, value: dayShort(r.at, tz) })) })
  if (artist) out.push({ id: 'artist', kicker: t('your_artist_of_the_year'), big: artist.name, text: plural(artist.n, 'you_kept_n_of_their_songs') })
  if (mine.length > 2) {
    const m = top(months)
    out.push({ id: 'month', kicker: t('the_month_you_fell_in_love_most'), big: initial(monthName(m)), bars: { values: months, label: monthName } })
    out.push({ id: 'first', kicker: t('the_first_heart_of_the_year'), big: mine[0].title || t('untitled'), text: [mine[0].artist, dayShort(mine[0].at, tz)].filter(Boolean).join(' · ') })
  }
  if (nights && !tally?.nights) out.push({ id: 'late', kicker: t('hearts_left_at_night'), big: int(nights), text: t('between_midnight_and_five') })
  return out
}

export function minePoster({ mine, artist, tally }: Mine, year: number, name: string): Poster {
  const numbers: Poster['numbers'] = []
  if (tally && tally.seconds >= 5400) numbers.push({ big: int(tally.seconds / 3600), small: t('hours_all_together') })
  if (mine.length) numbers.push({ big: int(mine.length), small: t('songs_i_kept') })
  if (artist) numbers.push({ big: artist.name, small: t('my_artist_of_the_year') })
  return { name, title: t('my_year', { year }), numbers, list: mine.length ? { title: t('songs_i_kept'), rows: mine.slice(-5).reverse().map(song) } : undefined }
}
