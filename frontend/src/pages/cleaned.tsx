import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Sparkles, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { bytes } from '@/lib/format'
import { preview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Cleaned } from '@/lib/types'
import { Button, Dialog, ErrorBox, Loading, Meter, Notice, Segmented, Switch, btn, confirm, useAction } from '@/ui'

/** The copy of a recording with a better sound: to make it, to compare it, to use it. */
export function CleanDialog({ rec, title, onClose }: { rec: number; title: string; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const at = `${s.base}/broadcasts/${rec}/clean`
  const q = useQuery({
    queryKey: [s.id, 'clean', rec],
    queryFn: () => api.get<Cleaned>(at),
    refetchInterval: (x) => (['waiting', 'working'].includes(x.state.data?.state.status ?? '') ? 2000 : false),
  })
  const d = q.data
  const making = d?.state.status === 'waiting' || d?.state.status === 'working'
  const act = (name: string, f: () => Promise<unknown>, done?: string) =>
    run(
      name,
      async () => {
        await f()
        await Promise.all([q.refetch(), qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] }), qc.invalidateQueries({ queryKey: [s.id, 'edit', rec] })])
      },
      done,
    )
  const make = (
    <Button variant={d?.ready ? 'soft' : 'primary'} icon={<Sparkles className="size-4" />} busy={busy === 'make'} onClick={() => act('make', () => api.post(at))}>
      {t(d?.ready ? 'clean_it_again' : 'clean_up')}
    </Button>
  )
  return (
    <Dialog open title={t('clean_up_the_sound')} onClose={onClose}>
      <div className="grid gap-5">
        <div className="grid gap-1">
          <p className="font-semibold">{title}</p>
          <p className="text-muted">{t('clean_up_intro')}</p>
        </div>
        {q.error && !d ? (
          <ErrorBox error={q.error} />
        ) : !d ? (
          <Loading />
        ) : (
          <>
            {d.state.status === 'error' && <ErrorBox error={new Error(d.state.error)} />}
            {(d.ready && !making ? d.way === 'mix' : !d.voices) && <Notice>{t('cleaned_from_the_mix_alone')}</Notice>}
            {making && (
              <div className="grid gap-2" aria-live="polite">
                <Meter value={d.state.progress} max={1} label={t('cleaning_up')} progress />
                <p className="text-muted">{d.state.status === 'waiting' ? t('cleaning_waits') : d.state.paused ? t('cleaning_paused', { done: Math.round(d.state.progress * 100) }) : `${t('cleaning_up')} ${Math.round(d.state.progress * 100)}%`}</p>
              </div>
            )}
            {d.ready && <Compare file={here(`/api${s.base}/broadcasts/${rec}/audio`)} size={d.size} />}
            {d.ready && (
              <Switch checked={d.used} disabled={!!busy} onChange={(used) => void act('use', () => api.put(at, { used }))} label={t('use_the_cleaned_copy')} help={t('use_the_cleaned_copy_help')} />
            )}
            {d.ready && d.episode && s.can('podcasts') && (
              <div className="grid justify-items-start gap-2">
                <p className="text-sm text-muted">{t('the_episode_has_its_own_file')}</p>
                <Button busy={busy === 'episode'} onClick={() => act('episode', () => api.post(`${s.base}/broadcasts/${rec}/edit/episode`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'episodes'] })), t('the_episode_has_this_sound'))}>
                  {t('put_it_in_the_episode')}
                </Button>
              </div>
            )}
            <div className="flex flex-wrap gap-2">
              {!making && make}
              {making && !d.ready && (
                <Button busy={busy === 'stop'} onClick={() => act('stop', () => api.del(at))}>
                  {t('stop')}
                </Button>
              )}
              {d.ready && (
                <>
                  <a className={btn('soft')} href={here(`/api${s.base}/broadcasts/${rec}/audio?clean=1&download=1`)} download>
                    <Download className="size-4" /> {t('download')} ({bytes(d.size)})
                  </a>
                  {!making && (
                    <Button
                      variant="plain"
                      icon={<Trash2 className="size-4" />}
                      busy={busy === 'del'}
                      onClick={async () => {
                        if (await confirm({ title: t('delete_the_cleaned_copy'), body: t('the_recording_stays_as_it_is'), action: t('delete'), danger: true })) void act('del', () => api.del(at))
                      }}
                    >
                      {t('delete')}
                    </Button>
                  )}
                </>
              )}
            </div>
          </>
        )}
      </div>
    </Dialog>
  )
}

/** One player for the two: changing goes on from the same moment. */
function Compare({ file, size }: { file: string; size: number }) {
  const [which, setWhich] = useState<'before' | 'after'>('after')
  const el = useRef<HTMLAudioElement>(null)
  const was = useRef({ at: 0, on: false })
  return (
    <div className="grid justify-items-start gap-3">
      <Segmented
        label={t('compare_the_two')}
        value={which}
        onChange={(v) => {
          if (v === which || !el.current) return
          was.current = { at: el.current.currentTime, on: !el.current.paused }
          setWhich(v)
        }}
        options={[
          { value: 'before', label: t('original') },
          { value: 'after', label: t('cleaned_up') },
        ]}
      />
      <audio
        ref={el}
        controls
        preload="metadata"
        className="w-full"
        aria-label={t(which === 'before' ? 'original' : 'cleaned_up')}
        src={which === 'before' ? file : `${file}?clean=1&v=${size}`}
        onPlay={() => preview.stop()}
        onLoadedMetadata={(e) => {
          if (was.current.at) e.currentTarget.currentTime = was.current.at
          if (was.current.on) void e.currentTarget.play().catch(() => {})
        }}
      />
      <p className="text-note text-muted">{t('compare_help')}</p>
    </div>
  )
}
