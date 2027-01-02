import { Check, Copy, ExternalLink, MoreVertical, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { useScale } from '@/lib/size'
import { useStation } from '@/lib/station'
import type { Branding, Look, Theme } from '@/lib/types'
import { PageView, usePage } from '@/public/page'
import type { PageData } from '@/public/page'
import { LOOKS, newID } from '@/public/themes'
import { Button, LinkButton, Menu, btn, confirm, cx, useAction } from '@/ui'
import { SeasonNote } from '@/ui/season-note'
import { useElsewhere } from '@/ui/templates'

export const LOOK_TEXT: Record<Look, { name: () => string; about: () => string }> = {
  classic: { name: () => t('theme_classic'), about: () => t('theme_classic_about') },
  dial: { name: () => t('theme_dial'), about: () => t('theme_dial_about') },
  poster: { name: () => t('theme_poster'), about: () => t('theme_poster_about') },
  cassette: { name: () => t('theme_cassette'), about: () => t('theme_cassette_about') },
  sky: { name: () => t('theme_sky'), about: () => t('theme_sky_about') },
  sleeve: { name: () => t('theme_sleeve'), about: () => t('theme_sleeve_about') },
}
export const lookImage = (l: Look) => `/themes/${l}.webp`

/** The themes of the public page: the official ones, and the ones the station made. Choosing one applies it at once. */
export function ThemePicker({ short, v, apply }: { short: string; v: Branding; apply: (x: Partial<Branding>) => Promise<void> }) {
  const s = useStation()
  const { run, busy } = useAction()
  const other = useElsewhere('theme')
  const own = v.themes ?? []
  const current = v.theme || 'classic'
  const { d } = usePage(own.length ? short : '', false)
  const use = (id: string, name: string) => run(id, () => apply({ theme: id === 'classic' ? '' : id }), t('the_page_now_wears_name', { name }))
  const edit = (id: string) => s.link('public-page/' + id)
  return (
    <section className="grid gap-5 border-t border-line pt-6">
      <div className="flex flex-wrap items-end justify-between gap-x-8 gap-y-3">
        <div className="grid gap-1.5">
          <h2 className="text-base font-bold">{t('theme_of_the_page')}</h2>
          <p className="max-w-[65ch] text-note leading-relaxed text-muted">{t('choose_a_theme_or_customize_it')}</p>
        </div>
        <LinkButton to={edit('new-' + (own.find((x) => x.id === current)?.look ?? current))} variant="primary" icon={<Plus className="size-4" />}>
          {t('create_your_own_theme')}
        </LinkButton>
      </div>
      <SeasonNote part="theme" />
      {other.dialog}
      {!!own.length && (
        <ul className="grid gap-5 sm:grid-cols-2 xl:grid-cols-3">
          {own.map((x) => (
            <Card key={x.id} on={current === x.id} busy={busy === x.id} name={x.name} about={t('starts_from_name', { name: LOOK_TEXT[x.look].name() })} picture={<Mini d={d} theme={x} />} use={() => use(x.id, x.name)}>
              <LinkButton to={edit(x.id)} small icon={<Pencil className="size-4" />}>
                {t('edit')}
              </LinkButton>
              <Menu
                label={t('more_actions_for_name', { name: x.name })}
                icon={<MoreVertical className="size-4" />}
                items={[
                  { label: t('duplicate'), icon: <Copy />, onClick: () => void run('copy', () => apply({ themes: [...own, { ...x, id: newID(), name: t('copy_of_name', { name: x.name }).slice(0, 60) }] })) },
                  other.entry(x),
                  {
                    label: t('delete'),
                    icon: <Trash2 />,
                    danger: true,
                    onClick: async () => {
                      if (await confirm({ title: t('delete_the_theme_name', { name: x.name }), body: current === x.id ? t('the_page_goes_back_to_the_classic_theme') : undefined, action: t('delete'), danger: true })) void run('del', () => apply({ themes: own.filter((y) => y.id !== x.id), ...(current === x.id && { theme: '' }) }))
                    },
                  },
                ]}
              />
            </Card>
          ))}
        </ul>
      )}
      {!!own.length && <h3 className="text-sm font-bold">{t('official_themes')}</h3>}
      <ul className="grid gap-5 sm:grid-cols-2 xl:grid-cols-3">
        {LOOKS.map((l) => {
          const name = LOOK_TEXT[l].name()
          return (
            <Card key={l} on={current === l} busy={busy === l} name={name} about={LOOK_TEXT[l].about()} picture={<img src={lookImage(l)} alt="" loading="lazy" className="aspect-[16/10] w-full object-cover object-top" />} use={() => use(l, name)}>
              <a className={btn('soft', true)} href={`/${short}?theme=${l}`} target="_blank" rel="noreferrer">
                <ExternalLink className="size-4" />
                {t('try_it')}
              </a>
              <LinkButton to={edit('new-' + l)} small icon={<Pencil className="size-4" />}>
                {t('customize')}
              </LinkButton>
            </Card>
          )
        })}
      </ul>
    </section>
  )
}

const Card = ({ on, busy, name, about, picture, use, children }: { on: boolean; busy: boolean; name: string; about: string; picture: ReactNode; use: () => void; children: ReactNode }) => (
  <li className={cx('flex overflow-hidden rounded-panel border-2 bg-surface sm:flex-col', on ? 'border-brand' : 'border-line')}>
    <button type="button" aria-pressed={on} aria-label={name} onClick={on ? undefined : use} className="block w-full aria-pressed:cursor-default max-sm:mt-3.5 max-sm:ml-3.5 max-sm:w-28 max-sm:shrink-0 max-sm:self-start max-sm:overflow-hidden max-sm:rounded-ctl">
      {picture}
    </button>
    <div className="flex min-w-0 flex-1 flex-col gap-3 p-3.5">
      <div className="grid flex-1 content-start gap-0.5">
        <p className="font-bold">{name}</p>
        <p className="text-note leading-snug text-muted">{about}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {on ? (
          <span className="inline-flex min-h-8 items-center gap-1.5 pr-2 text-note font-bold text-brand-ink">
            <Check className="size-4" /> {t('in_use')}
          </span>
        ) : (
          <Button small variant="primary" busy={busy} onClick={(e) => (e.currentTarget.closest('li')?.querySelector('button')?.focus(), use())}>
            {t('use_this_theme')}
          </Button>
        )}
        {children}
      </div>
    </div>
  </li>
)

/** The real page, small: drawn only when it is about to be seen. */
function Mini({ d, theme, width: asked = 1200 }: { d?: PageData; theme: Theme | Look; width?: number }) {
  const box = useRef<HTMLDivElement>(null)
  const width = asked * useScale()
  const [size, setSize] = useState(0)
  const [seen, setSeen] = useState(false)
  useEffect(() => {
    const a = new ResizeObserver(([e]) => setSize(e.contentRect.width))
    const b = new IntersectionObserver(([e]) => e.isIntersecting && setSeen(true), { rootMargin: '200px' })
    a.observe(box.current!)
    b.observe(box.current!)
    return () => (a.disconnect(), b.disconnect())
  }, [])
  return (
    <div ref={box} inert className="relative aspect-[16/10] overflow-hidden bg-sunken text-left">
      {d && seen && size > 0 && (
        <div className="absolute top-0 left-0 origin-top-left" style={{ width, height: (width * 10) / 16, transform: `scale(${size / width})` }}>
          <PageView d={d} theme={theme} />
        </div>
      )}
    </div>
  )
}
