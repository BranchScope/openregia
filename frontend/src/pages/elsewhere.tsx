import { useQueryClient } from '@tanstack/react-query'
import { FileUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Slot } from '@/lib/types'
import { Button, Checkbox, Empty, FilePick, LinkButton, Notice, Page, Section, Sections, Tag, useAction } from '@/ui'
import { slotText } from '@/ui/schedule-editor'

interface List {
  name: string
  kind: string
  jingles: boolean
  on: boolean
  hourly: boolean
  minute: number
  tracks: number
  here: number
  taken: boolean
  slots: Slot[]
}
interface Found {
  token: string
  program: string
  tracks: number
  here: number
  missing: string[]
  points: number
  lists: List[]
  notes: string[]
}

const kindName = (k: string) => ({ playlist: t('playlist'), crate: t('crate'), autodj: t('crate_of_the_auto_dj'), category: t('category'), event: t('with_its_times') })[k] ?? k

/** When a list would play. Once: from that time, all of it. */
const times = (l: List) => {
  const at = l.hourly ? t('every_hour_at_minute', { minute: String(l.minute).padStart(2, '0') }) : ''
  const s = l.slots.map((x) => (x.loop_once ? slotText({ ...x, end_time: x.start_time }) : slotText(x)))
  return [at, ...s].filter(Boolean).join('; ')
}

/** Playlists, times, jingles and cue points of another program. First what was found, then the yes. */
export function ElsewherePage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [r, setR] = useState<Found | null>(null)
  const [pick, setPick] = useState<number[]>([])
  const [on, setOn] = useState(false)
  const [points, setPoints] = useState(false)
  const [replace, setReplace] = useState(false)
  const [done, setDone] = useState<{ playlists: number; points: number } | null>(null)
  const end = useRef<HTMLDivElement>(null)
  const look = (files: File[]) => {
    const f = new FormData()
    for (const x of files) f.append('file', x, x.name)
    setR(null)
    setDone(null)
    void run('look', async () => {
      const x = await api.upload<Found>(s.base + '/elsewhere', f)
      setPick(x.lists.flatMap((l, i) => (l.here && !l.taken ? [i] : [])))
      setPoints(x.points > 0 && s.can('media'))
      setR(x)
    })
  }
  useEffect(() => {
    if (r || done) end.current?.focus({ preventScroll: true })
  }, [r, done])
  const bring = () =>
    run('bring', async () => {
      const x = await api.post<{ playlists: number; points: number }>(s.base + '/elsewhere/bring', { token: r!.token, lists: pick, on, points, replace })
      setDone(x)
      setR(null)
      void qc.invalidateQueries({ queryKey: [s.id] })
    })
  const wasOn = !!r?.lists.some((l, i) => l.on && pick.includes(i))
  return (
    <Page title={t('from_another_program')} intro={t('from_another_program_intro')}>
      <Sections>
        <Section title={t('the_files')} intro={t('put_the_music_in_the_library_first')}>
          <ul className="grid max-w-prose list-disc gap-1 pl-5 text-sm">
            <li>{t('files_of_mixxx')}</li>
            <li>{t('files_of_radioboss')}</li>
            <li>{t('files_of_sam')}</li>
          </ul>
          <FilePick multiple onFiles={look}>
            <FileUp className="size-4" />
            {busy === 'look' ? t('reading_the_files') : t('choose_the_files')}
          </FilePick>
        </Section>
      </Sections>
      {done && (
        <section ref={end} tabIndex={-1} className="grid justify-items-start gap-3 border-t border-line pt-6 outline-none" role="status">
          <h2 className="text-lg font-bold">{t('it_is_here')}</h2>
          <p>{[plural(done.playlists, 'n_new_playlists'), plural(done.points, 'n_tracks_with_points')].join(' · ')}</p>
          <p className="text-sm text-muted">{t('undo_takes_it_all_back')}</p>
          <LinkButton variant="primary" to={s.link('playlists')}>
            {t('open_the_playlists')}
          </LinkButton>
        </section>
      )}
      {r && (
        <section ref={end} tabIndex={-1} className="grid gap-5 border-t border-line pt-6 outline-none">
          <div className="grid gap-1">
            <h2 className="text-lg font-bold">{t('found_in_program', { program: r.program })}</h2>
            <p>{t('n_of_tracks_are_in_the_library', { here: int(r.here), tracks: int(r.tracks) })}</p>
          </div>
          {r.here < r.tracks && (
            <Notice tone="amber">
              <p>{t('the_missing_tracks_are_left_out')}</p>
              <details className="mt-2">
                <summary className="cursor-pointer font-semibold">{t('which_ones')}</summary>
                <ul className="mt-2 grid max-h-64 gap-1 overflow-y-auto" tabIndex={0} aria-label={t('which_ones')}>
                  {r.missing.map((x) => (
                    <li key={x} className="break-all">
                      {x}
                    </li>
                  ))}
                  {r.tracks - r.here > r.missing.length && <li>{t('and_n_more_tracks', { n: int(r.tracks - r.here - r.missing.length) })}</li>}
                </ul>
              </details>
            </Notice>
          )}
          {r.notes.length > 0 && (
            <Notice tone="neutral">
              <ul className="grid list-disc gap-1 pl-5">
                {r.notes.map((x) => (
                  <li key={x} className="break-words">
                    {x}
                  </li>
                ))}
              </ul>
            </Notice>
          )}
          {r.lists.length > 0 ? (
            <fieldset className="grid gap-2">
              <legend className="mb-2 font-semibold">{t('playlists_to_bring_in')}</legend>
              {r.lists.map((l, i) => (
                <div key={i} className="grid min-w-0 gap-1 rounded-panel bg-surface px-4 py-3">
                  <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
                    <span className="min-w-0 flex-1 basis-48 break-words">
                      <Checkbox checked={pick.includes(i)} disabled={!l.here} onChange={(v) => setPick(v ? [...pick, i] : pick.filter((x) => x !== i))} label={l.name} />
                    </span>
                    <span className="text-note text-muted">{kindName(l.kind)}</span>
                    {l.jingles && <Tag tone="brand">{t('jingles')}</Tag>}
                    {l.taken && <Tag tone="amber">{t('there_is_one_with_this_name')}</Tag>}
                    <span className="text-note text-muted">{t('here_of_tracks', { here: int(l.here), tracks: int(l.tracks) })}</span>
                  </div>
                  {times(l) && <p className="text-note break-words text-muted">{times(l)}</p>}
                </div>
              ))}
            </fieldset>
          ) : (
            <Empty title={t('no_playlists_in_it')}>{t('only_the_tracks_were_found')}</Empty>
          )}
          <div className="grid gap-3">
            {wasOn && <Checkbox checked={on} onChange={setOn} label={t('turn_on_those_that_were_on')} />}
            {r.points > 0 && s.can('media') && <Checkbox checked={points} onChange={setPoints} label={plural(r.points, 'bring_the_points_of_n_tracks')} />}
            {points && <Checkbox checked={replace} onChange={setReplace} label={t('replace_the_points_here')} />}
            {!on && pick.length > 0 && <p className="text-note text-muted">{t('they_arrive_turned_off')}</p>}
          </div>
          <Button variant="primary" className="justify-self-start" busy={busy === 'bring'} disabled={!pick.length && !points} onClick={() => void bring()}>
            {t('bring_it_here')}
          </Button>
        </section>
      )}
    </Page>
  )
}
