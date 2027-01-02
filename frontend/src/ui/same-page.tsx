import { Users } from 'lucide-react'
import { useEffect, useId, useRef, useState, useSyncExternalStore } from 'react'
import { ApiError, api } from '@/lib/api'
import { merge, same, type Clash } from '@/lib/both'
import { useHere, type Companion } from '@/lib/here'
import { locale, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Dialog, cx } from '.'

/** What a field is called on the page, and how its value is read. */
export type Fields = Record<string, [name: string, show?: (x: any) => string]>

const names = (l: string[]) => new Intl.ListFormat(locale).format(l)

/** Who else has this open, and who has just changed it. Nothing at all for whoever is alone. */
export function SamePage({ at, className }: { at: string; className?: string }) {
  const { people, news } = useHere(at)
  const others = people.filter((x) => !x.me)
  return (
    <div role="status" className={cx('text-sm', (people.length > 0 || news) && 'flex flex-wrap items-center gap-x-4 gap-y-1 rounded-ctl bg-brand-soft px-3 py-2', className)}>
      {people.length > 0 && (
        <span className="flex items-center gap-2 font-semibold">
          <Users className="size-4 shrink-0" />
          {others.length > 0 ? t('also_here_names', { names: names(others.map((x) => x.name)) }) : t('open_in_another_window_of_yours')}
        </span>
      )}
      {news && <span>{t(news.gone ? 'name_has_just_deleted_it' : 'name_has_just_changed_it', { name: news.by })}</span>}
    </div>
  )
}

/** Who is writing in an item, beside it. */
export function WritingHere({ people, id }: { people: Companion[]; id: string }) {
  const l = people.filter((x) => x.on === id && !x.me)
  return l.length ? <span className="shrink-0 rounded-full bg-brand-soft px-2 py-0.5 text-note font-semibold">{t('name_is_writing_here', { name: names(l.map((x) => x.name)) })}</span> : null
}

// ---------------------------------------------------------------- when both have changed the same words

interface Ask {
  owner: string
  clashes: Clash[]
  fields: Fields
  by: string
  resolve: (x: ('mine' | 'theirs')[] | null) => void
}
let asked: Ask | null = null
const heard = new Set<() => void>()
const put = (x: Ask | null) => {
  asked = x
  heard.forEach((f) => f())
}
/** Asks which of the two to keep, one answer for each clash. Nothing when whoever is writing wants to look at it again. */
const choose = (owner: string, clashes: Clash[], fields: Fields, by = '') => new Promise<('mine' | 'theirs')[] | null>((resolve) => put({ owner, clashes, fields, by, resolve }))

const read = (x: unknown, show?: (x: any) => string): string =>
  x == null || x === '' || (Array.isArray(x) && !x.length) ? t('nothing_written') : Array.isArray(x) ? x.map((y) => read(y, show)).join('\n') : show ? show(x) : typeof x === 'boolean' ? t(x ? 'yes' : 'no') : typeof x === 'object' ? Object.values(x).filter((y) => typeof y === 'string').join(' ') : String(x)

