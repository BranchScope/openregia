import { ArrowLeft, BookOpen, ChevronRight, Footprints, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { allGuides, placeOf, searchGuides, type Book } from '@/lib/guide'
import { SHELVES } from '@/lib/guide-pages'
import { plural, t } from '@/lib/i18n'
import { usePanel } from '@/lib/panel'
import { useMe } from '@/lib/station'
import { stepsFor } from '@/lib/tour'
import { guide, useGuide } from './guide'
import { Button, ErrorBox, IconButton, Loading, SearchInput, cx } from '.'

const TEXT =
  '[&_p]:my-2.5 [&_ul]:my-2.5 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2.5 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-1.5 [&_a]:font-semibold [&_a]:text-brand-ink [&_a]:underline [&_a]:underline-offset-2 [&_code]:rounded [&_code]:bg-sunken [&_code]:px-1 [&_code]:text-note [&_code]:wrap-anywhere [&_pre]:my-3 [&_pre]:overflow-x-auto [&_pre]:rounded-ctl [&_pre]:bg-sunken [&_pre]:p-3 [&_pre_code]:p-0 [&_pre_code]:[overflow-wrap:normal] [&_blockquote]:border-l-3 [&_blockquote]:border-line [&_blockquote]:pl-3 [&_img]:my-3 [&_img]:h-auto [&_img]:w-full [&_img]:rounded-ctl [&_.wide]:my-3 [&_.wide]:overflow-x-auto [&_table]:w-full [&_table]:text-note [&_th]:border-b [&_th]:border-line [&_th]:py-1.5 [&_th]:pr-3 [&_th]:text-left [&_td]:border-b [&_td]:border-line/60 [&_td]:py-1.5 [&_td]:pr-3 [&_td]:align-top'
const row = 'flex w-full items-center gap-2 rounded-ctl px-3 py-2 text-left text-sm hover:bg-sunken'

/** The station one is in, or the only one there is. */
function useAt() {
  const { pathname } = useLocation()
  const me = useMe().data!
  return me.stations.find((s) => pathname.split('/')[2] === s.uuid) ?? me.stations[0]
}

export function GuidePanel() {
  const { tour } = useGuide()
  return tour ? <Tour /> : <Reader />
}

function Frame({ title, back, low, children }: { title: string; back?: () => void; low?: boolean; children: ReactNode }) {
  const head = useRef<HTMLHeadingElement>(null)
  useEffect(() => head.current?.focus(), [low])
  return (
    <aside
      aria-label={t('guide')}
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || e.defaultPrevented) return
        e.preventDefault()
        guide.close()
      }}
      className={cx(
        'fixed z-30 flex flex-col border-line bg-surface text-ink shadow-2xl xl:sticky xl:top-0 xl:z-auto xl:h-dvh xl:w-auto xl:border-l xl:shadow-none',
        low ? 'inset-x-0 bottom-0 max-h-[55dvh] rounded-t-panel border-t sm:top-auto sm:right-4 sm:bottom-4 sm:left-auto sm:w-96 sm:rounded-panel sm:border xl:right-auto xl:bottom-auto xl:max-h-none xl:rounded-none xl:border-0 xl:border-l' : 'inset-y-0 right-0 w-full sm:w-104 sm:border-l',
      )}
    >
      <header className="flex items-center gap-1 border-b border-line py-2 pr-2 pl-4">
        {back && (
          <IconButton label={t('back')} onClick={back} className="-ml-2">
            <ArrowLeft className="size-4.5" />
          </IconButton>
        )}
        <h2 ref={head} tabIndex={-1} className="min-w-0 flex-1 truncate text-base font-bold outline-none">
          {title}
        </h2>
        <IconButton label={t('close_the_guide')} onClick={() => guide.close()}>
          <X className="size-5" />
        </IconButton>
      </header>
      {children}
    </aside>
  )
}

