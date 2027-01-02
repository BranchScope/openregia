import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Download, ImageUp, RotateCcw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qs } from '@/lib/api'
import { lang, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Placard, PosterSays, PosterShape, PosterStyle } from '@/lib/types'
import { Button, Dialog, ErrorBox, Field, FilePick, Input, Loading, Segmented, Switch, btn, copy, useAction, useForm } from '.'
import { PublishButton } from './publish'

export const shapes = (): { value: PosterShape; label: string; size: string; where: string }[] => [
  { value: 'square', label: t('square'), size: '1080 × 1080', where: t('posts_everywhere') },
  { value: 'portrait', label: t('portrait'), size: '1080 × 1350', where: t('posts_on_instagram_and_facebook') },
  { value: 'story', label: t('story'), size: '1080 × 1920', where: t('stories_and_status') },
  { value: 'screen', label: t('screen_shape'), size: '1920 × 1080', where: t('youtube_and_screens') },
  { value: 'wide', label: t('link_shape'), size: '1200 × 630', where: t('previews_of_links') },
]
export const styles = (): { value: PosterStyle; label: string }[] => [
  { value: 'split', label: t('photo_and_words') },
  { value: 'full', label: t('photo_everywhere') },
  { value: 'words', label: t('only_words') },
]
const says = ({ title, line, when, style, logo }: PosterSays): PosterSays => ({ title, line, when, style, logo })

/** Where a poster is drawn. Everything that changes it is in the address: browsers keep the last one. */
export const posterURL = (base: string, x: Pick<Placard, 'key' | 'version'>, shape: PosterShape, more: Record<string, string | boolean> = {}) => `/api${base}/posters/${x.key}/${shape}.jpg${qs({ lang, v: x.version, ...more })}`

/** The poster of a show, an episode, an event or a guest: seen in every size, corrected and downloaded. */
export function PosterDialog({ k, onClose }: { k: string; onClose: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'posters', k], queryFn: () => api.get<Placard>(`${s.base}/posters/${k}`) })
  if (q.data) return <Open x={q.data} onClose={onClose} />
  return (
    <Dialog open onClose={onClose} title={t('poster')} size="xl">
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading />}
    </Dialog>
  )
}

let last: PosterShape = 'square' // who makes stories makes the next one too

function Open({ x, onClose }: { x: Placard; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [shape, setShape] = useState(last)
  const f = useForm(says(x))
  const [seen, setSeen] = useState('') // what is being tried and not saved yet
  const can = s.can('podcasts')
  const at = `${s.base}/posters/${x.key}`
  const now = JSON.stringify(f.v)
  const changed = now !== JSON.stringify(says(x))
  useEffect(() => {
    const id = setTimeout(() => setSeen(changed ? now : ''), 400)
    return () => clearTimeout(id)
  }, [now, changed])
  const keep = (p: Promise<Placard>, words = false) =>
    p.then((n) => {
      qc.setQueryData([s.id, 'posters', x.key], n)
      if (words) f.setV(says(n))
      void qc.invalidateQueries({ queryKey: [s.id, 'posters'] })
    })
  const all = shapes()
  const one = all.find((z) => z.value === shape)!
  const own = (k: 'title' | 'line' | 'when') => ({ ...f.text(k), placeholder: x.usual[k], maxLength: k === 'when' ? 80 : 200 })
  const logo = !!s.overview?.station.branding.logo
  return (
    <Dialog
      open
      onClose={onClose}
      size="xl"
      title={t('poster_of_name', { name: x.title })}
      footer={
        <>
          {changed && (
            <Button
              variant="primary"
              busy={busy === 'save'}
              onClick={() => void run('save', () => keep(api.put<Placard>(at, { ...f.v, logo: f.v.logo === x.usual.logo ? null : f.v.logo, show_id: x.own?.show_id }), true), t('saved'))}
            >
              {t('save')}
            </Button>
          )}
          <Button icon={<Copy className="size-4" />} onClick={() => void copy(x.caption)}>
            {t('copy_the_text')}
          </Button>
          <a className={btn('soft')} href={`/api${at}/all.zip${qs({ lang })}`} download>
            <Download className="size-4" />
            {t('all_the_sizes')}
          </a>
          {!changed && can && <PublishButton about={x.key} />}
          {!changed && (
            <a className={btn('primary')} href={posterURL(s.base, x, shape, { download: true })} download>
              <Download className="size-4" />
              {t('download')}
            </a>
          )}
        </>
      }
    >
      <div className="grid gap-6 md:grid-cols-[minmax(0,1fr)_18rem]">
        <div className="grid content-start justify-items-center gap-3">
          <Segmented
            label={t('shape')}
            value={shape}
            onChange={(v) => setShape((last = v))}
            options={all.map(({ value, label }) => ({ value, label }))}
          />
          <p className="text-center text-note text-muted">
            {one.size} · {one.where}
          </p>
          <div className="grid h-[52vh] w-full place-items-center">
            <img key={shape} src={posterURL(s.base, x, shape, seen ? { as: seen } : {})} alt={[f.v.when, f.v.title, f.v.line].filter(Boolean).join(', ')} className="max-h-[52vh] max-w-full rounded-ctl shadow-sm" />
          </div>
        </div>
        {can && (
          <div className="grid content-start gap-4">
            <Field label={x.kind === 'guest' ? t('name_of_the_guest') : t('title')}>
              <Input {...own('title')} />
            </Field>
            <Field label={t('line_below')}>
              <Input {...own('line')} />
            </Field>
            <Field label={t('when_line')} help={x.kind === 'guest' || x.kind === 'show' ? t('empty_it_follows_the_schedule') : undefined}>
              <Input {...own('when')} />
            </Field>
            <Field label={t('look')}>
              <Segmented label={t('look')} value={f.v.style} onChange={(v) => f.set('style', v)} options={styles()} />
            </Field>
            {logo && <Switch {...f.flag('logo')} label={t('with_the_logo')} />}
            {f.v.style !== 'words' && (
              <div className="flex flex-wrap gap-2">
                <FilePick accept="image/*" className={btn('soft', true)} onFiles={([file]) => void run('photo', () => keep(api.upload<Placard>(at + '/photo', file)), t('photo_saved'))}>
                  <ImageUp className="size-4" />
                  {x.photo ? t('change_the_photo') : t('add_a_photo')}
                </FilePick>
                {!!x.own?.art_updated_at && (
                  <Button small onClick={() => void run('photo', () => keep(api.del<Placard>(at + '/photo')))}>
                    {t('remove_the_photo')}
                  </Button>
                )}
              </div>
            )}
            {x.own && x.kind !== 'guest' && (
              <Button
                small
                variant="plain"
                className="justify-self-start"
                icon={<RotateCcw className="size-4" />}
                onClick={() => void run('back', () => api.del(at).then(() => keep(api.get<Placard>(at), true)), t('the_poster_follows_by_itself'))}
              >
                {t('as_it_was_by_itself')}
              </Button>
            )}
          </div>
        )}
      </div>
    </Dialog>
  )
}
