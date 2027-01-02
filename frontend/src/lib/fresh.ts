import { radio } from './radio'
import { inPanel } from './where'

/**
 * After an update, the pages left open belong to the old version, and may no longer understand what the server says. The
 * server tells its version when a page connects: when it isn't the one this page came with, the page loads itself again,
 * as soon as nobody is in the middle of something.
 */
const mine = document.querySelector<HTMLMetaElement>('meta[name="openregia-build"]')?.content ?? ''
const KEY = 'openregia-fresh'
let theirs = ''

function busy() {
  if (radio().get().state !== 'off') return true // a page that loads again can't start the sound by itself
  if (document.querySelector('dialog[open], [role=dialog]')) return true
  if ([...document.querySelectorAll('audio, video')].some((e) => !(e as HTMLMediaElement).paused)) return true
  const e = document.activeElement
  if (e?.matches('input:not([type=range], [type=checkbox], [type=radio]), textarea, select, [contenteditable=true]')) return true
  if ([...document.querySelectorAll('textarea')].some((x) => x.value !== x.defaultValue)) return true
  return !dispatchEvent(new Event('beforeunload', { cancelable: true })) // whoever would lose something says so here
}

function renew() {
  if (!theirs || busy()) return
  try {
    if (sessionStorage.getItem(KEY) === theirs) return // already tried: something in between keeps giving the old page
    sessionStorage.setItem(KEY, theirs)
  } catch {
    return
  }
  location.reload()
}

export const fresh = {
  /** The version of the server. */
  told(build: string) {
    if (mine && build && build !== mine) theirs = build
  },
  /** The server is not the one this page came from. */
  old: () => !!theirs,
  /** A good moment to load the page again, if it is old. */
  now: renew,
}

setInterval(() => !inPanel() && renew(), 5000)
document.addEventListener('visibilitychange', () => !document.hidden && renew())
