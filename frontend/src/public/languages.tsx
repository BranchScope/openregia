import { Languages } from 'lucide-react'
import type { Source } from '@/lib/radio'
import { t } from '@/lib/i18n'
import type { NowPlaying } from '@/lib/types'
import { cx } from '@/ui'
import { languageID } from './data'

/** In which language to listen, while somebody is interpreting. */
export function LanguageChoice({ np, src, pick, usual }: { np: NowPlaying; src?: Source; pick: (id: string) => void; usual: string }) {
  const list = (np.languages ?? []).filter((l) => l.here || src?.id === languageID(l.url))
  if (!list.length || !np.online) return null
  const all = [{ id: usual, name: t('the_original') }, ...list.map((l) => ({ id: languageID(l.url), name: l.name }))]
  const now = all.find((x) => x.id === src?.id) ?? all[0]
  const silent = list.find((l) => languageID(l.url) === now.id && !l.here)
  return (
    <section aria-labelledby="languages" className="mb-12 grid gap-3 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <h2 id="languages" className="wide flex items-center gap-2 text-xl leading-snug font-extrabold">
        <Languages className="size-5 shrink-0" aria-hidden />
        {t('listen_in_your_language')}
      </h2>
      <div role="group" aria-labelledby="languages" className="flex flex-wrap gap-2">
        {all.map((x) => (
          <button key={x.id} type="button" aria-pressed={x === now} onClick={() => pick(x.id)} className={cx('min-h-11 rounded-ctl border-2 px-5 font-semibold', x === now ? 'border-brand bg-brand text-on-brand' : 'border-line hover:border-brand')}>
            {x.name}
          </button>
        ))}
      </div>
      {silent && <p role="status" className="text-sm text-muted">{t('the_interpreter_went_away_usual_program')}</p>}
    </section>
  )
}
