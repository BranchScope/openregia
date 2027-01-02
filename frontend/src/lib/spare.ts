import { inPanel } from './where'

// The station can have two addresses. When the one of this page does not answer, sound and news come from the other, and go back as soon
// as it does.

let other = ''
let away = false
let timer = 0
let asking: Promise<boolean> | undefined
const told = new Set<() => void>()

/** What to put before a path of this installation: nothing, or the other address. */
export const base = () => (away ? other : '')
export const hasOther = () => !!other
/** Called when the address changes. */
export const onMove = (f: () => void) => {
  told.add(f)
  return () => void told.delete(f)
}

// An expired domain may lead to somebody else's page: it answers, but without our header. An error is this server starting again.
const answers = (at: string, within: number) =>
  fetch(at + '/healthz', { mode: 'no-cors', cache: 'no-store', signal: AbortSignal.timeout(within) }).then(
    (r) => r.type === 'opaque' || !r.ok || r.headers.has('x-openregia'),
    () => false,
  )
async function look() {
  const [here, there] = await Promise.all([answers('', 1500), answers(other, 2500)])
  if (away === (!here && there)) return false // with no line at all, neither answers: nothing to move for
  away = !away
  clearInterval(timer)
  if (away) timer = window.setInterval(() => void moved(), 20_000)
  told.forEach((f) => f())
  return true
}
/** Something got no answer: looks at who is there, and says whether the address changed. */
export const moved = () => (other ? (asking ??= look().finally(() => (asking = undefined))) : Promise.resolve(false))

/** The worker of the page. With a second address it also opens that one when the first does not answer, next time. */
export const worker = () => '/sw.js' + (other ? `?spare=${encodeURIComponent(other)}` : '')

/** The addresses the server says it has, if there are two. */
export function addresses(l?: string[] | null) {
  const now = l?.find((x) => x !== location.origin) ?? ''
  if (now === other || inPanel()) return
  other = now
  const sw = window.isSecureContext ? navigator.serviceWorker : undefined
  if (now) void sw?.register(worker()).catch(() => {})
  else void sw?.getRegistration('/').then((r) => r && sw.register(worker()))
}