function Reader() {
  const { at } = useGuide()
  const { pathname } = useLocation()
  const [books, setBooks] = useState<Book[]>()
  const [error, setError] = useState<Error>()
  const [text, setText] = useState('')
  const [trail, setTrail] = useState<string[]>([]) // where one went from the page of the guide that opened
  const body = useRef<HTMLDivElement>(null)
  const load = () => (setError(undefined), void allGuides().then(setBooks, setError))
  useEffect(load, [])
  useEffect(() => {
    setTrail(at ? [at] : [])
    setText('')
  }, [pathname, at])
  const place = trail.at(-1) ?? placeOf(pathname)
  useEffect(() => void body.current?.scrollTo(0, 0), [place]) // it gives back a promise in the newest browsers
  const found = useMemo(() => (books && text.trim() ? searchGuides(books, text) : []), [books, text])
  const open = (to: string) => {
    setText('')
    setTrail((l) => [...l, to])
    body.current?.focus()
  }
  const [name, part] = place.split('/')
  const book = books?.find((b) => b.id === name)
  const i = book ? Math.max(0, book.parts.findIndex((p) => p.id === part)) : -1
  const end = book?.parts.findIndex((p, n) => n > i && (!i || p.level <= book.parts[i].level)) ?? -1
  const shown = book?.parts.slice(i, end < 0 ? undefined : end) ?? []
  const rest = book?.parts.filter((p, n) => p.level === 2 && n !== i) ?? []
  return (
    <Frame title={t('guide')} back={trail.length || text ? () => (text ? setText('') : setTrail((l) => l.slice(0, -1))) : undefined}>
      <form
        role="search"
        className="border-b border-line px-4 py-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (found[0]) open(found[0].at)
        }}
      >
        <SearchInput value={text} onChange={setText} placeholder={t('ask_in_your_own_words')} />
      </form>
      <div ref={body} tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-3 text-sm leading-relaxed outline-none">
        <p role="status" className={text.trim() && books ? 'pb-2 text-note text-muted' : 'sr-only'}>
          {text.trim() && books ? (found.length ? plural(found.length, 'n_answers') : t('the_guide_has_nothing_about_it')) : ''}
        </p>
        {error ? (
          <ErrorBox error={error} retry={load} />
        ) : !books ? (
          <Loading />
        ) : text.trim() ? (
          <ul className="-mx-3 grid gap-1">
            {found.map((x) => (
              <li key={x.at}>
                <button type="button" onClick={() => open(x.at)} className="block w-full rounded-ctl px-3 py-2 text-left hover:bg-sunken">
                  <span className="block font-semibold">{x.title}</span>
                  {x.book && <span className="block text-note text-muted">{x.book}</span>}
                  <span className="mt-0.5 block text-note wrap-anywhere">{x.text}</span>
                </button>
              </li>
            ))}
          </ul>
        ) : book ? (
          <>
            {shown.map((p, n) => (
              <section key={p.id}>
                {n ? <h4 className="mt-5 text-sm font-bold">{p.title}</h4> : <h3 className="wide text-lg leading-tight font-bold">{p.title}</h3>}
                <div
                  className={TEXT}
                  onClick={(e) => {
                    const to = (e.target as HTMLElement).closest('a')?.getAttribute('href')
                    if (to?.[0] !== '#') return
                    e.preventDefault()
                    open(to.slice(1))
                  }}
                  dangerouslySetInnerHTML={{ __html: p.html }} // made while building from our own files: see guide.ts
                />
              </section>
            ))}
            {rest.length > 0 && (
              <nav aria-label={t('in_the_same_guide')} className="mt-6">
                <h4 className="pb-1 text-note font-bold text-muted">{i ? t('in_the_same_guide') : t('what_is_in_it')}</h4>
                <ul className="-mx-3">
                  {i > 0 && <Row title={book.parts[0].title} onClick={() => open(book.id + '/')} />}
                  {rest.map((p) => (
                    <Row key={p.id} title={p.title} onClick={() => open(`${book.id}/${p.id}`)} />
                  ))}
                </ul>
              </nav>
            )}
          </>
        ) : (
          SHELVES.map(([title, l]) => (
            <section key={title} className="pb-4">
              <h3 className="pb-1 text-note font-bold text-muted">{t(title)}</h3>
              <ul className="-mx-3">
                {l.map((id) => (
                  <Row key={id} title={books.find((b) => b.id === id)!.parts[0].title} onClick={() => open(id + '/')} />
                ))}
              </ul>
            </section>
          ))
        )}
      </div>
      <footer className="flex flex-wrap gap-2 border-t border-line px-4 py-3">
        {(book || text) && (
          <Button small icon={<BookOpen className="size-4" />} onClick={() => open('')}>
            {t('all_the_guides')}
          </Button>
        )}
        <TourButton />
      </footer>
    </Frame>
  )
}

