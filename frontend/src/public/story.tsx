import { Download, Share } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { Art, Segmented, cx, toast } from '@/ui'
import { SIZE, draw } from './story-picture'
import type { Shape } from './story-picture'
import type { Poster, Scene } from './story-scenes'

/** A story, one scene under the other. */
export function Scenes({ scenes }: { scenes: Scene[] }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)]">
      {scenes.map((x) => (
        <section key={x.id} className="grid grid-cols-[minmax(0,1fr)] gap-3 border-t border-line py-8 first:border-0 first:pt-0">
          <h3 className="text-sm font-semibold text-muted">{x.kicker}</h3>
          <p className="wide text-[clamp(2rem,8vw,3.75rem)] leading-[1.05] font-extrabold break-words hyphens-auto">{x.big}</p>
          {x.text && <p className="max-w-[60ch] text-lg">{x.text}</p>}
          {x.bars && <Bars {...x.bars} />}
          {!!x.rows?.length && (
            <ol className="mt-2 grid">
              {x.rows.map((r, i) => (
                <li key={i} className="flex items-center gap-3 border-b border-line/70 py-2.5 last:border-0">
                  <span className="num w-6 shrink-0 font-bold text-muted">{i + 1}</span>
                  {r.art && <Art src={r.art} className="size-11 rounded-ctl" />}
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-semibold">{r.title}</span>
                    {r.sub && <span className="block truncate text-sm text-muted">{r.sub}</span>}
                  </span>
                  {r.value && <span className="num shrink-0 text-sm text-muted">{r.value}</span>}
                </li>
              ))}
            </ol>
          )}
        </section>
      ))}
    </div>
  )
}

/** How the months or the hours compare. The highest one has the color, and it is the one written above. */
function Bars({ values, label }: { values: number[]; label: (i: number) => string }) {
  const most = Math.max(...values, 1e-9)
  const best = values.indexOf(Math.max(...values))
  return (
    <div aria-hidden className="mt-2 grid gap-1.5">
      <div className="flex h-28 items-end gap-1">
        {values.map((v, i) => (
          <span key={i} title={label(i)} className={cx('min-h-0.5 flex-1 rounded-t-[3px]', i === best ? 'bg-brand' : 'bg-ink/20')} style={{ height: `${(v / most) * 100}%` }} />
        ))}
      </div>
      <div className="flex justify-between text-sm text-muted">
        <span>{label(0)}</span>
        <span>{label(values.length - 1)}</span>
      </div>
    </div>
  )
}

/** The picture to share. It is made here, and goes where the person sends it. */
export function Picture({ poster, short }: { poster: Poster; short: string }) {
  const [shape, setShape] = useState<Shape>('tall')
  const [made, setMade] = useState<{ blob: Blob; url: string } | null>(null)
  const probe = useRef<HTMLDivElement>(null)
  const key = JSON.stringify(poster)
  useEffect(() => {
    let gone = false
    let url = ''
    const css = getComputedStyle(probe.current!)
    void draw(poster, shape, { back: css.backgroundColor, ink: css.color, font: css.fontFamily }, `${location.host}/${short}`)
      .then((blob) => {
        if (gone) return
        url = URL.createObjectURL(blob)
        setMade({ blob, url })
      })
      .catch(() => undefined)
    return () => {
      gone = true
      if (url) URL.revokeObjectURL(url)
    }
  }, [key, shape]) // eslint-disable-line
  const name = `${short}-${poster.title.replace(/\D+/g, '')}.png`
  const png = made && new File([made.blob], name, { type: 'image/png' })
  const can = !!png && !!navigator.canShare?.({ files: [png] })
  const button = 'inline-flex min-h-11 items-center gap-2 rounded-ctl px-4 text-sm font-semibold'
  return (
    <section className="grid gap-4">
      <h2 className="wide text-xl font-extrabold">{t('a_picture_to_share')}</h2>
      <div ref={probe} aria-hidden className="wide hidden bg-brand text-on-brand" />
      <Segmented
        label={t('shape_of_the_picture')}
        value={shape}
        onChange={setShape}
        options={[
          { value: 'tall', label: t('for_the_stories') },
          { value: 'square', label: t('square') },
        ]}
      />
      {made && <img src={made.url} width={SIZE[shape][0]} height={SIZE[shape][1]} alt={[poster.name, poster.title, ...poster.numbers.map((n) => `${n.big} ${n.small}`)].join(', ')} className={cx('h-auto rounded-panel', shape === 'tall' ? 'w-60' : 'w-80 max-w-full')} />}
      <div className="flex flex-wrap gap-2">
        {can && (
          <button type="button" className={cx(button, 'bg-brand text-on-brand')} onClick={() => void navigator.share({ files: [png!] }).catch((e) => e.name !== 'AbortError' && toast(e.message, 'error'))}>
            <Share className="size-4" />
            {t('share')}
          </button>
        )}
        {made && (
          <a className={cx(button, can ? 'border border-line' : 'bg-brand text-on-brand')} href={made.url} download={name}>
            <Download className="size-4" />
            {t('download')}
          </a>
        )}
      </div>
    </section>
  )
}