function Clashes({ owner }: { owner: string }) {
  const all = useSyncExternalStore((f) => (heard.add(f), () => void heard.delete(f)), () => asked)
  const q = all?.owner === owner ? all : null
  const [pick, setPick] = useState<('mine' | 'theirs')[]>([])
  useEffect(() => setPick(q?.clashes.map(() => 'mine') ?? []), [q])
  if (!q || pick.length !== q.clashes.length) return null
  const end = (x: typeof pick | null) => {
    q.resolve(x)
    put(null)
  }
  return (
    <Dialog
      open
      size="lg"
      title={t('you_both_changed_the_same_thing')}
      onClose={() => end(null)}
      footer={
        <>
          <Button onClick={() => end(null)}>{t('let_me_look_again')}</Button>
          <Button variant="primary" data-then onClick={() => end(pick)}>
            {t('save')}
          </Button>
        </>
      }
    >
      <p className="mb-4 text-sm text-muted">{t('choose_which_one_to_keep_the_rest_is_saved')}</p>
      <div className="grid gap-5">
        {q.clashes.map((c, i) => {
          const [name, show] = q.fields[c.path.findLast((k) => q.fields[k]) ?? ''] ?? [t('what_you_wrote')]
          const of = c.of && typeof c.of.title === 'string' ? c.of.title : ''
          return (
            <fieldset key={c.path.join('/')} className="grid gap-2 sm:grid-cols-2">
              <legend className="mb-1.5 text-sm font-semibold">{of ? `${of}: ${name}` : name}</legend>
              {(['mine', 'theirs'] as const).map((w) => (
                <label key={w} className={cx('grid cursor-pointer content-start gap-2 rounded-ctl border p-3 has-focus-visible:outline-2', pick[i] === w ? 'border-brand bg-brand-soft/50' : 'border-line')}>
                  <span className="flex items-center gap-2 text-sm font-semibold">
                    <input type="radio" name={'clash' + i} className="accent-(--c-brand)" checked={pick[i] === w} onChange={() => setPick(pick.with(i, w))} />
                    {w === 'mine' ? t('yours') : q.by ? t('by_name', { name: q.by }) : t('the_other_ones')}
                  </span>
                  <span className="max-h-56 overflow-y-auto text-sm whitespace-pre-wrap wrap-anywhere">{read(c[w], show)}</span>
                </label>
              ))}
            </fieldset>
          )
        })}
      </div>
    </Dialog>
  )
}

/** Puts two rows together for a page, asking when it cannot be avoided. `line` goes at the top of the page: who is there, and the question. */
export function useTogether(at: string, fields: Fields, on?: string) {
  const owner = useId()
  const { people, news } = useHere(at, on)
  return {
    at,
    people,
    line: (
      <>
        <SamePage at={at} />
        <Clashes owner={owner} />
      </>
    ),
    /** Nothing comes back when whoever is writing does not want to choose now. */
    join: async <T,>(base: T, mine: T, theirs: T): Promise<T | null> => {
      const first = merge(base, mine, theirs)
      if (!first.clashes.length) return first.v
      const l = await choose(owner, first.clashes, fields, news?.by)
      let i = 0
      return l && merge(base, mine, theirs, () => l[i++]).v
    },
  }
}

/**
 * A row that two people can write in at the same time: what the other does arrives by itself also in the middle of a sentence, and saving
 * sends only what was changed here. `row` is how it is on the server, `v` how it is on the page.
 */
export function useShared<T extends { id: number }>({ kind, row, v, set, fields, tidy = (x) => x, on }: { kind: string; row?: T | null; v?: Partial<T> | null; set: (v: T) => void; fields: Fields; tidy?: (v: T) => T; on?: string }) {
  const s = useStation()
  const g = useTogether(v?.id ? `${kind}/${v.id}` : '', fields, on)
  const base = useRef<T | null>(null)
  const cur = useRef(v)
  cur.current = v
  useEffect(() => {
    if (!row || row.id !== v?.id) return
    const b = base.current
    if (!b || b.id !== row.id) {
      base.current = row
      return
    }
    const m = merge(b, cur.current as T, row)
    base.current = m.base
    if (!same(m.v, cur.current)) set(tidy(m.v))
  }, [row, v?.id]) // eslint-disable-line
  return {
    ...g,
    /** Gives back how it is now, and whether something was written while it was being saved. */
    save: async (): Promise<{ row: T; late: boolean }> => {
      const sent = cur.current as T
      let mine = sent
      let b = base.current ?? sent
      for (let i = 0; ; i++) {
        try {
          const r = await api.put<T>(`${s.base}/${g.at}`, { ...mine, _base: b })
          base.current = r
          const late = !!cur.current && cur.current !== sent
          set(late ? tidy(merge(sent, cur.current as T, r).v) : r)
          return { row: r, late }
        } catch (e) {
          if (!(e instanceof ApiError) || e.code !== 'both' || i > 5) throw e
          const now = e.data.now as T
          const l = await g.join(b, mine, now)
          if (!l) throw new Error(t('not_saved_what_you_wrote_is_here'))
          mine = tidy(l)
          b = now
        }
      }
    },
  }
}
