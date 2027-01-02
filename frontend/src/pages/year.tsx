import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Save } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { useStation } from '@/lib/station'
import { Picture, Scenes } from '@/public/story'
import { stationPoster, stationScenes } from '@/public/story-scenes'
import type { Year } from '@/public/story-scenes'
import { Button, CopyText, Empty, ErrorBox, Field, Loading, Notice, Panel, Select, Switch, Textarea, btn, cx, useAction } from '@/ui'

interface Page {
  year: number
  is_public: boolean
  hidden: string[]
  words: string
}
interface Told {
  years: number[]
  story: Year
  page: Page
  parts: string[]
}
const PART: Record<string, () => string> = {
  hours: () => t('how_long_people_listened'),
  months: () => t('the_month_with_the_most_of_you'),
  day: () => t('the_day_with_the_most_of_you'),
  clock: () => t('the_hour_of_the_day_you_like_most'),
  nights: () => t('the_sleepless_night'),
  peak: () => t('all_together_at_the_same_moment'),
  air: () => t('on_air_this_year'),
  shows: () => t('the_show_you_listened_to_most'),
  tracks: () => t('the_song_you_listened_to_most'),
  hearts: () => t('the_hearts_you_left'),
  first: () => t('the_first_song_of_the_year'),
}

/** The story of the year: the station reads it, chooses what to tell, and only then puts it on its page. */
export function YearView() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [params, set] = useSearchParams()
  const asked = params.get('y') ?? ''
  const key = [s.id, 'year', asked]
  const q = useQuery({ queryKey: key, placeholderData: keepPreviousData, refetchOnWindowFocus: false, queryFn: () => api.get<Told>(`${s.base}/reports/year${qs({ y: asked })}`) })
  const [v, setV] = useState<Page | null>(null)
  const was = q.data?.page
  useEffect(() => setV(was ?? null), [was])
  const dirty = !!v && !!was && JSON.stringify({ ...v, is_public: 0 }) !== JSON.stringify({ ...was, is_public: 0 })
  useLeave(dirty)
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data || !v) return <Loading rows={10} />
  const { years, story, parts } = q.data
  const st = s.overview?.station
  const may = s.can('profile')
  const save = (o: Partial<Page>, said: string) =>
    run('save', async () => {
      const page = await api.put<Page>(`${s.base}/reports/year/${story.year}`, { ...v, ...o })
      qc.setQueryData<Told>(key, (x) => x && { ...x, page })
    }, said)
  const shown = stationScenes(story).filter((x) => !v.hidden.includes(x.id))
  const link = st ? `${location.origin}/${st.short_name}/year/${story.year}` : ''
  const some = stationScenes(story).length > 0
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <p className="max-w-prose text-sm text-muted">{t('the_story_of_the_year_intro')}</p>
        <Field label={t('year')}>
          <Select value={story.year} onChange={(e) => set({ y: e.target.value }, { replace: true })}>
            {years.map((y) => (
              <option key={y} value={y}>
                {y}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      {!some ? (
        <Panel>
          <Empty title={t('there_is_nothing_to_tell_yet')}>{t('there_is_nothing_to_tell_yet_why')}</Empty>
        </Panel>
      ) : (
        <div className={cx('grid grid-cols-[minmax(0,1fr)] items-start gap-5 xl:grid-cols-[minmax(0,1fr)_24rem]', q.isPlaceholderData && 'opacity-60')}>
          <Panel title={t('the_year_of_station', { year: story.year, station: st?.name ?? '' })}>
            <div className="grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-8">
              {v.words && <p className="text-lg whitespace-pre-line">{v.words}</p>}
              {shown.length ? <Scenes scenes={shown} /> : <p className="text-muted">{t('everything_is_hidden')}</p>}
              <Picture poster={stationPoster(hide(story, v.hidden), st?.name ?? '')} short={st?.short_name ?? ''} />
            </div>
          </Panel>
          <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
            <Panel title={t('the_story_on_the_public_page')}>
              <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
                {!v.is_public ? <p className="text-sm text-muted">{t('only_you_see_it_until_you_say')}</p> : <Notice tone="ok">{t('everybody_can_read_it')}</Notice>}
                {v.is_public && <CopyText text={link} label={t('copy_the_link')} />}
                {!story.over && <p className="text-note text-muted">{t('the_year_is_not_over')}</p>}
                <div className="flex flex-wrap gap-2">
                  {v.is_public && (
                    <a className={btn('soft')} href={link} target="_blank" rel="noreferrer">
                      <ExternalLink className="size-4" />
                      {t('open_it')}
                    </a>
                  )}
                  {may && (
                    <Button variant={v.is_public ? 'soft' : 'primary'} busy={busy === 'save'} onClick={() => void save({ is_public: !v.is_public }, v.is_public ? t('it_is_not_public_any_more') : t('now_everybody_can_read_it'))}>
                      {v.is_public ? t('take_it_off_the_page') : t('put_it_on_the_public_page')}
                    </Button>
                  )}
                </div>
              </div>
            </Panel>
            {may && (
              <Panel title={t('what_it_tells')}>
                <form
                  className="grid grid-cols-[minmax(0,1fr)] gap-4"
                  onSubmit={(e) => {
                    e.preventDefault()
                    void save({}, t('saved'))
                  }}
                >
                  {parts.map((p) => (
                    <Switch key={p} checked={!v.hidden.includes(p)} onChange={(on) => setV({ ...v, hidden: on ? v.hidden.filter((x) => x !== p) : [...v.hidden, p].sort() })} label={PART[p]?.() ?? p} />
                  ))}
                  <p className="text-note text-muted">{t('without_the_hours_the_others_say_no_numbers')}</p>
                  <Field label={t('your_words')} help={t('your_words_help')}>
                    <Textarea rows={4} maxLength={600} value={v.words} onChange={(e) => setV({ ...v, words: e.target.value })} />
                  </Field>
                  <Button type="submit" variant="primary" className="justify-self-start" icon={<Save className="size-4" />} disabled={!dirty} busy={busy === 'save'}>
                    {t('save')}
                  </Button>
                </form>
              </Panel>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

/** The picture tells only what the page tells. */
const hide = (y: Year, hidden: string[]): Year => ({
  ...y,
  ...(hidden.includes('hours') && { seconds: 0 }),
  ...(hidden.includes('air') && { plays: 0, lives: 0 }),
  ...(hidden.includes('hearts') && { hearts: 0 }),
  ...(hidden.includes('tracks') && { tracks: undefined }),
  ...(hidden.includes('shows') && { shows: undefined }),
})
