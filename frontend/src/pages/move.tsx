import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FileUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Button, LinkButton, Notice, Page } from '@/ui'

interface MoveState {
  running: boolean
  step: 'files' | 'music' | 'stations' | ''
  files: number
  bytes: number
  error: string
  stations: { id: number; name: string; tracks: number; missing: number; playlists: number; slots: number; djs: number; mounts: number; notes: string[] }[]
}

/** Stations, playlists, schedule and DJs from an AzuraCast backup. */
export function MovePage() {
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null) // being sent
  const [error, setError] = useState('')
  const q = useQuery({ queryKey: ['move'], queryFn: () => api.get<MoveState>('/system/azuracast'), refetchInterval: (x) => (file || x.state.data?.running ? 1500 : false) })
  const m = q.data
  const busy = !!file || !!m?.running
  useEffect(() => {
    const stay = (e: BeforeUnloadEvent) => e.preventDefault()
    if (file) addEventListener('beforeunload', stay)
    return () => removeEventListener('beforeunload', stay)
  }, [file])
  useEffect(() => {
    if (m && !m.running) void qc.invalidateQueries({ queryKey: ['stations'] })
  }, [m, qc])
  const send = async (f: File) => {
    setFile(f)
    setError('')
    try {
      await api.upload('/system/azuracast', f)
    } catch (e: any) {
      setError(e.message)
    }
    setFile(null)
    void q.refetch()
  }
  const problem = error || (!busy && m?.error)
  return (
    <Page title={t('move_from_azuracast')} intro={t('stations_music_playlists_schedule_and_djs')}>
      <ol className="grid max-w-3xl list-decimal gap-3 pl-6 marker:font-bold">
        <li>{t('in_azuracast_make_a_backup')}</li>
        <li>{t('choose_here_the_file_it_made')}</li>
      </ol>
      <p className="max-w-3xl text-sm text-muted">{t('what_you_have_here_stays')}</p>
      <input
        ref={input}
        type="file"
        hidden
        accept=".zip,.tzst,.zst,.gz,.tgz,.tar"
        onChange={(e) => {
          const f = e.target.files?.[0]
          if (f) void send(f)
          e.target.value = ''
        }}
      />
      {busy ? (
        <div className="grid max-w-xl gap-2" role="status">
          <p className="text-lg font-semibold">{t(m?.step === 'music' ? 'putting_the_music_in_its_place' : m?.step === 'stations' ? 'building_playlists_and_schedule' : 'reading_the_backup')}</p>
          <progress className="h-3 w-full accent-brand" {...(file && (!m || m.step === 'files' || !m.step) ? { value: Math.min(m?.running ? m.bytes : 0, file.size), max: file.size } : {})} />
          <p className="text-sm text-muted">
            {m?.running && bytes(m.bytes)}
            {file && ' / ' + bytes(file.size)}
            {file && ' · ' + t('keep_this_page_open')}
          </p>
        </div>
      ) : (
        <Button variant="primary" className="justify-self-start" icon={<FileUp className="size-4" />} onClick={() => input.current?.click()}>
          {t('choose_the_backup')}
        </Button>
      )}
      {problem && <Notice tone="lamp">{problem}</Notice>}
      {!!m?.stations?.length && (
        <section className="grid gap-4">
          {m.stations.map((s) => (
            <article key={s.id} className="grid gap-3 rounded-panel border border-line bg-surface p-5">
              <h2 className="text-lg font-bold">{s.name}</h2>
              <p>{[plural(s.tracks, 'n_tracks'), `${t('playlists')}: ${s.playlists}`, `${t('time_slots')}: ${s.slots}`, `DJ: ${s.djs}`].join(' · ')}</p>
              {(s.missing > 0 || s.notes.length > 0) && (
                <ul className="grid list-disc gap-1 pl-5 text-sm">
                  {s.missing > 0 && <li>{t('tracks_that_were_not_in_the_backup_n', { n: s.missing })}</li>}
                  {s.notes.map((x) => (
                    <li key={x}>{x}</li>
                  ))}
                </ul>
              )}
              <div className="flex gap-3">
                <LinkButton variant="primary" to={`/station/${s.id}`}>
                  {t('open')}
                </LinkButton>
              </div>
            </article>
          ))}
        </section>
      )}
    </Page>
  )
}
