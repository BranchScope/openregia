/**
 * Brings somebody in front of a setting: it opens what hides it, scrolls there and lights it up. The shared components write
 * their name on what they draw (data-set, data-title): it is the same text the index says, so no page has to know about this.
 */
import type { Setting } from './find'

const clean = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))
const seen = (e: Element) => e.checkVisibility?.() ?? e.getClientRects().length > 0
/** The window that is open, or the page. */
const place = () => [...document.querySelectorAll('dialog[open]')].at(-1) ?? document.querySelector('main') ?? document.body
const titleOf = (e: Element) => clean((e as HTMLElement).dataset.title)

/** What has that name, in the right place if there are more. */
const WHERE = ['button', '[data-title], h2, h3, h4, summary', '[data-set], :is(input, select, textarea)[aria-label]']
function look(name: string, kind: number, path: string[]) {
  const all = [...place().querySelectorAll<HTMLElement>(WHERE[kind])]
  const own = (e: HTMLElement) => clean(e.dataset.title ?? e.dataset.set ?? e.getAttribute('aria-label') ?? e.textContent)
  let best: HTMLElement | undefined
  let most = -1
  for (const e of all.filter((x) => own(x) === name)) {
    let n = 0
    for (let up: Element | null = e; (up = up.parentElement?.closest('[data-title]') ?? null); ) if (path.includes(titleOf(up))) n++
    for (let up = e.closest('details'); up; up = up.parentElement?.closest('details') ?? null) if (e.tagName !== 'SUMMARY' || up !== e.parentElement) up.open = true
    if (n > most && seen(e)) [best, most] = [e, n]
  }
  return best
}

/** Presses a button that only opens something: which ones, the index knows. */
async function press(step: string[], stop: () => boolean) {
  // A card says more after its name: then the name is the first piece of it.
  const named = (e: Element, x: string) => clean(e.getAttribute('aria-label') ?? e.textContent) === x || (e.childElementCount > 1 && clean(e.firstElementChild!.textContent) === x)
  const button = (x: string, where: ParentNode, what = 'button') => [...where.querySelectorAll<HTMLButtonElement>(what)].find((b) => named(b, x) && seen(b) && !b.disabled)
  for (let i = 0; i < 40 && !stop(); i++) {
    if (step.length === 1) {
      const b = button(step[0], place())
      if (b) return b.getAttribute('aria-pressed') !== 'true' && b.click(), true
    } else
      for (const menu of place().querySelectorAll<HTMLButtonElement>('button[aria-haspopup=menu]')) {
        if (!seen(menu) || (step[0] && !named(menu, step[0]))) continue
        menu.click()
        await wait(60)
        const b = button(step[1], document, '[role=menuitem]')
        if (b) return b.click(), true
        menu.click()
      }
    if (i > 12 && !place().querySelector('[aria-busy=true]')) return false
    await wait(80)
  }
  return false
}

export type Reached = 'here' | 'by' | 'inside' | 'near' | 'no'
/** here: it is the one. Otherwise what is lit is the nearest thing: what makes it appear, the list it is in, or its page. */
export async function reveal(s: Setting, stop: () => boolean, say: (how: Reached) => void): Promise<void> {
  let ok = true
  for (const step of s.steps) ok &&= await press(step, stop)
  let how: Reached = 'here'
  const find = () => {
    how = 'here'
    return look(s.name, s.kind, s.path)
  }
  const near = () => {
    for (const x of s.by) {
      const e = look(x, 2, s.path) ?? look(x, 0, s.path)
      if (e) return (how = 'by'), e
    }
    how = s.inside ? 'inside' : 'near'
    for (const x of s.path.toReversed()) {
      const e = look(x, 1, [])
      if (e) return e
    }
    return (s.inside && [...place().querySelectorAll<HTMLElement>('table, main ul')].find(seen)) || place().querySelector<HTMLElement>('h1, h2') || document.querySelector<HTMLElement>('h1') || undefined
  }
  let e = ok ? find() : undefined
  // The page may still be asking for what it shows.
  let calm = 0
  for (let i = 0; ok && !e && i < 120 && calm < 9 && !stop(); i++) {
    await wait(80)
    calm = place().querySelector('[aria-busy=true]') ? 0 : calm + 1
    e = find()
  }
  e ??= near()
  if (stop()) return
  if (!e) return say('no')
  say(how) // together with the light
  await show(e, () => (how === 'here' ? find() : near()), stop)
}

/** Out of the window, or under the buttons at the foot of a dialog. */
function hidden(e: HTMLElement) {
  const r = e.getBoundingClientRect()
  if (r.bottom < 60 || r.top > innerHeight - 40) return true
  const over = document.elementFromPoint(r.left + Math.min(r.width / 2, 200), Math.max(r.top + Math.min(r.height / 2, 30), 1))
  return !over || over.matches('dialog') || !(e.contains(over) || over.contains(e))
}

/** Two seconds of light. What arrives late above it does not push it away, unless somebody has already moved. */
async function show(e: HTMLElement, again: () => HTMLElement | undefined, stop: () => boolean) {
  let moved = false
  const move = () => (moved = true)
  const moves = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const
  for (const m of moves) addEventListener(m, move, { passive: true })
  const put = (x: HTMLElement) => {
    x.dataset.lit = ''
    if (!moved) {
      x.scrollIntoView({ block: x.offsetHeight > innerHeight * 0.7 ? 'start' : 'center' })
      x.tabIndex = -1
      x.focus({ preventScroll: true })
    }
  }
  put(e)
  for (let i = 0; i < 20 && !stop(); i++) {
    await wait(100)
    if (!e.isConnected) {
      const x = again()
      if (x) put((e = x))
    } else if (!moved) {
      if (hidden(e)) put(e)
    }
  }
  delete e.dataset.lit
  for (const m of moves) removeEventListener(m, move)
}
