/**
 * Two people on the same thing: puts together what this page changed and what somebody else did in the meantime, both starting from
 * the same row. Only when they changed the same words does somebody have to choose.
 */
type Obj = Record<string, unknown>
export interface Clash {
  /** Where it is: items, the name of the item, text. */
  path: string[]
  mine: unknown
  theirs: unknown
  /** The item it belongs to, as the other left it. */
  of?: Obj
}

const isObj = (x: unknown): x is Obj => !!x && typeof x === 'object' && !Array.isArray(x)
/** What makes two equal things look different goes away: nothing and an empty list, a moment written in two ways, the numbers of rows that are written again at every change. */
function plain(x: unknown): unknown {
  if (Array.isArray(x)) return x.length ? x.map((y) => plain(y) ?? null) : undefined
  if (isObj(x)) return Object.fromEntries(Object.keys(x).sort().filter((k) => k !== 'id' || typeof x.id !== 'number').map((k) => [k, plain(x[k])]))
  if (typeof x === 'string' && /^\d{4}-\d\d-\d\dT\d\d:/.test(x) && +new Date(x)) return +new Date(x)
  return x ?? undefined
}
const text = (x: unknown) => JSON.stringify(plain(x)) ?? ''
export const same = (a: unknown, b: unknown) => a === b || text(a) === text(b)

/** What tells an item from the others, also after it has changed. */
const keyOf = (x: unknown) => (isObj(x) ? [x.key, x.id].find((k): k is string => typeof k === 'string' && !!k) : ['string', 'number'].includes(typeof x) ? typeof x + x : undefined)
const keyed = (l: unknown[]) => new Set(l.map(keyOf)).size === l.length && l.every((x) => keyOf(x) !== undefined)

/** For each of a, the one of b it is the same as: the longest run that keeps the order. Nothing if they are too long to compare. */
function pairs(a: string[], b: string[]): number[] | undefined {
  if (a.length * b.length > 4e6) return
  const w = b.length + 1
  const n = new Uint32Array((a.length + 1) * w)
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) n[i * w + j] = a[i] === b[j] ? n[(i + 1) * w + j + 1] + 1 : Math.max(n[(i + 1) * w + j], n[i * w + j + 1])
  const out = a.map(() => -1)
  for (let i = 0, j = 0; i < a.length && j < b.length; ) {
    if (a[i] === b[j]) out[i++] = j++
    else if (n[(i + 1) * w + j] >= n[i * w + j + 1]) i++
    else j++
  }
  return out
}

/**
 * v is the two together, base is what the page begins from now: the row of the other, but where the two clash still the old one, so that
 * the server knows that nobody has chosen yet. Without `pick` a clash keeps what is on this page.
 */
export function merge<T>(base: T, mine: T, theirs: T, pick?: (c: Clash) => 'mine' | 'theirs'): { v: T; base: T; clashes: Clash[] } {
  const clashes: Clash[] = []
  const clash = (b: unknown, c: Clash): [unknown, unknown] => {
    clashes.push(c)
    return pick?.(c) === 'theirs' ? [c.theirs, c.theirs] : [c.mine, pick ? c.theirs : b]
  }

  const both = (b: unknown, m: unknown, t: unknown, path: string[], of?: Obj): [unknown, unknown] => {
    if (same(m, b)) return [t, t]
    if (same(t, b) || same(m, t)) return [m, t]
    const all = [b, m, t]
    if (all.some(Array.isArray) && all.every((x) => x == null || Array.isArray(x))) {
      const [x, y, z] = all.map((l) => (l ?? []) as unknown[])
      return [x, y, z].every(keyed) ? items(x, y, z, path) : (runs(x, y, z, path, of) ?? clash(b, { path, mine: m, theirs: t, of }))
    }
    if (all.every(isObj)) {
      const [x, y, z] = all as Obj[]
      const v: Obj = {}
      const from: Obj = {}
      for (const k of new Set([...Object.keys(z), ...Object.keys(y)])) [v[k], from[k]] = both(x[k], y[k], z[k], [...path, k], path.length ? z : undefined)
      return [v, from]
    }
    if (all.every((x) => typeof x === 'string') && all.some((x) => (x as string).includes('\n'))) {
      const r = runs((b as string).split('\n'), (m as string).split('\n'), (t as string).split('\n'))
      if (r) return [r[0].join('\n'), t]
    }
    return clash(b, { path, mine: m, theirs: t, of })
  }

  /** Lists whose items have a name: each one is put together by itself. What one took away and the other changed stays. */
  const items = (b: unknown[], m: unknown[], t: unknown[], path: string[]): [unknown[], unknown[]] => {
    const [B, M, T] = [b, m, t].map((l) => new Map(l.map((x) => [keyOf(x)!, x])))
    const stays = (k: string) => (M.has(k) && T.has(k)) || !B.has(k) || (M.has(k) ? !same(M.get(k), B.get(k)) : !same(T.get(k), B.get(k)))
    const moved = text([...B.keys()].filter((k) => M.has(k))) !== text([...M.keys()].filter((k) => B.has(k)))
    const [frame, other] = (moved ? [M, T] : [T, M]).map((x) => [...x.keys()])
    const order = frame.filter(stays)
    other.forEach((k, i) => {
      if (order.includes(k) || !stays(k)) return
      const before = other.slice(0, i).findLast((x) => order.includes(x))
      order.splice(before === undefined ? 0 : order.indexOf(before) + 1, 0, k)
    })
    const from = new Map(T)
    const v = order.map((k) => {
      if (!M.has(k) || !T.has(k)) return M.get(k) ?? T.get(k)
      const [x, y] = both(B.get(k), M.get(k), T.get(k), [...path, k])
      from.set(k, y)
      return x
    })
    return [v, [...from.values()]]
  }

  /** Lists and lines without a name: the pieces that did not change hold the others in place. Without a path the first clash ends it. */
  const runs = (b: unknown[], m: unknown[], t: unknown[], path?: string[], of?: Obj): [unknown[], unknown[]] | undefined => {
    const [x, y, z] = [b, m, t].map((l) => l.map(text))
    const [inMine, inTheirs] = [pairs(x, y), pairs(x, z)]
    if (!inMine || !inTheirs) return
    const v: unknown[] = []
    const from: unknown[] = []
    for (let i = 0, j = 0, k = 0; ; ) {
      let n = i
      while (n < b.length && (inMine[n] < 0 || inTheirs[n] < 0)) n++
      const [p, q, r] = [b.slice(i, n), m.slice(j, inMine[n] ?? m.length), t.slice(k, inTheirs[n] ?? t.length)]
      if (same(q, p)) v.push(...r), from.push(...r)
      else if (same(r, p) || same(q, r)) v.push(...q), from.push(...r)
      else if (!p.length) v.push(...r, ...q), from.push(...r)
      else if (!path) return
      else if (p.length === q.length && p.length === r.length)
        p.forEach((_, a) => {
          const [one, was] = both(p[a], q[a], r[a], [...path, String(k + a)], of)
          v.push(one)
          from.push(was)
        })
      else {
        const [one, was] = clash(p, { path, mine: q, theirs: r, of }) as unknown[][]
        v.push(...one)
        from.push(...was)
      }
      if (n >= b.length) return [v, from]
      v.push(t[inTheirs[n]])
      from.push(t[inTheirs[n]])
      ;[i, j, k] = [n + 1, inMine[n] + 1, inTheirs[n] + 1]
    }
  }

  const [v, from] = both(base, mine, theirs, [])
  return { v: v as T, base: from as T, clashes }
}