const Row = ({ title, onClick }: { title: string; onClick: () => void }) => (
  <li>
    <button type="button" className={row} onClick={onClick}>
      <span className="min-w-0 flex-1">{title}</span>
      <ChevronRight className="size-4 shrink-0 text-muted" />
    </button>
  </li>
)

function TourButton() {
  const steps = stepsFor(useAt())
  const { tour } = usePanel().panel
  if (!steps.length) return null
  return (
    <Button small icon={<Footprints className="size-4" />} onClick={() => guide.show({ tour: true })}>
      {t(steps.some((x) => x.id === tour) ? 'take_the_tour_up_again' : tour === 'done' ? 'take_the_tour_again' : 'take_the_tour')}
    </Button>
  )
}

function Tour() {
  const station = useAt()
  const nav = useNavigate()
  const { pathname } = useLocation()
  const { panel, change } = usePanel()
  const steps = stepsFor(station)
  const [n, setN] = useState(() => Math.max(0, steps.findIndex((x) => x.id === panel.tour)))
  const title = useRef<HTMLHeadingElement>(null)
  const step = steps[n] as (typeof steps)[number] | undefined
  const path = step ? `/station/${station.uuid}${step.page && '/' + step.page}` : ''
  const there = pathname.replace(/\/$/, '') === path

  useEffect(() => {
    change({ tour: step?.id ?? 'done' })
    if (step && !there) void nav(path)
    title.current?.focus()
  }, [n]) // eslint-disable-line

  useEffect(() => {
    if (!step || !there) return
    let lit: HTMLElement | undefined
    let moved = false
    // What arrives late changes the page under the light: it is looked for again as long as the step is there.
    const look = () => {
      const e = step.light() as HTMLElement | null | undefined
      if (!e || e === lit) return
      delete lit?.dataset.tour
      lit = e
      e.dataset.tour = ''
      if (!moved) e.scrollIntoView({ block: innerWidth < 1280 || e.offsetHeight > innerHeight * 0.6 ? 'start' : 'center' })
      moved = true
    }
    look()
    const timer = setInterval(look, 300)
    return () => {
      clearInterval(timer)
      delete lit?.dataset.tour
    }
  }, [step, there])

  if (!step)
    return (
      <Frame low title={t('the_tour')}>
        <div className="grid gap-3 px-4 py-4 text-sm leading-relaxed">
          <h3 ref={title} tabIndex={-1} className="wide text-lg leading-tight font-bold outline-none">
            {t('tour_done')}
          </h3>
          <p>{t('tour_done_text')}</p>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" onClick={() => guide.close()}>
              {t('close')}
            </Button>
            <Button onClick={() => guide.show({ at: 'control-panel/' })}>{t('read_the_guide')}</Button>
          </div>
        </div>
      </Frame>
    )
  return (
    <Frame low title={t('the_tour')}>
      <div className="grid min-h-0 content-start gap-3 overflow-y-auto px-4 py-4 text-sm leading-relaxed">
        <p className="num text-note font-semibold text-muted">{t('step_n_of_total', { n: n + 1, total: steps.length })}</p>
        <h3 ref={title} tabIndex={-1} className="wide text-lg leading-tight font-bold outline-none">
          {t(step.title)}
        </h3>
        <p>{t(step.text)}</p>
        {!there && (
          <Button small className="justify-self-start" onClick={() => void nav(path)}>
            {t('back_to_the_page_of_this_step')}
          </Button>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Button disabled={!n} onClick={() => setN(n - 1)}>
            {t('back')}
          </Button>
          <Button variant="primary" onClick={() => setN(n + 1)}>
            {t(n === steps.length - 1 ? 'finish' : 'go_on')}
          </Button>
        </div>
        <p className="text-note text-muted">
          <button type="button" className="py-1 font-semibold text-brand-ink underline underline-offset-2" onClick={() => guide.show({ at: step.more })}>
            {t('read_more_about_this')}
          </button>
          <span className="block">{t('leave_when_you_like')}</span>
        </p>
      </div>
    </Frame>
  )
}
