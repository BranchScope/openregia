/** The guides inside the control panel: which one speaks of a page, and the search in them. They are downloaded when somebody opens them. */
import guides from 'virtual:guide'
import type { Book } from './guide-pages'
import { GUIDE } from './guide-pages'
import { LANGUAGES, lang } from './i18n'

export type { Book }

/** Italian and its dialects read the guides in Italian, the others in English. */
const italian = lang === 'it' || LANGUAGES.find((l) => l.code === lang)?.fallback === 'it'
export const guideLang = italian ? 'it' : 'en'
let books: Promise<Book[]> | undefined
export const allGuides = () => (books ??= guides[guideLang]().then((m) => m.default)).catch((e) => ((books = undefined), Promise.reject(e)))

/** A place in the guides, as it is written in the links: "playlists/it-fills-by-itself". */
export const slugOf = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}\s-]/gu, '').trim().replace(/\s/g, '-')
export function placeOf(pathname: string) {
  const page = pathname.replace(/^\/station\/[^/]+/, '~').replace(/(.)\/$/, '$1')
  const parts = page.split('/')
  for (let n = parts.length; n > 0; n--) {
    const at = parts.slice(0, n).join('/')
    const to = GUIDE[at] ?? (n > 1 ? GUIDE[[...parts.slice(0, n - 1), ':id'].join('/')] : undefined)
    if (to && (n > 1 || parts.length === 1)) {
      const [book, title] = to.split('#')
      return `${book}/${title ? slugOf(title) : ''}`
    }
  }
  return ''
}

// ---------------------------------------------------------------- the search

const plain = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '')
const wordsOf = (s: string) => plain(s).match(/[\p{L}\p{N}]+/gu) ?? []
const textOf = (html: string) =>
  html
    .replace(/<[^>]+>/g, ' ')
    .replace(/&(lt|gt|quot|amp);/g, (_, x: string) => ({ lt: '<', gt: '>', quot: '"', amp: '&' })[x]!)
    .replace(/\s+/g, ' ')
    .trim()
/** The words of a question that say nothing about what is being looked for. */
const empty = new Set(
  (italian
    ? 'come cosa dove quando perche quale quali chi che non il lo la le gli un una uno di da in con su per tra fra del della dei delle degli dal dalla al alla ai alle nel nella sul sulla mi ti si ci vi me te se ma ed ho hai ha sono sei siamo e o a i l d posso puo fare faccio fa fai voglio vorrei devo mio mia miei mie tuo tua suo sua questo questa quello quella piu anche qualcuno vuole vogliono serve bisogno'
    : 'how what where when why which who that not the a an of from in with on for to and or is are am be it its do does did can could i my me you your want would like should have has this these there so if but at by as somebody someone anybody anyone wants wanted need needs'
  ).split(' '),
)
/** The beginning of a word, which does not change with the number or the time of a verb. */
const stem = (w: string) => (w.length < 5 ? w : w.slice(0, Math.max(4, w.length - (w.length > 7 ? 3 : 2))))

/** Whether two words are the same but for a letter: one changed, missing, added, or two swapped. */
export function near(a: string, b: string) {
  if (Math.abs(a.length - b.length) > 1) return false
  let i = 0
  while (i < a.length && a[i] === b[i]) i++
  const [x, y] = [a.slice(i), b.slice(i)]
  return x.slice(1) === y.slice(1) || x.slice(1) === y || x === y.slice(1) || (x[0] === y[1] && x[1] === y[0] && x.slice(2) === y.slice(2))
}

export interface Hit {
  at: string
  title: string
  book: string
  /** The sentence where the words are. */
  text: string
}
interface Entry extends Hit {
  words: Map<string, number>
  all: number
}
let made: { entries: Entry[]; has: Map<string, number> } | undefined
function index(l: Book[]) {
  if (made) return made
  const has = new Map<string, number>()
  const entries = l.flatMap((b) =>
    b.parts.map((p) => {
      const text = textOf(p.html)
      const words = new Map<string, number>()
      const add = (s: string, n: number) => wordsOf(s).forEach((w) => words.set(w, (words.get(w) ?? 0) + n))
      add(text, 1)
      add(p.title, 12)
      if (!p.id) add(b.parts[0].title, 6)
      for (const w of words.keys()) has.set(w, (has.get(w) ?? 0) + 1)
      return { at: `${b.id}/${p.id}`, title: p.title, book: p.id ? b.parts[0].title : '', text, words, all: text.length }
    }),
  )
  return (made = { entries, has })
}

/** The pieces that answer, the best first. A word that is everywhere counts little, one that is in few places counts a lot. */
export function searchGuides(l: Book[], question: string): Hit[] {
  const { entries, has } = index(l)
  const asked = [...new Set(wordsOf(question))]
  const useful = asked.filter((w) => w.length > 1 && !empty.has(w))
  const words = (useful.length ? useful : asked).slice(0, 8)
  if (!words.length) return []
  const vocabulary = [...has.keys()]
  const same = words.map((w) => {
    const out = new Map<string, number>()
    const s = stem(w)
    for (const x of vocabulary) {
      const n = x === w ? 1 : w.length > 2 && x.startsWith(w) ? 0.8 : w.length > 4 && stem(x).startsWith(s) ? 0.6 : 0
      if (n) out.set(x, n)
    }
    // Only when nobody writes it like that: otherwise it is not a mistake.
    if (!out.size && w.length > 3) for (const x of vocabulary) if (near(w, x) || (x.length > w.length && near(w, x.slice(0, w.length)))) out.set(x, 0.5)
    return out
  })
  const found = entries.flatMap((e) => {
    let score = 0
    let hits = 0
    for (const m of same) {
      let best = 0
      for (const [x, n] of m) {
        const times = e.words.get(x)
        if (times) best = Math.max(best, n * Math.log(1 + entries.length / has.get(x)!) * (times / (times + 1.5 + e.all / 1500)))
      }
      if (best) hits++
      score += best
    }
    return hits ? [{ e, score: score * (hits / words.length) ** 2 }] : []
  })
  const top = Math.max(0, ...found.map((x) => x.score))
  const all = new Set(same.flatMap((m) => [...m.keys()]))
  return found
    .filter((x) => x.score > top / 4)
    .sort((a, b) => b.score - a.score)
    .slice(0, 12)
    .map(({ e }) => ({ at: e.at, title: e.title, book: e.book, text: sentence(e.text, all) }))
}

/** The sentence with most of the words that were asked. */
function sentence(text: string, words: Set<string>) {
  let best = ''
  let most = -1
  for (const s of text.split(/(?<=[.!?:]) /)) {
    const n = new Set(wordsOf(s).filter((w) => words.has(w))).size
    if (n > most) [best, most] = [s, n]
  }
  return best.length > 170 ? best.slice(0, 165).replace(/\s\S*$/, '') + '…' : best
}
