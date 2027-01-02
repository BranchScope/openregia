import { useQueryClient } from '@tanstack/react-query'
import { Palmtree, Pencil, Plus, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { api } from '@/lib/api'
import { addDays, date, dateOf, isoDay } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Playlist, ShowPage, ShowRecording, ShowSeason } from '@/lib/types'
import { Button, Field, Fold, FormDialog, IconButton, Input, NumberInput, Select } from '.'

const long = { weekday: 'long', day: 'numeric', month: 'long' } as const

/** Where a show is today, from what is written in the form. */
function today(l: ShowSeason[], now: string) {
  const on = l.find((s) => s.from && now >= s.from && (!s.to || now <= s.to))
  if (on) return t('season_season', { season: on.number })
  const next = l.filter((s) => s.from > now).sort((a, b) => (a.from < b.from ? -1 : 1))[0]
  const day = next && date(dateOf(next.from), long)
  return !next ? t('on_a_break_the_return_is_to_be_decided') : l.some((s) => s.from && s.from <= now) ? t('on_a_break_it_starts_again_day', { day }) : t('it_starts_day', { day })
}

/** The seasons of a show, in its form: the numbers of the episodes, and the breaks between one and the next. */
export function ShowSeasons({ v, set, playlists, since }: { v: Partial<ShowPage>; set: (o: Partial<ShowPage>) => void; playlists: Playlist[]; since?: string }) {
  const s = useStation()
  const box = useRef<HTMLDivElement>(null)
  const l = v.seasons ?? []
  const now = new Date().toLocaleDateString('sv', { timeZone: s.overview?.station.timezone })
  const put = (seasons: ShowSeason[]) => set({ seasons })
  const change = (i: number, o: Partial<ShowSeason>) => put(l.map((x, j) => (j === i ? { ...x, ...o } : x)))
  const last = l[l.length - 1]
  const number = Math.max(0, ...l.map((x) => x.number)) + 1
  const focus = (n: number, k: string) => setTimeout(() => box.current?.querySelectorAll<HTMLElement>('fieldset')[n]?.querySelector<HTMLElement>(`[name=${k}]`)?.focus())
  const add = () => {
    put([...l, { number, from: last?.to ? isoDay(addDays(dateOf(last.to), 1)) : now, to: '', first: 1 }])
    focus(l.length, 'from')
  }
  const rest = () => {
    const open = last ?? { number: 1, from: since && since < now ? since : now, to: '', first: 1 }
    const to = open.to || now
    put([...l.slice(0, -1), { ...open, to }, { number: open.number + 1, from: isoDay(addDays(dateOf(to > now ? to : now), 60)), to: '', first: 1 }])
    focus(Math.max(0, l.length - 1), 'to')
  }
  const pauses = l.some((x) => x.to)
  return (
    <Fold title={t('seasons_and_breaks')} note={l.length ? today(l, now) : t('off')} open={!!l.length}>
      <p className="text-note text-muted">{t('each_episode_gets_its_number')}</p>
      <div ref={box} className="grid gap-3">
        {l.map((x, i) => (
          <fieldset key={i} className="grid gap-3 rounded-ctl border border-line p-4">
            <legend className="sr-only">{t('season_season', { season: x.number })}</legend>
            <div className="grid grid-cols-2 gap-4">
              <Field label={t('season')}>
                <NumberInput min={1} max={9999} required value={x.number} onValue={(n) => change(i, { number: n ?? 0 })} />
              </Field>
              <Field label={t('number_of_its_first_episode')}>
                <NumberInput min={1} max={99999} required value={x.first} onValue={(n) => change(i, { first: n ?? 1 })} />
              </Field>
              <Field label={t('from_the_day')}>
                <Input type="date" name="from" required value={x.from} onChange={(e) => change(i, { from: e.target.value })} />
              </Field>
              <Field label={t('last_day')} help={x.to ? undefined : i < l.length - 1 ? t('empty_until_the_next_one') : t('empty_it_goes_on')}>
                <Input type="date" name="to" min={x.from} value={x.to} onChange={(e) => change(i, { to: e.target.value })} />
              </Field>
            </div>
            <Button
              small
              className="justify-self-start"
              icon={<Trash2 className="size-4" />}
              onClick={() => {
                put(l.filter((_, j) => j !== i))
                setTimeout(() => box.current?.nextElementSibling?.querySelector('button')?.focus())
              }}
            >
              {t('remove_season_n', { n: x.number })}
            </Button>
          </fieldset>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button icon={<Palmtree className="size-4" />} onClick={rest}>
          {t('take_a_break')}
        </Button>
        <Button icon={<Plus className="size-4" />} onClick={add}>
          {t('add_a_season')}
        </Button>
      </div>
      {pauses && (
        <Field label={t('what_plays_during_the_break')} help={t('at_the_times_of_the_show')}>
          <Select value={v.break_playlist ?? 0} onChange={(e) => set({ break_playlist: Number(e.target.value) })}>
            <option value={0}>{t('the_usual_music_capital')}</option>
            {playlists
              .filter((p) => !p.is_jingle && p.source !== 'remote' && !v.playlists?.includes(p.id))
              .map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
          </Select>
        </Field>
      )}
    </Fold>
  )
}

/** The number of an episode, beside its recording. */
export function EpisodeNumber({ show, r }: { show: ShowPage; r: ShowRecording }) {
  const s = useStation()
  const qc = useQueryClient()
  const [edit, setEdit] = useState<{ season: number; number: number } | null>(null)
  if (!show.seasons.length && !r.number) return null
  return (
    <p className="flex flex-wrap items-center gap-1 text-sm">
      {r.number ? t('season_s_episode_n', { s: r.season, n: r.number }) : t('without_a_number')}
      {s.can('podcasts') && (
        <IconButton label={t('change_the_number')} onClick={() => setEdit({ season: r.season || show.seasons[show.seasons.length - 1]?.number || 1, number: r.number || 1 })}>
          <Pencil className="size-4" />
        </IconButton>
      )}
      {edit && (
        <FormDialog
          open
          title={t('change_the_number')}
          onClose={() => setEdit(null)}
          onSubmit={async () => {
            await api.put(`${s.base}/shows/${show.id}/recordings/${r.id}`, edit)
            await Promise.all([['shows'], ['episodes']].map((k) => qc.invalidateQueries({ queryKey: [s.id, ...k] })))
            setEdit(null)
          }}
        >
          <div className="grid grid-cols-2 gap-4">
            <Field label={t('season')}>
              <NumberInput min={1} max={9999} required value={edit.season} onValue={(n) => setEdit({ ...edit, season: n ?? 0 })} />
            </Field>
            <Field label={t('number')}>
              <NumberInput min={1} max={99999} required value={edit.number} onValue={(n) => setEdit({ ...edit, number: n ?? 0 })} />
            </Field>
          </div>
          {!!r.episode && <p className="text-note text-muted">{t('the_published_episode_changes_too')}</p>}
        </FormDialog>
      )}
    </p>
  )
}
