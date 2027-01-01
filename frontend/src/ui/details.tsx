import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BookSearch, Check } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { Button, Checkbox, Tag, toast, useAction } from '.'

export interface Found {
  state: 'waiting' | 'open' | 'accepted' | 'refused' | 'none'
  how: '' | 'name' | 'code' | 'sound'
  sure: boolean
  heard: string
  recording: string
  fields: Record<string, string> | null
  cover: boolean
  looked_at: string
}
type Detail = 'artist' | 'title' | 'album' | 'year' | 'genre' | 'label' | 'composer' | 'isrc' | 'cover'
const LABELS: Record<Detail, string> = { artist: t('artist'), title: t('title'), album: t('album'), year: t('year'), genre: t('genre'), label: t('label'), composer: t('composer'), isrc: 'ISRC', cover: t('cover') }
const ORDER = Object.keys(LABELS) as Detail[]
const missing: Partial<Record<Detail, string>> = { year: t('year_lowercase'), genre: t('genre_lowercase'), cover: t('cover_lowercase'), isrc: t('isrc_lowercase') }

/** What was found for a track, to take or to leave piece by piece. */
export function Proposal({ m, found, onDone, children }: { m: Media; found: Found; onDone: (taken: string[]) => void; children?: React.ReactNode }) {
  const s = useStation()
  const { run, busy } = useAction()
  const taken = (k: Detail) => found.state !== 'accepted' || (k === 'cover' ? m.art_updated_at > 0 : m[k] === found.fields![k])
  const parts = ORDER.filter((k) => (k === 'cover' ? found.cover : found.fields?.[k]) && taken(k))
  const [off, setOff] = useState<Set<Detail>>(new Set())
  const wanted = parts.filter((k) => !off.has(k))
  const open = found.state === 'open'
  const what = { what: found.heard }
  const how = found.how === 'name' ? t('recognized_by_name', what) : found.how === 'code' ? t('recognized_by_code', what) : found.how === 'sound' ? t('recognized_by_sound', what) : ''
  return (
    <div className="grid gap-3">
      {how && (
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm wrap-anywhere">
          <Tag tone={found.sure ? 'ok' : 'amber'}>{found.sure ? t('no_doubt') : t('check_it')}</Tag>
          <span>{how}</span>
          {found.recording && (
            <a className="text-note font-semibold text-brand-ink underline" href={`https://musicbrainz.org/recording/${found.recording}`} target="_blank" rel="noreferrer">
              {t('see_it_on_musicbrainz')}
            </a>
          )}
        </p>
      )}
      {open && !found.sure && <p className="text-note text-muted">{t('check_it_help')}</p>}
      {parts.length > 0 && (
        <ul className="grid gap-x-6 gap-y-2 sm:grid-cols-2">
          {parts.map((k) => {
            const text = (
              <span className="flex min-w-0 flex-wrap items-center gap-x-2 text-sm wrap-anywhere">
                <span className="text-muted">{LABELS[k]}</span>
                {k === 'cover' ? <img src={`/api${s.base}/media/${m.id}/details/cover?v=${Date.parse(found.looked_at)}`} alt="" loading="lazy" className="size-16 rounded-[4px] bg-sunken object-cover" /> : <span className="font-semibold">{found.fields![k]}</span>}
              </span>
            )
            return (
              <li key={k} className="min-w-0">
                {open && s.can('media') ? (
                  <Checkbox
                    label={text}
                    checked={!off.has(k)}
                    onChange={(v) => {
                      const x = new Set(off)
                      v ? x.delete(k) : x.add(k)
                      setOff(x)
                    }}
                  />
                ) : (
                  text
                )}
              </li>
            )
          })}
        </ul>
      )}
      {s.can('media') && (
        <div className="flex flex-wrap gap-2 empty:hidden">
          {open && (
            <>
              <Button
                small
                variant="primary"
                icon={<Check className="size-3.5" />}
                busy={busy === 'yes'}
                onClick={() => {
                  if (!wanted.length) return toast(t('choose_something_to_accept'), 'error')
                  void run('yes', () => api.post(s.base + '/media/details/accept', { tracks: [{ id: m.id, fields: wanted }] }).then(() => onDone(wanted)), t('details_saved'))
                }}
              >
                {t('accept_the_details')}
              </Button>
              <Button small busy={busy === 'no'} onClick={() => void run('no', () => api.post(s.base + '/media/details/refuse', { ids: [m.id] }).then(() => onDone([])))}>
                {t('no_thanks')}
              </Button>
            </>
          )}
          {found.state === 'refused' && (
            <Button small busy={busy === 'back'} onClick={() => void run('back', () => api.post(s.base + '/media/details/refuse', { ids: [m.id], back: true }).then(() => onDone([])))}>
              {t('decide_again')}
            </Button>
          )}
          {children}
        </div>
      )}
    </div>
  )
}

/** What a track lacks, in its details, with a button to look for it. fill puts what is accepted in the form that is open. */
export function MissingDetails({ m, fill }: { m: Media; fill: (o: Record<string, string>) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const key = [s.id, 'media', 'details', 'one', m.id]
  const q = useQuery({ queryKey: key, queryFn: () => api.get<{ details: Found | null; lacks: Detail[] }>(`${s.base}/media/${m.id}/details`), enabled: s.can('media'), staleTime: 0 })
  if (!q.data) return null
  const { details: found, lacks } = q.data
  const what = lacks.filter((k) => missing[k]).map((k) => missing[k]!)
  if (found?.state !== 'open' && !what.length) return null
  return (
    <section className="grid justify-items-start gap-3 border-t border-line pt-4 sm:col-span-2">
      <h3 className="flex items-center gap-2 text-sm font-semibold">
        <BookSearch className="size-4 text-muted" />
        {t('missing_details')}
      </h3>
      {found?.state === 'open' ? (
        <Proposal
          m={m}
          found={found}
          onDone={(taken) => {
            fill(Object.fromEntries(taken.filter((k) => found.fields?.[k]).map((k) => [k, found.fields![k]])))
            void qc.invalidateQueries({ queryKey: [s.id, 'media'] })
          }}
        />
      ) : (
        <>
          <p className="text-sm text-muted" role="status">
            {busy ? t('looking_in_the_encyclopedia') : found?.state === 'none' ? t('nothing_found_for_this_track') : t('this_track_lacks', { what: what.join(', ') })}
          </p>
          <Button small icon={<BookSearch className="size-3.5" />} busy={busy === 'look'} onClick={() => void run('look', () => api.post(`${s.base}/media/${m.id}/details`).then((r) => qc.setQueryData(key, r)))}>
            {t('find_the_details')}
          </Button>
        </>
      )}
    </section>
  )
}
